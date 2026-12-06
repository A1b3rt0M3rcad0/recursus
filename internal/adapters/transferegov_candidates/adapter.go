// Package transferegov_candidates parses bounded, explicitly unverified
// Transferegov candidate payloads. Candidate rows are never canonical writes.
package transferegov_candidates

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/transform"
)

const (
	DefaultMaxBytes   = int64(16 << 20)
	MaximumBytes      = int64(64 << 20)
	DefaultMaxRecords = 100_000
	MaximumColumns    = 4096
	MaximumRowBytes   = 1 << 20
)

var (
	ErrInvalidInput  = errors.New("invalid Transferegov candidate input")
	ErrInvalidRecord = errors.New("invalid Transferegov candidate record")
	ErrSchemaDrift   = errors.New("Transferegov candidate schema differs from local fixture contract")
	ErrTooLarge      = errors.New("Transferegov candidate input exceeds configured limit")
	ErrHandler       = errors.New("Transferegov candidate handler failed")
)

type Contract struct {
	SourceID            string
	DatasetID           string
	CandidateEntityType string
	KeyFields           []string
	CandidateFields     []string
	CandidateTypes      map[string]string
	RelationshipFields  []string
}

type Options struct {
	ObservedAt        time.Time
	PageNumber        int
	CursorFingerprint string
	Encoding          string
	Delimiter         rune
	MaxBytes          int64
	MaxRecords        int
}

type Record struct {
	SourceID            string            `json:"source_id"`
	DatasetID           string            `json:"dataset_id"`
	ExternalKey         string            `json:"external_key"`
	EntityType          string            `json:"entity_type"`
	CandidateEntityType string            `json:"candidate_entity_type"`
	ObservedAt          time.Time         `json:"observed_at"`
	SourceFields        map[string]string `json:"source_fields"`
	Fields              json.RawMessage   `json:"fields"`
	Locator             json.RawMessage   `json:"locator"`
	SchemaFingerprint   string            `json:"schema_fingerprint"`
}

type Summary struct {
	SourceID             string `json:"source_id"`
	DatasetID            string `json:"dataset_id"`
	Rows                 int    `json:"rows"`
	SourceSchemaVerified bool   `json:"source_schema_verified"`
	Complete             bool   `json:"complete"`
	Completeness         string `json:"completeness"`
	SchemaFingerprint    string `json:"schema_fingerprint"`
}

type Handler func(Record) error

func StreamJSON(ctx context.Context, contract Contract, input io.Reader, options Options, emit Handler) (Summary, error) {
	if ctx == nil || input == nil || emit == nil || !validContract(contract) || !validOptions(options, false) {
		return Summary{}, ErrInvalidInput
	}
	options = defaultOptions(options)
	payload, err := readBounded(input, options)
	if err != nil {
		return Summary{}, err
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 {
		return Summary{}, ErrInvalidInput
	}
	if !utf8.Valid(trimmed) {
		return Summary{}, ErrInvalidInput
	}
	if bytes.IndexByte(trimmed, 0) >= 0 || !validJSONUnicodeEscapes(trimmed) {
		return Summary{}, ErrInvalidInput
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	rows, fingerprint := 0, ""
	consume := func(raw json.RawMessage) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if rows >= options.MaxRecords || len(raw) == 0 || len(raw) > MaximumRowBytes {
			return ErrInvalidInput
		}
		fields, actualTypes, err := decodeObject(raw)
		if err != nil {
			return ErrInvalidRecord
		}
		keys := sortedKeys(fields)
		if !sameFields(keys, contract.CandidateFields) {
			return ErrSchemaDrift
		}
		if !validJSONTypes(contract, fields, actualTypes) {
			return ErrInvalidRecord
		}
		rowFingerprint := SchemaFingerprintWithTypes(keys, contract.CandidateTypes)
		if fingerprint == "" {
			fingerprint = rowFingerprint
		} else if fingerprint != rowFingerprint {
			return ErrSchemaDrift
		}
		record, err := mapRecord(contract, fields, rows+1, options, fingerprint)
		if err != nil {
			return err
		}
		if err := emit(record); err != nil {
			if errors.Is(err, context.Canceled) {
				return context.Canceled
			}
			if errors.Is(err, context.DeadlineExceeded) {
				return context.DeadlineExceeded
			}
			return ErrHandler
		}
		rows++
		return nil
	}

	switch trimmed[0] {
	case '{':
		var object json.RawMessage
		if len(trimmed) > MaximumRowBytes || decoder.Decode(&object) != nil {
			return Summary{}, ErrInvalidInput
		}
		if err := consume(object); err != nil {
			return partial(contract, rows, fingerprint), err
		}
	case '[':
		if _, err := decoder.Token(); err != nil {
			return Summary{}, ErrInvalidInput
		}
		for decoder.More() {
			var object json.RawMessage
			if err := decoder.Decode(&object); err != nil {
				return partial(contract, rows, fingerprint), ErrInvalidInput
			}
			if err := consume(object); err != nil {
				return partial(contract, rows, fingerprint), err
			}
		}
		if closing, err := decoder.Token(); err != nil || closing != json.Delim(']') {
			return partial(contract, rows, fingerprint), ErrInvalidInput
		}
	default:
		return Summary{}, ErrInvalidInput
	}
	var trailing json.RawMessage
	if decoder.Decode(&trailing) != io.EOF || rows == 0 {
		return partial(contract, rows, fingerprint), ErrInvalidInput
	}
	return Summary{SourceID: contract.SourceID, DatasetID: contract.DatasetID, Rows: rows, Completeness: "unknown", SchemaFingerprint: fingerprint}, nil
}

func StreamCSV(ctx context.Context, contract Contract, input io.Reader, options Options, emit Handler) (Summary, error) {
	if ctx == nil || input == nil || emit == nil || !validContract(contract) || !validOptions(options, true) {
		return Summary{}, ErrInvalidInput
	}
	options = defaultOptions(options)
	payload, err := readBounded(input, options)
	if err != nil {
		return Summary{}, err
	}
	text, err := decodeText(payload, options.Encoding)
	if err != nil || strings.IndexByte(text, 0) >= 0 {
		return Summary{}, ErrInvalidInput
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = options.Delimiter
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil || len(header) == 0 || len(header) > MaximumColumns {
		return Summary{}, ErrInvalidInput
	}
	for index := range header {
		header[index] = normalizeName(header[index])
	}
	if hasDuplicates(header) || !sameFields(header, contract.CandidateFields) {
		return Summary{}, ErrSchemaDrift
	}
	fingerprint := SchemaFingerprintWithTypes(header, contract.CandidateTypes)
	rows := 0
	for {
		if err := ctx.Err(); err != nil {
			return partial(contract, rows, fingerprint), err
		}
		values, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(values) != len(header) || rows >= options.MaxRecords || recordSize(values) > MaximumRowBytes {
			return partial(contract, rows, fingerprint), ErrInvalidInput
		}
		fields := make(map[string]string, len(header))
		for index, name := range header {
			fields[name] = values[index]
		}
		if !validCSVTypes(contract, fields) {
			return partial(contract, rows, fingerprint), ErrInvalidRecord
		}
		record, err := mapRecord(contract, fields, rows+1, options, fingerprint)
		if err != nil {
			return partial(contract, rows, fingerprint), err
		}
		if err := emit(record); err != nil {
			if errors.Is(err, context.Canceled) {
				return partial(contract, rows, fingerprint), context.Canceled
			}
			if errors.Is(err, context.DeadlineExceeded) {
				return partial(contract, rows, fingerprint), context.DeadlineExceeded
			}
			return partial(contract, rows, fingerprint), ErrHandler
		}
		rows++
	}
	if rows == 0 {
		return Summary{}, ErrInvalidInput
	}
	return Summary{SourceID: contract.SourceID, DatasetID: contract.DatasetID, Rows: rows, Completeness: "unknown", SchemaFingerprint: fingerprint}, nil
}

func mapRecord(contract Contract, sourceFields map[string]string, row int, options Options, fingerprint string) (Record, error) {
	if hasNULField(sourceFields) {
		return Record{}, ErrInvalidRecord
	}
	for _, name := range contract.CandidateFields {
		if strings.TrimSpace(sourceFields[name]) == "" {
			return Record{}, ErrInvalidRecord
		}
	}
	parts := make([]string, 0, len(contract.KeyFields))
	for _, name := range contract.KeyFields {
		value := strings.TrimSpace(sourceFields[name])
		if value == "" || len(value) > 256 || strings.ContainsAny(value, "\x00\r\n") {
			return Record{}, ErrInvalidRecord
		}
		parts = append(parts, url.QueryEscape(value))
	}
	observedAt := options.ObservedAt.UTC()
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	fields, err := json.Marshal(map[string]any{
		"candidate_entity_type":         contract.CandidateEntityType,
		"candidate_schema_verified":     false,
		"candidate_fields":              sourceFields,
		"candidate_relationship_fields": contract.RelationshipFields,
	})
	if err != nil {
		return Record{}, ErrInvalidInput
	}
	page := options.PageNumber
	if page == 0 {
		page = 1
	}
	locator, err := json.Marshal(map[string]any{
		"format": "candidate", "page_number": page, "row_number": row,
		"schema_fingerprint": fingerprint, "cursor_fingerprint": options.CursorFingerprint,
	})
	if err != nil {
		return Record{}, ErrInvalidInput
	}
	externalKey := strings.Join(parts, ":")
	if len(externalKey) > 512 {
		return Record{}, ErrInvalidRecord
	}
	return Record{
		SourceID: contract.SourceID, DatasetID: contract.DatasetID,
		ExternalKey: externalKey, EntityType: "administrative_observation",
		CandidateEntityType: contract.CandidateEntityType, ObservedAt: observedAt,
		SourceFields: cloneFields(sourceFields), Fields: fields, Locator: locator, SchemaFingerprint: fingerprint,
	}, nil
}

func hasNULField(fields map[string]string) bool {
	for name, value := range fields {
		if strings.IndexByte(name, 0) >= 0 || strings.IndexByte(value, 0) >= 0 {
			return true
		}
	}
	return false
}

type Orphan struct {
	DatasetID     string `json:"dataset_id"`
	ExternalKey   string `json:"external_key"`
	Relationship  string `json:"relationship"`
	UnresolvedKey string `json:"unresolved_key"`
}

// FindOrphans compares exact identifier fields only; it never falls back to
// names, amounts, or file names.
func FindOrphans(children, parents []Record, childField, parentField string) []Orphan {
	parentKeys := make(map[string]struct{}, len(parents))
	for _, parent := range parents {
		if value := strings.TrimSpace(parent.SourceFields[parentField]); value != "" {
			parentKeys[value] = struct{}{}
		}
	}
	var result []Orphan
	for _, child := range children {
		key := strings.TrimSpace(child.SourceFields[childField])
		if key == "" {
			continue
		}
		if _, found := parentKeys[key]; !found {
			result = append(result, Orphan{DatasetID: child.DatasetID, ExternalKey: child.ExternalKey, Relationship: childField + " -> " + parentField, UnresolvedKey: key})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ExternalKey < result[j].ExternalKey })
	return result
}

type OverlapReport struct {
	Status         string   `json:"status"`
	SharedCount    int      `json:"shared_count"`
	LeftOnlyCount  int      `json:"left_only_count"`
	RightOnlyCount int      `json:"right_only_count"`
	SharedIDs      []string `json:"shared_ids,omitempty"`
}

// CompareIdentifiers measures overlap only when equivalence of the two ID
// namespaces has been verified; otherwise no comparison is claimed.
func CompareIdentifiers(left, right []Record, leftField, rightField string, verifiedEquivalent bool) OverlapReport {
	if !verifiedEquivalent || leftField == "" || rightField == "" {
		return OverlapReport{Status: "UNKNOWN_UNVERIFIED"}
	}
	leftIDs, rightIDs := identifierSet(left, leftField), identifierSet(right, rightField)
	shared := make([]string, 0)
	for id := range leftIDs {
		if _, found := rightIDs[id]; found {
			shared = append(shared, id)
		}
	}
	sort.Strings(shared)
	return OverlapReport{Status: "MEASURED_EXACT_ID", SharedCount: len(shared), LeftOnlyCount: len(leftIDs) - len(shared), RightOnlyCount: len(rightIDs) - len(shared), SharedIDs: shared}
}

func SchemaFingerprint(fields []string) string {
	data, _ := json.Marshal(fields)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// SchemaFingerprintWithTypes fingerprints both the normalized candidate field
// names and their declared candidate types.
func SchemaFingerprintWithTypes(fields []string, types map[string]string) string {
	type fieldType struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	ordered := append([]string(nil), fields...)
	sort.Strings(ordered)
	values := make([]fieldType, 0, len(ordered))
	for _, field := range ordered {
		values = append(values, fieldType{Name: field, Type: types[field]})
	}
	data, _ := json.Marshal(values)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// CloneContract returns a copy whose mutable fields do not alias its source.
func CloneContract(contract Contract) Contract {
	contract.KeyFields = append([]string(nil), contract.KeyFields...)
	contract.CandidateFields = append([]string(nil), contract.CandidateFields...)
	contract.RelationshipFields = append([]string(nil), contract.RelationshipFields...)
	if contract.CandidateTypes != nil {
		cloned := make(map[string]string, len(contract.CandidateTypes))
		for field, valueType := range contract.CandidateTypes {
			cloned[field] = valueType
		}
		contract.CandidateTypes = cloned
	}
	return contract
}

func validContract(contract Contract) bool {
	if contract.SourceID == "" || contract.DatasetID == "" || contract.CandidateEntityType == "" || len(contract.KeyFields) == 0 || len(contract.CandidateFields) == 0 ||
		len(contract.CandidateFields) > MaximumColumns || len(contract.KeyFields) > len(contract.CandidateFields) || hasDuplicates(contract.CandidateFields) || hasDuplicates(contract.KeyFields) || len(contract.CandidateTypes) != len(contract.CandidateFields) {
		return false
	}
	for _, field := range append(append([]string{}, contract.KeyFields...), contract.CandidateFields...) {
		if field == "" || field != normalizeName(field) {
			return false
		}
	}
	for _, field := range contract.CandidateFields {
		switch contract.CandidateTypes[field] {
		case "string", "number", "integer":
		default:
			return false
		}
	}
	for _, key := range contract.KeyFields {
		if !contains(contract.CandidateFields, key) {
			return false
		}
	}
	return true
}

func validOptions(options Options, csvInput bool) bool {
	maxBytes, maxRecords := options.MaxBytes, options.MaxRecords
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	}
	if maxRecords == 0 {
		maxRecords = DefaultMaxRecords
	}
	if maxBytes < 1 || maxBytes > MaximumBytes || maxRecords < 1 || maxRecords > DefaultMaxRecords || options.PageNumber < 0 ||
		(options.CursorFingerprint != "" && len(options.CursorFingerprint) != 64) || strings.ContainsAny(options.CursorFingerprint, "\x00\r\n") {
		return false
	}
	if options.CursorFingerprint != "" {
		if _, err := hex.DecodeString(options.CursorFingerprint); err != nil {
			return false
		}
	}
	if !csvInput {
		return true
	}
	if !utf8.ValidRune(options.Delimiter) || options.Delimiter == utf8.RuneError || options.Delimiter == 0 ||
		options.Delimiter == '"' || options.Delimiter == '\r' || options.Delimiter == '\n' {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(options.Encoding)) {
	case "utf-8", "utf8", "latin-1", "latin1":
		return true
	default:
		return false
	}
}

func defaultOptions(options Options) Options {
	if options.MaxBytes == 0 {
		options.MaxBytes = DefaultMaxBytes
	}
	if options.MaxRecords == 0 {
		options.MaxRecords = DefaultMaxRecords
	}
	return options
}

func readBounded(input io.Reader, options Options) ([]byte, error) {
	limit := options.MaxBytes
	if limit == 0 {
		limit = DefaultMaxBytes
	}
	payload, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil {
		return nil, ErrInvalidInput
	}
	if int64(len(payload)) > limit {
		return nil, ErrTooLarge
	}
	return payload, nil
}

func decodeText(payload []byte, encoding string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "utf-8", "utf8":
		if !utf8.Valid(payload) {
			return "", ErrInvalidInput
		}
		return string(payload), nil
	case "latin-1", "latin1":
		value, _, err := transform.Bytes(charmap.ISO8859_1.NewDecoder(), payload)
		return string(value), err
	default:
		return "", ErrInvalidInput
	}
}

func decodeObject(raw json.RawMessage) (map[string]string, map[string]string, error) {
	if !validJSONUnicodeEscapes(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return nil, nil, ErrInvalidRecord
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, nil, ErrInvalidRecord
	}
	fields := make(map[string]string)
	actualTypes := make(map[string]string)
	for decoder.More() {
		keyToken, err := decoder.Token()
		key, ok := keyToken.(string)
		if err != nil || !ok || strings.TrimSpace(key) == "" || len(key) > 128 {
			return nil, nil, ErrInvalidRecord
		}
		key = normalizeName(key)
		if _, exists := fields[key]; exists || len(fields) >= MaximumColumns {
			return nil, nil, ErrInvalidRecord
		}
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, nil, ErrInvalidRecord
		}
		switch typed := value.(type) {
		case nil:
			fields[key] = ""
			actualTypes[key] = "null"
		case string:
			fields[key] = typed
			actualTypes[key] = "string"
		case json.Number:
			fields[key] = typed.String()
			actualTypes[key] = "number"
			if integerLiteral(typed.String()) {
				actualTypes[key] = "integer"
			}
		case bool:
			fields[key] = strconv.FormatBool(typed)
			actualTypes[key] = "boolean"
		default:
			return nil, nil, ErrInvalidRecord
		}
	}
	if closing, err := decoder.Token(); err != nil || closing != json.Delim('}') {
		return nil, nil, ErrInvalidRecord
	}
	var trailing json.RawMessage
	if decoder.Decode(&trailing) != io.EOF {
		return nil, nil, ErrInvalidRecord
	}
	return fields, actualTypes, nil
}

// validJSONUnicodeEscapes rejects U+0000 and unpaired UTF-16 surrogate
// escapes before encoding/json can replace malformed surrogates with U+FFFD.
func validJSONUnicodeEscapes(raw []byte) bool {
	inString := false
	for index := 0; index < len(raw); index++ {
		if !inString {
			if raw[index] == '"' {
				inString = true
			}
			continue
		}
		switch raw[index] {
		case '"':
			inString = false
		case '\\':
			if index+1 >= len(raw) {
				return false
			}
			if raw[index+1] != 'u' {
				index++
				continue
			}
			codeUnit, ok := parseJSONCodeUnit(raw, index+2)
			if !ok {
				return false
			}
			switch {
			case codeUnit == 0:
				return false
			case codeUnit >= 0xD800 && codeUnit <= 0xDBFF:
				lowStart := index + 6
				if lowStart+6 > len(raw) || raw[lowStart] != '\\' || raw[lowStart+1] != 'u' {
					return false
				}
				low, valid := parseJSONCodeUnit(raw, lowStart+2)
				if !valid || low < 0xDC00 || low > 0xDFFF {
					return false
				}
				index += 11
			case codeUnit >= 0xDC00 && codeUnit <= 0xDFFF:
				return false
			default:
				index += 5
			}
		}
	}
	return !inString
}

func parseJSONCodeUnit(raw []byte, start int) (uint16, bool) {
	if start+4 > len(raw) {
		return 0, false
	}
	var value uint16
	for _, digit := range raw[start : start+4] {
		value <<= 4
		switch {
		case digit >= '0' && digit <= '9':
			value |= uint16(digit - '0')
		case digit >= 'a' && digit <= 'f':
			value |= uint16(digit-'a') + 10
		case digit >= 'A' && digit <= 'F':
			value |= uint16(digit-'A') + 10
		default:
			return 0, false
		}
	}
	return value, true
}

func validJSONTypes(contract Contract, fields, actualTypes map[string]string) bool {
	for _, field := range contract.CandidateFields {
		expected, actual := contract.CandidateTypes[field], actualTypes[field]
		switch expected {
		case "string":
			if actual != "string" {
				return false
			}
		case "number":
			if actual != "integer" && actual != "number" {
				return false
			}
		case "integer":
			if actual != "integer" {
				return false
			}
		default:
			return false
		}
		if strings.TrimSpace(fields[field]) == "" {
			return false
		}
	}
	return true
}

func validCSVTypes(contract Contract, fields map[string]string) bool {
	for _, field := range contract.CandidateFields {
		value := strings.TrimSpace(fields[field])
		if value == "" {
			return false
		}
		switch contract.CandidateTypes[field] {
		case "string":
			continue
		case "integer":
			if _, err := strconv.ParseInt(value, 10, 64); err != nil {
				return false
			}
		case "number":
			parsed, err := strconv.ParseFloat(value, 64)
			if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func integerLiteral(value string) bool {
	if value == "" {
		return false
	}
	for index, char := range value {
		if char == '-' && index == 0 {
			continue
		}
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func sameFields(fields, expected []string) bool {
	if len(fields) != len(expected) {
		return false
	}
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		seen[normalizeName(field)] = struct{}{}
	}
	for _, field := range expected {
		if _, ok := seen[normalizeName(field)]; !ok {
			return false
		}
	}
	return true
}

func sortedKeys(fields map[string]string) []string {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func normalizeName(value string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(value, "\ufeff")))
}

func hasDuplicates(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			return true
		}
		seen[value] = struct{}{}
	}
	return false
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func recordSize(values []string) int {
	total := 0
	for _, value := range values {
		total += len(value)
		if total > MaximumRowBytes {
			return total
		}
	}
	return total
}

func cloneFields(fields map[string]string) map[string]string {
	result := make(map[string]string, len(fields))
	for key, value := range fields {
		result[key] = value
	}
	return result
}

func partial(contract Contract, rows int, fingerprint string) Summary {
	return Summary{SourceID: contract.SourceID, DatasetID: contract.DatasetID, Rows: rows, Completeness: "unknown", SchemaFingerprint: fingerprint}
}

func identifierSet(records []Record, field string) map[string]struct{} {
	result := make(map[string]struct{})
	for _, record := range records {
		if value := strings.TrimSpace(record.SourceFields[field]); value != "" {
			result[value] = struct{}{}
		}
	}
	return result
}
