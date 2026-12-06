// Package transferegov_especiais maps unverified FED-02 candidate records.
package transferegov_especiais

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/financial"
	"github.com/A1b3rt0M3rcad0/recursus/internal/ingest"
)

const (
	SourceID                  = "FED-02"
	OfficialAPIHost           = "api-publica.transferegov.gestao.gov.br"
	DatasetAmendments         = "emendas_especiais"
	DatasetActionPlans        = "planos_acao"
	DatasetInstallments       = "parcelas_repasses"
	DatasetBeneficiaries      = "beneficiarios_especiais"
	DatasetExecutionDocuments = "execucao_documentos_especiais"
	DefaultMaxPageBytes       = int64(16 << 20)
	MaxPageBytes              = int64(64 << 20)
	DefaultMaxRecords         = 100_000
	DefaultMaxDatasetPages    = 100
	MaxDatasetPages           = 1_000
	DefaultMaxDatasetBytes    = int64(64 << 20)
	MaxDatasetBytes           = int64(1 << 30)
	MaxExternalKeyBytes       = 512
)

var (
	ErrInvalidInput        = errors.New("invalid FED-02 adapter input")
	ErrInvalidRecord       = errors.New("invalid FED-02 source record")
	ErrUnsupportedDataset  = errors.New("unsupported FED-02 dataset")
	ErrInvalidAPIConfig    = errors.New("invalid FED-02 API client configuration")
	ErrInvalidPagination   = errors.New("invalid FED-02 API cursor")
	ErrResponseTooLarge    = errors.New("FED-02 API response exceeds configured limit")
	ErrUnsupportedEncoding = errors.New("FED-02 API response encoding is not supported")
	ErrRecordHandler       = errors.New("FED-02 record handler failed")
	ErrRawArchiveFailed    = errors.New("FED-02 raw source archive failed")
	ErrUnexpectedRedirect  = errors.New("FED-02 API returned a redirect")
	ErrUpstreamStatus      = errors.New("FED-02 API returned an unsuccessful status")
	ErrTooManyPages        = errors.New("FED-02 API pagination exceeds configured page limit")
	ErrCollectionTooLarge  = errors.New("FED-02 API dataset exceeds configured byte limit")
)

type datasetContract struct {
	entityType     string
	required       []string
	candidateTypes map[string]candidateFieldType
}

type candidateFieldType uint8

const (
	candidateString candidateFieldType = iota + 1
	candidateInteger
	candidateNumber
)

var datasetContracts = map[string]datasetContract{
	DatasetAmendments: {
		entityType: "amendment",
		required:   []string{"exercise", "amendment_code", "municipality_ibge_code", "planned_amount_brl"},
		candidateTypes: map[string]candidateFieldType{
			"exercise": candidateInteger, "amendment_code": candidateString,
			"municipality_ibge_code": candidateString, "planned_amount_brl": candidateNumber,
		},
	},
	DatasetActionPlans: {
		entityType: "instrument",
		required:   []string{"action_plan_id", "amendment_code", "planned_amount_brl"},
		candidateTypes: map[string]candidateFieldType{
			"action_plan_id": candidateString, "amendment_code": candidateString, "planned_amount_brl": candidateNumber,
		},
	},
	DatasetInstallments: {
		entityType: "transfer",
		required:   []string{"transfer_event_id", "action_plan_id", "transferred_amount_brl"},
		candidateTypes: map[string]candidateFieldType{
			"transfer_event_id": candidateString, "action_plan_id": candidateString, "transferred_amount_brl": candidateNumber,
		},
	},
	DatasetBeneficiaries: {
		entityType: "allocation",
		required:   []string{"action_plan_id", "beneficiary_municipality_code", "beneficiary_label", "planned_amount_brl"},
		candidateTypes: map[string]candidateFieldType{
			"action_plan_id": candidateString, "beneficiary_municipality_code": candidateString,
			"beneficiary_label": candidateString, "planned_amount_brl": candidateNumber,
		},
	},
	DatasetExecutionDocuments: {
		entityType: "document",
		required:   []string{"execution_document_id", "action_plan_id", "record_kind", "document_amount_brl"},
		candidateTypes: map[string]candidateFieldType{
			"execution_document_id": candidateString, "action_plan_id": candidateString,
			"record_kind": candidateString, "document_amount_brl": candidateNumber,
		},
	},
}

type Record struct {
	SourceID         string            `json:"source_id"`
	DatasetID        string            `json:"dataset_id"`
	SourceURL        string            `json:"source_url,omitempty"`
	ExternalKey      string            `json:"external_key"`
	EntityType       string            `json:"entity_type"`
	ObservedAt       time.Time         `json:"observed_at"`
	SourceVersion    string            `json:"source_version,omitempty"`
	SourceFields     map[string]string `json:"-"`
	ResponseMetadata json.RawMessage   `json:"response_metadata,omitempty"`
	Fields           json.RawMessage   `json:"fields"`
	Coverage         json.RawMessage   `json:"coverage"`
	Locator          json.RawMessage   `json:"locator"`
}

type ImportSummary struct {
	SourceID             string   `json:"source_id"`
	DatasetID            string   `json:"dataset_id"`
	Rows                 int      `json:"rows"`
	Exercises            []string `json:"exercises,omitempty"`
	SourceSchemaVerified bool     `json:"source_schema_verified"`
	Complete             bool     `json:"complete"`
	Completeness         string   `json:"completeness"`
}

type JSONOptions struct {
	ObservedAt        time.Time
	SourceURL         string
	SourceVersion     string
	PageNumber        int
	CursorFingerprint string
	MaxBytes          int64
	MaxRecords        int
}

type RecordHandler func(Record) error

type rowError struct{ row int }

func (err rowError) Error() string {
	return fmt.Sprintf("FED-02 row %d is invalid: %v", err.row, ErrInvalidRecord)
}
func (err rowError) Unwrap() error { return ErrInvalidRecord }

func StreamJSONRecords(ctx context.Context, datasetID string, input io.Reader, options JSONOptions, emit RecordHandler) (ImportSummary, error) {
	if ctx == nil || input == nil || emit == nil {
		return ImportSummary{}, ErrInvalidInput
	}
	contract, ok := datasetContracts[datasetID]
	if !ok {
		return ImportSummary{}, ErrUnsupportedDataset
	}
	maxBytes := options.MaxBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxPageBytes
	}
	maxRecords := options.MaxRecords
	if maxRecords == 0 {
		maxRecords = DefaultMaxRecords
	}
	if maxBytes < 1 || maxBytes > MaxPageBytes || maxRecords < 1 || maxRecords > DefaultMaxRecords || options.PageNumber < 0 ||
		len(options.CursorFingerprint) > 64 || (options.CursorFingerprint != "" && len(options.CursorFingerprint) != 64) ||
		strings.TrimSpace(options.SourceVersion) != options.SourceVersion || len(options.SourceVersion) > 200 ||
		strings.ContainsAny(options.SourceVersion, "\x00\r\n") || !validSourceURL(options.SourceURL) {
		return ImportSummary{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return ImportSummary{}, err
	}
	payload, err := io.ReadAll(io.LimitReader(input, maxBytes+1))
	if err != nil {
		return ImportSummary{}, ErrInvalidInput
	}
	if int64(len(payload)) > maxBytes {
		return ImportSummary{}, ErrResponseTooLarge
	}
	if !utf8.Valid(payload) {
		return ImportSummary{}, ErrInvalidInput
	}
	if !validJSONStringSurrogatePairs(payload) {
		return ImportSummary{}, ErrInvalidInput
	}
	pageNumber := options.PageNumber
	if pageNumber == 0 {
		pageNumber = 1
	}
	observedAt := options.ObservedAt.UTC()
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	rows := 0
	exercises := make(map[string]struct{})
	consume := func(object json.RawMessage, rowNumber int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(bytes.TrimSpace(object)) > ingest.MaxRecordBytes {
			return ErrInvalidInput
		}
		sourceFields, decodeErr := decodeCandidateObject(object, contract.candidateTypes)
		if decodeErr != nil || len(sourceFields) > ingest.MaxColumns {
			return rowError{row: rowNumber}
		}
		record, mapErr := makeRecord(datasetID, contract, sourceFields, rowNumber, pageNumber, options, observedAt)
		if mapErr != nil {
			return mapErr
		}
		if emitErr := emit(record); emitErr != nil {
			return sanitizeHandlerError(emitErr)
		}
		rows++
		if exercise := strings.TrimSpace(sourceFields["exercise"]); exercise != "" {
			exercises[exercise] = struct{}{}
		}
		return nil
	}

	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 {
		return ImportSummary{}, ErrInvalidInput
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	switch trimmed[0] {
	case '{':
		if len(trimmed) > ingest.MaxRecordBytes {
			return ImportSummary{}, ErrInvalidInput
		}
		var object json.RawMessage
		if err := decoder.Decode(&object); err != nil {
			return ImportSummary{}, ErrInvalidInput
		}
		if err := consume(object, 1); err != nil {
			return summaryFor(datasetID, rows, exercises), err
		}
		var trailing json.RawMessage
		if err := decoder.Decode(&trailing); err != io.EOF {
			return summaryFor(datasetID, rows, exercises), ErrInvalidInput
		}
	case '[':
		if err := iterateJSONArray(trimmed, maxRecords, func(object json.RawMessage) error {
			return consume(object, rows+1)
		}); err != nil {
			return summaryFor(datasetID, rows, exercises), err
		}
	default:
		return ImportSummary{}, ErrInvalidInput
	}
	if rows == 0 {
		return summaryFor(datasetID, rows, exercises), ErrInvalidInput
	}
	return summaryFor(datasetID, rows, exercises), nil
}

func makeRecord(datasetID string, contract datasetContract, sourceFields map[string]string, rowNumber, pageNumber int, options JSONOptions, observedAt time.Time) (Record, error) {
	values := make(map[string]string, len(sourceFields))
	for key, value := range sourceFields {
		values[key] = strings.TrimSpace(value)
	}
	rowFingerprint := sha256.Sum256(encodeCandidateObject(values))
	rowFingerprintText := hex.EncodeToString(rowFingerprint[:])
	for _, required := range contract.required {
		if values[required] == "" {
			return Record{}, rowError{row: rowNumber}
		}
	}

	fields := map[string]any{"source_namespace": SourceID}
	var keyParts []string
	switch datasetID {
	case DatasetAmendments:
		year, err := parseExercise(values["exercise"])
		if err != nil {
			return Record{}, rowError{row: rowNumber}
		}
		amount, err := normalizeAmount(values["planned_amount_brl"])
		if err != nil {
			return Record{}, rowError{row: rowNumber}
		}
		fields["budget_year"] = year
		fields["official_code"] = values["amendment_code"]
		fields["source_municipality_code"] = values["municipality_ibge_code"]
		fields["planned_amount"] = amount
		keyParts = []string{values["exercise"], values["amendment_code"]}
	case DatasetActionPlans:
		amount, err := normalizeAmount(values["planned_amount_brl"])
		if err != nil {
			return Record{}, rowError{row: rowNumber}
		}
		fields["action_plan_id"] = values["action_plan_id"]
		fields["amendment_external_code"] = values["amendment_code"]
		fields["planned_amount"] = amount
		keyParts = []string{values["action_plan_id"]}
	case DatasetInstallments:
		amount, err := normalizeAmount(values["transferred_amount_brl"])
		if err != nil {
			return Record{}, rowError{row: rowNumber}
		}
		fields["transfer_event_id"] = values["transfer_event_id"]
		fields["action_plan_id"] = values["action_plan_id"]
		fields["transferred_amount"] = amount
		keyParts = []string{values["action_plan_id"], values["transfer_event_id"]}
	case DatasetBeneficiaries:
		amount, err := normalizeAmount(values["planned_amount_brl"])
		if err != nil {
			return Record{}, rowError{row: rowNumber}
		}
		fields["action_plan_id"] = values["action_plan_id"]
		fields["beneficiary_municipality_code"] = values["beneficiary_municipality_code"]
		fields["beneficiary_label"] = values["beneficiary_label"]
		fields["planned_amount"] = amount
		fields["candidate_identity_stability"] = "page_row_locator_unverified"
		keyParts = []string{"page", strconv.Itoa(pageNumber)}
		if options.CursorFingerprint != "" {
			keyParts = append(keyParts, "cursor", options.CursorFingerprint)
		}
		keyParts = append(keyParts, "row", strconv.Itoa(rowNumber), rowFingerprintText)
	case DatasetExecutionDocuments:
		amount, err := normalizeAmount(values["document_amount_brl"])
		if err != nil {
			return Record{}, rowError{row: rowNumber}
		}
		fields["action_plan_id"] = values["action_plan_id"]
		fields["document_external_id"] = values["execution_document_id"]
		fields["record_kind"] = values["record_kind"]
		fields["document_amount"] = amount
		keyParts = []string{values["action_plan_id"], values["execution_document_id"]}
	}
	externalKey, err := sourceKey(keyParts)
	if err != nil {
		return Record{}, rowError{row: rowNumber}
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
	locatorFields := map[string]any{"format": "json", "page_number": pageNumber, "row_number": rowNumber}
	locatorFields["row_sha256"] = rowFingerprintText
	if options.CursorFingerprint != "" {
		locatorFields["cursor_fingerprint"] = options.CursorFingerprint
	}
	locator, err := json.Marshal(locatorFields)
	if err != nil {
		return Record{}, ErrInvalidInput
	}
	fieldsJSON, err := json.Marshal(fields)
	if err != nil {
		return Record{}, ErrInvalidInput
	}
	return Record{
		SourceID: SourceID, DatasetID: datasetID, SourceURL: options.SourceURL, ExternalKey: externalKey,
		EntityType: contract.entityType, ObservedAt: observedAt.UTC(), SourceVersion: options.SourceVersion,
		SourceFields: sourceFields, Fields: fieldsJSON, Coverage: coverage, Locator: locator,
	}, nil
}

func normalizeAmount(value string) (string, error) {
	amount, err := financial.ParseAmount(value)
	if err != nil {
		return "", err
	}
	return amount.String(), nil
}

func decodeCandidateObject(raw json.RawMessage, candidateTypes map[string]candidateFieldType) (map[string]string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, ErrInvalidRecord
	}
	fields := make(map[string]string)
	for decoder.More() {
		keyToken, err := decoder.Token()
		key, ok := keyToken.(string)
		if err != nil || !ok || strings.TrimSpace(key) == "" || len(key) > 128 || strings.ContainsRune(key, '\x00') {
			return nil, ErrInvalidRecord
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if _, exists := fields[key]; exists {
			return nil, ErrInvalidRecord
		}
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, ErrInvalidRecord
		}
		if !jsonbCompatibleValue(value) {
			return nil, ErrInvalidRecord
		}
		if expectedType, isCandidateField := candidateTypes[key]; isCandidateField && !candidateValueMatches(value, expectedType) {
			return nil, ErrInvalidRecord
		}
		fields[key] = scalarString(value)
		if len(fields) > ingest.MaxColumns {
			return nil, ErrInvalidRecord
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return nil, ErrInvalidRecord
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, ErrInvalidRecord
	}
	return fields, nil
}

func jsonbCompatibleValue(value any) bool {
	switch typed := value.(type) {
	case string:
		return !strings.ContainsRune(typed, '\x00')
	case []any:
		for _, item := range typed {
			if !jsonbCompatibleValue(item) {
				return false
			}
		}
	case map[string]any:
		for key, item := range typed {
			if strings.ContainsRune(key, '\x00') || !jsonbCompatibleValue(item) {
				return false
			}
		}
	}
	return true
}

func validJSONStringSurrogatePairs(payload []byte) bool {
	inString := false
	for index := 0; index < len(payload); index++ {
		switch payload[index] {
		case '"':
			inString = !inString
		case '\\':
			if !inString {
				continue
			}
			if index+1 >= len(payload) {
				return false
			}
			if payload[index+1] != 'u' {
				index++
				continue
			}
			unit, ok := jsonUnicodeEscapeUnit(payload, index)
			if !ok {
				return false
			}
			switch {
			case unit >= 0xD800 && unit <= 0xDBFF:
				nextIndex := index + 6
				nextUnit, ok := jsonUnicodeEscapeUnit(payload, nextIndex)
				if !ok || nextUnit < 0xDC00 || nextUnit > 0xDFFF {
					return false
				}
				index = nextIndex + 5
			case unit >= 0xDC00 && unit <= 0xDFFF:
				return false
			default:
				index += 5
			}
		}
	}
	return true
}

func jsonUnicodeEscapeUnit(payload []byte, index int) (uint16, bool) {
	if index+6 > len(payload) || payload[index] != '\\' || payload[index+1] != 'u' {
		return 0, false
	}
	value, err := strconv.ParseUint(string(payload[index+2:index+6]), 16, 16)
	if err != nil {
		return 0, false
	}
	return uint16(value), true
}

func candidateValueMatches(value any, expected candidateFieldType) bool {
	switch expected {
	case candidateString:
		_, ok := value.(string)
		return ok
	case candidateInteger:
		number, ok := value.(json.Number)
		if !ok {
			return false
		}
		_, err := strconv.ParseInt(number.String(), 10, 64)
		return err == nil
	case candidateNumber:
		_, ok := value.(json.Number)
		return ok
	default:
		return false
	}
}

func scalarString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case json.Number:
		return typed.String()
	case bool:
		return strconv.FormatBool(typed)
	default:
		encoded, _ := json.Marshal(typed)
		return string(encoded)
	}
}

func encodeCandidateObject(fields map[string]string) []byte {
	encoded, _ := json.Marshal(fields)
	return encoded
}

func iterateJSONArray(payload []byte, maxRecords int, visit func(json.RawMessage) error) error {
	if len(payload) < 2 || payload[0] != '[' || maxRecords < 1 || visit == nil {
		return ErrInvalidInput
	}
	position := 1
	skipJSONWhitespace(payload, &position)
	if position < len(payload) && payload[position] == ']' {
		position++
		skipJSONWhitespace(payload, &position)
		if position != len(payload) {
			return ErrInvalidInput
		}
		return nil
	}
	rows := 0
	for {
		if rows >= maxRecords {
			return ErrInvalidInput
		}
		start := position
		depth := 0
		inString := false
		escaped := false
		for position < len(payload) {
			value := payload[position]
			if inString {
				if escaped {
					escaped = false
				} else if value == '\\' {
					escaped = true
				} else if value == '"' {
					inString = false
				}
				position++
				continue
			}
			switch value {
			case '"':
				inString = true
				position++
			case '{', '[':
				depth++
				position++
			case '}':
				if depth == 0 {
					return ErrInvalidInput
				}
				depth--
				position++
			case ']':
				if depth == 0 {
					goto recordEnd
				}
				depth--
				position++
			case ',':
				if depth == 0 {
					goto recordEnd
				}
				position++
			default:
				position++
			}
		}
	recordEnd:
		if inString || escaped || depth != 0 {
			return ErrInvalidInput
		}
		end := position
		for end > start && isJSONWhitespace(payload[end-1]) {
			end--
		}
		if end <= start || end-start > ingest.MaxRecordBytes {
			return ErrInvalidInput
		}
		if err := visit(json.RawMessage(payload[start:end])); err != nil {
			return err
		}
		rows++
		skipJSONWhitespace(payload, &position)
		if position >= len(payload) {
			return ErrInvalidInput
		}
		if payload[position] == ',' {
			position++
			skipJSONWhitespace(payload, &position)
			if position >= len(payload) || payload[position] == ']' {
				return ErrInvalidInput
			}
			continue
		}
		if payload[position] == ']' {
			position++
			skipJSONWhitespace(payload, &position)
			if position != len(payload) {
				return ErrInvalidInput
			}
			return nil
		}
		return ErrInvalidInput
	}
}

func skipJSONWhitespace(payload []byte, position *int) {
	for *position < len(payload) && isJSONWhitespace(payload[*position]) {
		*position++
	}
}

func isJSONWhitespace(value byte) bool {
	return value == ' ' || value == '\t' || value == '\n' || value == '\r'
}

func parseExercise(value string) (int, error) {
	if len(value) != 4 {
		return 0, ErrInvalidRecord
	}
	year, err := strconv.Atoi(value)
	if err != nil || year < 1800 || year > 9999 {
		return 0, ErrInvalidRecord
	}
	return year, nil
}

func sourceKey(parts []string) (string, error) {
	if len(parts) < 1 {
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
	sort.Strings(values)
	return ImportSummary{SourceID: SourceID, DatasetID: datasetID, Rows: rows, Exercises: values,
		SourceSchemaVerified: false, Complete: false, Completeness: "unknown"}
}

func validSourceURL(raw string) bool {
	if raw == "" {
		return true
	}
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme == "https" && strings.EqualFold(parsed.Hostname(), OfficialAPIHost) &&
		parsed.User == nil && parsed.Fragment == "" && parsed.RawQuery == "" && (parsed.Port() == "" || parsed.Port() == "443")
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
