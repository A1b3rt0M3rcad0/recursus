// Package sc_candidates validates bounded, explicitly unverified SC-01/SC-02
// CSV layouts. It produces candidate observations only; it never writes
// canonical financial records.
package sc_candidates

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	textencoding "golang.org/x/text/encoding"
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
	DefaultMaxRecords = 10_000
	MaximumColumns    = 4096
	MaximumRowBytes   = 1 << 20
)

var (
	ErrInvalidInput  = errors.New("invalid state transfer candidate input")
	ErrInvalidRecord = errors.New("invalid state transfer candidate record")
	ErrSchemaDrift   = errors.New("state transfer candidate schema differs from the selected layout")
	ErrTooLarge      = errors.New("state transfer candidate input exceeds configured limit")
	ErrHandler       = errors.New("state transfer candidate handler failed")
)

type Contract struct {
	SourceID            string
	DatasetID           string
	CandidateEntityType string
	LayoutVersion       string
	CandidateFields     []string
	CandidateTypes      map[string]string
	KeyFields           []string
	RelationshipFields  []string
	MoneyFields         []string
	DateFields          []string
	StageField          string
}

type Options struct {
	Exercise           int
	LayoutVersion      string
	Encoding           string
	Delimiter          rune
	HeaderRow          int
	DecimalSeparator   rune
	ThousandsSeparator rune
	DateLayouts        []string
	ObservedAt         time.Time
	MaxBytes           int64
	MaxRecords         int
}

type Record struct {
	SourceID            string            `json:"source_id"`
	DatasetID           string            `json:"dataset_id"`
	ExternalKey         string            `json:"external_key"`
	EntityType          string            `json:"entity_type"`
	CandidateEntityType string            `json:"candidate_entity_type"`
	LayoutVersion       string            `json:"layout_version"`
	Exercise            int               `json:"exercise"`
	RowNumber           int               `json:"row_number"`
	ObservedAt          time.Time         `json:"observed_at"`
	SourceFields        map[string]string `json:"source_fields"`
	NormalizedAmounts   map[string]string `json:"normalized_amounts"`
	ExecutionStage      string            `json:"execution_stage,omitempty"`
	SchemaFingerprint   string            `json:"schema_fingerprint"`
}

type Summary struct {
	SourceID             string `json:"source_id"`
	DatasetID            string `json:"dataset_id"`
	Exercise             int    `json:"exercise"`
	LayoutVersion        string `json:"layout_version"`
	Rows                 int    `json:"rows"`
	SourceSchemaVerified bool   `json:"source_schema_verified"`
	Complete             bool   `json:"complete"`
	Completeness         string `json:"completeness"`
	SchemaFingerprint    string `json:"schema_fingerprint"`
}

type Handler func(Record) error

type Orphan struct {
	DatasetID     string `json:"dataset_id"`
	ExternalKey   string `json:"external_key"`
	Relationship  string `json:"relationship"`
	UnresolvedKey string `json:"unresolved_key"`
}

// StreamCSV validates one declared candidate layout. LayoutVersion is a
// caller-selected local mapping version, not a claim about the source's schema.
func StreamCSV(ctx context.Context, contract Contract, input io.Reader, options Options, emit Handler) (Summary, error) {
	if ctx == nil || input == nil || emit == nil || !validContract(contract) || !validOptions(contract, options) {
		return Summary{}, ErrInvalidInput
	}
	options = defaults(options)
	decoded := decodeReader(input, options.Encoding, options.MaxBytes)
	limitedRecords := &recordLimitReader{
		reader: decoded, delimiter: byte(options.Delimiter), maxBytes: MaximumRowBytes,
		recordFields: 1, fieldStart: true,
	}
	reader := csv.NewReader(limitedRecords)
	reader.Comma = options.Delimiter
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = false
	var header []string
	var err error
	for row := 1; row <= options.HeaderRow; row++ {
		header, err = reader.Read()
		if errors.Is(err, ErrTooLarge) {
			return Summary{}, ErrTooLarge
		}
		if err != nil {
			return Summary{}, ErrInvalidInput
		}
		if row < options.HeaderRow {
			header = nil
		}
	}
	if len(header) == 0 || len(header) > MaximumColumns {
		return Summary{}, ErrInvalidInput
	}
	for index := range header {
		header[index] = normalizeName(header[index])
	}
	if hasDuplicates(header) || !sameFields(header, contract.CandidateFields) {
		return Summary{}, ErrSchemaDrift
	}
	fingerprint := SchemaFingerprint(contract.CandidateFields, contract.CandidateTypes)
	rows := 0
	observedAt := options.ObservedAt.UTC()
	for {
		if err := ctx.Err(); err != nil {
			return partial(contract, options, rows, fingerprint), err
		}
		values, readErr := reader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if errors.Is(readErr, ErrTooLarge) {
			return partial(contract, options, rows, fingerprint), ErrTooLarge
		}
		if readErr != nil || len(values) != len(header) || rows >= options.MaxRecords || recordSize(values) > MaximumRowBytes {
			return partial(contract, options, rows, fingerprint), ErrInvalidInput
		}
		fields := make(map[string]string, len(header))
		for index, name := range header {
			fields[name] = values[index]
		}
		amounts, stage, err := validateRow(contract, fields, options)
		if err != nil {
			return partial(contract, options, rows, fingerprint), err
		}
		externalKey, err := externalKey(contract, fields, options.Exercise, stage)
		if err != nil {
			return partial(contract, options, rows, fingerprint), err
		}
		record := Record{
			SourceID: contract.SourceID, DatasetID: contract.DatasetID, ExternalKey: externalKey,
			EntityType: "administrative_observation", CandidateEntityType: contract.CandidateEntityType,
			LayoutVersion: contract.LayoutVersion, Exercise: options.Exercise, RowNumber: options.HeaderRow + rows + 1,
			ObservedAt: observedAt, SourceFields: cloneFields(fields), NormalizedAmounts: amounts,
			ExecutionStage: stage, SchemaFingerprint: fingerprint,
		}
		if err := emit(record); err != nil {
			if errors.Is(err, context.Canceled) {
				return partial(contract, options, rows, fingerprint), context.Canceled
			}
			if errors.Is(err, context.DeadlineExceeded) {
				return partial(contract, options, rows, fingerprint), context.DeadlineExceeded
			}
			return partial(contract, options, rows, fingerprint), ErrHandler
		}
		rows++
	}
	if rows == 0 {
		return Summary{}, ErrInvalidInput
	}
	return Summary{
		SourceID: contract.SourceID, DatasetID: contract.DatasetID, Exercise: options.Exercise,
		LayoutVersion: contract.LayoutVersion, Rows: rows, Completeness: "unknown", SchemaFingerprint: fingerprint,
	}, nil
}

func FindOrphans(children, parents []Record, childField, parentField string) []Orphan {
	type relationshipKey struct {
		exercise int
		value    string
	}
	parentKeys := make(map[relationshipKey]struct{}, len(parents))
	for _, parent := range parents {
		if value := strings.TrimSpace(parent.SourceFields[parentField]); value != "" {
			parentKeys[relationshipKey{exercise: parent.Exercise, value: value}] = struct{}{}
		}
	}
	result := make([]Orphan, 0)
	for _, child := range children {
		key := strings.TrimSpace(child.SourceFields[childField])
		if key == "" {
			continue
		}
		if _, found := parentKeys[relationshipKey{exercise: child.Exercise, value: key}]; !found {
			result = append(result, Orphan{DatasetID: child.DatasetID, ExternalKey: child.ExternalKey,
				Relationship: childField + " -> " + parentField, UnresolvedKey: key})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ExternalKey < result[j].ExternalKey })
	return result
}

func SchemaFingerprint(fields []string, types map[string]string) string {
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

func CloneContract(contract Contract) Contract {
	contract.CandidateFields = append([]string(nil), contract.CandidateFields...)
	contract.KeyFields = append([]string(nil), contract.KeyFields...)
	contract.RelationshipFields = append([]string(nil), contract.RelationshipFields...)
	contract.MoneyFields = append([]string(nil), contract.MoneyFields...)
	contract.DateFields = append([]string(nil), contract.DateFields...)
	if contract.CandidateTypes != nil {
		copy := make(map[string]string, len(contract.CandidateTypes))
		for field, fieldType := range contract.CandidateTypes {
			copy[field] = fieldType
		}
		contract.CandidateTypes = copy
	}
	return contract
}

func validContract(contract Contract) bool {
	if contract.SourceID == "" || contract.DatasetID == "" || contract.CandidateEntityType == "" || contract.LayoutVersion == "" ||
		len(contract.CandidateFields) == 0 || len(contract.CandidateFields) > MaximumColumns || len(contract.KeyFields) == 0 ||
		len(contract.CandidateTypes) != len(contract.CandidateFields) || hasDuplicates(contract.CandidateFields) ||
		hasDuplicates(contract.KeyFields) || hasDuplicates(contract.RelationshipFields) || hasDuplicates(contract.MoneyFields) || hasDuplicates(contract.DateFields) {
		return false
	}
	for _, field := range contract.CandidateFields {
		if field == "" || normalizeName(field) != field {
			return false
		}
		switch contract.CandidateTypes[field] {
		case "string", "integer", "number":
		default:
			return false
		}
	}
	for _, field := range contract.KeyFields {
		if !contains(contract.CandidateFields, field) || contract.CandidateTypes[field] != "string" {
			return false
		}
	}
	for _, field := range contract.RelationshipFields {
		if !contains(contract.CandidateFields, field) || contract.CandidateTypes[field] != "string" {
			return false
		}
	}
	for _, field := range contract.MoneyFields {
		if !contains(contract.CandidateFields, field) || contract.CandidateTypes[field] != "number" {
			return false
		}
	}
	for _, field := range contract.DateFields {
		if !contains(contract.CandidateFields, field) || contract.CandidateTypes[field] != "string" {
			return false
		}
	}
	if contract.StageField != "" && (!contains(contract.CandidateFields, contract.StageField) || contract.CandidateTypes[contract.StageField] != "string") {
		return false
	}
	return true
}

func validOptions(contract Contract, options Options) bool {
	maxBytes, maxRecords := options.MaxBytes, options.MaxRecords
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	}
	if maxRecords == 0 {
		maxRecords = DefaultMaxRecords
	}
	if options.Exercise < 1900 || options.Exercise > 2200 || options.LayoutVersion != contract.LayoutVersion ||
		options.ObservedAt.IsZero() ||
		maxBytes < 1 || maxBytes > MaximumBytes || maxRecords < 1 || maxRecords > DefaultMaxRecords ||
		options.HeaderRow < 0 || options.HeaderRow > 100 ||
		!utf8.ValidRune(options.Delimiter) || options.Delimiter == utf8.RuneError || options.Delimiter == 0 ||
		options.Delimiter > 127 || options.Delimiter == '"' || options.Delimiter == '\r' || options.Delimiter == '\n' {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(options.Encoding)) {
	case "utf-8", "utf8", "latin-1", "latin1":
	default:
		return false
	}
	if len(contract.MoneyFields) > 0 && (options.DecimalSeparator != '.' && options.DecimalSeparator != ',' ||
		options.ThousandsSeparator != 0 && options.ThousandsSeparator != '.' && options.ThousandsSeparator != ',' ||
		options.DecimalSeparator == options.ThousandsSeparator) {
		return false
	}
	if len(contract.DateFields) > 0 {
		if len(options.DateLayouts) == 0 || len(options.DateLayouts) > 8 {
			return false
		}
		for _, layout := range options.DateLayouts {
			if layout == "" || len(layout) > 128 {
				return false
			}
		}
	}
	return true
}

func defaults(options Options) Options {
	if options.MaxBytes == 0 {
		options.MaxBytes = DefaultMaxBytes
	}
	if options.MaxRecords == 0 {
		options.MaxRecords = DefaultMaxRecords
	}
	if options.HeaderRow == 0 {
		options.HeaderRow = 1
	}
	return options
}

func decodeReader(input io.Reader, encoding string, maxBytes int64) io.Reader {
	bounded := &maxBytesReader{reader: input, maxBytes: maxBytes}
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "utf-8", "utf8":
		return transform.NewReader(bounded, textencoding.UTF8Validator)
	case "latin-1", "latin1":
		return transform.NewReader(bounded, charmap.ISO8859_1.NewDecoder())
	default:
		return strings.NewReader("")
	}
}

type maxBytesReader struct {
	reader   io.Reader
	maxBytes int64
	read     int64
	terminal error
}

func (reader *maxBytesReader) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	if reader.terminal != nil {
		return 0, reader.terminal
	}
	if reader.read >= reader.maxBytes {
		var extra [1]byte
		n, err := reader.reader.Read(extra[:])
		if n > 0 {
			reader.terminal = ErrTooLarge
			return 0, reader.terminal
		}
		if err != nil {
			reader.terminal = err
		}
		return 0, err
	}
	remaining := reader.maxBytes - reader.read
	if int64(len(buffer)) > remaining {
		buffer = buffer[:remaining]
	}
	n, err := reader.reader.Read(buffer)
	reader.read += int64(n)
	return n, err
}

type recordLimitReader struct {
	reader       io.Reader
	delimiter    byte
	maxBytes     int
	recordBytes  int
	recordFields int
	fieldStart   bool
	inQuotes     bool
	quoteSeen    bool
	terminal     error
}

func (reader *recordLimitReader) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	if reader.terminal != nil {
		return 0, reader.terminal
	}
	n, err := reader.reader.Read(buffer)
	for index := 0; index < n; index++ {
		value := buffer[index]
		if reader.inQuotes {
			if reader.quoteSeen {
				reader.quoteSeen = false
				if value == '"' {
					if !reader.addRecordByte() {
						return reader.exceeded(index)
					}
					continue
				}
				reader.inQuotes = false
			} else if value == '"' {
				reader.quoteSeen = true
				if !reader.addRecordByte() {
					return reader.exceeded(index)
				}
				continue
			} else {
				if !reader.addRecordByte() {
					return reader.exceeded(index)
				}
				continue
			}
		}
		if reader.fieldStart && value == '"' {
			reader.inQuotes = true
			reader.fieldStart = false
			if !reader.addRecordByte() {
				return reader.exceeded(index)
			}
			continue
		}
		if value == '\n' {
			reader.recordBytes = 0
			reader.recordFields = 1
			reader.fieldStart = true
			continue
		}
		if value == reader.delimiter {
			if reader.recordFields >= MaximumColumns {
				return reader.exceeded(index)
			}
			reader.recordFields++
		}
		if !reader.addRecordByte() {
			return reader.exceeded(index)
		}
		reader.fieldStart = value == reader.delimiter
	}
	return n, err
}

func (reader *recordLimitReader) addRecordByte() bool {
	reader.recordBytes++
	return reader.recordBytes <= reader.maxBytes
}

func (reader *recordLimitReader) exceeded(index int) (int, error) {
	reader.terminal = ErrInvalidInput
	if index > 0 {
		return index, nil
	}
	return 0, reader.terminal
}

func validateRow(contract Contract, fields map[string]string, options Options) (map[string]string, string, error) {
	for _, field := range contract.CandidateFields {
		value := fields[field]
		if strings.TrimSpace(value) == "" || strings.ContainsRune(value, '\x00') || len(value) > MaximumRowBytes {
			return nil, "", ErrInvalidRecord
		}
		switch contract.CandidateTypes[field] {
		case "string":
		case "integer":
			parsed, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return nil, "", ErrInvalidRecord
			}
			if field == "exercise" && parsed != options.Exercise {
				return nil, "", ErrInvalidRecord
			}
		case "number":
			if _, ok := normalizeDecimal(value, options.DecimalSeparator, options.ThousandsSeparator); !ok {
				return nil, "", ErrInvalidRecord
			}
		default:
			return nil, "", ErrInvalidRecord
		}
	}
	for _, field := range contract.DateFields {
		if _, valid := parseUnambiguousDate(fields[field], options.DateLayouts); !valid {
			return nil, "", ErrInvalidRecord
		}
	}
	amounts := make(map[string]string, len(contract.MoneyFields))
	for _, field := range contract.MoneyFields {
		amount, ok := normalizeDecimal(fields[field], options.DecimalSeparator, options.ThousandsSeparator)
		if !ok {
			return nil, "", ErrInvalidRecord
		}
		amounts[field] = amount
	}
	stage := ""
	if contract.StageField != "" {
		stage = normalizeExecutionStage(fields[contract.StageField])
		if stage == "" {
			return nil, "", ErrInvalidRecord
		}
	}
	return amounts, stage, nil
}

func normalizeDecimal(value string, decimalSeparator, thousandsSeparator rune) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || decimalSeparator == 0 {
		return "", false
	}
	sign := ""
	if value[0] == '-' {
		sign = "-"
		value = value[1:]
	}
	if value == "" || strings.Contains(value, "-") || strings.Contains(value, "+") {
		return "", false
	}
	parts := strings.Split(value, string(decimalSeparator))
	if len(parts) > 2 {
		return "", false
	}
	whole, fraction := parts[0], ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	if whole == "" || (len(parts) == 2 && (fraction == "" || len(fraction) > 2)) {
		return "", false
	}
	if thousandsSeparator != 0 {
		if strings.ContainsRune(fraction, thousandsSeparator) {
			return "", false
		}
		groups := strings.Split(whole, string(thousandsSeparator))
		if len(groups) > 1 {
			if len(groups[0]) < 1 || len(groups[0]) > 3 || !allDigits(groups[0]) {
				return "", false
			}
			for _, group := range groups[1:] {
				if len(group) != 3 || !allDigits(group) {
					return "", false
				}
			}
			whole = strings.Join(groups, "")
		}
	}
	if !allDigits(whole) || fraction != "" && !allDigits(fraction) {
		return "", false
	}
	if fraction == "" {
		fraction = "00"
	} else if len(fraction) == 1 {
		fraction += "0"
	}
	normalized := sign + whole + "." + fraction
	parsed, err := strconv.ParseFloat(normalized, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return "", false
	}
	return normalized, true
}

func normalizeExecutionStage(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	replacer := strings.NewReplacer("ç", "c", "ã", "a", "á", "a", "à", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u")
	switch replacer.Replace(normalized) {
	case "empenho":
		return "empenho"
	case "liquidacao":
		return "liquidacao"
	case "pagamento":
		return "pagamento"
	default:
		return ""
	}
}

func parseUnambiguousDate(value string, layouts []string) (time.Time, bool) {
	var result time.Time
	matched := false
	for _, layout := range layouts {
		parsed, err := time.Parse(layout, strings.TrimSpace(value))
		if err != nil {
			continue
		}
		if matched && !result.Equal(parsed) {
			return time.Time{}, false
		}
		result = parsed
		matched = true
	}
	return result, matched
}

func externalKey(contract Contract, fields map[string]string, exercise int, stage string) (string, error) {
	parts := []string{strconv.Itoa(exercise)}
	for _, field := range contract.KeyFields {
		value := strings.TrimSpace(fields[field])
		if value == "" || len(value) > 256 || strings.ContainsAny(value, "\x00\r\n") {
			return "", ErrInvalidRecord
		}
		parts = append(parts, url.QueryEscape(value))
	}
	if stage != "" {
		parts = append(parts, url.QueryEscape(stage))
	}
	key := strings.Join(parts, ":")
	if len(key) > 512 {
		return "", ErrInvalidRecord
	}
	return key, nil
}

func partial(contract Contract, options Options, rows int, fingerprint string) Summary {
	return Summary{SourceID: contract.SourceID, DatasetID: contract.DatasetID, Exercise: options.Exercise,
		LayoutVersion: contract.LayoutVersion, Rows: rows, Completeness: "unknown", SchemaFingerprint: fingerprint}
}

func sameFields(fields, expected []string) bool {
	if len(fields) != len(expected) {
		return false
	}
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		seen[field] = struct{}{}
	}
	for _, field := range expected {
		if _, ok := seen[field]; !ok {
			return false
		}
	}
	return true
}

func normalizeName(value string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(value, "\ufeff")))
}

func hasDuplicates(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, found := seen[value]; found {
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

func allDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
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
	cloned := make(map[string]string, len(fields))
	for key, value := range fields {
		cloned[key] = value
	}
	return cloned
}
