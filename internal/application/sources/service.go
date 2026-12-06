package sources

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

type Repository interface {
	RegisterSource(context.Context, domainsources.DataSource, audit.Event) error
	RegisterDataset(context.Context, domainsources.Dataset, audit.Event) error
	GetSource(context.Context, string) (domainsources.DataSource, error)
	ListSources(context.Context, string, int) ([]domainsources.DataSource, time.Time, SourceCatalogCoverage, error)
	GetDataset(context.Context, string, string) (domainsources.Dataset, error)
	StoreArtifact(context.Context, domainsources.RawArtifact, domainsources.Observation, authorization.TenantAccess, audit.Event) (domainsources.IngestResult, error)
	StoreObservation(context.Context, string, domainsources.Observation, authorization.TenantAccess, audit.Event) (domainsources.Observation, bool, error)
	GetArtifact(context.Context, string, authorization.TenantAccess) (domainsources.IngestResult, error)
}

type ManualImportRepository interface {
	StoreManualImport(context.Context, domainsources.RawArtifact, domainsources.ManualImport, []domainsources.ManualImportRow, authorization.TenantAccess, audit.Event) (domainsources.ManualImport, bool, error)
	GetManualImport(context.Context, string, authorization.TenantAccess) (domainsources.ManualImport, error)
	CommitManualImport(context.Context, string, authorization.TenantAccess, audit.Event) (domainsources.ManualImport, error)
}

type BlobStore interface {
	Put(context.Context, io.Reader) (domainsources.StoredBlob, error)
	PutValidated(context.Context, io.Reader, func(io.Reader) error) (domainsources.StoredBlob, error)
	Open(context.Context, string) (io.ReadCloser, error)
	MaxBytes() int64
}

const (
	MaxConcurrentArtifactOperations = 4
	MaxIngestBatchRecords           = 100_000
	ArtifactOperationSlotWait       = 10 * time.Second
	DefaultSourcePageSize           = 50
	MaxSourcePageSize               = 100
	sourceCursorVersion             = 1
)

var (
	ErrInvalidCursor = errors.New("invalid source catalog cursor")
	sourceCursorID   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)
)

type SourcePage struct {
	Items      []domainsources.DataSource `json:"items"`
	NextCursor string                     `json:"next_cursor"`
	AsOf       time.Time                  `json:"as_of"`
	Coverage   SourceCatalogCoverage      `json:"coverage"`
}

type SourceCatalogCoverage struct {
	SourceCount      int64 `json:"source_count"`
	VerifiedAdapters int64 `json:"verified_adapters"`
	Unverified       int64 `json:"unverified_adapters"`
}

type sourceCursor struct {
	Version int    `json:"v"`
	AfterID string `json:"after_id"`
}

type Service struct {
	repository              Repository
	blobs                   BlobStore
	policy                  authorization.Policy
	artifactSlots           chan struct{}
	stateCandidateValidator StateCandidateValidator
}

func NewService(repository Repository, blobs BlobStore) Service {
	return Service{
		repository: repository, blobs: blobs, policy: authorization.Policy{},
		artifactSlots: make(chan struct{}, MaxConcurrentArtifactOperations),
	}
}

func (service Service) MaxUploadBytes() int64 {
	if service.blobs == nil {
		return 0
	}
	return service.blobs.MaxBytes()
}

func (service Service) RegisterSource(ctx context.Context, principal authorization.Principal, tenantID string, source domainsources.DataSource, event audit.Event) error {
	if !principal.HasRole(authorization.RolePlatformAdmin) {
		return authorization.ErrDenied
	}
	if err := service.authorizeSync(principal, tenantID); err != nil {
		return err
	}
	if service.repository == nil || source.Validate() != nil {
		return domainsources.ErrInvalid
	}
	if len(source.Metadata) == 0 {
		source.Metadata = []byte(`{}`)
	}
	source.CreatedAt = time.Now().UTC()
	return service.repository.RegisterSource(ctx, source, allowedMutationEvent(event, ""))
}

func (service Service) RegisterDataset(ctx context.Context, principal authorization.Principal, tenantID string, dataset domainsources.Dataset, event audit.Event) error {
	if !principal.HasRole(authorization.RolePlatformAdmin) {
		return authorization.ErrDenied
	}
	if err := service.authorizeSync(principal, tenantID); err != nil {
		return err
	}
	if service.repository == nil || dataset.Validate() != nil {
		return domainsources.ErrInvalid
	}
	if len(dataset.Metadata) == 0 {
		dataset.Metadata = []byte(`{}`)
	}
	dataset.CreatedAt = time.Now().UTC()
	return service.repository.RegisterDataset(ctx, dataset, allowedMutationEvent(event, ""))
}

func (service Service) AuthorizeIngest(ctx context.Context, principal authorization.Principal, tenantID, sourceID, datasetID string) error {
	tenantID = strings.ToLower(tenantID)
	if service.repository == nil || !authorization.ValidTenantID(tenantID) {
		return domainsources.ErrInvalid
	}
	if err := service.authorizeSync(principal, tenantID); err != nil {
		return err
	}
	dataset, err := service.repository.GetDataset(ctx, sourceID, datasetID)
	if err != nil {
		return err
	}
	if dataset.Visibility == domainsources.VisibilityPublic && !canIngestPublicDataset(principal) {
		return authorization.ErrDenied
	}
	return nil
}

func (service Service) GetSource(ctx context.Context, principal authorization.Principal, tenantID, sourceID string) (domainsources.DataSource, error) {
	if service.repository == nil {
		return domainsources.DataSource{}, domainsources.ErrNotFound
	}
	if err := service.authorizeRead(principal, tenantID); err != nil {
		return domainsources.DataSource{}, err
	}
	return service.repository.GetSource(ctx, sourceID)
}

func (service Service) ListSources(ctx context.Context, principal authorization.Principal, limit int, cursor string) (SourcePage, error) {
	if err := service.policy.Authorize(principal, authorization.Permission{Scope: authorization.ScopeFundingRead}); err != nil {
		return SourcePage{}, err
	}
	if ctx == nil || service.repository == nil {
		return SourcePage{}, domainsources.ErrInvalid
	}
	if limit == 0 {
		limit = DefaultSourcePageSize
	}
	if limit < 1 || limit > MaxSourcePageSize {
		return SourcePage{}, domainsources.ErrInvalid
	}
	afterID, err := decodeSourceCursor(cursor)
	if err != nil {
		return SourcePage{}, err
	}
	items, asOf, coverage, err := service.repository.ListSources(ctx, afterID, limit+1)
	if err != nil {
		return SourcePage{}, err
	}
	if items == nil {
		items = []domainsources.DataSource{}
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	for index := range items {
		items[index].Metadata = nil
	}
	page := SourcePage{Items: items, AsOf: asOf.UTC(), Coverage: coverage}
	if hasMore && len(items) > 0 {
		page.NextCursor, err = encodeSourceCursor(items[len(items)-1].ID)
		if err != nil {
			return SourcePage{}, ErrInvalidCursor
		}
	}
	return page, nil
}

func decodeSourceCursor(token string) (string, error) {
	if token == "" {
		return "", nil
	}
	if len(token) > 512 {
		return "", ErrInvalidCursor
	}
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return "", ErrInvalidCursor
	}
	decoder := json.NewDecoder(strings.NewReader(string(decoded)))
	decoder.DisallowUnknownFields()
	var value sourceCursor
	if decoder.Decode(&value) != nil || decoder.Decode(&struct{}{}) != io.EOF ||
		value.Version != sourceCursorVersion || !sourceCursorID.MatchString(value.AfterID) {
		return "", ErrInvalidCursor
	}
	return value.AfterID, nil
}

func encodeSourceCursor(afterID string) (string, error) {
	if !sourceCursorID.MatchString(afterID) {
		return "", ErrInvalidCursor
	}
	encoded, err := json.Marshal(sourceCursor{Version: sourceCursorVersion, AfterID: afterID})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

func (service Service) GetDataset(ctx context.Context, principal authorization.Principal, tenantID, sourceID, datasetID string) (domainsources.Dataset, error) {
	if service.repository == nil {
		return domainsources.Dataset{}, domainsources.ErrNotFound
	}
	if err := service.authorizeRead(principal, tenantID); err != nil {
		return domainsources.Dataset{}, err
	}
	return service.repository.GetDataset(ctx, sourceID, datasetID)
}

func (service Service) Ingest(ctx context.Context, principal authorization.Principal, tenantID, sourceID, datasetID string, input domainsources.UploadInput, contentType string, content io.Reader, event audit.Event) (domainsources.IngestResult, error) {
	results, err := service.IngestBatch(ctx, principal, tenantID, sourceID, datasetID, []domainsources.UploadInput{input}, contentType, content, event)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	if len(results) != 1 {
		return domainsources.IngestResult{}, domainsources.ErrInvalid
	}
	return results[0], nil
}

// IngestBatch stores one raw response once, then records one artifact/observation
// per candidate row against the shared content-addressed blob.
func (service Service) IngestBatch(ctx context.Context, principal authorization.Principal, tenantID, sourceID, datasetID string, inputs []domainsources.UploadInput, contentType string, content io.Reader, event audit.Event) ([]domainsources.IngestResult, error) {
	tenantID = strings.ToLower(tenantID)
	if ctx == nil || service.repository == nil || service.blobs == nil || !authorization.ValidTenantID(tenantID) ||
		len(inputs) < 1 || len(inputs) > MaxIngestBatchRecords || !validContentType(contentType) || content == nil {
		return nil, domainsources.ErrInvalid
	}
	if err := service.authorizeSync(principal, tenantID); err != nil {
		return nil, err
	}
	dataset, err := service.repository.GetDataset(ctx, sourceID, datasetID)
	if err != nil {
		return nil, err
	}
	if dataset.Visibility == domainsources.VisibilityPublic && !canIngestPublicDataset(principal) {
		return nil, authorization.ErrDenied
	}
	for _, input := range inputs {
		if input.Validate(tenantID) != nil {
			return nil, domainsources.ErrInvalid
		}
	}
	if sourceID == "SC-03" || sourceID == "SC-05" {
		// These evidence datasets must pass the source-specific manual CSV
		// validator, which records provenance and non-primary semantics.
		return nil, domainsources.ErrInvalid
	}
	if service.blobs.MaxBytes() <= 0 {
		return nil, domainsources.ErrInvalid
	}
	if sourceID == "SC-04" {
		if datasetID != "atos_portarias" || contentType != "application/pdf" || len(inputs) != 1 {
			return nil, domainsources.ErrInvalid
		}
		return service.ingestDOEManualPDF(ctx, principal, tenantID, dataset, inputs[0], content, event)
	}
	release, err := service.acquireArtifactSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	var municipality string
	fields := make([]json.RawMessage, len(inputs))
	blob, err := service.blobs.PutValidated(ctx, content, func(raw io.Reader) error {
		var classifyErr error
		municipality, fields, classifyErr = classifyRawMunicipalities(contentType, raw, inputs)
		if classifyErr != nil {
			return classifyErr
		}
		if principal.MunicipalityIBGE != "" && municipality != principal.MunicipalityIBGE {
			return authorization.ErrDenied
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	artifactTenantID := tenantID
	if dataset.Visibility == domainsources.VisibilityPublic {
		artifactTenantID = ""
	}
	results := make([]domainsources.IngestResult, 0, len(inputs))
	for index, input := range inputs {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		artifactID, err := newUUID()
		if err != nil {
			return results, err
		}
		observationID, err := newUUID()
		if err != nil {
			return results, err
		}
		input.Fields = fields[index]
		fetchedAt := time.Now().UTC()
		artifact := domainsources.RawArtifact{
			ID: artifactID, SourceID: sourceID, DatasetID: datasetID, TenantID: artifactTenantID,
			Visibility: dataset.Visibility, ExternalKey: input.ExternalKey,
			MunicipalityIBGE: municipality,
			ContentSHA256:    blob.SHA256, StorageKey: blob.StorageKey, ContentType: contentType,
			SizeBytes: blob.SizeBytes, SourceURL: input.SourceURL, SourceVersion: input.SourceVersion,
			Metadata: input.ResponseMetadata, Version: 1, FetchedAt: fetchedAt,
		}
		if len(artifact.Metadata) == 0 {
			artifact.Metadata = []byte(`{}`)
		}
		observation := domainsources.Observation{
			ID: observationID, ArtifactID: artifactID, SourceID: sourceID, DatasetID: datasetID,
			TenantID: artifactTenantID, Visibility: dataset.Visibility, ExternalKey: input.ExternalKey,
			MunicipalityIBGE: municipality,
			ObservedAt:       input.ObservedAt.UTC(), ContentSHA256: blob.SHA256,
			SchemaVersion: dataset.SchemaVersion, MappingVersion: input.MappingVersion,
			EntityType: input.EntityType, Metadata: input.Metadata, Coverage: input.Coverage,
			Fields: input.Fields, Locator: input.Locator, Version: 1,
		}
		stored, err := service.repository.StoreArtifact(ctx, artifact, observation, principal.TenantAccess(), allowedMutationEvent(event, artifact.ID))
		if err != nil {
			return results, err
		}
		results = append(results, stored)
	}
	return results, nil
}

func (service Service) Reprocess(ctx context.Context, principal authorization.Principal, tenantID, artifactID string, input domainsources.ReprocessInput, event audit.Event) (domainsources.IngestResult, error) {
	tenantID = strings.ToLower(tenantID)
	if service.repository == nil || service.blobs == nil || !authorization.ValidTenantID(tenantID) || !authorization.ValidTenantID(strings.ToLower(artifactID)) {
		return domainsources.IngestResult{}, domainsources.ErrInvalid
	}
	if err := service.authorizeSync(principal, tenantID); err != nil {
		return domainsources.IngestResult{}, err
	}
	if input.Validate() != nil {
		return domainsources.IngestResult{}, domainsources.ErrInvalid
	}
	access := principal.TenantAccess()
	if !principal.HasRole(authorization.RolePlatformAdmin) {
		access.TenantIDs = []string{tenantID}
	}
	current, err := service.repository.GetArtifact(ctx, strings.ToLower(artifactID), access)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	if current.Artifact.Visibility == domainsources.VisibilityPublic && !principal.HasRole(authorization.RolePlatformAdmin) {
		return domainsources.IngestResult{}, authorization.ErrDenied
	}
	if current.Artifact.Visibility == domainsources.VisibilityPrivate && current.Artifact.TenantID != tenantID &&
		!principal.HasRole(authorization.RolePlatformAdmin) {
		return domainsources.IngestResult{}, authorization.ErrDenied
	}
	if current.Artifact.SourceID == "SC-03" || current.Artifact.SourceID == "SC-04" || current.Artifact.SourceID == "SC-05" {
		return domainsources.IngestResult{}, domainsources.ErrReprocessUnsupported
	}
	if current.Artifact.ContentType != "text/csv" {
		return domainsources.IngestResult{}, domainsources.ErrReprocessUnsupported
	}
	release, err := service.acquireArtifactSlot(ctx)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	defer release()
	verified, err := service.blobs.Open(ctx, current.Artifact.StorageKey)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	fields, parseErr := reprocessCSV(verified, input.ColumnMap)
	closeErr := verified.Close()
	if parseErr != nil {
		return domainsources.IngestResult{}, parseErr
	}
	if closeErr != nil {
		return domainsources.IngestResult{}, closeErr
	}
	municipality, err := domainsources.ExtractMunicipalityIBGE(fields)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	if municipality != current.Artifact.MunicipalityIBGE || (principal.MunicipalityIBGE != "" && municipality != principal.MunicipalityIBGE) {
		return domainsources.IngestResult{}, authorization.ErrDenied
	}
	observationID, err := newUUID()
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	observation := domainsources.Observation{
		ID: observationID, ArtifactID: current.Artifact.ID, SourceID: current.Artifact.SourceID,
		DatasetID: current.Artifact.DatasetID, TenantID: current.Artifact.TenantID,
		Visibility: current.Artifact.Visibility, ExternalKey: current.Artifact.ExternalKey,
		MunicipalityIBGE: municipality,
		ObservedAt:       current.Observation.ObservedAt, ContentSHA256: current.Artifact.ContentSHA256,
		SchemaVersion: current.Observation.SchemaVersion, MappingVersion: input.MappingVersion,
		EntityType: current.Observation.EntityType, Metadata: current.Observation.Metadata,
		Coverage: current.Observation.Coverage, Fields: fields, Locator: current.Observation.Locator,
	}
	stored, duplicate, err := service.repository.StoreObservation(ctx, current.Artifact.ID, observation, access, allowedMutationEvent(event, ""))
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	current.Observation = stored
	current.Duplicate = duplicate
	return current, nil
}

func (service Service) GetArtifact(ctx context.Context, principal authorization.Principal, id string) (domainsources.IngestResult, error) {
	id = strings.ToLower(id)
	if !authorization.ValidTenantID(id) {
		return domainsources.IngestResult{}, domainsources.ErrInvalid
	}
	if service.repository == nil {
		return domainsources.IngestResult{}, domainsources.ErrNotFound
	}
	access, authorized := service.readableTenantAccess(principal)
	if !authorized {
		return domainsources.IngestResult{}, authorization.ErrDenied
	}
	result, err := service.repository.GetArtifact(ctx, id, access)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	if principal.MunicipalityIBGE != "" && result.Artifact.MunicipalityIBGE != principal.MunicipalityIBGE {
		return domainsources.IngestResult{}, domainsources.ErrNotFound
	}
	tenantID := result.Artifact.TenantID
	if result.Artifact.Visibility == domainsources.VisibilityPublic {
		if principal.HasRole(authorization.RolePlatformAdmin) && principal.HasScope(authorization.ScopeTenantRead) {
			return result, nil
		}
		if len(access.TenantIDs) > 0 {
			return result, nil
		}
		return domainsources.IngestResult{}, authorization.ErrDenied
	}
	if err := service.policy.Authorize(principal, authorization.Permission{Scope: authorization.ScopeTenantRead, TenantID: tenantID}); err != nil {
		return domainsources.IngestResult{}, err
	}
	return result, nil
}

func (service Service) readableTenantAccess(principal authorization.Principal) (authorization.TenantAccess, bool) {
	access := principal.TenantAccess()
	if principal.HasRole(authorization.RolePlatformAdmin) {
		allowed := principal.ActorType == authorization.ActorUser && strings.TrimSpace(principal.Subject) != "" &&
			principal.HasScope(authorization.ScopeTenantRead)
		return access, allowed
	}
	access.TenantIDs = nil
	for _, tenantID := range principal.TenantIDs {
		if service.authorizeRead(principal, tenantID) == nil {
			access.TenantIDs = append(access.TenantIDs, strings.ToLower(tenantID))
		}
	}
	return access, len(access.TenantIDs) > 0
}

func classifyRawMunicipalities(contentType string, raw io.Reader, inputs []domainsources.UploadInput) (string, []json.RawMessage, error) {
	fields := make([]json.RawMessage, len(inputs))
	declared := make([]string, len(inputs))
	for index, input := range inputs {
		municipality, err := domainsources.ExtractMunicipalityIBGE(input.Fields)
		if err != nil {
			return "", nil, domainsources.ErrInvalid
		}
		declared[index] = municipality
		fields[index] = input.Fields
	}
	if contentType != "text/csv" {
		for _, municipality := range declared {
			if municipality != "" {
				return "", nil, domainsources.ErrInvalid
			}
		}
		return "", fields, nil
	}
	municipality, found, err := municipalityFromCSV(raw)
	if err != nil {
		return "", nil, err
	}
	if !found {
		for _, value := range declared {
			if value != "" {
				return "", nil, domainsources.ErrInvalid
			}
		}
		return "", fields, nil
	}
	for index, value := range declared {
		if value != "" && value != municipality {
			return "", nil, domainsources.ErrInvalid
		}
		if value == "" {
			var object map[string]json.RawMessage
			if json.Unmarshal(fields[index], &object) != nil || object == nil {
				return "", nil, domainsources.ErrInvalid
			}
			encodedMunicipality, _ := json.Marshal(municipality)
			object["municipality_ibge"] = encodedMunicipality
			fields[index], err = json.Marshal(object)
			if err != nil {
				return "", nil, domainsources.ErrInvalid
			}
		}
	}
	return municipality, fields, nil
}

const (
	maxCSVRecordBytes = 1 << 20
	maxCSVColumns     = 4096
)

func municipalityFromCSV(raw io.Reader) (string, bool, error) {
	reader := csv.NewReader(&boundedCSVRecordReader{reader: raw})
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil || len(header) == 0 || len(header) > maxCSVColumns {
		return "", false, domainsources.ErrInvalid
	}
	var municipalityColumns []int
	seen := make(map[string]struct{}, len(header))
	for index, name := range header {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			return "", false, domainsources.ErrInvalid
		}
		if _, exists := seen[name]; exists {
			return "", false, domainsources.ErrInvalid
		}
		seen[name] = struct{}{}
		if name == "municipality_ibge" || name == "municipality_ibge_code" {
			municipalityColumns = append(municipalityColumns, index)
		}
	}
	if len(municipalityColumns) == 0 {
		for {
			row, err := reader.Read()
			if errors.Is(err, io.EOF) {
				return "", false, nil
			}
			if err != nil || len(row) != len(header) || len(row) > maxCSVColumns {
				return "", false, domainsources.ErrInvalid
			}
		}
	}
	municipality := ""
	rows := 0
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || len(row) != len(header) || len(row) > maxCSVColumns {
			return "", false, domainsources.ErrInvalid
		}
		rowMunicipality := ""
		for _, index := range municipalityColumns {
			value := strings.TrimSpace(row[index])
			fields, marshalErr := json.Marshal(map[string]string{"municipality_ibge": value})
			if marshalErr != nil {
				return "", false, domainsources.ErrInvalid
			}
			code, codeErr := domainsources.ExtractMunicipalityIBGE(fields)
			if codeErr != nil || (rowMunicipality != "" && rowMunicipality != code) {
				return "", false, domainsources.ErrInvalid
			}
			rowMunicipality = code
		}
		if rowMunicipality == "" || (municipality != "" && municipality != rowMunicipality) {
			return "", false, domainsources.ErrInvalid
		}
		municipality = rowMunicipality
		rows++
	}
	if rows == 0 {
		return "", false, domainsources.ErrInvalid
	}
	return municipality, true, nil
}

type boundedCSVRecordReader struct {
	reader       io.Reader
	recordBytes  int
	inQuotes     bool
	pendingQuote bool
	pendingError error
}

func (reader *boundedCSVRecordReader) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	if reader.pendingError != nil {
		err := reader.pendingError
		reader.pendingError = nil
		return 0, err
	}
	n, err := reader.reader.Read(buffer)
	for index, value := range buffer[:n] {
		if reader.recordBytes >= maxCSVRecordBytes {
			reader.pendingError = domainsources.ErrInvalid
			return index, nil
		}
		reader.recordBytes++
		if reader.inQuotes {
			if reader.pendingQuote {
				reader.pendingQuote = false
				if value == '"' {
					continue
				}
				reader.inQuotes = false
			} else if value == '"' {
				reader.pendingQuote = true
				continue
			} else {
				continue
			}
		}
		if value == '"' {
			reader.inQuotes = true
			continue
		}
		if value == '\n' {
			reader.recordBytes = 0
		}
	}
	return n, err
}

func (service Service) acquireArtifactSlot(ctx context.Context) (func(), error) {
	return service.acquireArtifactSlotWithWait(ctx, ArtifactOperationSlotWait)
}

func (service Service) acquireArtifactSlotWithWait(ctx context.Context, wait time.Duration) (func(), error) {
	if service.artifactSlots == nil {
		return func() {}, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if wait <= 0 {
		return nil, context.DeadlineExceeded
	}
	waitContext, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	select {
	case service.artifactSlots <- struct{}{}:
		if err := waitContext.Err(); err != nil {
			<-service.artifactSlots
			return nil, err
		}
		return func() { <-service.artifactSlots }, nil
	case <-waitContext.Done():
		return nil, waitContext.Err()
	}
}

func allowedMutationEvent(event audit.Event, resourceID string) audit.Event {
	event.Outcome = audit.OutcomeAllowed
	event.ReasonCode = "success"
	event.ResourceID = resourceID
	return event
}

func reprocessCSV(reader io.Reader, columnMap map[string]string) (json.RawMessage, error) {
	csvReader := csv.NewReader(&boundedCSVRecordReader{reader: reader})
	csvReader.FieldsPerRecord = -1
	header, err := csvReader.Read()
	if err != nil || len(header) == 0 || len(header) > maxCSVColumns {
		return nil, domainsources.ErrInvalid
	}
	indexes := make(map[string]int, len(header))
	for index, name := range header {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, domainsources.ErrInvalid
		}
		if _, exists := indexes[name]; exists {
			return nil, domainsources.ErrInvalid
		}
		indexes[name] = index
	}
	row, err := csvReader.Read()
	if err != nil || len(row) != len(header) || len(row) > maxCSVColumns {
		return nil, domainsources.ErrInvalid
	}
	if extra, err := csvReader.Read(); err == nil {
		if len(extra) > maxCSVColumns {
			return nil, domainsources.ErrInvalid
		}
		return nil, domainsources.ErrReprocessUnsupported
	} else if !errors.Is(err, io.EOF) {
		return nil, domainsources.ErrInvalid
	}
	fields := make(map[string]string, len(columnMap))
	for source, target := range columnMap {
		index, exists := indexes[source]
		if !exists {
			return nil, domainsources.ErrInvalid
		}
		fields[target] = row[index]
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return nil, domainsources.ErrInvalid
	}
	return encoded, nil
}

func (service Service) OpenArtifact(ctx context.Context, principal authorization.Principal, id string) (domainsources.RawArtifact, io.ReadCloser, error) {
	result, err := service.GetArtifact(ctx, principal, id)
	if err != nil {
		return domainsources.RawArtifact{}, nil, err
	}
	if service.blobs == nil {
		return domainsources.RawArtifact{}, nil, domainsources.ErrNotFound
	}
	reader, err := service.blobs.Open(ctx, result.Artifact.StorageKey)
	if err != nil {
		return domainsources.RawArtifact{}, nil, err
	}
	return result.Artifact, reader, nil
}

func (service Service) authorizeSync(principal authorization.Principal, tenantID string) error {
	return service.policy.Authorize(principal, authorization.Permission{
		Scope: authorization.ScopeSourceSync, TenantID: strings.ToLower(tenantID),
	})
}

func canIngestPublicDataset(principal authorization.Principal) bool {
	return principal.HasRole(authorization.RolePlatformAdmin) ||
		(principal.ActorType == authorization.ActorServiceAccount &&
			principal.HasRole(authorization.RoleSourceOperator) && principal.HasScope(authorization.ScopeSourceSync))
}

func (service Service) authorizeRead(principal authorization.Principal, tenantID string) error {
	return service.policy.Authorize(principal, authorization.Permission{
		Scope: authorization.ScopeTenantRead, TenantID: strings.ToLower(tenantID),
	})
}

func validContentType(value string) bool {
	return value == "application/octet-stream" || value == "application/json" || value == "text/csv" ||
		value == "application/pdf" || value == "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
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

func IsNotFound(err error) bool {
	return errors.Is(err, domainsources.ErrNotFound)
}
