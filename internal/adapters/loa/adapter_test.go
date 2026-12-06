package loa_test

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

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/loa"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/municipal_candidate"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/filesystem"
)

func TestAmendmentsSeparateProposedAuthorizedAndChangedStatusByExercise(t *testing.T) {
	content := "municipality_ibge_code;exercise;document_type;law_reference;amendment_code;author_label;object_description;beneficiary_label;amount_brl;documented_status;edition;page_number;document_url;document_hash\n" +
		"4207304;2024;lei_orcamentaria;Lei 1;000001;Autora A;Objeto A;Beneficiário A;25.000,00;proposta;ED-1;1;https://example.invalid/loa/1;sha256-claim-a\n" +
		"4207304;2025;anexo_loa;Lei 2;000001;Bancada B;Objeto B;Beneficiário B;50.000,00;aprovada_no_documento;ED-2;2;https://example.invalid/loa/2;sha256-claim-b\n" +
		"4207304;2026;ato_retificador;Lei 3;000001;Autora C;Objeto C;Beneficiário C;40.000,00;alterada_no_documento;ED-3;3;https://example.invalid/loa/3;sha256-claim-c\n"
	var candidates []loa.AmendmentCandidate
	summary, err := loa.ImportAmendmentsCSV(context.Background(), options(), strings.NewReader(content), func(candidate loa.AmendmentCandidate) error {
		candidates = append(candidates, candidate)
		return nil
	})
	if err != nil || summary.Rows != 3 || len(candidates) != 3 {
		t.Fatalf("LOA import = %#v, candidates=%#v, error=%v", summary, candidates, err)
	}
	wantStatuses := []string{"PROPOSED", "DOCUMENTED_AS_APPROVED", "DOCUMENTED_AS_CHANGED"}
	for i, candidate := range candidates {
		if candidate.StatusCandidate != wantStatuses[i] || candidate.ValueAttributionStatus != loa.ValueAttributionNone ||
			candidate.DocumentHashClaimState != loa.DocumentHashUnverified || candidate.Record.Fields["amendment_code"] != "000001" ||
			candidate.Record.Fields["author_label"] == "" || candidate.Record.Fields["object_description"] == "" ||
			candidate.Record.Fields["beneficiary_label"] == "" || candidate.Record.MunicipalityCode != "4207304" {
			t.Fatalf("LOA amendment state/document claim was promoted or source fields lost: %#v", candidate)
		}
	}
	if candidates[0].Record.ExternalKey == candidates[1].Record.ExternalKey || candidates[1].Record.ExternalKey == candidates[2].Record.ExternalKey {
		t.Fatalf("year-specific amendment candidates collided: %#v", candidates)
	}
}

func TestAmendmentRejectsUnsupportedStatusAndDoesNotEmitPartialBatch(t *testing.T) {
	header := "municipality_ibge_code;exercise;document_type;law_reference;amendment_code;author_label;object_description;beneficiary_label;amount_brl;documented_status;edition;page_number;document_url;document_hash\n"
	content := header +
		"4207304;2025;lei_orcamentaria;Lei 1;000001;Autora;Objeto;Beneficiário;25.000,00;proposta;ED-1;1;https://example.invalid/loa/1;sha256-claim-a\n" +
		"4207304;2025;lei_orcamentaria;Lei 1;000002;Autora;Objeto;Beneficiário;25.000,00;vigente_sem_documento;ED-1;2;https://example.invalid/loa/2;sha256-claim-b\n"
	var emitted int
	_, err := loa.ImportAmendmentsCSV(context.Background(), options(), strings.NewReader(content), func(loa.AmendmentCandidate) error {
		emitted++
		return nil
	})
	if !errors.Is(err, municipal_candidate.ErrInvalidRecord) || emitted != 0 {
		t.Fatalf("unsupported status emitted=%d, error=%v", emitted, err)
	}
}

func TestActsPreserveChangeHistoryWithoutReplacingSourceStatus(t *testing.T) {
	content := "municipality_ibge_code;act_id;target_amendment_code;act_type;publication_date;previous_status;new_status;edition;page_number;document_url;document_hash\n" +
		"4207304;ACT-1;000001;alteracao;2024-08-01;prevista;alterada;ED-4;4;https://example.invalid/acts/1;sha256-claim-a\n" +
		"4207304;ACT-2;000002;remanejamento;2025-10-11;aprovada;remanejada;ED-5;5;https://example.invalid/acts/2;sha256-claim-b\n" +
		"4207304;ACT-3;000003;retificacao;2026-11-03;publicada;retificada;ED-6;6;https://example.invalid/acts/3;sha256-claim-c\n"
	var candidates []loa.ActCandidate
	_, err := loa.ImportActsCSV(context.Background(), options(), strings.NewReader(content), func(candidate loa.ActCandidate) error {
		candidates = append(candidates, candidate)
		return nil
	})
	if err != nil || len(candidates) != 3 {
		t.Fatalf("act import candidates=%#v, error=%v", candidates, err)
	}
	wantTypes := []string{"AMENDMENT_CHANGE", "REALLOCATION", "CORRECTION"}
	for i, candidate := range candidates {
		if candidate.ActTypeCandidate != wantTypes[i] || candidate.TargetAmendmentCode == "" ||
			candidate.PreviousStatusClaim == "" || candidate.NewStatusClaim == "" ||
			candidate.DocumentHashClaimState != loa.DocumentHashUnverified ||
			candidate.Record.ReferenceDates["publication_date"] == "" || candidate.Record.ObservedAt != options().ObservedAt {
			t.Fatalf("act change history was collapsed or document claim overstated: %#v", candidate)
		}
	}
}

func TestManualPDFEvidenceStoresOriginalAndDoesNotClaimTextExtraction(t *testing.T) {
	store, persist := manualPDFStore(t)
	pdf := "%PDF-1.4\n% Synthetic municipal LOA PDF\n%%EOF"
	capturedAt := time.Date(2026, 12, 5, 17, 5, 0, 0, time.UTC)
	evidence, err := loa.InspectManualPDF(context.Background(), loa.ManualDocumentInput{
		SourceURL: "https://diariomunicipal.sc.gov.br/", DocumentURL: "https://diariomunicipal.sc.gov.br/atos/synthetic.pdf",
		MunicipalityCode: "4207304", Exercise: "2025", LawReference: "SYN-LEI-2025", Edition: "SYN-ED-001", PageNumber: "17",
		CapturedAt: capturedAt, Content: strings.NewReader(pdf), PersistArtifact: persist,
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(pdf))
	if evidence.OriginalPDFSHA256 != hex.EncodeToString(digest[:]) || evidence.OriginalPDFBytes != int64(len(pdf)) ||
		evidence.PDFHashStatus != loa.DocumentHashVerified || evidence.ExtractionStatus != "TEXT_UNAVAILABLE" ||
		evidence.AutomatedExtractionValidated || !evidence.CapturedAt.Equal(capturedAt) {
		t.Fatalf("stored PDF evidence overstates extraction or misses provenance: %#v", evidence)
	}
	stored, err := store.Open(context.Background(), evidence.OriginalPDFArtifactKey())
	if err != nil {
		t.Fatal(err)
	}
	defer stored.Close()
	storedBytes, err := io.ReadAll(stored)
	if err != nil || string(storedBytes) != pdf {
		t.Fatalf("stored PDF=%q, error=%v", storedBytes, err)
	}
}

func TestManualPDFEvidenceRejectsUnpersistedOrMismatchedBytes(t *testing.T) {
	pdf := "%PDF-1.4\n%%EOF"
	input := loa.ManualDocumentInput{
		SourceURL: "https://diariomunicipal.sc.gov.br/", DocumentURL: "https://diariomunicipal.sc.gov.br/atos/synthetic.pdf",
		MunicipalityCode: "4207304", Exercise: "2025", LawReference: "SYN-LEI-2025", Edition: "ED-1", PageNumber: "1",
		CapturedAt: time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC), Content: strings.NewReader(pdf),
		PersistArtifact: func(context.Context, string, io.Reader) (loa.StoredArtifact, error) {
			return loa.StoredArtifact{StorageKey: "raw/key", SHA256: strings.Repeat("0", 64), SizeBytes: int64(len(pdf))}, nil
		},
	}
	if _, err := loa.InspectManualPDF(context.Background(), input); !errors.Is(err, loa.ErrInvalidDocument) {
		t.Fatalf("mismatched persister hash error=%v", err)
	}
	input.Content = strings.NewReader("not a pdf")
	input.PersistArtifact = func(context.Context, string, io.Reader) (loa.StoredArtifact, error) { return loa.StoredArtifact{}, nil }
	if _, err := loa.InspectManualPDF(context.Background(), input); !errors.Is(err, loa.ErrInvalidDocument) {
		t.Fatalf("non-PDF upload error=%v", err)
	}
}

func TestMUN02AdaptersRejectDifferentPilotMunicipalityConfiguration(t *testing.T) {
	wrongScope := options()
	wrongScope.ExpectedMunicipalityCode = "4210001"
	if _, err := loa.ImportAmendmentsCSV(context.Background(), wrongScope, strings.NewReader(""), func(loa.AmendmentCandidate) error { return nil }); err == nil {
		t.Fatal("MUN-02 Imbituba adapter accepted a different municipality scope")
	}
	input := loa.ManualDocumentInput{
		SourceURL: "https://diariomunicipal.sc.gov.br/", DocumentURL: "https://diariomunicipal.sc.gov.br/atos/1.pdf",
		MunicipalityCode: "4210001", Exercise: "2025", LawReference: "SYN-LEI", Edition: "ED-1", PageNumber: "1",
		CapturedAt: time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC), Content: strings.NewReader("%PDF-1.4\n%%EOF"),
		PersistArtifact: func(context.Context, string, io.Reader) (loa.StoredArtifact, error) { return loa.StoredArtifact{}, nil },
	}
	if _, err := loa.InspectManualPDF(context.Background(), input); !errors.Is(err, loa.ErrInvalidDocument) {
		t.Fatalf("different-municipality PDF evidence error=%v", err)
	}
}

func options() municipal_candidate.Options {
	return municipal_candidate.Options{
		LayoutVersion: municipal_candidate.CandidateLayoutV1, Encoding: "utf-8", Delimiter: ';', HeaderRow: 1,
		DecimalSeparator: ',', ThousandsSeparator: '.', DateLayouts: []string{"2006-01-02"},
		ExpectedMunicipalityCode: "4207304", ObservedAt: time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC),
		Provenance: municipal_candidate.Provenance{
			SourceURL: "https://imbituba.atende.net/cidadao/pagina/diario-oficial-municipal", ExportedAt: time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC),
			Filters: map[string]string{"exercise": "2025"},
		},
	}
}

func manualPDFStore(t *testing.T) (filesystem.ArtifactStore, loa.ArtifactPersister) {
	t.Helper()
	store, err := filesystem.NewArtifactStore(filepath.Join(t.TempDir(), "raw"), loa.MaxPDFBytes)
	if err != nil {
		t.Fatal(err)
	}
	persist := func(ctx context.Context, contentType string, content io.Reader) (loa.StoredArtifact, error) {
		if contentType != "application/pdf" {
			return loa.StoredArtifact{}, errors.New("unexpected artifact content type")
		}
		artifact, putErr := store.Put(ctx, content)
		if putErr != nil {
			return loa.StoredArtifact{}, putErr
		}
		return loa.StoredArtifact{StorageKey: artifact.StorageKey, SHA256: artifact.SHA256, SizeBytes: artifact.SizeBytes}, nil
	}
	return store, persist
}
