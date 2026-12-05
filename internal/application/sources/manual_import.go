package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/ingest"
)

type ManualImportInput struct {
	MappingVersion   string          `json:"mapping_version"`
	EntityType       string          `json:"entity_type"`
	Parser           ingest.Options  `json:"parser"`
	Metadata         json.RawMessage `json:"metadata,omitempty"`
	Coverage         json.RawMessage `json:"coverage,omitempty"`
	SourceURL        string          `json:"source_url,omitempty"`
	SourceVersion    string          `json:"source_version,omitempty"`
	ResponseMetadata json.RawMessage `json:"response_metadata,omitempty"`
}

func (service Service) PreviewManualImport(
	ctx context.Context,
	principal authorization.Principal,
	tenantID, sourceID, datasetID string,
	input ManualImportInput,
	contentType string,
	content io.Reader,
	event audit.Event,
) (domainsources.ManualImport, error) {
	tenantID = strings.ToLower(tenantID)
	repository, ok := service.repository.(ManualImportRepository)
	if !ok || service.blobs == nil || !authorization.ValidTenantID(tenantID) ||
		!supportedManualContentType(contentType) || content == nil {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	if err := service.authorizeSync(principal, tenantID); err != nil {
		return domainsources.ManualImport{}, err
	}
	dataset, err := service.repository.GetDataset(ctx, sourceID, datasetID)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	if dataset.Visibility == domainsources.VisibilityPublic && !principal.HasRole(authorization.RolePlatformAdmin) {
		return domainsources.ManualImport{}, authorization.ErrDenied
	}
	input.Parser.ContentType = contentType
	if input.Parser.HeaderRow == 0 {
		input.Parser.HeaderRow = 1
	}
	if !validManualImportInput(input, tenantID) {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	maxBytes := service.blobs.MaxBytes()
	if maxBytes <= 0 {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	release, err := service.acquireArtifactSlot(ctx)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	defer release()

	var parsed ingest.Result
	blob, err := service.blobs.PutValidated(ctx, content, func(raw io.Reader) error {
		var readErr error
		parsed, readErr = ingest.ParseReader(raw, input.Parser)
		if readErr != nil {
			if errors.Is(readErr, ingest.ErrInputTooLarge) {
				return domainsources.ErrTooLarge
			}
			return domainsources.ErrInvalid
		}
		if principal.MunicipalityIBGE != "" && parsed.Municipality != principal.MunicipalityIBGE {
			return authorization.ErrDenied
		}
		return nil
	})
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	artifactID, err := newUUID()
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	importID, err := newUUID()
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	artifactTenantID := tenantID
	if dataset.Visibility == domainsources.VisibilityPublic {
		artifactTenantID = ""
	}
	fetchedAt := time.Now().UTC()
	artifact := domainsources.RawArtifact{
		ID: artifactID, SourceID: sourceID, DatasetID: datasetID, TenantID: artifactTenantID,
		Visibility: dataset.Visibility, MunicipalityIBGE: parsed.Municipality,
		ExternalKey:   "manual-import:" + blob.SHA256,
		ContentSHA256: blob.SHA256, StorageKey: blob.StorageKey,
		ContentType: contentType, SizeBytes: blob.SizeBytes,
		SourceURL: input.SourceURL, SourceVersion: input.SourceVersion,
		Metadata: input.ResponseMetadata, Version: 1, FetchedAt: fetchedAt,
	}
	if len(artifact.Metadata) == 0 {
		artifact.Metadata = []byte(`{}`)
	}
	if err := artifact.Validate(); err != nil {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	parserConfig, err := json.Marshal(input.Parser)
	if err != nil {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	metadata := input.Metadata
	if len(metadata) == 0 {
		metadata = []byte(`{}`)
	}
	coverage := input.Coverage
	if len(coverage) == 0 {
		coverage = []byte(`{}`)
	}
	report, err := json.Marshal(parsed.Report)
	if err != nil {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	configFingerprint, err := json.Marshal(struct {
		MappingVersion string          `json:"mapping_version"`
		SchemaVersion  string          `json:"schema_version"`
		EntityType     string          `json:"entity_type"`
		Parser         ingest.Options  `json:"parser"`
		Metadata       json.RawMessage `json:"metadata"`
		Coverage       json.RawMessage `json:"coverage"`
		SourceURL      string          `json:"source_url,omitempty"`
		SourceVersion  string          `json:"source_version,omitempty"`
		Response       json.RawMessage `json:"response_metadata,omitempty"`
	}{input.MappingVersion, dataset.SchemaVersion, input.EntityType, input.Parser, metadata, coverage,
		input.SourceURL, input.SourceVersion, input.ResponseMetadata})
	if err != nil {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	configHash := sha256.Sum256(configFingerprint)
	manualImport := domainsources.ManualImport{
		ID: importID, ArtifactID: artifact.ID, Artifact: artifact,
		SourceID: sourceID, DatasetID: datasetID, TenantID: artifactTenantID, Visibility: dataset.Visibility,
		MappingVersion: input.MappingVersion, SchemaVersion: dataset.SchemaVersion, EntityType: input.EntityType,
		ConfigSHA256: hex.EncodeToString(configHash[:]), ParserConfig: parserConfig,
		Metadata: metadata, Coverage: coverage, Report: report, Status: "previewed",
		InputCount: parsed.Report.InputCount, AcceptedCount: parsed.Report.AcceptedCount,
		RejectedCount: parsed.Report.RejectedCount, IgnoredCount: parsed.Report.IgnoredCount,
		DuplicateCount: parsed.Report.DuplicateCount,
	}
	rows := make([]domainsources.ManualImportRow, 0, len(parsed.Rows))
	for _, row := range parsed.Rows {
		rows = append(rows, domainsources.ManualImportRow{
			ImportID: importID, RowNumber: row.Number, ExternalKey: row.ExternalKey,
			ObservedAt: row.ObservedAt, MunicipalityIBGE: row.Municipality,
			Status: row.Status, ErrorCodes: row.ErrorCodes, Fields: row.Fields,
		})
	}
	if err := manualImport.Validate(); err != nil {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	for _, row := range rows {
		if err := row.Validate(); err != nil {
			return domainsources.ManualImport{}, domainsources.ErrInvalid
		}
	}
	stored, duplicate, err := repository.StoreManualImport(
		ctx, artifact, manualImport, rows, principal.TenantAccess(),
		allowedMutationEvent(event, importID),
	)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	stored.Duplicate = duplicate
	return stored, nil
}

func (service Service) GetManualImport(
	ctx context.Context,
	principal authorization.Principal,
	tenantID, importID string,
) (domainsources.ManualImport, error) {
	repository, ok := service.repository.(ManualImportRepository)
	tenantID = strings.ToLower(tenantID)
	importID = strings.ToLower(importID)
	if !ok || !authorization.ValidTenantID(tenantID) || !authorization.ValidTenantID(importID) {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	if err := service.authorizeSync(principal, tenantID); err != nil {
		return domainsources.ManualImport{}, err
	}
	access := principal.TenantAccess()
	if !principal.HasRole(authorization.RolePlatformAdmin) {
		access.TenantIDs = []string{tenantID}
	}
	result, err := repository.GetManualImport(ctx, importID, access)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	if result.Visibility == domainsources.VisibilityPublic && !principal.HasRole(authorization.RolePlatformAdmin) {
		return domainsources.ManualImport{}, authorization.ErrDenied
	}
	if result.Visibility == domainsources.VisibilityPrivate && result.TenantID != tenantID &&
		!principal.HasRole(authorization.RolePlatformAdmin) {
		return domainsources.ManualImport{}, authorization.ErrDenied
	}
	if principal.MunicipalityIBGE != "" && result.Artifact.MunicipalityIBGE != principal.MunicipalityIBGE {
		return domainsources.ManualImport{}, domainsources.ErrNotFound
	}
	return result, nil
}

func (service Service) CommitManualImport(
	ctx context.Context,
	principal authorization.Principal,
	tenantID, importID string,
	event audit.Event,
) (domainsources.ManualImport, error) {
	repository, ok := service.repository.(ManualImportRepository)
	tenantID = strings.ToLower(tenantID)
	importID = strings.ToLower(importID)
	if !ok || !authorization.ValidTenantID(tenantID) || !authorization.ValidTenantID(importID) {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	current, err := service.GetManualImport(ctx, principal, tenantID, importID)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	access := principal.TenantAccess()
	if !principal.HasRole(authorization.RolePlatformAdmin) {
		access.TenantIDs = []string{tenantID}
	}
	result, err := repository.CommitManualImport(ctx, importID, access, allowedMutationEvent(event, importID))
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	if result.ID != current.ID {
		return domainsources.ManualImport{}, domainsources.ErrConflict
	}
	return result, nil
}

func (service Service) ReprocessManualImport(
	ctx context.Context,
	principal authorization.Principal,
	tenantID, importID string,
	input ManualImportInput,
	event audit.Event,
) (domainsources.ManualImport, error) {
	current, err := service.GetManualImport(ctx, principal, tenantID, importID)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	if len(input.Metadata) == 0 {
		input.Metadata = current.Metadata
	}
	if len(input.Coverage) == 0 {
		input.Coverage = current.Coverage
	}
	if input.EntityType == "" {
		input.EntityType = current.EntityType
	}
	if input.SourceURL == "" {
		input.SourceURL = current.Artifact.SourceURL
	}
	if input.SourceVersion == "" {
		input.SourceVersion = current.Artifact.SourceVersion
	}
	if len(input.ResponseMetadata) == 0 {
		input.ResponseMetadata = current.Artifact.Metadata
	}
	if service.blobs == nil {
		return domainsources.ManualImport{}, domainsources.ErrNotFound
	}
	raw, err := service.blobs.Open(ctx, current.Artifact.StorageKey)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	result, parseErr := service.PreviewManualImport(ctx, principal, tenantID, current.SourceID, current.DatasetID,
		input, current.Artifact.ContentType, raw, event)
	closeErr := raw.Close()
	if parseErr != nil {
		return domainsources.ManualImport{}, parseErr
	}
	if closeErr != nil {
		return domainsources.ManualImport{}, closeErr
	}
	return result, nil
}

func (service Service) OpenManualImportRaw(
	ctx context.Context,
	principal authorization.Principal,
	tenantID, importID string,
) (domainsources.ManualImport, io.ReadCloser, error) {
	result, err := service.GetManualImport(ctx, principal, tenantID, importID)
	if err != nil {
		return domainsources.ManualImport{}, nil, err
	}
	if service.blobs == nil {
		return domainsources.ManualImport{}, nil, domainsources.ErrNotFound
	}
	reader, err := service.blobs.Open(ctx, result.Artifact.StorageKey)
	if err != nil {
		return domainsources.ManualImport{}, nil, err
	}
	return result, reader, nil
}

func validManualImportInput(input ManualImportInput, tenantID string) bool {
	now := time.Now().UTC()
	metadata := input.Metadata
	coverage := input.Coverage
	if len(metadata) == 0 {
		metadata = []byte(`{}`)
	}
	if len(coverage) == 0 {
		coverage = []byte(`{}`)
	}
	upload := domainsources.UploadInput{
		ExternalKey: "manual-import", ObservedAt: now, MappingVersion: input.MappingVersion,
		EntityType: input.EntityType, Metadata: metadata, Coverage: coverage, Fields: []byte(`{}`),
		SourceURL: input.SourceURL, SourceVersion: input.SourceVersion,
		ResponseMetadata: input.ResponseMetadata,
	}
	return upload.Validate(tenantID) == nil
}

func supportedManualContentType(contentType string) bool {
	switch contentType {
	case "text/csv", "application/json", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return true
	default:
		return false
	}
}
