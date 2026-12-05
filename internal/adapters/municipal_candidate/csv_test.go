package municipal_candidate_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/municipal_candidate"
)

func TestStreamCSVPreservesScopeProvenanceAndExactDecimal(t *testing.T) {
	contract := sampleContract()
	options := sampleOptions()
	var records []municipal_candidate.Record
	summary, err := municipal_candidate.StreamCSV(context.Background(), contract, strings.NewReader(
		"municipality_ibge_code;exercise;event_date;amount_brl\n4207304;2025;2025-06-30;1.234,50\n"), options,
		func(record municipal_candidate.Record) error { records = append(records, record); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || summary.Rows != 1 || records[0].MunicipalityCode != "4207304" ||
		len(records[0].SourceArtifactSHA256) != 64 || records[0].SourceArtifactSHA256 != summary.SourceArtifactSHA256 ||
		records[0].NormalizedAmounts["amount_brl"] != "1234.50" || records[0].ReferenceDates["event_date"] != "2025-06-30" ||
		records[0].Fields["amount_brl"] != "1.234,50" || records[0].Fields["municipality_ibge_code"] != "4207304" ||
		records[0].ObservedAt != options.ObservedAt || records[0].SchemaFingerprint == "" ||
		records[0].SourceSchemaVerified || records[0].Complete || records[0].Completeness != "unknown" ||
		records[0].Provenance.Filters["exercise"] != "2025" || summary.SourceSchemaVerified || summary.Complete {
		t.Fatalf("candidate record lost source scope, exact money, date or provenance: record=%#v summary=%#v", records, summary)
	}
}

func TestStreamCSVRejectsMunicipalityMismatchAndDoesNotEmitPartialBatch(t *testing.T) {
	content := "municipality_ibge_code;exercise;event_date;amount_brl\n" +
		"4207304;2025;2025-06-30;10,00\n" + "4210001;2025;2025-07-01;20,00\n"
	var emitted int
	_, err := municipal_candidate.StreamCSV(context.Background(), sampleContract(), strings.NewReader(content), sampleOptions(), func(municipal_candidate.Record) error {
		emitted++
		return nil
	})
	if !errors.Is(err, municipal_candidate.ErrInvalidRecord) || emitted != 0 {
		t.Fatalf("mixed municipality batch emitted=%d, error=%v", emitted, err)
	}
}

func TestStreamCSVRejectsAmbiguousDateAndDuplicateKeys(t *testing.T) {
	options := sampleOptions()
	options.DateLayouts = []string{"02/01/2006", "01/02/2006"}
	ambiguous := "municipality_ibge_code;exercise;event_date;amount_brl\n4207304;2025;03/04/2025;10,00\n"
	if _, err := municipal_candidate.StreamCSV(context.Background(), sampleContract(), strings.NewReader(ambiguous), options, func(municipal_candidate.Record) error { return nil }); !errors.Is(err, municipal_candidate.ErrInvalidRecord) {
		t.Fatalf("ambiguous date error=%v", err)
	}
	options = sampleOptions()
	duplicate := "municipality_ibge_code;exercise;event_date;amount_brl\n" +
		"4207304;2025;2025-06-30;10,00\n4207304;2025;2025-06-30;10,00\n"
	var emitted int
	if _, err := municipal_candidate.StreamCSV(context.Background(), sampleContract(), strings.NewReader(duplicate), options, func(municipal_candidate.Record) error {
		emitted++
		return nil
	}); !errors.Is(err, municipal_candidate.ErrDuplicateKey) || emitted != 0 {
		t.Fatalf("duplicate key emitted=%d, error=%v", emitted, err)
	}
	options.DateLayouts = []string{"2006-01-02", "02/01/2006"}
	duplicate = "municipality_ibge_code;exercise;event_date;amount_brl\n" +
		"4207304;2025;2025-06-30;10,00\n4207304;2025;30/06/2025;10,00\n"
	emitted = 0
	if _, err := municipal_candidate.StreamCSV(context.Background(), sampleContract(), strings.NewReader(duplicate), options, func(municipal_candidate.Record) error {
		emitted++
		return nil
	}); !errors.Is(err, municipal_candidate.ErrDuplicateKey) || emitted != 0 {
		t.Fatalf("duplicate with equivalent date layouts emitted=%d, error=%v", emitted, err)
	}
}

func TestExternalKeyUsesCanonicalReferenceDate(t *testing.T) {
	options := sampleOptions()
	options.DateLayouts = []string{"2006-01-02", "02/01/2006"}
	readKey := func(date string) string {
		t.Helper()
		content := "municipality_ibge_code;exercise;event_date;amount_brl\n4207304;2025;" + date + ";10,00\n"
		var key string
		_, err := municipal_candidate.StreamCSV(context.Background(), sampleContract(), strings.NewReader(content), options, func(record municipal_candidate.Record) error {
			key = record.ExternalKey
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	if iso, localized := readKey("2025-06-30"), readKey("30/06/2025"); iso != localized {
		t.Fatalf("equivalent dates produced different keys: %q != %q", iso, localized)
	}
}

func TestStreamCSVRejectsSchemaDriftInvalidUTF8AndOversizedInput(t *testing.T) {
	wrongHeader := "municipality_ibge_code;exercise;date;amount_brl\n4207304;2025;2025-06-30;10,00\n"
	if _, err := municipal_candidate.StreamCSV(context.Background(), sampleContract(), strings.NewReader(wrongHeader), sampleOptions(), func(municipal_candidate.Record) error { return nil }); !errors.Is(err, municipal_candidate.ErrSchemaDrift) {
		t.Fatalf("schema drift error=%v", err)
	}
	invalidUTF8 := string([]byte("municipality_ibge_code;exercise;event_date;amount_brl\n4207304;2025;2025-06-30;10,00\n\xff"))
	if _, err := municipal_candidate.StreamCSV(context.Background(), sampleContract(), strings.NewReader(invalidUTF8), sampleOptions(), func(municipal_candidate.Record) error { return nil }); !errors.Is(err, municipal_candidate.ErrInvalidInput) {
		t.Fatalf("invalid UTF-8 error=%v", err)
	}
	if _, err := municipal_candidate.StreamCSV(context.Background(), sampleContract(), strings.NewReader(strings.Repeat("x", municipal_candidate.MaxInputBytes+1)), sampleOptions(), func(municipal_candidate.Record) error { return nil }); !errors.Is(err, municipal_candidate.ErrTooLarge) {
		t.Fatalf("input size limit error=%v", err)
	}
}

func sampleContract() municipal_candidate.Contract {
	return municipal_candidate.Contract{
		SourceID: "MUN-01", DatasetID: "synthetic", CandidateType: "synthetic_candidate",
		LayoutVersion: municipal_candidate.CandidateLayoutV1,
		Fields: []municipal_candidate.Field{
			{Name: "municipality_ibge_code", Kind: "municipality", Required: true},
			{Name: "exercise", Kind: "integer", Required: true},
			{Name: "event_date", Kind: "date", Required: true},
			{Name: "amount_brl", Kind: "decimal", Required: true},
		},
		KeyFields: []string{"exercise", "event_date"}, DateFields: []string{"event_date"}, MoneyFields: []string{"amount_brl"},
	}
}

func sampleOptions() municipal_candidate.Options {
	return municipal_candidate.Options{
		LayoutVersion: municipal_candidate.CandidateLayoutV1, Encoding: "utf-8", Delimiter: ';', HeaderRow: 1,
		DecimalSeparator: ',', ThousandsSeparator: '.', DateLayouts: []string{"2006-01-02"},
		ExpectedMunicipalityCode: "4207304", ObservedAt: time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC),
		Provenance: municipal_candidate.Provenance{
			SourceURL: "https://imbituba.atende.net/transparencia/", ExportedAt: time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC),
			Filters: map[string]string{"exercise": "2025"},
		},
	}
}
