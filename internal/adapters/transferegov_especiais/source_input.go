package transferegov_especiais

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

const CandidateMappingVersion = "fed02-candidate-v1"

// UploadInput maps only the versioned candidate fields. Original response
// bytes are passed separately to the source service for raw artifact storage.
func (record Record) UploadInput(tenantID string) (domainsources.UploadInput, error) {
	if _, supported := datasetContracts[record.DatasetID]; !supported || !authorization.ValidTenantID(tenantID) || record.SourceID != SourceID ||
		record.ExternalKey == "" || record.EntityType == "" || record.ObservedAt.IsZero() ||
		!jsonObject(record.Fields) || !jsonObject(record.Coverage) || !jsonObject(record.Locator) ||
		(record.ResponseMetadata != nil && !jsonObject(record.ResponseMetadata)) {
		return domainsources.UploadInput{}, ErrInvalidRecord
	}
	metadata, err := json.Marshal(map[string]any{
		"source_schema_verified": false,
		"mapping_status":         "unverified_candidate",
	})
	if err != nil {
		return domainsources.UploadInput{}, ErrInvalidRecord
	}
	input := domainsources.UploadInput{
		ExternalKey: record.ExternalKey, ObservedAt: record.ObservedAt,
		MappingVersion: CandidateMappingVersion, EntityType: record.EntityType,
		Metadata: metadata, Coverage: record.Coverage, Fields: record.Fields,
		Locator: record.Locator, SourceURL: record.SourceURL, SourceVersion: record.SourceVersion,
		ResponseMetadata: record.ResponseMetadata,
	}
	if err := input.Validate(tenantID); err != nil {
		return domainsources.UploadInput{}, errors.Join(ErrInvalidRecord, err)
	}
	return input, nil
}

func jsonObject(raw json.RawMessage) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal(bytes.TrimSpace(raw), &object) == nil && object != nil
}
