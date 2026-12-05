package postgres

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/jackc/pgx/v5"
)

const manualImportSelect = `SELECT
	i.id::text, i.artifact_id::text, i.source_id, i.dataset_id, COALESCE(i.tenant_id::text, ''),
	i.visibility, i.mapping_version, i.schema_version, i.entity_type, i.config_sha256,
	i.parser_config, i.metadata, i.coverage, i.report, i.status, i.input_count, i.accepted_count,
	i.rejected_count, i.ignored_count, i.duplicate_count, i.published_count, i.created_at, i.committed_at,
	a.id::text, a.source_id, a.dataset_id, COALESCE(a.tenant_id::text, ''), a.visibility,
	a.municipality_ibge, a.external_key, a.content_sha256, a.storage_key, a.content_type, a.size_bytes,
	COALESCE(a.source_url, ''), COALESCE(a.source_version, ''), a.metadata, a.version, a.fetched_at, a.created_at
	FROM manual_import i JOIN raw_artifact a ON a.id = i.artifact_id`

func (store SourceStore) StoreManualImport(
	ctx context.Context,
	artifact domainsources.RawArtifact,
	manualImport domainsources.ManualImport,
	rows []domainsources.ManualImportRow,
	access authorization.TenantAccess,
	event audit.Event,
) (domainsources.ManualImport, bool, error) {
	if artifact.Validate() != nil || manualImport.Validate() != nil ||
		len(rows) != manualImport.InputCount {
		return domainsources.ManualImport{}, false, domainsources.ErrInvalid
	}
	countAccepted, countRejected, countIgnored, countDuplicates := 0, 0, 0, 0
	for _, row := range rows {
		if row.Validate() != nil || row.ImportID != manualImport.ID {
			return domainsources.ManualImport{}, false, domainsources.ErrInvalid
		}
		switch row.Status {
		case "accepted":
			countAccepted++
		case "rejected":
			countRejected++
		case "duplicate":
			countIgnored++
			countDuplicates++
		}
	}
	if countAccepted != manualImport.AcceptedCount || countRejected != manualImport.RejectedCount ||
		countIgnored != manualImport.IgnoredCount || countDuplicates != manualImport.DuplicateCount {
		return domainsources.ManualImport{}, false, domainsources.ErrInvalid
	}
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return domainsources.ManualImport{}, false, err
	}
	defer tx.Rollback(ctx)
	if err := setTenantAccess(ctx, tx, access); err != nil {
		return domainsources.ManualImport{}, false, err
	}
	lockKey := fmt.Sprintf("manual-import:%s:%s:%s:%s", artifact.SourceID, artifact.DatasetID, artifact.TenantID, artifact.ContentSHA256)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
		return domainsources.ManualImport{}, false, err
	}
	artifact, _, err = store.findOrCreateArtifact(ctx, tx, artifact)
	if err != nil {
		return domainsources.ManualImport{}, false, err
	}
	if !manualImportArtifactMatches(artifact, manualImport.Artifact) {
		return domainsources.ManualImport{}, false, domainsources.ErrConflict
	}
	manualImport.ArtifactID = artifact.ID
	manualImport.Artifact = artifact
	manualImport.SourceID = artifact.SourceID
	manualImport.DatasetID = artifact.DatasetID
	manualImport.TenantID = artifact.TenantID
	manualImport.Visibility = artifact.Visibility
	existing, err := scanManualImport(tx.QueryRow(ctx,
		manualImportSelect+` WHERE i.artifact_id = $1::uuid AND i.mapping_version = $2 FOR UPDATE OF i`,
		artifact.ID, manualImport.MappingVersion,
	))
	if err == nil {
		if existing.ConfigSHA256 != manualImport.ConfigSHA256 {
			return domainsources.ManualImport{}, false, domainsources.ErrConflict
		}
		event.ResourceID = existing.ID
		if err := recordAuditInTx(ctx, tx, event); err != nil {
			return domainsources.ManualImport{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return domainsources.ManualImport{}, false, err
		}
		return existing, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domainsources.ManualImport{}, false, err
	}
	if manualImport.CreatedAt.IsZero() {
		manualImport.CreatedAt = time.Now().UTC()
	}
	if err := manualImport.Validate(); err != nil {
		return domainsources.ManualImport{}, false, domainsources.ErrInvalid
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO manual_import
			 (id, artifact_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, mapping_version, schema_version, entity_type,
		  config_sha256, parser_config, metadata, coverage, report, status, input_count, accepted_count, rejected_count,
		  ignored_count, duplicate_count, published_count, created_at, committed_at)
		 VALUES ($1::uuid, $2::uuid, $3, $4, NULLIF($5, '')::uuid, $6, $7, $8, $9, $10, $11,
		         $12::jsonb, $13::jsonb, $14::jsonb, $15::jsonb, $16, $17, $18, $19, $20, $21, $22, $23, NULL)`,
		manualImport.ID, artifact.ID, artifact.SourceID, artifact.DatasetID, artifact.TenantID,
		string(artifact.Visibility), artifact.MunicipalityIBGE, manualImport.MappingVersion, manualImport.SchemaVersion, manualImport.EntityType,
		manualImport.ConfigSHA256, manualImport.ParserConfig, manualImport.Metadata, manualImport.Coverage,
		manualImport.Report, manualImport.Status, manualImport.InputCount, manualImport.AcceptedCount,
		manualImport.RejectedCount, manualImport.IgnoredCount, manualImport.DuplicateCount,
		manualImport.PublishedCount, manualImport.CreatedAt,
	)
	if err != nil {
		return domainsources.ManualImport{}, false, mapSourceStoreError(err)
	}
	for _, row := range rows {
		codes := row.ErrorCodes
		if codes == nil {
			codes = []string{}
		}
		errorCodes, marshalErr := json.Marshal(codes)
		if marshalErr != nil {
			return domainsources.ManualImport{}, false, domainsources.ErrInvalid
		}
		var observedAt any
		if !row.ObservedAt.IsZero() {
			observedAt = row.ObservedAt.UTC()
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO manual_import_row
			 (import_id, source_id, dataset_id, tenant_id, visibility, row_number, external_key, observed_at,
			  municipality_ibge, status, error_codes, fields)
			 VALUES ($1::uuid, $2, $3, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9, $10, $11::jsonb, $12::jsonb)`,
			manualImport.ID, artifact.SourceID, artifact.DatasetID, artifact.TenantID, string(artifact.Visibility),
			row.RowNumber, row.ExternalKey, observedAt, row.MunicipalityIBGE, row.Status, errorCodes, nullableJSON(row.Fields),
		)
		if err != nil {
			return domainsources.ManualImport{}, false, mapSourceStoreError(err)
		}
	}
	event.ResourceID = manualImport.ID
	if err := recordAuditInTx(ctx, tx, event); err != nil {
		return domainsources.ManualImport{}, false, err
	}
	stored, err := scanManualImport(tx.QueryRow(ctx, manualImportSelect+` WHERE i.id = $1::uuid`, manualImport.ID))
	if err != nil {
		return domainsources.ManualImport{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsources.ManualImport{}, false, err
	}
	return stored, false, nil
}

func manualImportArtifactMatches(existing, requested domainsources.RawArtifact) bool {
	return existing.SourceID == requested.SourceID && existing.DatasetID == requested.DatasetID &&
		existing.TenantID == requested.TenantID && existing.Visibility == requested.Visibility &&
		existing.ExternalKey == requested.ExternalKey && existing.ContentSHA256 == requested.ContentSHA256 &&
		existing.StorageKey == requested.StorageKey && existing.ContentType == requested.ContentType &&
		existing.MunicipalityIBGE == requested.MunicipalityIBGE && existing.SizeBytes == requested.SizeBytes &&
		existing.SourceURL == requested.SourceURL && existing.SourceVersion == requested.SourceVersion &&
		manualImportJSONValuesEqual(existing.Metadata, requested.Metadata)
}

func manualImportJSONValuesEqual(left, right json.RawMessage) bool {
	leftValue, leftErr := decodeManualImportJSONValue(left)
	rightValue, rightErr := decodeManualImportJSONValue(right)
	return leftErr == nil && rightErr == nil && reflect.DeepEqual(leftValue, rightValue)
}

func decodeManualImportJSONValue(raw json.RawMessage) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, domainsources.ErrInvalid
		}
		return nil, err
	}
	return value, nil
}

func (store SourceStore) GetManualImport(
	ctx context.Context,
	id string,
	access authorization.TenantAccess,
) (domainsources.ManualImport, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	defer tx.Rollback(ctx)
	if err := setTenantAccess(ctx, tx, access); err != nil {
		return domainsources.ManualImport{}, err
	}
	result, err := scanManualImport(tx.QueryRow(ctx, manualImportSelect+` WHERE i.id = $1::uuid`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsources.ManualImport{}, domainsources.ErrNotFound
	}
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsources.ManualImport{}, err
	}
	return result, nil
}

func (store SourceStore) CommitManualImport(
	ctx context.Context,
	id string,
	access authorization.TenantAccess,
	event audit.Event,
) (domainsources.ManualImport, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	defer tx.Rollback(ctx)
	if err := setTenantAccess(ctx, tx, access); err != nil {
		return domainsources.ManualImport{}, err
	}
	manualImport, err := scanManualImport(tx.QueryRow(ctx,
		manualImportSelect+` WHERE i.id = $1::uuid FOR UPDATE OF i`, id,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsources.ManualImport{}, domainsources.ErrNotFound
	}
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	event.ResourceID = manualImport.ID
	if manualImport.Status == "committed" {
		manualImport.Duplicate = true
		if err := recordAuditInTx(ctx, tx, event); err != nil {
			return domainsources.ManualImport{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return domainsources.ManualImport{}, err
		}
		return manualImport, nil
	}
	if manualImport.AcceptedCount == 0 {
		return domainsources.ManualImport{}, domainsources.ErrManualImportNotReady
	}
	// The locked parent serializes commits and row inserts; child rows stay append-only.
	rows, err := tx.Query(ctx,
		`SELECT row_number, external_key, observed_at, municipality_ibge, fields
		 FROM manual_import_row WHERE import_id = $1::uuid AND status = 'accepted' ORDER BY row_number`,
		manualImport.ID,
	)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	type acceptedRow struct {
		number       int
		externalKey  string
		observedAt   time.Time
		municipality string
		fields       json.RawMessage
	}
	accepted := make([]acceptedRow, 0, manualImport.AcceptedCount)
	for rows.Next() {
		var row acceptedRow
		if err := rows.Scan(&row.number, &row.externalKey, &row.observedAt, &row.municipality, &row.fields); err != nil {
			rows.Close()
			return domainsources.ManualImport{}, err
		}
		accepted = append(accepted, row)
	}
	rowsErr := rows.Err()
	rows.Close()
	if rowsErr != nil {
		return domainsources.ManualImport{}, rowsErr
	}
	if len(accepted) != manualImport.AcceptedCount {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	lockSet := make(map[string]struct{}, len(accepted))
	for _, row := range accepted {
		lockSet[strings.Join([]string{
			manualImport.SourceID, manualImport.DatasetID, manualImport.TenantID, row.externalKey,
		}, ":")] = struct{}{}
	}
	lockKeys := make([]string, 0, len(lockSet))
	for key := range lockSet {
		lockKeys = append(lockKeys, key)
	}
	sort.Strings(lockKeys)
	for _, key := range lockKeys {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key); err != nil {
			return domainsources.ManualImport{}, err
		}
	}
	for _, row := range accepted {
		rowArtifactID, uuidErr := newUUID()
		if uuidErr != nil {
			return domainsources.ManualImport{}, uuidErr
		}
		rowArtifact := manualImport.Artifact
		rowArtifact.ID = rowArtifactID
		rowArtifact.ExternalKey = row.externalKey
		rowArtifact.MunicipalityIBGE = row.municipality
		rowArtifact.Version = 1
		rowArtifact.CreatedAt = time.Time{}
		rowArtifact, _, err = store.findOrCreateArtifact(ctx, tx, rowArtifact)
		if err != nil {
			return domainsources.ManualImport{}, err
		}
		locator, marshalErr := json.Marshal(map[string]any{
			"manual_import_id": manualImport.ID,
			"row_number":       row.number,
		})
		if marshalErr != nil {
			return domainsources.ManualImport{}, domainsources.ErrInvalid
		}
		observationID, uuidErr := newUUID()
		if uuidErr != nil {
			return domainsources.ManualImport{}, uuidErr
		}
		observation := domainsources.Observation{
			ID: observationID, ArtifactID: rowArtifact.ID,
			SourceID: rowArtifact.SourceID, DatasetID: rowArtifact.DatasetID,
			TenantID: rowArtifact.TenantID, Visibility: rowArtifact.Visibility,
			MunicipalityIBGE: row.municipality, ExternalKey: row.externalKey,
			ObservedAt: row.observedAt, ContentSHA256: rowArtifact.ContentSHA256,
			SchemaVersion: manualImport.SchemaVersion, MappingVersion: manualImport.MappingVersion,
			EntityType: manualImport.EntityType, Metadata: manualImport.Metadata, Coverage: manualImport.Coverage,
			Fields: row.fields, Locator: locator,
		}
		if _, _, err := store.findOrCreateObservation(ctx, tx, observation); err != nil {
			return domainsources.ManualImport{}, err
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE manual_import
		    SET status = 'committed', published_count = accepted_count, committed_at = now(),
		        report = jsonb_set(report, '{published_count}', to_jsonb(accepted_count), true)
		  WHERE id = $1::uuid`,
		manualImport.ID,
	); err != nil {
		return domainsources.ManualImport{}, mapSourceStoreError(err)
	}
	if err := recordAuditInTx(ctx, tx, event); err != nil {
		return domainsources.ManualImport{}, err
	}
	manualImport, err = scanManualImport(tx.QueryRow(ctx, manualImportSelect+` WHERE i.id = $1::uuid`, id))
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsources.ManualImport{}, err
	}
	return manualImport, nil
}

func scanManualImport(row pgx.Row) (domainsources.ManualImport, error) {
	var result domainsources.ManualImport
	err := row.Scan(
		&result.ID, &result.ArtifactID, &result.SourceID, &result.DatasetID, &result.TenantID,
		&result.Visibility, &result.MappingVersion, &result.SchemaVersion, &result.EntityType, &result.ConfigSHA256,
		&result.ParserConfig, &result.Metadata, &result.Coverage, &result.Report, &result.Status,
		&result.InputCount, &result.AcceptedCount, &result.RejectedCount, &result.IgnoredCount,
		&result.DuplicateCount, &result.PublishedCount, &result.CreatedAt, &result.CommittedAt,
		&result.Artifact.ID, &result.Artifact.SourceID, &result.Artifact.DatasetID, &result.Artifact.TenantID,
		&result.Artifact.Visibility, &result.Artifact.MunicipalityIBGE, &result.Artifact.ExternalKey,
		&result.Artifact.ContentSHA256, &result.Artifact.StorageKey, &result.Artifact.ContentType,
		&result.Artifact.SizeBytes, &result.Artifact.SourceURL, &result.Artifact.SourceVersion,
		&result.Artifact.Metadata, &result.Artifact.Version, &result.Artifact.FetchedAt, &result.Artifact.CreatedAt,
	)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	return result, nil
}

func nullableJSON(value json.RawMessage) any {
	if len(value) == 0 {
		return nil
	}
	return value
}

func newUUID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	encoded := hex.EncodeToString(value[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}
