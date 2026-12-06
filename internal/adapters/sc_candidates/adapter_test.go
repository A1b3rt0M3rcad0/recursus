package sc_candidates_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_candidates"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_transferencias"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sef"
)

func TestSC01InstrumentCSVPreservesIdentifiersAndExactMoney(t *testing.T) {
	var record sc_candidates.Record
	input := "exercise;instrument_code;instrument_type;beneficiary_label;beneficiary_municipality_code;object_description;ordinance_number;planned_amount_brl;transferred_amount_brl;status\n" +
		"2023;2023TE000123;transferencia;Prefeitura exemplo;4207304;Objeto candidato;0007;1.234,5;900,00;vigente\n"
	summary, err := sc_transferencias.ImportCSV(context.Background(), "transferencias_instrumentos", options(2023), strings.NewReader(input), func(got sc_candidates.Record) error {
		record = got
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Rows != 1 || summary.SourceSchemaVerified || summary.Complete || summary.LayoutVersion != sc_transferencias.CandidateLayoutV1 {
		t.Fatalf("candidate summary = %#v", summary)
	}
	if record.ExternalKey != "2023:2023TE000123" || record.SourceFields["instrument_code"] != "2023TE000123" ||
		record.SourceFields["ordinance_number"] != "0007" || record.EntityType != "administrative_observation" {
		t.Fatalf("identifier or candidate boundary changed: %#v", record)
	}
	if record.NormalizedAmounts["planned_amount_brl"] != "1234.50" || record.NormalizedAmounts["transferred_amount_brl"] != "900.00" {
		t.Fatalf("amounts were not normalized exactly: %#v", record.NormalizedAmounts)
	}
}

func TestSC01CSVLayoutCanBeSelectedPerExerciseAndHeaderRow(t *testing.T) {
	contract, ok := sc_transferencias.ContractForVersion("transferencias_instrumentos", sc_transferencias.CandidateLayoutV1)
	if !ok {
		t.Fatal("candidate layout not found")
	}
	first := options(2012)
	first.HeaderRow = 2
	var oldRecord sc_candidates.Record
	_, err := sc_candidates.StreamCSV(context.Background(), contract, strings.NewReader("Exportacao oficial\nexercise;instrument_code;instrument_type;beneficiary_label;beneficiary_municipality_code;object_description;ordinance_number;planned_amount_brl;transferred_amount_brl;status\n2012;2012TE000001;tipo;Org;4207304;Objeto;1;10,00;0,00;ativo\n"), first, func(got sc_candidates.Record) error {
		oldRecord = got
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	current := options(2026)
	var currentRecord sc_candidates.Record
	_, err = sc_transferencias.ImportCSV(context.Background(), "transferencias_instrumentos", current, strings.NewReader("exercise;instrument_code;instrument_type;beneficiary_label;beneficiary_municipality_code;object_description;ordinance_number;planned_amount_brl;transferred_amount_brl;status\n2026;2026TE000001;tipo;Org;4207304;Objeto;1;10,00;0,00;ativo\n"), func(got sc_candidates.Record) error {
		currentRecord = got
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if oldRecord.Exercise != 2012 || currentRecord.Exercise != 2026 || oldRecord.ExternalKey == currentRecord.ExternalKey {
		t.Fatalf("exercise-scoped import keys collided: old=%#v current=%#v", oldRecord, currentRecord)
	}
	if _, ok := sc_transferencias.ContractForVersion("transferencias_instrumentos", "official-2023"); ok {
		t.Fatal("a source schema version was claimed without evidence")
	}
}

func TestSC02ExecutionStagesRemainSeparateCandidateEvents(t *testing.T) {
	input := "exercise;execution_document_id;amendment_code;execution_stage;event_date;beneficiary_label;amount_brl\n" +
		"2025;000042;000007;empenho;2025-02-01;Org;100,00\n" +
		"2025;000042;000007;liquidação;2025-03-01;Org;90,00\n" +
		"2025;000042;000007;pagamento;2025-04-01;Org;80,00\n"
	var records []sc_candidates.Record
	summary, err := sef.ImportCSV(context.Background(), "execucao_orcamentaria", options(2025), strings.NewReader(input), func(record sc_candidates.Record) error {
		records = append(records, record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Rows != 3 || len(records) != 3 {
		t.Fatalf("records = %#v summary = %#v", records, summary)
	}
	wantStages := []string{"empenho", "liquidacao", "pagamento"}
	keys := map[string]struct{}{}
	for index, record := range records {
		if record.ExecutionStage != wantStages[index] || record.SourceFields["execution_document_id"] != "000042" ||
			record.NormalizedAmounts["amount_brl"] == "" || record.EntityType != "administrative_observation" {
			t.Fatalf("stage or string identifier lost: %#v", record)
		}
		if _, exists := keys[record.ExternalKey]; exists {
			t.Fatalf("execution stages collided on external key %q", record.ExternalKey)
		}
		keys[record.ExternalKey] = struct{}{}
	}
}

func TestSCAdapterRejectsSchemaExerciseAmountAndStageDrift(t *testing.T) {
	contract, _ := sef.ContractFor("execucao_orcamentaria")
	validHeader := "exercise;execution_document_id;amendment_code;execution_stage;event_date;beneficiary_label;amount_brl\n"
	baseOptions := options(2025)
	baseOptions.DateLayouts = []string{"2006-01-02"}
	tests := []struct {
		name  string
		input string
		want  error
	}{
		{name: "schema drift", input: "exercise;execution_document_id;amendment_code;execution_stage;event_date;beneficiary_label;amount_brl;extra\n", want: sc_candidates.ErrSchemaDrift},
		{name: "exercise mismatch", input: validHeader + "2024;000042;000007;empenho;2025-02-01;Org;100,00\n", want: sc_candidates.ErrInvalidRecord},
		{name: "ambiguous amount", input: validHeader + "2025;000042;000007;empenho;2025-02-01;Org;1.2,3\n", want: sc_candidates.ErrInvalidRecord},
		{name: "unknown execution stage", input: validHeader + "2025;000042;000007;transferencia;2025-02-01;Org;100,00\n", want: sc_candidates.ErrInvalidRecord},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := sc_candidates.StreamCSV(context.Background(), contract, strings.NewReader(test.input), baseOptions, func(sc_candidates.Record) error { return nil })
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
		})
	}
	ambiguousDateOptions := options(2025)
	ambiguousDateOptions.DateLayouts = []string{"02/01/2006", "01/02/2006"}
	ambiguousDate := validHeader + "2025;000042;000007;empenho;03/04/2025;Org;100,00\n"
	if _, err := sc_candidates.StreamCSV(context.Background(), contract, strings.NewReader(ambiguousDate), ambiguousDateOptions, func(sc_candidates.Record) error { return nil }); !errors.Is(err, sc_candidates.ErrInvalidRecord) {
		t.Fatalf("ambiguous date error = %v, want %v", err, sc_candidates.ErrInvalidRecord)
	}
}

func TestSC01OrphansUseExactInstrumentCodes(t *testing.T) {
	parents := []sc_candidates.Record{{Exercise: 2024, DatasetID: "transferencias_instrumentos", ExternalKey: "2024:001", SourceFields: map[string]string{"instrument_code": "2024TE001"}}}
	children := []sc_candidates.Record{
		{Exercise: 2024, DatasetID: "repasses_eventos", ExternalKey: "2024:2024TE001:E1", SourceFields: map[string]string{"instrument_code": "2024TE001"}},
		{Exercise: 2024, DatasetID: "repasses_eventos", ExternalKey: "2024:2024TE002:E2", SourceFields: map[string]string{"instrument_code": "2024TE002"}},
		{Exercise: 2023, DatasetID: "repasses_eventos", ExternalKey: "2023:2024TE001:E0", SourceFields: map[string]string{"instrument_code": "2024TE001"}},
	}
	orphans := sc_candidates.FindOrphans(children, parents, "instrument_code", "instrument_code")
	if len(orphans) != 2 || orphans[0].UnresolvedKey != "2024TE001" || orphans[0].ExternalKey != "2023:2024TE001:E0" ||
		orphans[1].UnresolvedKey != "2024TE002" || orphans[1].ExternalKey != "2024:2024TE002:E2" {
		t.Fatalf("orphan report = %#v", orphans)
	}
}

func TestSCAdaptersEnforceColumnLimitBeforeParsingRecords(t *testing.T) {
	fields := make([]string, sc_candidates.MaximumColumns)
	types := make(map[string]string, sc_candidates.MaximumColumns)
	values := make([]string, sc_candidates.MaximumColumns)
	for index := range fields {
		fields[index] = fmt.Sprintf("field%04d", index)
		types[fields[index]] = "string"
		values[index] = "x"
	}
	contract := sc_candidates.Contract{
		SourceID: "SC-01", DatasetID: "test", CandidateEntityType: "test", LayoutVersion: "candidate-v1",
		CandidateFields: fields, CandidateTypes: types, KeyFields: []string{fields[0]},
	}
	validCSV := strings.Join(fields, ";") + "\n" + strings.Join(values, ";") + "\n"
	if summary, err := sc_candidates.StreamCSV(context.Background(), contract, strings.NewReader(validCSV), options(2026), func(sc_candidates.Record) error { return nil }); err != nil || summary.Rows != 1 {
		t.Fatalf("maximum supported column count summary=%#v error=%v", summary, err)
	}
	tooManyValues := append(append([]string(nil), values...), "x")
	emitted := 0
	if _, err := sc_candidates.StreamCSV(context.Background(), contract,
		strings.NewReader(strings.Join(fields, ";")+"\n"+strings.Join(tooManyValues, ";")+"\n"), options(2026), func(sc_candidates.Record) error {
			emitted++
			return nil
		}); !errors.Is(err, sc_candidates.ErrInvalidInput) || emitted != 0 {
		t.Fatalf("row column overflow error=%v emitted=%d", err, emitted)
	}
	tooManyFields := append(append([]string(nil), fields...), "extra")
	maliciousCSV := strings.Join(tooManyFields, ";") + "\n" + strings.Join(append(values, "x"), ";") + "\n"
	emitted = 0
	if _, err := sc_candidates.StreamCSV(context.Background(), contract, strings.NewReader(maliciousCSV), options(2026), func(sc_candidates.Record) error {
		emitted++
		return nil
	}); !errors.Is(err, sc_candidates.ErrInvalidInput) || emitted != 0 {
		t.Fatalf("column overflow error=%v emitted=%d", err, emitted)
	}
}

func TestSCAdaptersBoundRowsAndRejectInvalidUTF8(t *testing.T) {
	contract, _ := sc_transferencias.ContractFor("transferencias_instrumentos")
	one := "exercise;instrument_code;instrument_type;beneficiary_label;beneficiary_municipality_code;object_description;ordinance_number;planned_amount_brl;transferred_amount_brl;status\n2026;001;tipo;Org;4207304;Objeto;1;10,00;0,00;ativo\n"
	limited := options(2026)
	limited.MaxRecords = 1
	if _, err := sc_candidates.StreamCSV(context.Background(), contract, strings.NewReader(one+strings.TrimPrefix(one, "exercise;instrument_code;instrument_type;beneficiary_label;beneficiary_municipality_code;object_description;ordinance_number;planned_amount_brl;transferred_amount_brl;status\n")), limited, func(sc_candidates.Record) error { return nil }); !errors.Is(err, sc_candidates.ErrInvalidInput) {
		t.Fatalf("record limit error = %v", err)
	}
	invalidUTF8 := append([]byte("exercise;instrument_code;instrument_type;beneficiary_label;beneficiary_municipality_code;object_description;ordinance_number;planned_amount_brl;transferred_amount_brl;status\n2026;001;tipo;"), 0xff)
	if _, err := sc_candidates.StreamCSV(context.Background(), contract, strings.NewReader(string(invalidUTF8)), options(2026), func(sc_candidates.Record) error { return nil }); !errors.Is(err, sc_candidates.ErrInvalidInput) {
		t.Fatalf("invalid UTF-8 error = %v", err)
	}
	longRecord := "2026;001;tipo;" + strings.Repeat("x", sc_candidates.MaximumRowBytes) + ";4207304;Objeto;1;10,00;0,00;ativo\n"
	emitted := 0
	if _, err := sc_candidates.StreamCSV(context.Background(), contract, strings.NewReader("exercise;instrument_code;instrument_type;beneficiary_label;beneficiary_municipality_code;object_description;ordinance_number;planned_amount_brl;transferred_amount_brl;status\n"+longRecord), options(2026), func(sc_candidates.Record) error {
		emitted++
		return nil
	}); !errors.Is(err, sc_candidates.ErrInvalidInput) || emitted != 0 {
		t.Fatalf("oversized row error = %v, emitted=%d", err, emitted)
	}
	smallInput := options(2026)
	smallInput.MaxBytes = 16
	if _, err := sc_candidates.StreamCSV(context.Background(), contract, strings.NewReader(one), smallInput, func(sc_candidates.Record) error { return nil }); !errors.Is(err, sc_candidates.ErrTooLarge) {
		t.Fatalf("oversized input error = %v, want %v", err, sc_candidates.ErrTooLarge)
	}
}

func TestSCAdaptersRequireExplicitCaptureTimestamp(t *testing.T) {
	contract, _ := sc_transferencias.ContractFor("transferencias_instrumentos")
	input := "exercise;instrument_code;instrument_type;beneficiary_label;beneficiary_municipality_code;object_description;ordinance_number;planned_amount_brl;transferred_amount_brl;status\n" +
		"2026;001;tipo;Org;4207304;Objeto;1;10,00;0,00;ativo\n"
	withoutSnapshot := options(2026)
	withoutSnapshot.ObservedAt = time.Time{}
	if _, err := sc_candidates.StreamCSV(context.Background(), contract, strings.NewReader(input), withoutSnapshot, func(sc_candidates.Record) error { return nil }); !errors.Is(err, sc_candidates.ErrInvalidInput) {
		t.Fatalf("missing explicit capture timestamp error = %v", err)
	}
}

func TestContractForReturnsIndependentCopies(t *testing.T) {
	contract, ok := sc_transferencias.ContractFor("repasses_eventos")
	if !ok {
		t.Fatal("SC-01 event contract not found")
	}
	contract.KeyFields[0] = "mutated"
	contract.CandidateFields[0] = "mutated"
	contract.CandidateTypes["instrument_code"] = "number"
	contract.RelationshipFields[0] = "mutated"
	second, _ := sc_transferencias.ContractFor("repasses_eventos")
	if second.KeyFields[0] != "instrument_code" || second.CandidateFields[0] != "instrument_code" ||
		second.CandidateTypes["instrument_code"] != "string" || second.RelationshipFields[0] != "instrument_code" {
		t.Fatalf("contract storage was mutated: %#v", second)
	}
}

func options(exercise int) sc_candidates.Options {
	return sc_candidates.Options{
		Exercise: exercise, LayoutVersion: sc_transferencias.CandidateLayoutV1,
		Encoding: "utf-8", Delimiter: ';', DecimalSeparator: ',', ThousandsSeparator: '.',
		DateLayouts: []string{"2006-01-02"}, ObservedAt: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
	}
}
