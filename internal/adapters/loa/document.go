package loa

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/municipal_candidate"
)

const MaxPDFBytes = int64(64 << 20)

var ErrInvalidDocument = errors.New("invalid municipal source document")

type StoredArtifact struct {
	StorageKey string
	SHA256     string
	SizeBytes  int64
}

type ArtifactPersister func(context.Context, string, io.Reader) (StoredArtifact, error)

type ManualDocumentInput struct {
	SourceURL        string
	DocumentURL      string
	MunicipalityCode string
	Exercise         string
	LawReference     string
	Edition          string
	PageNumber       string
	CapturedAt       time.Time
	Content          io.Reader
	PersistArtifact  ArtifactPersister
}

type DocumentEvidence struct {
	SourceID                     string    `json:"source_id"`
	DatasetID                    string    `json:"dataset_id"`
	SourceURL                    string    `json:"source_url"`
	DocumentURL                  string    `json:"document_url"`
	MunicipalityCode             string    `json:"municipality_ibge_code"`
	Exercise                     string    `json:"exercise"`
	LawReference                 string    `json:"law_reference"`
	Edition                      string    `json:"edition"`
	PageNumber                   string    `json:"page_number"`
	CapturedAt                   time.Time `json:"captured_at"`
	OriginalPDFSHA256            string    `json:"original_pdf_sha256"`
	OriginalPDFBytes             int64     `json:"original_pdf_bytes"`
	PDFHashStatus                string    `json:"pdf_hash_status"`
	ExtractionStatus             string    `json:"extraction_status"`
	AutomatedExtractionValidated bool      `json:"automated_extraction_validated"`
	storageKey                   string
}

func (evidence DocumentEvidence) OriginalPDFArtifactKey() string { return evidence.storageKey }

// InspectManualPDF persists and hashes an authorized PDF upload. It does not
// extract text, run OCR, or infer an amendment's legal/financial status.
func InspectManualPDF(ctx context.Context, input ManualDocumentInput) (DocumentEvidence, error) {
	if ctx == nil || input.Content == nil || input.PersistArtifact == nil || input.CapturedAt.IsZero() ||
		!municipal_candidate.ValidateExercise(input.Exercise) || input.MunicipalityCode != MunicipalityCode || !validMunicipalityCode(input.MunicipalityCode) ||
		!validDocumentLabel(input.LawReference, 256) || !validDocumentLabel(input.Edition, 128) ||
		!validDocumentLabel(input.PageNumber, 128) || !validHTTPURL(input.SourceURL) || !validHTTPURL(input.DocumentURL) {
		return DocumentEvidence{}, ErrInvalidDocument
	}
	data, err := io.ReadAll(io.LimitReader(input.Content, MaxPDFBytes+1))
	if err != nil {
		return DocumentEvidence{}, ErrInvalidDocument
	}
	if int64(len(data)) > MaxPDFBytes {
		return DocumentEvidence{}, ErrInvalidDocument
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return DocumentEvidence{}, ErrInvalidDocument
	}
	actual := sha256.Sum256(data)
	actualSHA256 := hex.EncodeToString(actual[:])
	stored, err := input.PersistArtifact(ctx, "application/pdf", bytes.NewReader(data))
	if err != nil || strings.TrimSpace(stored.StorageKey) == "" || stored.SizeBytes != int64(len(data)) || !strings.EqualFold(stored.SHA256, actualSHA256) {
		return DocumentEvidence{}, ErrInvalidDocument
	}
	return DocumentEvidence{
		SourceID: SourceID, DatasetID: "loa_emendas_atos", SourceURL: input.SourceURL, DocumentURL: input.DocumentURL,
		MunicipalityCode: input.MunicipalityCode, Exercise: input.Exercise, LawReference: input.LawReference,
		Edition: input.Edition, PageNumber: input.PageNumber, CapturedAt: input.CapturedAt.UTC(),
		OriginalPDFSHA256: actualSHA256, OriginalPDFBytes: int64(len(data)),
		PDFHashStatus: DocumentHashVerified, ExtractionStatus: "TEXT_UNAVAILABLE",
		AutomatedExtractionValidated: false, storageKey: stored.StorageKey,
	}, nil
}

func validHTTPURL(value string) bool {
	if value == "" || value != strings.TrimSpace(value) || len(value) > 2048 || strings.ContainsAny(value, "\x00\r\n") {
		return false
	}
	parsed, err := url.Parse(value)
	return err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.User == nil && parsed.Fragment == ""
}

func validDocumentLabel(value string, maximum int) bool {
	return value != "" && value == strings.TrimSpace(value) && len(value) <= maximum && utf8.ValidString(value) && !strings.ContainsAny(value, "\x00\r\n")
}

func validMunicipalityCode(value string) bool {
	if len(value) != 7 {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}
