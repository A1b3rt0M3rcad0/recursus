package doe_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/doe"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_evidence"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/filesystem"
)

func TestActMetadataKeepsReferenceDateAndNeverAttributesValue(t *testing.T) {
	store, persist := manualPDFStore(t)
	options := sc_evidence.Options{
		LayoutVersion: sc_evidence.CandidateLayoutV1, Encoding: "utf-8", Delimiter: ';', HeaderRow: 1,
		DecimalSeparator: ',', ThousandsSeparator: '.', DateLayouts: []string{"2006-01-02"},
		ObservedAt: time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC),
		Provenance: sc_evidence.Provenance{
			SourceURL: "https://portal.doe.sea.sc.gov.br/", ExportedAt: time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC),
			Filters: map[string]string{"publication_date_from": "2025-01-01", "edition": "Edição sintética"},
		},
	}
	pdf := "%PDF-1.4\n% Synthetic PDF\n%%EOF"
	evidence, err := doe.InspectManualPDF(context.Background(), doe.ManualPDFInput{
		SourceURL: "https://portal.doe.sea.sc.gov.br/", DocumentURL: "https://portal.doe.sea.sc.gov.br/documento/sintetico.pdf",
		Edition: "SYN-ED-001", PageNumber: "17", CapturedAt: options.ObservedAt,
		Content: strings.NewReader(pdf), PersistArtifact: persist,
	})
	if err != nil {
		t.Fatal(err)
	}
	bindings, err := doe.PDFHashBindings([]doe.PDFEvidence{evidence})
	if err != nil {
		t.Fatal(err)
	}
	content := "act_id;act_type;instrument_code;publication_date;edition;page_number;document_url;pdf_sha256;value_attribution_status\n" +
		";portaria;2025TE000001;2025-04-12;SYN-ED-001;17;https://portal.doe.sea.sc.gov.br/documento/sintetico.pdf;" + evidence.OriginalPDFSHA256 + ";UNATTRIBUTED\n"
	var record sc_evidence.Record
	summary, err := doe.ImportCSV(context.Background(), "atos_portarias", options, strings.NewReader(content), bindings, func(got sc_evidence.Record) error {
		record = got
		return nil
	})
	if err != nil || summary.Rows != 1 || summary.SourceSchemaVerified || summary.Provenance.Filters["edition"] != "Edição sintética" {
		t.Fatalf("DOE metadata import = %#v, error = %v", summary, err)
	}
	if record.ExternalKey == "" || record.ValueAttribution != "UNATTRIBUTED" || record.Fields["instrument_code"] != "2025TE000001" ||
		record.ReferenceDates["publication_date"] != "2025-04-12" || record.ObservedAt != options.ObservedAt ||
		record.Fields["document_url"] != "https://portal.doe.sea.sc.gov.br/documento/sintetico.pdf" {
		t.Fatalf("act reference metadata or capture time changed: %#v", record)
	}
	wrongHash := strings.Replace(content, evidence.OriginalPDFSHA256, strings.Repeat("b", 64), 1)
	if _, err := doe.ImportCSV(context.Background(), "atos_portarias", options, strings.NewReader(wrongHash), bindings, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidRecord) {
		t.Fatalf("unbound PDF hash error = %v", err)
	}
	if _, err := doe.ImportCSV(context.Background(), "atos_portarias", options, strings.NewReader(content), []doe.PDFHashBinding{{}}, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("forged zero-value PDF binding error = %v", err)
	}
	forgedEvidence := doe.PDFEvidence{
		SourceID: doe.SourceID, DatasetID: "atos_portarias", DocumentURL: "https://portal.doe.sea.sc.gov.br/documento/sintetico.pdf",
		Edition: "SYN-ED-001", PageNumber: "17", OriginalPDFSHA256: evidence.OriginalPDFSHA256,
		OriginalPDFBytes: evidence.OriginalPDFBytes,
	}
	if _, err := doe.PDFHashBindings([]doe.PDFEvidence{forgedEvidence}); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("manually constructed PDF metadata cannot create a verified binding: %v", err)
	}
	contract, _ := doe.ContractFor("atos_portarias")
	if _, err := sc_evidence.StreamCSV(context.Background(), contract, strings.NewReader(content), options, func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("generic CSV parser must not bypass DOE document evidence: %v", err)
	}
	original, err := store.Open(context.Background(), evidence.OriginalPDFArtifactKey())
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	storedPDF, err := io.ReadAll(original)
	if err != nil || string(storedPDF) != pdf {
		t.Fatalf("stored original PDF = %q, error = %v", storedPDF, err)
	}
}

func TestDOEExternalKeyNormalizesSHA256Case(t *testing.T) {
	_, persist := manualPDFStore(t)
	pdf := "%PDF-1.4\n% Synthetic PDF\n%%EOF"
	evidence, err := doe.InspectManualPDF(context.Background(), doe.ManualPDFInput{
		SourceURL: "https://portal.doe.sea.sc.gov.br/", DocumentURL: "https://portal.doe.sea.sc.gov.br/documento/sintetico.pdf",
		Edition: "SYN-ED-001", PageNumber: "17", CapturedAt: time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC),
		Content: strings.NewReader(pdf), PersistArtifact: persist,
	})
	if err != nil {
		t.Fatal(err)
	}
	bindings, err := doe.PDFHashBindings([]doe.PDFEvidence{evidence})
	if err != nil {
		t.Fatal(err)
	}
	options := sc_evidence.Options{
		LayoutVersion: sc_evidence.CandidateLayoutV1, Encoding: "utf-8", Delimiter: ';', HeaderRow: 1,
		DecimalSeparator: ',', ThousandsSeparator: '.', DateLayouts: []string{"2006-01-02"},
		ObservedAt: time.Date(2026, 12, 5, 16, 5, 0, 0, time.UTC),
		Provenance: sc_evidence.Provenance{SourceURL: "https://portal.doe.sea.sc.gov.br/", ExportedAt: time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC), Filters: map[string]string{}},
	}
	url := evidence.DocumentURL
	fields := []string{"", "portaria", "", "2025-04-12", evidence.Edition, evidence.PageNumber, url, evidence.OriginalPDFSHA256, "UNATTRIBUTED"}
	upperFields := append([]string(nil), fields...)
	upperFields[7] = strings.ToUpper(upperFields[7])
	content := "act_id;act_type;instrument_code;publication_date;edition;page_number;document_url;pdf_sha256;value_attribution_status\n" +
		strings.Join(fields, ";") + "\n" + strings.Join(upperFields, ";") + "\n"
	var records []sc_evidence.Record
	if _, err := doe.ImportCSV(context.Background(), "atos_portarias", options, strings.NewReader(content), bindings, func(got sc_evidence.Record) error {
		records = append(records, got)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].ExternalKey != records[1].ExternalKey || records[1].Fields["pdf_sha256"] != strings.ToUpper(evidence.OriginalPDFSHA256) {
		t.Fatalf("hash casing must not change fallback identity while source value remains preserved: %#v", records)
	}
}

func TestManualPDFEvidenceHashesOriginalAndUnverifiedText(t *testing.T) {
	pdf := "%PDF-1.4\n% Synthetic textual PDF; no official content\n1 0 obj << /Type /Catalog >> endobj\n%%EOF"
	text := "PORTARIA SINTÉTICA Nº 1 — valor não atribuído."
	capturedAt := time.Date(2026, 12, 5, 16, 5, 0, 0, time.UTC)
	store, persist := manualPDFStore(t)
	evidence, err := doe.InspectManualPDF(context.Background(), doe.ManualPDFInput{
		SourceURL: "https://portal.doe.sea.sc.gov.br/", DocumentURL: "https://portal.doe.sea.sc.gov.br/synthetic/1.pdf",
		Edition: "SYN-ED-001", PageNumber: "1", CapturedAt: capturedAt,
		Content: strings.NewReader(pdf), ReviewedText: text, ExtractionMethod: "manual_transcription", PersistArtifact: persist,
	})
	if err != nil {
		t.Fatal(err)
	}
	pdfDigest := sha256.Sum256([]byte(pdf))
	textDigest := sha256.Sum256([]byte(text))
	if evidence.OriginalPDFSHA256 != hex.EncodeToString(pdfDigest[:]) || evidence.ReviewedTextSHA256 != hex.EncodeToString(textDigest[:]) ||
		evidence.OriginalPDFBytes != int64(len(pdf)) || evidence.ExtractionStatus != "MANUAL_TRANSCRIPTION_UNVERIFIED" ||
		evidence.AutomatedExtractionValidated || evidence.ValueAttributionStatus != "UNATTRIBUTED" || !evidence.CapturedAt.Equal(capturedAt) {
		t.Fatalf("PDF evidence overstated extraction or lost source metadata: %#v", evidence)
	}
	storedTranscript, err := store.Open(context.Background(), evidence.ReviewedTextArtifactKey())
	if err != nil {
		t.Fatal(err)
	}
	defer storedTranscript.Close()
	transcript, err := io.ReadAll(storedTranscript)
	if err != nil || string(transcript) != text {
		t.Fatalf("stored manual transcription = %q, error = %v", transcript, err)
	}
	if _, err := doe.InspectManualPDF(context.Background(), doe.ManualPDFInput{
		SourceURL: "https://portal.doe.sea.sc.gov.br/", DocumentURL: "https://portal.doe.sea.sc.gov.br/synthetic/1.pdf",
		Edition: "SYN-ED-001", PageNumber: "1", CapturedAt: capturedAt, Content: strings.NewReader("not a PDF"), PersistArtifact: persist,
	}); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("non-PDF upload error = %v", err)
	}
	unavailableText, err := doe.InspectManualPDF(context.Background(), doe.ManualPDFInput{
		SourceURL: "https://portal.doe.sea.sc.gov.br/", DocumentURL: "https://portal.doe.sea.sc.gov.br/synthetic/1.pdf",
		Edition: "SYN-ED-001", PageNumber: "1", CapturedAt: capturedAt, Content: strings.NewReader(pdf), PersistArtifact: persist,
	})
	if err != nil || unavailableText.ExtractionStatus != "TEXT_UNAVAILABLE" || unavailableText.AutomatedExtractionValidated {
		t.Fatalf("PDF without reviewed text must remain unavailable: evidence=%#v error=%v", unavailableText, err)
	}
	conflictingEvidence, err := doe.InspectManualPDF(context.Background(), doe.ManualPDFInput{
		SourceURL: evidence.SourceURL, DocumentURL: evidence.DocumentURL, Edition: evidence.Edition, PageNumber: evidence.PageNumber,
		CapturedAt: capturedAt, Content: strings.NewReader("%PDF-1.4\n% different bytes\n%%EOF"), PersistArtifact: persist,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doe.PDFHashBindings([]doe.PDFEvidence{evidence, conflictingEvidence}); !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("conflicting PDF hash binding error = %v", err)
	}
}

func TestManualPDFTextRequiresExplicitManualMethod(t *testing.T) {
	_, err := doe.InspectManualPDF(context.Background(), doe.ManualPDFInput{
		SourceURL: "https://portal.doe.sea.sc.gov.br/", DocumentURL: "https://portal.doe.sea.sc.gov.br/synthetic/1.pdf",
		Edition: "SYN-ED-001", PageNumber: "1", CapturedAt: time.Now().UTC(), Content: strings.NewReader("%PDF-1.4\n%%EOF"),
		ReviewedText: "text without review method", PersistArtifact: func(context.Context, string, io.Reader) (doe.StoredArtifact, error) {
			return doe.StoredArtifact{}, nil
		},
	})
	if !errors.Is(err, sc_evidence.ErrInvalidInput) {
		t.Fatalf("text without explicit manual method error = %v", err)
	}
}

func TestManualPDFRejectsCredentialedQueryURLs(t *testing.T) {
	capturedAt := time.Date(2026, 12, 5, 16, 5, 0, 0, time.UTC)
	for _, documentURL := range []string{
		"https://portal.doe.sea.sc.gov.br/ato.pdf?access_token=synthetic",
		"https://portal.doe.sea.sc.gov.br/ato.pdf?X-Amz-Signature=synthetic",
	} {
		_, err := doe.InspectManualPDF(context.Background(), doe.ManualPDFInput{
			SourceURL: "https://portal.doe.sea.sc.gov.br/", DocumentURL: documentURL,
			Edition: "SYN-ED-001", PageNumber: "1", CapturedAt: capturedAt,
			Content: strings.NewReader("%PDF-1.4\n%%EOF"), PersistArtifact: func(context.Context, string, io.Reader) (doe.StoredArtifact, error) {
				return doe.StoredArtifact{}, nil
			},
		})
		if !errors.Is(err, sc_evidence.ErrInvalidInput) {
			t.Errorf("credentialed PDF URL %q error = %v", documentURL, err)
		}
	}
}

func manualPDFStore(t *testing.T) (filesystem.ArtifactStore, doe.ArtifactPersister) {
	t.Helper()
	store, err := filesystem.NewArtifactStore(filepath.Join(t.TempDir(), "raw"), doe.MaxPDFBytes+doe.MaxReviewedTextBytes)
	if err != nil {
		t.Fatal(err)
	}
	persist := func(ctx context.Context, contentType string, content io.Reader) (doe.StoredArtifact, error) {
		if contentType != "application/pdf" && contentType != "text/plain; charset=utf-8" {
			return doe.StoredArtifact{}, errors.New("unexpected artifact content type")
		}
		blob, putErr := store.Put(ctx, content)
		if putErr != nil {
			return doe.StoredArtifact{}, putErr
		}
		return doe.StoredArtifact{StorageKey: blob.StorageKey, SHA256: blob.SHA256, SizeBytes: blob.SizeBytes}, nil
	}
	return store, persist
}
