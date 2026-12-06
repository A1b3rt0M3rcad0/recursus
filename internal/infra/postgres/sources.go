package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	sourceapplication "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type SourceStore struct {
	pool *pgxpool.Pool
}

func NewSourceStore(pool *pgxpool.Pool) SourceStore {
	return SourceStore{pool: pool}
}

func (store SourceStore) RegisterSource(ctx context.Context, source domainsources.DataSource, event audit.Event) error {
	if source.Validate() != nil {
		return domainsources.ErrInvalid
	}
	metadata := source.Metadata
	if len(metadata) == 0 {
		metadata = []byte(`{}`)
	}
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO data_source
		 (id, name, scope, discovery_status, official_url, proposed_method, license, adapter_verified, metadata)
		 VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, $9::jsonb)`,
		source.ID, source.Name, source.Scope, source.DiscoveryStatus, source.OfficialURL,
		source.ProposedMethod, source.License, source.AdapterVerified, metadata,
	)
	if err != nil {
		return mapSourceStoreError(err)
	}
	if err := recordAuditInTx(ctx, tx, event); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (store SourceStore) RegisterDataset(ctx context.Context, dataset domainsources.Dataset, event audit.Event) error {
	if dataset.Validate() != nil {
		return domainsources.ErrInvalid
	}
	keys, err := json.Marshal(dataset.Keys)
	if err != nil {
		return domainsources.ErrInvalid
	}
	metadata := dataset.Metadata
	if len(metadata) == 0 {
		metadata = []byte(`{}`)
	}
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO dataset
			 (source_id, id, name, adapter_version, schema_version, auth_ref, coverage,
			  pagination_type, cadence, manifest_keys, source_timezone, visibility, license, metadata)
			 VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10::jsonb, $11, $12, $13, $14::jsonb)`,
		dataset.SourceID, dataset.DatasetID, dataset.Name, dataset.AdapterVersion, dataset.SchemaVersion,
		dataset.AuthRef, dataset.Coverage, dataset.PaginationType, dataset.Cadence, keys,
		dataset.SourceTimezone, string(dataset.Visibility), dataset.License, metadata,
	)
	if err != nil {
		return mapSourceStoreError(err)
	}
	if err := recordAuditInTx(ctx, tx, event); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (store SourceStore) GetDataset(ctx context.Context, sourceID, datasetID string) (domainsources.Dataset, error) {
	var dataset domainsources.Dataset
	var metadata, coverage, keys []byte
	err := store.pool.QueryRow(ctx,
		`SELECT source_id, id, name, adapter_version, schema_version, auth_ref, coverage,
		        pagination_type, cadence, manifest_keys, source_timezone, visibility, license, metadata, created_at
		 FROM dataset WHERE source_id = $1 AND id = $2`, sourceID, datasetID,
	).Scan(&dataset.SourceID, &dataset.DatasetID, &dataset.Name, &dataset.AdapterVersion,
		&dataset.SchemaVersion, &dataset.AuthRef, &coverage, &dataset.PaginationType,
		&dataset.Cadence, &keys, &dataset.SourceTimezone, &dataset.Visibility,
		&dataset.License, &metadata, &dataset.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsources.Dataset{}, domainsources.ErrNotFound
	}
	if err != nil {
		return domainsources.Dataset{}, err
	}
	dataset.Metadata = metadata
	dataset.Coverage = coverage
	if err := json.Unmarshal(keys, &dataset.Keys); err != nil {
		return domainsources.Dataset{}, err
	}
	return dataset, nil
}

func (store SourceStore) GetSource(ctx context.Context, sourceID string) (domainsources.DataSource, error) {
	var source domainsources.DataSource
	var metadata []byte
	err := store.pool.QueryRow(ctx,
		`SELECT id, name, scope, discovery_status, official_url, proposed_method,
		       COALESCE(license, ''), adapter_verified, metadata, created_at
		 FROM data_source WHERE id = $1`, sourceID,
	).Scan(&source.ID, &source.Name, &source.Scope, &source.DiscoveryStatus,
		&source.OfficialURL, &source.ProposedMethod, &source.License,
		&source.AdapterVerified, &metadata, &source.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsources.DataSource{}, domainsources.ErrNotFound
	}
	if err != nil {
		return domainsources.DataSource{}, err
	}
	source.Metadata = metadata
	return source, nil
}

func (store SourceStore) ListSources(ctx context.Context, afterID string, limit int) ([]domainsources.DataSource, time.Time, sourceapplication.SourceCatalogCoverage, error) {
	if store.pool == nil || ctx == nil || limit < 1 || limit > 101 {
		return nil, time.Time{}, sourceapplication.SourceCatalogCoverage{}, domainsources.ErrInvalid
	}
	tx, err := store.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, time.Time{}, sourceapplication.SourceCatalogCoverage{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return nil, time.Time{}, sourceapplication.SourceCatalogCoverage{}, err
	}
	var asOf time.Time
	if err := tx.QueryRow(ctx, `SELECT transaction_timestamp()`).Scan(&asOf); err != nil {
		return nil, time.Time{}, sourceapplication.SourceCatalogCoverage{}, err
	}
	var coverage sourceapplication.SourceCatalogCoverage
	if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE adapter_verified) FROM data_source`).Scan(&coverage.SourceCount, &coverage.VerifiedAdapters); err != nil {
		return nil, time.Time{}, sourceapplication.SourceCatalogCoverage{}, err
	}
	coverage.Unverified = coverage.SourceCount - coverage.VerifiedAdapters
	rows, err := tx.Query(ctx,
		`SELECT id, name, scope, discovery_status, official_url, proposed_method,
		        COALESCE(license, ''), adapter_verified, created_at
		 FROM data_source
		 WHERE $1 = '' OR id > $1
		 ORDER BY id
		 LIMIT $2`, afterID, limit,
	)
	if err != nil {
		return nil, time.Time{}, sourceapplication.SourceCatalogCoverage{}, err
	}
	items := make([]domainsources.DataSource, 0, limit)
	for rows.Next() {
		var source domainsources.DataSource
		if err := rows.Scan(&source.ID, &source.Name, &source.Scope, &source.DiscoveryStatus,
			&source.OfficialURL, &source.ProposedMethod, &source.License,
			&source.AdapterVerified, &source.CreatedAt); err != nil {
			rows.Close()
			return nil, time.Time{}, sourceapplication.SourceCatalogCoverage{}, err
		}
		items = append(items, source)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, time.Time{}, sourceapplication.SourceCatalogCoverage{}, err
	}
	rows.Close()
	if err := tx.Commit(ctx); err != nil {
		return nil, time.Time{}, sourceapplication.SourceCatalogCoverage{}, err
	}
	return items, asOf.UTC(), coverage, nil
}

func (store SourceStore) StoreArtifact(ctx context.Context, artifact domainsources.RawArtifact, observation domainsources.Observation, access authorization.TenantAccess, event audit.Event) (domainsources.IngestResult, error) {
	if artifact.Validate() != nil || observation.Validate() != nil {
		return domainsources.IngestResult{}, domainsources.ErrInvalid
	}
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	defer tx.Rollback(ctx)
	if err := setTenantAccess(ctx, tx, access); err != nil {
		return domainsources.IngestResult{}, err
	}
	lockKey := strings.Join([]string{artifact.SourceID, artifact.DatasetID, artifact.TenantID, artifact.ExternalKey}, ":")
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
		return domainsources.IngestResult{}, err
	}
	result := domainsources.IngestResult{}
	artifact, created, err := store.findOrCreateArtifact(ctx, tx, artifact)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	if observation.MunicipalityIBGE != artifact.MunicipalityIBGE {
		return domainsources.IngestResult{}, domainsources.ErrConflict
	}
	result.Artifact = artifact
	event.ResourceID = artifact.ID
	observation.ArtifactID = artifact.ID
	observation.SourceID = artifact.SourceID
	observation.DatasetID = artifact.DatasetID
	observation.TenantID = artifact.TenantID
	observation.Visibility = artifact.Visibility
	observation.ContentSHA256 = artifact.ContentSHA256
	observation, observationCreated, err := store.findOrCreateObservation(ctx, tx, observation)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	result.Observation = observation
	result.Duplicate = !created && !observationCreated
	if err := recordAuditInTx(ctx, tx, event); err != nil {
		return domainsources.IngestResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsources.IngestResult{}, err
	}
	return result, nil
}

func (store SourceStore) StoreObservation(ctx context.Context, artifactID string, observation domainsources.Observation, access authorization.TenantAccess, event audit.Event) (domainsources.Observation, bool, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return domainsources.Observation{}, false, err
	}
	defer tx.Rollback(ctx)
	if err := setTenantAccess(ctx, tx, access); err != nil {
		return domainsources.Observation{}, false, err
	}
	var artifact domainsources.RawArtifact
	err = tx.QueryRow(ctx,
		`SELECT id::text, source_id, dataset_id, COALESCE(tenant_id::text, ''), visibility,
	        municipality_ibge, content_sha256, external_key
		 FROM raw_artifact WHERE id = $1::uuid`, artifactID,
	).Scan(&artifact.ID, &artifact.SourceID, &artifact.DatasetID, &artifact.TenantID,
		&artifact.Visibility, &artifact.MunicipalityIBGE, &artifact.ContentSHA256, &artifact.ExternalKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsources.Observation{}, false, domainsources.ErrNotFound
	}
	if err != nil {
		return domainsources.Observation{}, false, err
	}
	if observation.MunicipalityIBGE != artifact.MunicipalityIBGE {
		return domainsources.Observation{}, false, domainsources.ErrInvalid
	}
	lockKey := strings.Join([]string{artifact.SourceID, artifact.DatasetID, artifact.TenantID, artifact.ExternalKey}, ":")
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
		return domainsources.Observation{}, false, err
	}
	observation.ArtifactID = artifact.ID
	observation.SourceID = artifact.SourceID
	observation.DatasetID = artifact.DatasetID
	observation.TenantID = artifact.TenantID
	observation.Visibility = artifact.Visibility
	observation.ExternalKey = artifact.ExternalKey // gitleaks:allow (domain identifier, not a credential)
	observation.ContentSHA256 = artifact.ContentSHA256
	stored, created, err := store.findOrCreateObservation(ctx, tx, observation)
	if err != nil {
		return domainsources.Observation{}, false, err
	}
	event.ResourceID = stored.ID
	if err := recordAuditInTx(ctx, tx, event); err != nil {
		return domainsources.Observation{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsources.Observation{}, false, err
	}
	return stored, !created, nil
}

func (store SourceStore) findOrCreateArtifact(ctx context.Context, tx pgx.Tx, artifact domainsources.RawArtifact) (domainsources.RawArtifact, bool, error) {
	var existing domainsources.RawArtifact
	err := tx.QueryRow(ctx,
		`SELECT id::text, source_id, dataset_id, COALESCE(tenant_id::text, ''), visibility, municipality_ibge, external_key,
		 content_sha256, storage_key, content_type, size_bytes, COALESCE(source_url, ''),
		 COALESCE(source_version, ''), metadata, version, fetched_at, created_at
		 FROM raw_artifact
		 WHERE source_id = $1 AND dataset_id = $2
		   AND external_key = $4 AND content_sha256 = $5
		   AND tenant_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid`,
		artifact.SourceID, artifact.DatasetID, artifact.TenantID, artifact.ExternalKey, artifact.ContentSHA256,
	).Scan(&existing.ID, &existing.SourceID, &existing.DatasetID, &existing.TenantID, &existing.Visibility,
		&existing.MunicipalityIBGE, &existing.ExternalKey, &existing.ContentSHA256, &existing.StorageKey, &existing.ContentType,
		&existing.SizeBytes, &existing.SourceURL, &existing.SourceVersion, &existing.Metadata,
		&existing.Version, &existing.FetchedAt, &existing.CreatedAt)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domainsources.RawArtifact{}, false, err
	}
	if len(artifact.Metadata) == 0 {
		artifact.Metadata = []byte(`{}`)
	}
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(MAX(version), 0) + 1 FROM raw_artifact
		 WHERE source_id = $1 AND dataset_id = $2 AND tenant_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid AND external_key = $4`,
		artifact.SourceID, artifact.DatasetID, artifact.TenantID, artifact.ExternalKey,
	).Scan(&artifact.Version); err != nil {
		return domainsources.RawArtifact{}, false, err
	}
	err = tx.QueryRow(ctx,
		`INSERT INTO raw_artifact
		 (id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, content_sha256, storage_key,
		  content_type, size_bytes, source_url, source_version, metadata, version, fetched_at)
		 VALUES ($1::uuid, $2, $3, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9, $10, $11,
		         NULLIF($12, ''), NULLIF($13, ''), $14::jsonb, $15, $16)
		 RETURNING id::text, source_id, dataset_id, COALESCE(tenant_id::text, ''), visibility, municipality_ibge, external_key,
		           content_sha256, storage_key, content_type, size_bytes, COALESCE(source_url, ''),
		           COALESCE(source_version, ''), metadata, version, fetched_at, created_at`,
		artifact.ID, artifact.SourceID, artifact.DatasetID, artifact.TenantID,
		string(artifact.Visibility), artifact.MunicipalityIBGE, artifact.ExternalKey, artifact.ContentSHA256,
		artifact.StorageKey, artifact.ContentType, artifact.SizeBytes, artifact.SourceURL,
		artifact.SourceVersion, artifact.Metadata, artifact.Version, artifact.FetchedAt,
	).Scan(&artifact.ID, &artifact.SourceID, &artifact.DatasetID, &artifact.TenantID, &artifact.Visibility,
		&artifact.MunicipalityIBGE, &artifact.ExternalKey, &artifact.ContentSHA256, &artifact.StorageKey, &artifact.ContentType,
		&artifact.SizeBytes, &artifact.SourceURL, &artifact.SourceVersion, &artifact.Metadata,
		&artifact.Version, &artifact.FetchedAt, &artifact.CreatedAt)
	if err != nil {
		return domainsources.RawArtifact{}, false, mapSourceStoreError(err)
	}
	return artifact, true, nil
}

func (store SourceStore) findOrCreateObservation(ctx context.Context, tx pgx.Tx, observation domainsources.Observation) (domainsources.Observation, bool, error) {
	var existing domainsources.Observation
	err := tx.QueryRow(ctx,
		`SELECT id::text, artifact_id::text, source_id, dataset_id, COALESCE(tenant_id::text, ''), visibility, municipality_ibge,
		 external_key, observed_at, content_sha256, schema_version, mapping_version, entity_type,
		 metadata, coverage, fields, locator, version, created_at
		 FROM observation WHERE artifact_id = $1::uuid AND mapping_version = $2`,
		observation.ArtifactID, observation.MappingVersion,
	).Scan(&existing.ID, &existing.ArtifactID, &existing.SourceID, &existing.DatasetID,
		&existing.TenantID, &existing.Visibility, &existing.MunicipalityIBGE, &existing.ExternalKey, &existing.ObservedAt,
		&existing.ContentSHA256, &existing.SchemaVersion, &existing.MappingVersion,
		&existing.EntityType, &existing.Metadata, &existing.Coverage,
		&existing.Fields, &existing.Locator, &existing.Version, &existing.CreatedAt)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domainsources.Observation{}, false, err
	}
	if len(observation.Fields) == 0 {
		observation.Fields = []byte(`{}`)
	}
	if len(observation.Metadata) == 0 {
		observation.Metadata = []byte(`{}`)
	}
	if len(observation.Coverage) == 0 {
		observation.Coverage = []byte(`{}`)
	}
	if len(observation.Locator) == 0 {
		observation.Locator = []byte(`{}`)
	}
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(MAX(version), 0) + 1 FROM observation
		 WHERE source_id = $1 AND dataset_id = $2 AND tenant_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid AND external_key = $4`,
		observation.SourceID, observation.DatasetID, observation.TenantID, observation.ExternalKey,
	).Scan(&observation.Version); err != nil {
		return domainsources.Observation{}, false, err
	}
	if observation.Validate() != nil {
		return domainsources.Observation{}, false, domainsources.ErrInvalid
	}
	err = tx.QueryRow(ctx,
		`INSERT INTO observation
		 (id, artifact_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, observed_at,
		  content_sha256, schema_version, mapping_version, entity_type, metadata, coverage, fields, locator, version)
		 VALUES ($1::uuid, $2::uuid, $3, $4, NULLIF($5, '')::uuid, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb, $15::jsonb, $16::jsonb, $17::jsonb, $18)
		 RETURNING id::text, artifact_id::text, source_id, dataset_id, COALESCE(tenant_id::text, ''), visibility, municipality_ibge,
		           external_key, observed_at, content_sha256, schema_version, mapping_version,
		           entity_type, metadata, coverage, fields, locator, version, created_at`,
		observation.ID, observation.ArtifactID, observation.SourceID, observation.DatasetID,
		observation.TenantID, string(observation.Visibility), observation.MunicipalityIBGE, observation.ExternalKey,
		observation.ObservedAt, observation.ContentSHA256, observation.SchemaVersion,
		observation.MappingVersion, observation.EntityType, observation.Metadata, observation.Coverage,
		observation.Fields, observation.Locator, observation.Version,
	).Scan(&observation.ID, &observation.ArtifactID, &observation.SourceID, &observation.DatasetID,
		&observation.TenantID, &observation.Visibility, &observation.MunicipalityIBGE, &observation.ExternalKey, &observation.ObservedAt,
		&observation.ContentSHA256, &observation.SchemaVersion, &observation.MappingVersion,
		&observation.EntityType, &observation.Metadata, &observation.Coverage,
		&observation.Fields, &observation.Locator, &observation.Version, &observation.CreatedAt)
	if err != nil {
		return domainsources.Observation{}, false, mapSourceStoreError(err)
	}
	return observation, true, nil
}

func (store SourceStore) GetArtifact(ctx context.Context, id string, access authorization.TenantAccess) (domainsources.IngestResult, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	defer tx.Rollback(ctx)
	if err := setTenantAccess(ctx, tx, access); err != nil {
		return domainsources.IngestResult{}, err
	}
	var result domainsources.IngestResult
	err = tx.QueryRow(ctx,
		`SELECT a.id::text, a.source_id, a.dataset_id, COALESCE(a.tenant_id::text, ''), a.visibility,
		       a.municipality_ibge, a.external_key, a.content_sha256, a.storage_key, a.content_type, a.size_bytes,
		       COALESCE(a.source_url, ''), COALESCE(a.source_version, ''), a.metadata, a.version,
		       a.fetched_at, a.created_at,
		       o.id::text, o.artifact_id::text, o.source_id, o.dataset_id, COALESCE(o.tenant_id::text, ''),
		       o.visibility, o.municipality_ibge, o.external_key, o.observed_at, o.content_sha256, o.schema_version,
		       o.mapping_version, o.entity_type, o.metadata, o.coverage, o.fields, o.locator, o.version, o.created_at
		 FROM raw_artifact AS a
		 JOIN LATERAL (
		   SELECT * FROM observation AS candidate
		   WHERE candidate.artifact_id = a.id
		   ORDER BY candidate.version DESC
		   LIMIT 1
		 ) AS o ON true
		 WHERE a.id = $1::uuid`, id,
	).Scan(&result.Artifact.ID, &result.Artifact.SourceID, &result.Artifact.DatasetID,
		&result.Artifact.TenantID, &result.Artifact.Visibility, &result.Artifact.MunicipalityIBGE, &result.Artifact.ExternalKey,
		&result.Artifact.ContentSHA256, &result.Artifact.StorageKey, &result.Artifact.ContentType,
		&result.Artifact.SizeBytes, &result.Artifact.SourceURL, &result.Artifact.SourceVersion,
		&result.Artifact.Metadata, &result.Artifact.Version, &result.Artifact.FetchedAt, &result.Artifact.CreatedAt,
		&result.Observation.ID, &result.Observation.ArtifactID, &result.Observation.SourceID,
		&result.Observation.DatasetID, &result.Observation.TenantID, &result.Observation.Visibility,
		&result.Observation.MunicipalityIBGE, &result.Observation.ExternalKey, &result.Observation.ObservedAt, &result.Observation.ContentSHA256,
		&result.Observation.SchemaVersion, &result.Observation.MappingVersion, &result.Observation.EntityType,
		&result.Observation.Metadata, &result.Observation.Coverage, &result.Observation.Fields,
		&result.Observation.Locator, &result.Observation.Version, &result.Observation.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsources.IngestResult{}, domainsources.ErrNotFound
	}
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsources.IngestResult{}, err
	}
	return result, nil
}

func setTenantAccess(ctx context.Context, tx pgx.Tx, access authorization.TenantAccess) error {
	_, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app")
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		"SELECT set_config('app.tenant_ids', $1, true), set_config('app.platform_admin', $2, true), set_config('app.municipality_ibge', $3, true), set_config('app.public_source_ingestor', $4, true)",
		strings.Join(access.TenantIDs, ","), boolSetting(access.PlatformAdmin), access.MunicipalityIBGE, boolSetting(access.PublicSourceIngestor),
	)
	return err
}

func mapSourceStoreError(err error) error {
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) {
		switch postgresError.Code {
		case "23505":
			return domainsources.ErrConflict
		case "23503":
			return domainsources.ErrNotFound
		case "23514", "22P02", "22001":
			return domainsources.ErrInvalid
		}
	}
	return fmt.Errorf("source catalog database error: %w", err)
}
