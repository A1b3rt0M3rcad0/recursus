package transferegov_especiais

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestRecordUploadInputKeepsCandidateMappingAndSourceProvenance(t *testing.T) {
	var record Record
	_, err := StreamJSONRecords(context.Background(), DatasetActionPlans, strings.NewReader(
		`[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`), JSONOptions{
		SourceURL: "https://" + OfficialAPIHost + "/confirmed/plans", SourceVersion: `"revision-1"`,
	}, func(value Record) error {
		record = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	record.ResponseMetadata = json.RawMessage(`{"content_type":"application/json","etag":"\"revision-1\""}`)
	input, err := record.UploadInput("00000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if input.ExternalKey != "000017" || input.MappingVersion != CandidateMappingVersion ||
		input.SourceURL != "https://"+OfficialAPIHost+"/confirmed/plans" || input.SourceVersion != `"revision-1"` ||
		string(input.ResponseMetadata) != string(record.ResponseMetadata) {
		t.Fatalf("UploadInput lost candidate identity or provenance: %#v", input)
	}
	var metadata map[string]any
	if err := json.Unmarshal(input.Metadata, &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata["source_schema_verified"] != false || metadata["mapping_status"] != "unverified_candidate" {
		t.Fatalf("candidate mapping was overstated: %s", input.Metadata)
	}
	var fields map[string]any
	if err := json.Unmarshal(input.Fields, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["planned_amount"] != "200.10" || fields["transferred_amount"] != nil || fields["amount"] != nil {
		t.Fatalf("planned value was merged with transfer stages: %#v", fields)
	}
	if _, err := record.UploadInput("invalid"); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("UploadInput(invalid tenant) error=%v", err)
	}
}

func TestRecordUploadInputDoesNotPromoteUnverifiedMunicipalityCode(t *testing.T) {
	var record Record
	_, err := StreamJSONRecords(context.Background(), DatasetAmendments, strings.NewReader(
		`[{"exercise":2025,"amendment_code":"000051","municipality_ibge_code":"4207304","planned_amount_brl":10000.50}]`), JSONOptions{}, func(value Record) error {
		record = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	input, err := record.UploadInput("00000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(input.Fields, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["source_municipality_code"] != "4207304" || fields["municipality_ibge_code"] != nil {
		t.Fatalf("unverified source municipality was lost or promoted: %#v", fields)
	}
}
