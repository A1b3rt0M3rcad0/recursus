// Package cgu maps candidate CGU Portal da Transparência datasets into the
// source observation contract. The official layouts remain unverified; these
// mappings are deliberately limited to the project fixtures and candidate
// field names in docs/sources/FED-01/manifest.json.
package cgu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/identity"
	"github.com/A1b3rt0M3rcad0/recursus/internal/ingest"
)

const (
	SourceID                = "FED-01"
	OfficialAPIHost         = "api.portaldatransparencia.gov.br"
	OfficialDownloadHost    = "portaldatransparencia.gov.br"
	DatasetAmendments       = "emendas_parlamentares"
	DatasetBeneficiaries    = "favorecidos_emenda"
	DatasetExpenseDocuments = "documentos_despesa"
	DefaultCSVMaxBytes      = int64(ingest.MaxInputBytes)
	DefaultCSVMaxRecords    = 1_000_000
	DefaultJSONMaxBytes     = int64(ingest.MaxInputBytes)
	DefaultJSONMaxRecords   = 1_000_000
	MaxExternalKeyBytes     = 512
)

var (
	ErrInvalidInput          = errors.New("invalid FED-01 adapter input")
	ErrInvalidRecord         = errors.New("invalid FED-01 source record")
	ErrUnsupportedDataset    = errors.New("unsupported FED-01 dataset")
	ErrAuthorizationRequired = errors.New("authorized FED-01 API credential is required")
	ErrInvalidAPIConfig      = errors.New("invalid FED-01 API client configuration")
	ErrInvalidPagination     = errors.New("invalid FED-01 API pagination link")
	ErrPaginationLimit       = errors.New("FED-01 API pagination limit reached")
	ErrResponseTooLarge      = errors.New("FED-01 API response exceeds configured limit")
	ErrInputTooLarge         = errors.New("FED-01 CSV input exceeds configured limit")
	ErrRecordTooLarge        = errors.New("FED-01 source record exceeds the 1 MiB limit")
	ErrTooManyColumns        = errors.New("FED-01 source record exceeds the 4096-column limit")
	ErrRecordHandler         = errors.New("FED-01 record handler failed")
	ErrRawArchiveFailed      = errors.New("FED-01 raw source archive failed")
	ErrUnexpectedRedirect    = errors.New("FED-01 API returned a redirect")
	ErrUpstreamStatus        = errors.New("FED-01 API returned an unsuccessful status")

	apiHeaderPattern = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
)

type datasetContract struct {
	entityType string
	required   []string
}

var datasetContracts = map[string]datasetContract{
	DatasetAmendments: {
		entityType: "amendment",
		required:   []string{"exercise", "amendment_code", "amount_brl", "amendment_author_label", "amendment_type"},
	},
	DatasetBeneficiaries: {
		entityType: "allocation",
		required:   []string{"exercise", "amendment_code", "beneficiary_municipality_code", "allocated_amount_brl", "beneficiary_external_id"},
	},
	DatasetExpenseDocuments: {
		entityType: "document",
		required:   []string{"expense_document_id", "amendment_code", "document_amount_brl"},
	},
}

// Record is one source row. SourceFields preserves the exact decoded cell
// values; Fields contains the versioned candidate mapping for the core.
type Record struct {
	SourceID      string            `json:"source_id"`
	DatasetID     string            `json:"dataset_id"`
	SourceURL     string            `json:"source_url,omitempty"`
	ExternalKey   string            `json:"external_key"`
	EntityType    string            `json:"entity_type"`
	ObservedAt    time.Time         `json:"observed_at"`
	SourceVersion string            `json:"source_version,omitempty"`
	SourceFields  map[string]string `json:"-"`
	Fields        json.RawMessage   `json:"fields"`
	Coverage      json.RawMessage   `json:"coverage"`
	Locator       json.RawMessage   `json:"locator"`
}

// ImportSummary reports what was read from a local file. Complete refers to
// source coverage, which is unknown until official publication semantics are
// verified; it is therefore never inferred from reaching end-of-file.
type ImportSummary struct {
	SourceID             string   `json:"source_id"`
	DatasetID            string   `json:"dataset_id"`
	Rows                 int      `json:"rows"`
	Exercises            []string `json:"exercises,omitempty"`
	SourceSchemaVerified bool     `json:"source_schema_verified"`
	Complete             bool     `json:"complete"`
	Completeness         string   `json:"completeness"`
}

type CSVOptions struct {
	Encoding      string
	Delimiter     rune
	ObservedAt    time.Time
	SourceURL     string
	SourceVersion string
	MaxBytes      int64
	MaxRecords    int
}

type JSONOptions struct {
	ObservedAt    time.Time
	SourceURL     string
	SourceVersion string
	PageNumber    int
	MaxBytes      int64
	MaxRecords    int
}

type RecordHandler func(Record) error

type rowError struct {
	row  int
	code string
}

func (e rowError) Error() string {
	return fmt.Sprintf("FED-01 row %d rejected (%s): %v", e.row, e.code, ErrInvalidRecord)
}

func (e rowError) Unwrap() error { return ErrInvalidRecord }

func contractFor(datasetID string) (datasetContract, error) {
	contract, ok := datasetContracts[datasetID]
	if !ok {
		return datasetContract{}, ErrUnsupportedDataset
	}
	return contract, nil
}

func sanitizeHandlerError(err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return ErrRecordHandler
}

func validateCommon(ctx context.Context, datasetID string, sourceURL, sourceVersion string, emit RecordHandler) (datasetContract, time.Time, error) {
	contract, err := contractFor(datasetID)
	if err != nil {
		return datasetContract{}, time.Time{}, err
	}
	if ctx == nil || emit == nil || !validSourceURL(sourceURL) || len(sourceVersion) > 200 ||
		strings.TrimSpace(sourceVersion) != sourceVersion || strings.ContainsAny(sourceVersion, "\x00\r\n") {
		return datasetContract{}, time.Time{}, ErrInvalidInput
	}
	return contract, time.Now().UTC(), nil
}

func validSourceURL(raw string) bool {
	if raw == "" {
		return true
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Fragment != "" ||
		(parsed.Port() != "" && parsed.Port() != "443") {
		return false
	}
	return (parsed.Hostname() == OfficialDownloadHost || parsed.Hostname() == OfficialAPIHost) && validateQuery(parsed.Query()) == nil
}

func sourceKey(parts []string) (string, error) {
	if len(parts) < 2 {
		return "", ErrInvalidRecord
	}
	escaped := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || len(part) > 256 || strings.ContainsAny(part, "\x00\r\n") {
			return "", ErrInvalidRecord
		}
		escaped = append(escaped, url.QueryEscape(part))
	}
	key := strings.Join(escaped, ":")
	if len(key) > MaxExternalKeyBytes {
		return "", ErrInvalidRecord
	}
	return key, nil
}

func summaryFor(datasetID string, rows int, exercises map[string]struct{}) ImportSummary {
	values := make([]string, 0, len(exercises))
	for exercise := range exercises {
		values = append(values, exercise)
	}
	// Exercise values are four-digit strings, so lexical order is chronological.
	sort.Strings(values)
	return ImportSummary{
		SourceID: SourceID, DatasetID: datasetID, Rows: rows, Exercises: values,
		SourceSchemaVerified: false, Complete: false, Completeness: "unknown",
	}
}

func makeRecord(datasetID string, contract datasetContract, sourceFields map[string]string, rowNumber, pageNumber int,
	format, sourceURL, sourceVersion string, observedAt time.Time) (Record, error) {
	values := make(map[string]string, len(sourceFields))
	for key, value := range sourceFields {
		values[key] = strings.TrimSpace(value)
	}
	for _, required := range contract.required {
		if strings.TrimSpace(values[required]) == "" {
			return Record{}, rowError{row: rowNumber, code: "required_field_missing"}
		}
	}

	// Preserve source columns separately so consumers can archive/replay the raw
	// artifact without exposing every source column in normalized observations.
	fields := make(map[string]any)
	var externalParts []string
	if values["exercise"] != "" {
		year, err := strconv.Atoi(values["exercise"])
		if err != nil || len(values["exercise"]) != 4 || year < 1800 || year > 9999 {
			return Record{}, rowError{row: rowNumber, code: "exercise_invalid"}
		}
		fields["budget_year"] = year
		fields["exercise"] = values["exercise"]
	}

	amendmentCode := values["amendment_code"]
	if amendmentCode != "" {
		fields["amendment_code"] = amendmentCode
	}

	entityType := contract.entityType
	switch datasetID {
	case DatasetAmendments:
		amount, err := ingest.NormalizeMoney(values["amount_brl"])
		if err != nil {
			return Record{}, rowError{row: rowNumber, code: "amount_invalid"}
		}
		fields["origin_sphere"] = "federal"
		fields["origin_jurisdiction"] = "BR"
		fields["code_namespace"] = SourceID
		fields["official_code"] = amendmentCode
		fields["authorized_amount"] = amount
		fields["author_label"] = values["amendment_author_label"]
		fields["type"] = values["amendment_type"]
		externalParts = append(externalParts, values["exercise"], amendmentCode)
	case DatasetBeneficiaries:
		amount, err := ingest.NormalizeMoney(values["allocated_amount_brl"])
		if err != nil {
			return Record{}, rowError{row: rowNumber, code: "amount_invalid"}
		}
		beneficiaryID := values["beneficiary_external_id"]
		fields["identity_namespace"] = SourceID
		fields["beneficiary_external_id"] = beneficiaryID
		fields["beneficiary_municipality_code"] = values["beneficiary_municipality_code"]
		fields["allocated_amount"] = amount
		if cnpj := values["beneficiary_cnpj"]; cnpj != "" {
			if !identity.IsValidCNPJ(cnpj) {
				return Record{}, rowError{row: rowNumber, code: "beneficiary_cnpj_invalid"}
			}
			fields["beneficiary_cnpj"] = cnpj
		}
		externalParts = append(externalParts, values["exercise"], amendmentCode, beneficiaryID)
	case DatasetExpenseDocuments:
		amount, err := ingest.NormalizeMoney(values["document_amount_brl"])
		if err != nil {
			return Record{}, rowError{row: rowNumber, code: "amount_invalid"}
		}
		documentID := values["expense_document_id"]
		fields["document_external_id"] = documentID
		fields["document_amount"] = amount
		// Exercise is coverage metadata when present, but is not part of the
		// candidate document identity, so adding it cannot change the key.
		externalParts = append(externalParts, amendmentCode, documentID)
	}

	externalKey, err := sourceKey(externalParts)
	if err != nil {
		return Record{}, rowError{row: rowNumber, code: "source_key_invalid"}
	}
	coverage, err := json.Marshal(map[string]any{
		"source_schema_verified": false,
		"completeness":           "unknown",
		"dataset_id":             datasetID,
		"exercise":               values["exercise"],
	})
	if err != nil {
		return Record{}, ErrInvalidInput
	}
	locatorFields := map[string]any{"format": format, "row_number": rowNumber}
	if format == "json" && pageNumber > 0 {
		// API imports parse each raw page independently. Include the page number
		// so identical row numbers and shared/missing HTTP validators still point
		// to the correct archived page.
		// PageNumber is set by ImportJSON; standalone JSON files remain page-less.
		locatorFields["page_number"] = pageNumber
	}
	locator, err := json.Marshal(locatorFields)
	if err != nil {
		return Record{}, ErrInvalidInput
	}
	fieldsJSON, err := json.Marshal(fields)
	if err != nil {
		return Record{}, ErrInvalidInput
	}
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	return Record{
		SourceID: SourceID, DatasetID: datasetID, SourceURL: sourceURL, ExternalKey: externalKey,
		EntityType: entityType, ObservedAt: observedAt.UTC(), SourceVersion: sourceVersion,
		SourceFields: sourceFields, Fields: fieldsJSON, Coverage: coverage, Locator: locator,
	}, nil
}
