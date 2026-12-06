package sc_evidence_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_evidence"
)

func TestCandidateParserRejectsAmbiguousDatesAndInvalidUTF8(t *testing.T) {
	contract := sc_evidence.Contract{
		SourceID: "SC-03", DatasetID: "synthetic", CandidateType: "synthetic_candidate",
		LayoutVersion: sc_evidence.CandidateLayoutV1,
		Fields:        []sc_evidence.Field{{Name: "record_id", Kind: "string", Required: true}, {Name: "reference_date", Kind: "date", Required: true}},
		KeyFields:     []string{"record_id"}, DateFields: []string{"reference_date"},
	}
	options := candidateOptions()
	options.DateLayouts = []string{"02/01/2006", "01/02/2006"}
	ambiguous := "record_id;reference_date\n001;03/04/2025\n"
	if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader(ambiguous), options, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidRecord) {
		t.Fatalf("ambiguous date error = %v", err)
	}
	invalidUTF8 := string([]byte("record_id;reference_date\n001;2025-04-03\n\xff"))
	options.DateLayouts = []string{"2006-01-02"}
	if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader(invalidUTF8), options, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("invalid UTF-8 error = %v", err)
	}
}

func TestCandidateParserBoundsInputAndRecords(t *testing.T) {
	contract := sc_evidence.Contract{
		SourceID: "SC-03", DatasetID: "synthetic", CandidateType: "synthetic_candidate",
		LayoutVersion: sc_evidence.CandidateLayoutV1,
		Fields:        []sc_evidence.Field{{Name: "record_id", Kind: "string", Required: true}}, KeyFields: []string{"record_id"},
	}
	options := candidateOptions()
	if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader(strings.Repeat("x", int(sc_evidence.MaxInputBytes)+1)), options, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrTooLarge) {
		t.Fatalf("input byte limit error = %v", err)
	}
	longValue := strings.Repeat("x", sc_evidence.MaxRecordBytes+1)
	input := "record_id\n" + longValue + "\n"
	if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader(input), options, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("record byte limit error = %v", err)
	}
}

func TestCandidateParserPreservesProvenanceAndExactDecimal(t *testing.T) {
	contract := sc_evidence.Contract{
		SourceID: "SC-03", DatasetID: "synthetic", CandidateType: "synthetic_candidate",
		LayoutVersion: sc_evidence.CandidateLayoutV1,
		Fields:        []sc_evidence.Field{{Name: "record_id", Kind: "string", Required: true}, {Name: "amount_brl", Kind: "decimal", Required: true}},
		KeyFields:     []string{"record_id"}, MoneyFields: []string{"amount_brl"},
	}
	options := candidateOptions()
	var record sc_evidence.Record
	summary, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader("record_id;amount_brl\n00001;1.234,50\n"), options, func(got sc_evidence.Record) error {
		record = got
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if record.Fields["record_id"] != "00001" || record.NormalizedAmounts["amount_brl"] != "1234.50" ||
		record.Provenance.Filters["exercise"] != "2025" || summary.Provenance.SourceURL != options.Provenance.SourceURL ||
		record.SchemaFingerprint == "" || summary.SourceSchemaVerified || summary.Complete {
		t.Fatalf("candidate provenance or exact money changed: record=%#v summary=%#v", record, summary)
	}
}

func TestCandidateParserRejectsCredentialedOrFragmentDocumentURLs(t *testing.T) {
	contract := sc_evidence.Contract{
		SourceID: "SC-04", DatasetID: "synthetic", CandidateType: "document_evidence_candidate",
		LayoutVersion: sc_evidence.CandidateLayoutV1,
		Fields:        []sc_evidence.Field{{Name: "document_url", Kind: "url", Required: true}},
		KeyFields:     []string{"document_url"},
	}
	for _, documentURL := range []string{
		"https://user:secret@example.gov/ato.pdf",
		"https://example.gov/ato.pdf#access-token",
		"https://example.gov/ato.pdf?access_token=synthetic",
		"https://example.gov/ato.pdf?X-Amz-Signature=synthetic",
		"https://example.gov/ato.pdf?session=synthetic",
		"https://example.gov/ato.pdf?sessionid=synthetic",
		"https://example.gov/ato.pdf?sid=synthetic",
		"https://example.gov/ato.pdf?access_key=synthetic",
		"https://example.gov/ato.pdf?bearer=synthetic",
		"https://example.gov/ato.pdf?jwt=synthetic",
		"https://example.gov/ato.pdf?chave=synthetic",
		"https://example.gov/ato.pdf?chave-api-dados=synthetic",
		"https://example.gov/ato.pdf?oauth=synthetic",
		"https://example.gov/ato.pdf?PHPSESSID=synthetic",
		"https://example.gov/ato.pdf?subscription_key=synthetic",
		"https://example.gov/ato.pdf?client_key=synthetic",
		"https://example.gov/ato.pdf?consumer_key=synthetic",
		"https://example.gov/ato.pdf?app_key=synthetic",
		"https://example.gov/ato.pdf?signing_key=synthetic",
		"https://example.gov/ato.pdf?passphrase=synthetic",
		"https://example.gov/ato.pdf?%20api_key%20=synthetic",
		"https://example.gov/ato.pdf?code=synthetic",
	} {
		t.Run(documentURL, func(t *testing.T) {
			input := "document_url\n" + documentURL + "\n"
			if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader(input), candidateOptions(), func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidRecord) {
				t.Fatalf("unsafe document URL error = %v", err)
			}
		})
	}

	options := candidateOptions()
	options.Provenance.DocumentURL = "https://example.gov/ato.pdf#fragment"
	if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader("document_url\nhttps://example.gov/ato.pdf\n"), options, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("document provenance fragment error = %v", err)
	}
	options = candidateOptions()
	options.Provenance.SourceURL = "https://example.gov/export.csv?api_key=synthetic"
	if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader("document_url\nhttps://example.gov/ato.pdf\n"), options, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("credentialed source provenance query error = %v", err)
	}
	options = candidateOptions()
	options.Provenance.DocumentURL = "https://example.gov/ato.pdf?X-Amz-Credential=synthetic"
	if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader("document_url\nhttps://example.gov/ato.pdf\n"), options, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("credentialed document provenance query error = %v", err)
	}
	options = candidateOptions()
	options.Provenance.DocumentURL = "https://example.gov/ato.pdf?auth_code=synthetic"
	if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader("document_url\nhttps://example.gov/ato.pdf\n"), options, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("auth code document provenance query error = %v", err)
	}
	for _, filterKey := range []string{"oauth_code", "code", "key", "sig", "auth", "client_auth", "signature", "session", "sessionid", "sid", "PHPSESSID", "access_key", "bearer", "jwt", "chave", "chave-api-dados", "oauth", "subscription_key", "client_key", "consumer_key", "app_key", "signing_key", "passphrase", " api_key "} {
		options = candidateOptions()
		options.Provenance.Filters = map[string]string{filterKey: "synthetic"}
		if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader("document_url\nhttps://example.gov/ato.pdf\n"), options, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidInput) {
			t.Errorf("credential-shaped filter key %q error = %v", filterKey, err)
		}
	}
}

func TestPotentialOverlapNamespacesAndAmbiguityAreDeterministic(t *testing.T) {
	candidates := []sc_evidence.Record{{
		SourceID: "SC-05", ExternalKey: "candidate-1",
		Fields: map[string]string{"exercise": "2025", "amendment_code": "SHARED-001", "instrument_code": "SHARED-001"},
	}}
	primary := []sc_evidence.PrimaryReference{
		{SourceID: "SC-03", Exercise: "2025", AmendmentCode: "SHARED-001"},
		{SourceID: "SC-02", Exercise: "2025", AmendmentCode: "SHARED-001"},
		{SourceID: "SC-01", InstrumentCode: "SHARED-001"},
	}
	first := sc_evidence.FindPotentialPrimaryOverlaps(candidates, primary)
	second := sc_evidence.FindPotentialPrimaryOverlaps(candidates, []sc_evidence.PrimaryReference{primary[2], primary[1], primary[0]})
	if !reflect.DeepEqual(first, second) || len(first) != 3 {
		t.Fatalf("overlap results must preserve all namespace matches independent of input order: first=%#v second=%#v", first, second)
	}
	seen := map[string]struct{}{}
	for _, overlap := range first {
		if !overlap.Ambiguous || overlap.PrimaryMatchCount != 3 || overlap.Disposition != "REVIEW_AMBIGUOUS_PRIMARY_MATCH_NO_AUTOMATIC_DEDUP" {
			t.Fatalf("ambiguous primary matches must be explicit: %#v", overlap)
		}
		seen[overlap.MatchType+":"+overlap.PrimarySource] = struct{}{}
	}
	for _, key := range []string{"amendment_code:SC-02", "amendment_code:SC-03", "instrument_code:SC-01"} {
		if _, ok := seen[key]; !ok {
			t.Fatalf("missing namespaced overlap %q in %#v", key, seen)
		}
	}
	caseMismatch := []sc_evidence.Record{{
		SourceID: "SC-05", ExternalKey: "candidate-case", Fields: map[string]string{"exercise": "2025", "amendment_code": "shared-001"},
	}}
	if overlaps := sc_evidence.FindPotentialPrimaryOverlaps(caseMismatch, primary); len(overlaps) != 0 {
		t.Fatalf("source identifiers must not be case-folded into a false match: %#v", overlaps)
	}
}

func candidateOptions() sc_evidence.Options {
	return sc_evidence.Options{
		LayoutVersion: sc_evidence.CandidateLayoutV1, Encoding: "utf-8", Delimiter: ';', HeaderRow: 1,
		DecimalSeparator: ',', ThousandsSeparator: '.', DateLayouts: []string{"2006-01-02"},
		ObservedAt: time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC),
		Provenance: sc_evidence.Provenance{
			SourceURL: "https://source.example.invalid/export", ExportedAt: time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC),
			Filters: map[string]string{"exercise": "2025", "municipality": "4207304"},
		},
	}
}
