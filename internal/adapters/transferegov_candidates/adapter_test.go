package transferegov_candidates

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestStreamJSONPreservesIdentifiersAndMarksCandidateSchema(t *testing.T) {
	contract := Contract{
		SourceID: "FED-04", DatasetID: "propostas_discricionarias", CandidateEntityType: "proposal",
		KeyFields:          []string{"proposal_id"},
		CandidateFields:    []string{"proposal_id", "program_id", "municipality_ibge_code", "proposed_amount_brl"},
		CandidateTypes:     map[string]string{"proposal_id": "string", "program_id": "string", "municipality_ibge_code": "string", "proposed_amount_brl": "number"},
		RelationshipFields: []string{"program_id"},
	}
	input := `[{"proposal_id":"000017","program_id":"000002","municipality_ibge_code":"4207304","proposed_amount_brl":120.50}]`
	var records []Record
	summary, err := StreamJSON(context.Background(), contract, strings.NewReader(input), Options{}, func(record Record) error {
		records = append(records, record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Rows != 1 || summary.SourceSchemaVerified || summary.Completeness != "unknown" || len(summary.SchemaFingerprint) != 64 || len(records) != 1 {
		t.Fatalf("candidate summary=%#v records=%#v", summary, records)
	}
	if records[0].ExternalKey != "000017" || records[0].EntityType != "administrative_observation" || records[0].CandidateEntityType != "proposal" ||
		records[0].SourceFields["proposal_id"] != "000017" || records[0].SourceFields["proposed_amount_brl"] != "120.50" {
		t.Fatalf("candidate record=%#v", records[0])
	}
	var fields map[string]any
	if err := json.Unmarshal(records[0].Fields, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["candidate_schema_verified"] != false || fields["candidate_entity_type"] != "proposal" {
		t.Fatalf("candidate not marked unverified: %s", records[0].Fields)
	}
}

func TestStreamJSONRejectsSchemaDriftAndDuplicateKeys(t *testing.T) {
	contract := Contract{
		SourceID: "FED-03", DatasetID: "instrumentos_parcerias", CandidateEntityType: "instrument",
		KeyFields: []string{"instrument_id"}, CandidateFields: []string{"instrument_id", "program_id", "municipality_ibge_code", "total_value_brl"},
		CandidateTypes: map[string]string{"instrument_id": "string", "program_id": "string", "municipality_ibge_code": "string", "total_value_brl": "number"},
	}
	_, err := StreamJSON(context.Background(), contract, strings.NewReader(`[{"instrument_id":"1","program_id":"p","municipality_ibge_code":"4207304","total_value_brl":10,"extra":"x"}]`), Options{}, func(Record) error { return nil })
	if !errors.Is(err, ErrSchemaDrift) {
		t.Fatalf("extra source field error=%v", err)
	}
	_, err = StreamJSON(context.Background(), contract, strings.NewReader(`[{"instrument_id":"1","instrument_id":"2","program_id":"p","municipality_ibge_code":"4207304","total_value_brl":10}]`), Options{}, func(Record) error { return nil })
	if !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("duplicate JSON key error=%v", err)
	}
}

func TestStreamJSONEnforcesPageAndRecordLimits(t *testing.T) {
	contract := Contract{
		SourceID: "FED-03", DatasetID: "programas_parcerias", CandidateEntityType: "program",
		KeyFields: []string{"program_id"}, CandidateFields: []string{"program_id", "program_name", "agency_code"},
		CandidateTypes: map[string]string{"program_id": "string", "program_name": "string", "agency_code": "string"},
	}
	input := `[{"program_id":"1","program_name":"A","agency_code":"X"},{"program_id":"2","program_name":"B","agency_code":"Y"}]`
	emitted := 0
	summary, err := StreamJSON(context.Background(), contract, strings.NewReader(input), Options{MaxRecords: 1}, func(Record) error {
		emitted++
		return nil
	})
	if !errors.Is(err, ErrInvalidInput) || summary.Rows != 1 || emitted != 1 {
		t.Fatalf("record limit summary=%#v emitted=%d err=%v", summary, emitted, err)
	}
	if _, err := StreamJSON(context.Background(), contract, strings.NewReader(input), Options{MaxBytes: 8}, func(Record) error { return nil }); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("page limit error=%v", err)
	}
}

func TestStreamCSVRequiresExplicitEncodingAndDelimiter(t *testing.T) {
	contract := Contract{
		SourceID: "FED-04", DatasetID: "instrumentos_discricionarias", CandidateEntityType: "instrument",
		KeyFields:          []string{"instrument_id", "proposal_id"},
		CandidateFields:    []string{"instrument_id", "proposal_id", "exercise", "instrument_value_brl"},
		CandidateTypes:     map[string]string{"instrument_id": "string", "proposal_id": "string", "exercise": "integer", "instrument_value_brl": "number"},
		RelationshipFields: []string{"proposal_id"},
	}
	input := "instrument_id;proposal_id;exercise;instrument_value_brl\n000041;000017;2025;1000.50\n"
	var records []Record
	summary, err := StreamCSV(context.Background(), contract, strings.NewReader(input), Options{Encoding: "utf-8", Delimiter: ';'}, func(record Record) error {
		records = append(records, record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Rows != 1 || len(summary.SchemaFingerprint) != 64 || len(records) != 1 || records[0].ExternalKey != "000041:000017" {
		t.Fatalf("CSV summary=%#v records=%#v", summary, records)
	}
	if _, err := StreamCSV(context.Background(), contract, strings.NewReader(input), Options{Delimiter: ';'}, func(Record) error { return nil }); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("CSV without declared encoding error=%v", err)
	}
}

func TestOrphanAndCrossSourceOverlapAuditsUseOnlyExplicitIdentifiers(t *testing.T) {
	parents := []Record{{DatasetID: "instrumentos_parcerias", ExternalKey: "I1", SourceFields: map[string]string{"instrument_id": "I1", "program_id": "P1"}}}
	children := []Record{
		{DatasetID: "planos_trabalho_parcerias", ExternalKey: "W1:I1", SourceFields: map[string]string{"work_plan_id": "W1", "instrument_id": "I1", "plan_status": "x"}},
		{DatasetID: "planos_trabalho_parcerias", ExternalKey: "W2:UNKNOWN", SourceFields: map[string]string{"work_plan_id": "W2", "instrument_id": "UNKNOWN", "plan_status": "x"}},
	}
	orphans := FindOrphans(children, parents, "instrument_id", "instrument_id")
	if len(orphans) != 1 || orphans[0].UnresolvedKey != "UNKNOWN" || orphans[0].Relationship != "instrument_id -> instrument_id" {
		t.Fatalf("orphan report=%#v", orphans)
	}
	right := []Record{{DatasetID: "instrumentos_discricionarias", ExternalKey: "I1", SourceFields: map[string]string{"instrument_id": "I1"}}}
	unknown := CompareIdentifiers(parents, right, "instrument_id", "instrument_id", false)
	if unknown.Status != "UNKNOWN_UNVERIFIED" || unknown.SharedCount != 0 {
		t.Fatalf("unverified overlap was claimed: %#v", unknown)
	}
	measured := CompareIdentifiers(parents, right, "instrument_id", "instrument_id", true)
	if measured.Status != "MEASURED_EXACT_ID" || measured.SharedCount != 1 || len(measured.SharedIDs) != 1 || measured.SharedIDs[0] != "I1" {
		t.Fatalf("verified exact ID comparison=%#v", measured)
	}
}

func TestSchemaFingerprintChangesWhenCandidateColumnsChange(t *testing.T) {
	if SchemaFingerprint([]string{"instrument_id", "proposal_id"}) == SchemaFingerprint([]string{"instrument_id", "proposal_id", "exercise"}) {
		t.Fatal("schema drift must change the fingerprint")
	}
}

func TestStreamJSONEnforcesCandidateTypesAndIntegerExercise(t *testing.T) {
	contract := Contract{
		SourceID: "FED-04", DatasetID: "instrumentos_discricionarias", CandidateEntityType: "instrument",
		KeyFields: []string{"instrument_id"}, CandidateFields: []string{"instrument_id", "proposal_id", "exercise", "instrument_value_brl"},
		CandidateTypes: map[string]string{"instrument_id": "string", "proposal_id": "string", "exercise": "integer", "instrument_value_brl": "number"},
	}
	valid := `[{"instrument_id":"000041","proposal_id":"000017","exercise":2025,"instrument_value_brl":400}]`
	if _, err := StreamJSON(context.Background(), contract, strings.NewReader(valid), Options{}, func(Record) error { return nil }); err != nil {
		t.Fatalf("integer JSON fields should be accepted: %v", err)
	}
	wrongIDType := `[{"instrument_id":41,"proposal_id":"000017","exercise":2025,"instrument_value_brl":400}]`
	if _, err := StreamJSON(context.Background(), contract, strings.NewReader(wrongIDType), Options{}, func(Record) error { return nil }); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("numeric ID should be rejected: %v", err)
	}
	wrongNumberType := `[{"instrument_id":"000041","proposal_id":"000017","exercise":2025,"instrument_value_brl":"400.00"}]`
	if _, err := StreamJSON(context.Background(), contract, strings.NewReader(wrongNumberType), Options{}, func(Record) error { return nil }); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("string amount should be rejected: %v", err)
	}
	fractionalExercise := `[{"instrument_id":"000041","proposal_id":"000017","exercise":2025.0,"instrument_value_brl":400}]`
	if _, err := StreamJSON(context.Background(), contract, strings.NewReader(fractionalExercise), Options{}, func(Record) error { return nil }); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("fractional exercise should be rejected: %v", err)
	}
}

func TestStreamJSONRejectsInvalidUTF8WithoutRewritingIdentifiers(t *testing.T) {
	contract := Contract{
		SourceID: "FED-03", DatasetID: "programas_parcerias", CandidateEntityType: "program",
		KeyFields: []string{"program_id"}, CandidateFields: []string{"program_id", "program_name", "agency_code"},
		CandidateTypes: map[string]string{"program_id": "string", "program_name": "string", "agency_code": "string"},
	}
	input := append([]byte(`[{"program_id":"`), 0xff)
	input = append(input, []byte(`","program_name":"Parceria","agency_code":"X"}]`)...)
	if _, err := StreamJSON(context.Background(), contract, strings.NewReader(string(input)), Options{}, func(Record) error { return nil }); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid UTF-8 must be rejected before decoding: %v", err)
	}
}

func TestStreamJSONRejectsNULAndUnpairedSurrogatesBeforeEmitting(t *testing.T) {
	contract := Contract{
		SourceID: "FED-03", DatasetID: "programas_parcerias", CandidateEntityType: "program",
		KeyFields: []string{"program_id"}, CandidateFields: []string{"program_id", "program_name", "agency_code"},
		CandidateTypes: map[string]string{"program_id": "string", "program_name": "string", "agency_code": "string"},
	}
	inputs := []string{
		`[{"program_id":"1","program_name":"A","agency_code":"X"},{"program_id":"2","program_name":"A\u0000B","agency_code":"X"}]`,
		`[{"program_id":"\uD800","program_name":"A","agency_code":"X"}]`,
		`[{"program_id":"\uDC00","program_name":"A","agency_code":"X"}]`,
	}
	for _, input := range inputs {
		emitted := 0
		if _, err := StreamJSON(context.Background(), contract, strings.NewReader(input), Options{}, func(Record) error {
			emitted++
			return nil
		}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("input %q error=%v, want invalid input", input, err)
		}
		if emitted != 0 {
			t.Errorf("input %q emitted %d records before validation", input, emitted)
		}
	}
	validPair := `[{"program_id":"3","program_name":"\uD83D\uDE00","agency_code":"X"}]`
	var records []Record
	if _, err := StreamJSON(context.Background(), contract, strings.NewReader(validPair), Options{}, func(record Record) error {
		records = append(records, record)
		return nil
	}); err != nil {
		t.Fatalf("valid surrogate pair must be accepted: %v", err)
	}
	if len(records) != 1 || records[0].SourceFields["program_name"] != "😀" {
		t.Fatalf("valid surrogate pair was not decoded faithfully: %#v", records)
	}
}

func TestStreamCSVRejectsNULBeforeEmitting(t *testing.T) {
	contract := Contract{
		SourceID: "FED-03", DatasetID: "programas_parcerias", CandidateEntityType: "program",
		KeyFields: []string{"program_id"}, CandidateFields: []string{"program_id", "program_name", "agency_code"},
		CandidateTypes: map[string]string{"program_id": "string", "program_name": "string", "agency_code": "string"},
	}
	input := "program_id;program_name;agency_code\n1;A;X\n2;A\x00B;X\n"
	emitted := 0
	if _, err := StreamCSV(context.Background(), contract, strings.NewReader(input), Options{Encoding: "utf-8", Delimiter: ';'}, func(Record) error {
		emitted++
		return nil
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("CSV NUL error=%v, want invalid input", err)
	}
	if emitted != 0 {
		t.Fatalf("CSV with NUL emitted %d records before validation", emitted)
	}
}

func TestStreamCSVValidatesCandidateTypesAndEscapedKeyLength(t *testing.T) {
	contract := Contract{
		SourceID: "FED-04", DatasetID: "instrumentos_discricionarias", CandidateEntityType: "instrument",
		KeyFields: []string{"instrument_id"}, CandidateFields: []string{"instrument_id", "proposal_id", "exercise", "instrument_value_brl"},
		CandidateTypes: map[string]string{"instrument_id": "string", "proposal_id": "string", "exercise": "integer", "instrument_value_brl": "number"},
	}
	badAmount := "instrument_id;proposal_id;exercise;instrument_value_brl\n000041;000017;2025;not-a-number\n"
	if _, err := StreamCSV(context.Background(), contract, strings.NewReader(badAmount), Options{Encoding: "utf8", Delimiter: ';'}, func(Record) error { return nil }); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("non-numeric CSV amount should be rejected: %v", err)
	}
	programContract := Contract{
		SourceID: "FED-03", DatasetID: "programas_parcerias", CandidateEntityType: "program",
		KeyFields: []string{"program_id"}, CandidateFields: []string{"program_id", "program_name", "agency_code"},
		CandidateTypes: map[string]string{"program_id": "string", "program_name": "string", "agency_code": "string"},
	}
	longKey := strings.Repeat("é", 128)
	jsonRow := `[{"program_id":"` + longKey + `","program_name":"Parceria","agency_code":"X"}]`
	if _, err := StreamJSON(context.Background(), programContract, strings.NewReader(jsonRow), Options{}, func(Record) error { return nil }); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("overlong escaped key should be rejected: %v", err)
	}
}

func TestCloneContractCopiesMutableFields(t *testing.T) {
	original := Contract{
		KeyFields: []string{"id"}, CandidateFields: []string{"id", "name"},
		RelationshipFields: []string{"parent_id"}, CandidateTypes: map[string]string{"id": "string", "name": "string"},
	}
	cloned := CloneContract(original)
	cloned.KeyFields[0] = "mutated"
	cloned.CandidateFields[0] = "mutated"
	cloned.RelationshipFields[0] = "mutated"
	cloned.CandidateTypes["id"] = "number"
	if original.KeyFields[0] != "id" || original.CandidateFields[0] != "id" || original.RelationshipFields[0] != "parent_id" || original.CandidateTypes["id"] != "string" {
		t.Fatalf("contract clone shares mutable fields: original=%#v cloned=%#v", original, cloned)
	}
}
