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
	MappingVersion   string                       `json:"mapping_version"`
	EntityType       string                       `json:"entity_type"`
	Parser           ingest.Options               `json:"parser"`
	StateCandidate   *StateCandidateImportOptions `json:"state_candidate,omitempty"`
	Metadata         json.RawMessage              `json:"metadata,omitempty"`
	Coverage         json.RawMessage              `json:"coverage,omitempty"`
	SourceURL        string                       `json:"source_url,omitempty"`
	SourceVersion    string                       `json:"source_version,omitempty"`
	ResponseMetadata json.RawMessage              `json:"response_metadata,omitempty"`
}

type StateCandidateImportOptions struct {
	Exercise           int                      `json:"exercise"`
	LayoutVersion      string                   `json:"layout_version"`
	Encoding           string                   `json:"encoding"`
	Delimiter          string                   `json:"delimiter"`
	HeaderRow          int                      `json:"header_row,omitempty"`
	DecimalSeparator   string                   `json:"decimal_separator,omitempty"`
	ThousandsSeparator string                   `json:"thousands_separator,omitempty"`
	DateLayouts        []string                 `json:"date_layouts,omitempty"`
	ObservedAt         time.Time                `json:"observed_at"`
	Provenance         StateCandidateProvenance `json:"provenance,omitempty"`
}

type StateCandidateProvenance struct {
	SourceURL     string            `json:"source_url,omitempty"`
	SourceVersion string            `json:"source_version,omitempty"`
	ExportedAt    time.Time         `json:"exported_at,omitempty"`
	Filters       map[string]string `json:"filters,omitempty"`
	License       string            `json:"license,omitempty"`
	DocumentURL   string            `json:"document_url,omitempty"`
	Edition       string            `json:"edition,omitempty"`
	PageNumber    string            `json:"page_number,omitempty"`
}

type StateCandidatePreflight struct {
	SourceID             string                `json:"source_id"`
	DatasetID            string                `json:"dataset_id"`
	Exercise             int                   `json:"exercise"`
	LayoutVersion        string                `json:"layout_version"`
	Rows                 int                   `json:"rows"`
	SchemaFingerprint    string                `json:"schema_fingerprint"`
	SourceSchemaVerified bool                  `json:"source_schema_verified"`
	Complete             bool                  `json:"complete"`
	Completeness         string                `json:"completeness"`
	CandidateType        string                `json:"candidate_type,omitempty"`
	SecondaryEvidence    bool                  `json:"secondary_evidence,omitempty"`
	Mirror               bool                  `json:"mirror,omitempty"`
	LocationRole         string                `json:"location_role,omitempty"`
	ValueAttribution     string                `json:"value_attribution_status,omitempty"`
	Fields               []StateCandidateField `json:"fields,omitempty"`
}

type StateCandidateField struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Required bool   `json:"required"`
}

type StateCandidateValidator interface {
	Validate(context.Context, string, string, StateCandidateImportOptions, io.Reader, func(StateCandidateImportKey) error) (StateCandidatePreflight, error)
}

type StateCandidateImportKey struct {
	RowNumber   int
	ExternalKey string
}

type StateCandidateImportEvidence struct {
	Options   StateCandidateImportOptions `json:"options"`
	Preflight StateCandidatePreflight     `json:"preflight"`
}

type StateCandidatePDFInput struct {
	SourceURL   string
	DocumentURL string
	Edition     string
	PageNumber  string
	CapturedAt  time.Time
}

type StateCandidatePDFResult struct {
	DocumentURL                  string
	Edition                      string
	PageNumber                   string
	CapturedAt                   time.Time
	OriginalPDFSHA256            string
	OriginalPDFBytes             int64
	StorageKey                   string
	ExtractionStatus             string
	AutomatedExtractionValidated bool
	ValueAttribution             string
}

type StateCandidatePDFInspector interface {
	InspectPDF(context.Context, StateCandidatePDFInput, io.Reader, func(context.Context, string, io.Reader) (domainsources.StoredBlob, error)) (StateCandidatePDFResult, error)
}

func NewServiceWithStateCandidateValidator(repository Repository, blobs BlobStore, validator StateCandidateValidator) Service {
	service := NewService(repository, blobs)
	service.stateCandidateValidator = validator
	return service
}

func validStateCandidateOptions(sourceID string, options StateCandidateImportOptions) bool {
	encoding := strings.ToLower(strings.TrimSpace(options.Encoding))
	exerciseValid := options.Exercise >= 1900 && options.Exercise <= 2200
	if sourceID == "SC-03" || sourceID == "SC-05" {
		exerciseValid = options.Exercise == 0
	}
	if !exerciseValid || strings.TrimSpace(options.LayoutVersion) == "" ||
		len(options.LayoutVersion) > 80 || options.ObservedAt.IsZero() || len(options.Delimiter) != 1 ||
		options.Delimiter[0] > 127 || options.Delimiter[0] == 0 || options.Delimiter == "\"" ||
		options.Delimiter == "\r" || options.Delimiter == "\n" || options.HeaderRow < 0 || options.HeaderRow > 100 {
		return false
	}
	if encoding != "utf-8" && encoding != "utf8" && encoding != "latin-1" && encoding != "latin1" {
		return false
	}
	if options.DecimalSeparator != "." && options.DecimalSeparator != "," ||
		options.ThousandsSeparator != "" && options.ThousandsSeparator != "." && options.ThousandsSeparator != "," ||
		options.DecimalSeparator == options.ThousandsSeparator {
		return false
	}
	if len(options.DateLayouts) > 8 {
		return false
	}
	for _, layout := range options.DateLayouts {
		if strings.TrimSpace(layout) == "" || len(layout) > 128 {
			return false
		}
	}
	if sourceID == "SC-03" || sourceID == "SC-05" {
		return validStateCandidateProvenance(options.Provenance)
	}
	if !emptyStateCandidateProvenance(options.Provenance) {
		return false
	}
	return true
}

func validStateCandidateProvenance(provenance StateCandidateProvenance) bool {
	validURL := func(value string, optional bool) bool {
		if optional && strings.TrimSpace(value) == "" {
			return true
		}
		return domainsources.SafeEvidenceURL(value)
	}
	if !validURL(provenance.SourceURL, false) || !validURL(provenance.DocumentURL, true) ||
		len(provenance.SourceVersion) > 256 || len(provenance.License) > 256 ||
		provenance.ExportedAt.IsZero() || provenance.Filters == nil || len(provenance.Filters) > 64 ||
		len(provenance.Edition) > 128 || len(provenance.PageNumber) > 128 {
		return false
	}
	for key, value := range provenance.Filters {
		if strings.TrimSpace(key) == "" || len(key) > 128 || len(value) > 1024 ||
			strings.ContainsAny(key+value, "\x00\r\n") || domainsources.HasSensitiveCredentialKey(key) {
			return false
		}
	}
	return true
}

func emptyStateCandidateProvenance(provenance StateCandidateProvenance) bool {
	return provenance.SourceURL == "" && provenance.SourceVersion == "" && provenance.ExportedAt.IsZero() &&
		provenance.Filters == nil && provenance.License == "" && provenance.DocumentURL == "" &&
		provenance.Edition == "" && provenance.PageNumber == ""
}

func candidateDateLayoutsMatch(columns map[string]ingest.FieldMapping, candidateLayouts []string) bool {
	for _, mapping := range columns {
		if mapping.Type != "date" {
			continue
		}
		if len(mapping.DateLayouts) != len(candidateLayouts) {
			return false
		}
		for index, layout := range mapping.DateLayouts {
			if layout != candidateLayouts[index] {
				return false
			}
		}
	}
	return true
}

func validStateCandidatePreflight(result StateCandidatePreflight, sourceID, datasetID string, options StateCandidateImportOptions) bool {
	if result.SourceID != sourceID || result.DatasetID != datasetID || result.Exercise != options.Exercise ||
		result.LayoutVersion != options.LayoutVersion || result.Rows < 1 || result.Rows > 10000 ||
		len(result.SchemaFingerprint) != 64 || result.SourceSchemaVerified || result.Complete || result.Completeness != "unknown" {
		return false
	}
	if (sourceID == "SC-03" || sourceID == "SC-05") && result.CandidateType == "" ||
		sourceID == "SC-05" && (!result.SecondaryEvidence || result.LocationRole == "") {
		return false
	}
	if sourceID == "SC-03" || sourceID == "SC-05" {
		if len(result.Fields) == 0 || len(result.Fields) > 256 {
			return false
		}
		seen := make(map[string]struct{}, len(result.Fields))
		for _, field := range result.Fields {
			if !validStateCandidateFieldName(field.Name) {
				return false
			}
			switch field.Kind {
			case "string", "integer", "decimal", "date", "url", "sha256", "boolean":
			default:
				return false
			}
			if _, exists := seen[field.Name]; exists {
				return false
			}
			seen[field.Name] = struct{}{}
		}
	}
	for _, character := range result.SchemaFingerprint {
		if character < '0' || character > '9' && character < 'a' || character > 'f' {
			return false
		}
	}
	return true
}

func validStateCandidateFieldName(value string) bool {
	if len(value) == 0 || len(value) > 64 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for index := 1; index < len(value); index++ {
		character := value[index]
		letter := character >= 'a' && character <= 'z'
		digit := character >= '0' && character <= '9'
		if !letter && !digit && character != '_' {
			return false
		}
	}
	return true
}

func validStateCandidateParserFields(columns map[string]ingest.FieldMapping, fields []StateCandidateField) bool {
	if len(columns) != len(fields) {
		return false
	}
	for _, field := range fields {
		mapping, exists := columns[field.Name]
		if !exists || mapping.Target != field.Name || mapping.Required != field.Required {
			return false
		}
		kind := "string"
		switch field.Kind {
		case "integer":
			kind = "integer"
		case "decimal":
			kind = "money"
		case "date":
			kind = "date"
		case "boolean":
			kind = "boolean"
		case "string", "url", "sha256":
		default:
			return false
		}
		if mapping.Type != kind {
			return false
		}
	}
	return true
}

func addStateCandidateEvidence(metadata json.RawMessage, options StateCandidateImportOptions, preflight StateCandidatePreflight) (json.RawMessage, error) {
	values := make(map[string]json.RawMessage)
	if len(metadata) > 0 {
		if err := json.Unmarshal(metadata, &values); err != nil || values == nil {
			return nil, domainsources.ErrInvalid
		}
	}
	const evidenceKey = "state_candidate_preflight"
	if _, exists := values[evidenceKey]; exists {
		return nil, domainsources.ErrInvalid
	}
	evidence, err := json.Marshal(StateCandidateImportEvidence{Options: options, Preflight: preflight})
	if err != nil {
		return nil, domainsources.ErrInvalid
	}
	values[evidenceKey] = evidence
	result, err := json.Marshal(values)
	if err != nil {
		return nil, domainsources.ErrInvalid
	}
	return result, nil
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
	if sourceID == "SC-04" {
		// DOE CSV rows require opaque PDF hash bindings. The public manual-import
		// route has no trusted way to resolve those bindings, so keep this path
		// closed until it can verify previously stored PDF evidence end to end.
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	isStateSource := sourceID == "SC-01" || sourceID == "SC-02" || sourceID == "SC-03" || sourceID == "SC-05"
	if isStateSource != (input.StateCandidate != nil) || input.StateCandidate != nil &&
		(service.stateCandidateValidator == nil || !validStateCandidateOptions(sourceID, *input.StateCandidate)) {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	if (sourceID == "SC-03" || sourceID == "SC-05") && input.EntityType != "administrative_observation" {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	dataset, err := service.repository.GetDataset(ctx, sourceID, datasetID)
	if err != nil {
		return domainsources.ManualImport{}, err
	}
	if dataset.Visibility == domainsources.VisibilityPublic && !principal.HasRole(authorization.RolePlatformAdmin) {
		return domainsources.ManualImport{}, authorization.ErrDenied
	}
	input.Parser.ContentType = contentType
	if input.StateCandidate != nil {
		candidateHeaderRow := input.StateCandidate.HeaderRow
		if candidateHeaderRow == 0 {
			candidateHeaderRow = 1
		}
		if input.Parser.HeaderRow != 0 && input.Parser.HeaderRow != candidateHeaderRow ||
			!strings.EqualFold(strings.TrimSpace(input.Parser.Encoding), strings.TrimSpace(input.StateCandidate.Encoding)) ||
			input.Parser.Delimiter != input.StateCandidate.Delimiter ||
			!candidateDateLayoutsMatch(input.Parser.Columns, input.StateCandidate.DateLayouts) {
			return domainsources.ManualImport{}, domainsources.ErrInvalid
		}
		input.StateCandidate.HeaderRow = candidateHeaderRow
		input.Parser.HeaderRow = candidateHeaderRow
		if input.Parser.ObservedAtColumn == "" {
			if !input.Parser.ObservedAt.IsZero() && !input.Parser.ObservedAt.Equal(input.StateCandidate.ObservedAt) {
				return domainsources.ManualImport{}, domainsources.ErrInvalid
			}
			input.Parser.ObservedAt = input.StateCandidate.ObservedAt
		}
	} else if input.Parser.HeaderRow == 0 {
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
	candidateExternalKeys := make(map[int]string)
	blob, err := service.blobs.PutValidated(ctx, content, func(raw io.Reader) error {
		var readErr error
		if input.StateCandidate != nil {
			seeker, ok := raw.(io.Seeker)
			if !ok {
				return domainsources.ErrInvalid
			}
			emitKey := func(candidateKey StateCandidateImportKey) error {
				if candidateKey.RowNumber < 1 || len(candidateKey.ExternalKey) == 0 || len(candidateKey.ExternalKey) > 512 ||
					strings.ContainsAny(candidateKey.ExternalKey, "\x00\r\n") {
					return domainsources.ErrInvalid
				}
				if _, exists := candidateExternalKeys[candidateKey.RowNumber]; exists {
					return domainsources.ErrInvalid
				}
				candidateExternalKeys[candidateKey.RowNumber] = candidateKey.ExternalKey
				return nil
			}
			preflight, preflightErr := service.stateCandidateValidator.Validate(ctx, sourceID, datasetID, *input.StateCandidate, raw, emitKey)
			if preflightErr != nil {
				if errors.Is(preflightErr, context.Canceled) || errors.Is(preflightErr, context.DeadlineExceeded) || errors.Is(preflightErr, domainsources.ErrTooLarge) {
					return preflightErr
				}
				return domainsources.ErrInvalid
			}
			if !validStateCandidatePreflight(preflight, sourceID, datasetID, *input.StateCandidate) || len(candidateExternalKeys) != preflight.Rows {
				return domainsources.ErrInvalid
			}
			if (sourceID == "SC-03" || sourceID == "SC-05") && !validStateCandidateParserFields(input.Parser.Columns, preflight.Fields) {
				return domainsources.ErrInvalid
			}
			input.Metadata, readErr = addStateCandidateEvidence(input.Metadata, *input.StateCandidate, preflight)
			if readErr != nil || !validManualImportInput(input, tenantID) {
				return domainsources.ErrInvalid
			}
			if _, seekErr := seeker.Seek(0, io.SeekStart); seekErr != nil {
				return domainsources.ErrInvalid
			}
		}
		parsed, readErr = ingest.ParseReaderWithExternalKeys(raw, input.Parser, candidateExternalKeys)
		if readErr != nil {
			if errors.Is(readErr, ingest.ErrInputTooLarge) {
				return domainsources.ErrTooLarge
			}
			return domainsources.ErrInvalid
		}
		if input.StateCandidate != nil {
			if len(candidateExternalKeys) != parsed.Report.InputCount {
				return domainsources.ErrInvalid
			}
			for _, row := range parsed.Rows {
				if candidateKey, exists := candidateExternalKeys[row.Number]; !exists || candidateKey != row.ExternalKey {
					return domainsources.ErrInvalid
				}
			}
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
