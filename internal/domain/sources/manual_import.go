package sources

import (
	"encoding/json"
	"errors"
	"regexp"
	"time"
)

var importErrorCodePattern = regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$")

type ManualImport struct {
	ID             string          `json:"id"`
	ArtifactID     string          `json:"artifact_id"`
	Artifact       RawArtifact     `json:"artifact"`
	SourceID       string          `json:"source_id"`
	DatasetID      string          `json:"dataset_id"`
	TenantID       string          `json:"tenant_id,omitempty"`
	Visibility     Visibility      `json:"visibility"`
	MappingVersion string          `json:"mapping_version"`
	SchemaVersion  string          `json:"schema_version"`
	EntityType     string          `json:"entity_type"`
	ConfigSHA256   string          `json:"config_sha256"`
	ParserConfig   json.RawMessage `json:"parser_config"`
	Metadata       json.RawMessage `json:"metadata,omitempty"`
	Coverage       json.RawMessage `json:"coverage,omitempty"`
	Report         json.RawMessage `json:"report"`
	Status         string          `json:"status"`
	InputCount     int             `json:"input_count"`
	AcceptedCount  int             `json:"accepted_count"`
	RejectedCount  int             `json:"rejected_count"`
	IgnoredCount   int             `json:"ignored_count"`
	DuplicateCount int             `json:"duplicate_count"`
	PublishedCount int             `json:"published_count"`
	Duplicate      bool            `json:"duplicate"`
	CreatedAt      time.Time       `json:"created_at,omitempty"`
	CommittedAt    *time.Time      `json:"committed_at,omitempty"`
}

type ManualImportRow struct {
	ImportID         string          `json:"import_id"`
	RowNumber        int             `json:"row_number"`
	ExternalKey      string          `json:"external_key"`
	ObservedAt       time.Time       `json:"observed_at,omitempty"`
	MunicipalityIBGE string          `json:"municipality_ibge,omitempty"`
	Status           string          `json:"status"`
	ErrorCodes       []string        `json:"error_codes,omitempty"`
	Fields           json.RawMessage `json:"fields,omitempty"`
}

func (manualImport ManualImport) Validate() error {
	if !validUUID(manualImport.ID) || !validUUID(manualImport.ArtifactID) ||
		!sourceIDPattern.MatchString(manualImport.SourceID) || !datasetIDPattern.MatchString(manualImport.DatasetID) ||
		!validTenantVisibility(manualImport.TenantID, manualImport.Visibility) ||
		!validText(manualImport.MappingVersion, 80) || !validText(manualImport.SchemaVersion, 80) ||
		!validEntityType(manualImport.EntityType) || !sha256Pattern.MatchString(manualImport.ConfigSHA256) ||
		!validObject(manualImport.ParserConfig, 128<<10) || !validMetadataObject(manualImport.Metadata, 64<<10) ||
		!validMetadataObject(manualImport.Coverage, 64<<10) || !validMetadataObject(manualImport.Report, 2<<20) ||
		!oneOf(manualImport.Status, "previewed", "committed") ||
		manualImport.InputCount < 1 || manualImport.InputCount > 10000 ||
		manualImport.AcceptedCount < 0 || manualImport.RejectedCount < 0 || manualImport.IgnoredCount < 0 ||
		manualImport.DuplicateCount < 0 || manualImport.PublishedCount < 0 ||
		manualImport.InputCount != manualImport.AcceptedCount+manualImport.RejectedCount+manualImport.IgnoredCount ||
		manualImport.DuplicateCount > manualImport.IgnoredCount ||
		manualImport.PublishedCount > manualImport.AcceptedCount ||
		(manualImport.Status == "previewed" && manualImport.PublishedCount != 0) ||
		(manualImport.Status == "committed" && manualImport.CommittedAt == nil) {
		return ErrInvalid
	}
	return nil
}

func (row ManualImportRow) Validate() error {
	if !validUUID(row.ImportID) || row.RowNumber < 1 || !validText(row.ExternalKey, 512) ||
		!validOptionalMunicipality(row.MunicipalityIBGE) ||
		!oneOf(row.Status, "accepted", "rejected", "duplicate") || len(row.ErrorCodes) > 32 {
		return ErrInvalid
	}
	if row.Status == "accepted" {
		if row.ObservedAt.IsZero() || !validObject(row.Fields, 1<<20) || len(row.ErrorCodes) != 0 {
			return ErrInvalid
		}
	} else if len(row.ErrorCodes) == 0 {
		return ErrInvalid
	}
	for _, code := range row.ErrorCodes {
		if !importErrorCodePattern.MatchString(code) {
			return ErrInvalid
		}
	}
	return nil
}

var ErrManualImportNotReady = errors.New("manual import has no accepted rows")
