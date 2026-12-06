package cgu

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

// CandidateMappingVersion identifies the unverified FED-01 field mapping.
// It must be changed if a later discovery changes the mapping contract.
const CandidateMappingVersion = "fed01-candidate-v1"

// UploadInput converts one candidate source row into the core observation
// contract. The original CSV/API payload is still supplied separately to the
// source service so it can be archived as the raw artifact. In particular,
// beneficiary_municipality_code is not promoted to municipality_ibge.
func (record Record) UploadInput(tenantID string) (domainsources.UploadInput, error) {
	if !authorization.ValidTenantID(tenantID) || record.SourceID != SourceID || record.ExternalKey == "" || record.EntityType == "" ||
		record.ObservedAt.IsZero() || len(record.Fields) == 0 || !jsonObject(record.Fields) ||
		len(record.Coverage) == 0 || !jsonObject(record.Coverage) || len(record.Locator) == 0 || !jsonObject(record.Locator) {
		return domainsources.UploadInput{}, ErrInvalidRecord
	}
	input := domainsources.UploadInput{
		ExternalKey: record.ExternalKey, ObservedAt: record.ObservedAt,
		MappingVersion: CandidateMappingVersion, EntityType: record.EntityType,
		Coverage: record.Coverage, Fields: record.Fields, Locator: record.Locator,
		SourceURL: record.SourceURL, SourceVersion: record.SourceVersion,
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
