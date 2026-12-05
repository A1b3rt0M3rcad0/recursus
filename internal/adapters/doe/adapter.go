// Package doe validates candidate metadata for Diário Oficial documents.
// It does not fetch PDFs, parse text, run OCR, or attribute a value from an act.
package doe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_evidence"
)

const SourceID = "SC-04"

const MaxPDFBytes = int64(64 << 20)
const MaxReviewedTextBytes = 1 << 20

var contracts = map[string]sc_evidence.Contract{
	"atos_portarias": {
		SourceID: SourceID, DatasetID: "atos_portarias", CandidateType: "document_evidence_candidate",
		LayoutVersion: sc_evidence.CandidateLayoutV1,
		Fields: []sc_evidence.Field{
			{Name: "act_id", Kind: "string"}, {Name: "act_type", Kind: "string", Required: true},
			{Name: "instrument_code", Kind: "string"}, {Name: "publication_date", Kind: "date", Required: true},
			{Name: "edition", Kind: "string", Required: true}, {Name: "page_number", Kind: "string", Required: true},
			{Name: "document_url", Kind: "url", Required: true}, {Name: "pdf_sha256", Kind: "sha256", Required: true},
			{Name: "value_attribution_status", Kind: "string", Required: true, AllowedValues: []string{"UNATTRIBUTED"}},
		},
		KeyFields: []string{"act_id"}, AlternateKeyFields: [][]string{{"document_url", "edition", "page_number", "pdf_sha256"}},
		DocumentHashField: "pdf_sha256", DocumentIdentity: []string{"document_url", "edition", "page_number"},
		DateFields: []string{"publication_date"}, RelationFields: []string{"instrument_code"},
		FixedValues:      map[string]string{"value_attribution_status": "UNATTRIBUTED"},
		ValueAttribution: "UNATTRIBUTED",
	},
}

type ManualPDFInput struct {
	SourceURL        string
	DocumentURL      string
	Edition          string
	PageNumber       string
	CapturedAt       time.Time
	Content          io.Reader
	ReviewedText     string
	ExtractionMethod string
	PersistArtifact  ArtifactPersister
}

type StoredArtifact struct {
	StorageKey string
	SHA256     string
	SizeBytes  int64
}

type ArtifactPersister func(context.Context, string, io.Reader) (StoredArtifact, error)

type PDFEvidence struct {
	SourceID                     string    `json:"source_id"`
	DatasetID                    string    `json:"dataset_id"`
	SourceURL                    string    `json:"source_url"`
	DocumentURL                  string    `json:"document_url"`
	Edition                      string    `json:"edition"`
	PageNumber                   string    `json:"page_number"`
	CapturedAt                   time.Time `json:"captured_at"`
	OriginalPDFSHA256            string    `json:"original_pdf_sha256"`
	OriginalPDFBytes             int64     `json:"original_pdf_bytes"`
	ReviewedTextSHA256           string    `json:"reviewed_text_sha256,omitempty"`
	ExtractionStatus             string    `json:"extraction_status"`
	AutomatedExtractionValidated bool      `json:"automated_extraction_validated"`
	ValueAttributionStatus       string    `json:"value_attribution_status"`
	originalPDFStorageKey        string
	reviewedTextStorageKey       string
	binding                      PDFHashBinding
}

// PDFHashBinding is an opaque proof that InspectManualPDF persisted and
// hashed the PDF bytes represented by this document identity.
type PDFHashBinding struct {
	identity string
	sha256   string
	verified bool
}

func DatasetIDs() []string { return []string{"atos_portarias"} }

func (evidence PDFEvidence) OriginalPDFArtifactKey() string { return evidence.originalPDFStorageKey }

func (evidence PDFEvidence) ReviewedTextArtifactKey() string { return evidence.reviewedTextStorageKey }

func ContractFor(datasetID string) (sc_evidence.Contract, bool) {
	contract, ok := contracts[datasetID]
	return sc_evidence.CloneContract(contract), ok
}

func ImportCSV(ctx context.Context, datasetID string, options sc_evidence.Options, input io.Reader, bindings []PDFHashBinding, emit sc_evidence.Handler) (sc_evidence.Summary, error) {
	contract, ok := ContractFor(datasetID)
	if !ok || contract.LayoutVersion != options.LayoutVersion || len(bindings) == 0 || input == nil || emit == nil {
		return sc_evidence.Summary{}, sc_evidence.ErrInvalidInput
	}
	boundPDFs := make(map[string]string, len(bindings))
	for _, binding := range bindings {
		if !binding.verified || binding.identity == "" || !validSHA256(binding.sha256) {
			return sc_evidence.Summary{}, sc_evidence.ErrInvalidInput
		}
		if previous, exists := boundPDFs[binding.identity]; exists && !strings.EqualFold(previous, binding.sha256) {
			return sc_evidence.Summary{}, sc_evidence.ErrInvalidInput
		}
		boundPDFs[binding.identity] = strings.ToLower(binding.sha256)
	}
	parserContract := sc_evidence.CloneContract(contract)
	parserContract.DocumentHashField = ""
	parserContract.DocumentIdentity = nil
	records := make([]sc_evidence.Record, 0)
	summary, err := sc_evidence.StreamCSV(ctx, parserContract, input, options, func(record sc_evidence.Record) error {
		identity := PDFDocumentIdentity(record.Fields["document_url"], record.Fields["edition"], record.Fields["page_number"])
		boundSHA256, exists := boundPDFs[identity]
		if !exists || !strings.EqualFold(boundSHA256, record.Fields["pdf_sha256"]) {
			return sc_evidence.ErrInvalidRecord
		}
		records = append(records, record)
		return nil
	})
	if err != nil {
		return sc_evidence.Summary{}, err
	}
	fingerprint := sc_evidence.SchemaFingerprint(contract)
	summary.SchemaFingerprint = fingerprint
	for _, record := range records {
		record.SchemaFingerprint = fingerprint
		if err := emit(record); err != nil {
			return sc_evidence.Summary{}, err
		}
	}
	return summary, nil
}

// InspectManualPDF records a manually supplied PDF and any human-reviewed
// transcription. It computes hashes only; it performs no document extraction.
func InspectManualPDF(ctx context.Context, input ManualPDFInput) (PDFEvidence, error) {
	if ctx == nil || input.Content == nil || input.PersistArtifact == nil || input.CapturedAt.IsZero() || strings.TrimSpace(input.Edition) == "" ||
		strings.TrimSpace(input.PageNumber) == "" || len(input.Edition) > 128 || len(input.PageNumber) > 128 ||
		!validURL(input.SourceURL) || !validURL(input.DocumentURL) {
		return PDFEvidence{}, sc_evidence.ErrInvalidInput
	}
	data, err := io.ReadAll(io.LimitReader(input.Content, MaxPDFBytes+1))
	if err != nil {
		return PDFEvidence{}, sc_evidence.ErrInvalidInput
	}
	if int64(len(data)) > MaxPDFBytes {
		return PDFEvidence{}, sc_evidence.ErrTooLarge
	}
	if err := ctx.Err(); err != nil {
		return PDFEvidence{}, err
	}
	if len(data) < 5 || string(data[:5]) != "%PDF-" {
		return PDFEvidence{}, sc_evidence.ErrInvalidInput
	}
	if !utf8.ValidString(input.ReviewedText) || len(input.ReviewedText) > MaxReviewedTextBytes || hasDisallowedControl(input.ReviewedText) {
		return PDFEvidence{}, sc_evidence.ErrInvalidInput
	}
	if input.ReviewedText != "" && input.ExtractionMethod != "manual_transcription" ||
		input.ReviewedText == "" && input.ExtractionMethod != "" {
		return PDFEvidence{}, sc_evidence.ErrInvalidInput
	}
	pdfDigest := sha256.Sum256(data)
	pdfSHA256 := hex.EncodeToString(pdfDigest[:])
	pdfArtifact, err := input.PersistArtifact(ctx, "application/pdf", bytes.NewReader(data))
	if err != nil {
		return PDFEvidence{}, err
	}
	if !validStoredArtifact(pdfArtifact, pdfSHA256, int64(len(data))) {
		return PDFEvidence{}, sc_evidence.ErrInvalidInput
	}
	result := PDFEvidence{
		SourceID: SourceID, DatasetID: "atos_portarias", SourceURL: input.SourceURL,
		DocumentURL: input.DocumentURL, Edition: strings.TrimSpace(input.Edition), PageNumber: strings.TrimSpace(input.PageNumber),
		CapturedAt: input.CapturedAt.UTC(), OriginalPDFSHA256: pdfSHA256, originalPDFStorageKey: pdfArtifact.StorageKey,
		OriginalPDFBytes: int64(len(data)), ExtractionStatus: "TEXT_UNAVAILABLE",
		AutomatedExtractionValidated: false, ValueAttributionStatus: "UNATTRIBUTED",
		binding: PDFHashBinding{identity: PDFDocumentIdentity(input.DocumentURL, input.Edition, input.PageNumber), sha256: pdfSHA256, verified: true},
	}
	if input.ReviewedText != "" {
		textDigest := sha256.Sum256([]byte(input.ReviewedText))
		textSHA256 := hex.EncodeToString(textDigest[:])
		textArtifact, persistErr := input.PersistArtifact(ctx, "text/plain; charset=utf-8", strings.NewReader(input.ReviewedText))
		if persistErr != nil {
			return PDFEvidence{}, persistErr
		}
		if !validStoredArtifact(textArtifact, textSHA256, int64(len(input.ReviewedText))) {
			return PDFEvidence{}, sc_evidence.ErrInvalidInput
		}
		result.ReviewedTextSHA256 = textSHA256
		result.reviewedTextStorageKey = textArtifact.StorageKey
		result.ExtractionStatus = "MANUAL_TRANSCRIPTION_UNVERIFIED"
	}
	return result, nil
}

func PDFDocumentIdentity(documentURL, edition, pageNumber string) string {
	return strings.Join([]string{strings.TrimSpace(documentURL), strings.TrimSpace(edition), strings.TrimSpace(pageNumber)}, "\x00")
}

func PDFHashBindings(evidence []PDFEvidence) ([]PDFHashBinding, error) {
	if len(evidence) == 0 || len(evidence) > sc_evidence.MaxRows {
		return nil, sc_evidence.ErrInvalidInput
	}
	bindings := make(map[string]string, len(evidence))
	for _, document := range evidence {
		binding := document.binding
		if !binding.verified || binding.identity == "" || !validSHA256(binding.sha256) {
			return nil, sc_evidence.ErrInvalidInput
		}
		if previous, exists := bindings[binding.identity]; exists && !strings.EqualFold(previous, binding.sha256) {
			return nil, sc_evidence.ErrInvalidInput
		}
		bindings[binding.identity] = strings.ToLower(binding.sha256)
	}
	identities := make([]string, 0, len(bindings))
	for identity := range bindings {
		identities = append(identities, identity)
	}
	sort.Strings(identities)
	result := make([]PDFHashBinding, 0, len(identities))
	for _, identity := range identities {
		result = append(result, PDFHashBinding{identity: identity, sha256: bindings[identity], verified: true})
	}
	return result, nil
}

func validStoredArtifact(artifact StoredArtifact, expectedSHA256 string, expectedSize int64) bool {
	if artifact.StorageKey == "" || len(artifact.StorageKey) > 512 || strings.ContainsAny(artifact.StorageKey, "\x00\r\n") ||
		artifact.SizeBytes != expectedSize || !strings.EqualFold(artifact.SHA256, expectedSHA256) {
		return false
	}
	return validSHA256(artifact.SHA256)
}

func validSHA256(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func validURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" &&
		parsed.User == nil && parsed.Fragment == "" && len(value) <= 2048
}

func hasDisallowedControl(value string) bool {
	for _, char := range value {
		if char < 0x20 && char != '\n' && char != '\r' && char != '\t' || char == 0x7f {
			return true
		}
	}
	return false
}
