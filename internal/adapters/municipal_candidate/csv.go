// Package municipal_candidate provides a bounded, candidate-only CSV reader
// for the MUN-01 and MUN-02 adapters. It does not fetch or publish source data.
package municipal_candidate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	CandidateLayoutV1 = "candidate-v1"
	MaxInputBytes     = 16 << 20
	MaxRecordBytes    = 1 << 20
	MaxRows           = 10000
	MaxColumns        = 256
)

var (
	ErrInvalidInput  = errors.New("invalid municipal candidate input")
	ErrInvalidRecord = errors.New("invalid municipal candidate record")
	ErrSchemaDrift   = errors.New("municipal candidate header differs from selected layout")
	ErrTooLarge      = errors.New("municipal candidate input exceeds configured limit")
	ErrDuplicateKey  = errors.New("municipal candidate contains duplicate external keys")
	fieldPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	digitsPattern    = regexp.MustCompile(`^[0-9]+$`)
)

type Field struct {
	Name          string            `json:"name"`
	Kind          string            `json:"kind"`
	Required      bool              `json:"required"`
	AllowNegative bool              `json:"allow_negative,omitempty"`
	KeyAliases    map[string]string `json:"key_aliases,omitempty"`
}

type Contract struct {
	SourceID           string     `json:"source_id"`
	DatasetID          string     `json:"dataset_id"`
	CandidateType      string     `json:"candidate_type"`
	LayoutVersion      string     `json:"layout_version"`
	Fields             []Field    `json:"fields"`
	KeyFields          []string   `json:"key_fields"`
	AlternateKeyFields [][]string `json:"alternate_key_fields,omitempty"`
	DateFields         []string   `json:"date_fields,omitempty"`
	MoneyFields        []string   `json:"money_fields,omitempty"`
}

type Provenance struct {
	SourceURL  string            `json:"source_url"`
	ExportedAt time.Time         `json:"exported_at"`
	Filters    map[string]string `json:"filters"`
	License    string            `json:"license,omitempty"`
}

type Options struct {
	LayoutVersion            string
	Encoding                 string
	Delimiter                rune
	HeaderRow                int
	DecimalSeparator         rune
	ThousandsSeparator       rune
	DateLayouts              []string
	ExpectedMunicipalityCode string
	ObservedAt               time.Time
	Provenance               Provenance
}

type Record struct {
	SourceID             string            `json:"source_id"`
	DatasetID            string            `json:"dataset_id"`
	ExternalKey          string            `json:"external_key"`
	SourceArtifactSHA256 string            `json:"source_artifact_sha256"`
	CandidateType        string            `json:"candidate_type"`
	LayoutVersion        string            `json:"layout_version"`
	RowNumber            int               `json:"row_number"`
	MunicipalityCode     string            `json:"municipality_ibge_code"`
	ObservedAt           time.Time         `json:"observed_at"`
	Fields               map[string]string `json:"source_fields"`
	NormalizedAmounts    map[string]string `json:"normalized_amounts,omitempty"`
	ReferenceDates       map[string]string `json:"reference_dates,omitempty"`
	SchemaFingerprint    string            `json:"schema_fingerprint"`
	SourceSchemaVerified bool              `json:"source_schema_verified"`
	Complete             bool              `json:"complete"`
	Completeness         string            `json:"completeness"`
	Provenance           Provenance        `json:"provenance"`
}

type Summary struct {
	SourceID             string     `json:"source_id"`
	DatasetID            string     `json:"dataset_id"`
	SourceArtifactSHA256 string     `json:"source_artifact_sha256"`
	Rows                 int        `json:"rows"`
	LayoutVersion        string     `json:"layout_version"`
	SchemaFingerprint    string     `json:"schema_fingerprint"`
	SourceSchemaVerified bool       `json:"source_schema_verified"`
	Complete             bool       `json:"complete"`
	Completeness         string     `json:"completeness"`
	Provenance           Provenance `json:"provenance"`
}

type Handler func(Record) error

func CloneContract(contract Contract) Contract {
	contract.Fields = append([]Field(nil), contract.Fields...)
	for i := range contract.Fields {
		if contract.Fields[i].KeyAliases != nil {
			aliases := make(map[string]string, len(contract.Fields[i].KeyAliases))
			for alias, canonical := range contract.Fields[i].KeyAliases {
				aliases[alias] = canonical
			}
			contract.Fields[i].KeyAliases = aliases
		}
	}
	contract.KeyFields = append([]string(nil), contract.KeyFields...)
	contract.AlternateKeyFields = append([][]string(nil), contract.AlternateKeyFields...)
	for i := range contract.AlternateKeyFields {
		contract.AlternateKeyFields[i] = append([]string(nil), contract.AlternateKeyFields[i]...)
	}
	contract.DateFields = append([]string(nil), contract.DateFields...)
	contract.MoneyFields = append([]string(nil), contract.MoneyFields...)
	return contract
}

func SchemaFingerprint(contract Contract) string {
	contract = CloneContract(contract)
	sort.Slice(contract.Fields, func(i, j int) bool { return contract.Fields[i].Name < contract.Fields[j].Name })
	data, _ := json.Marshal(contract)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func StreamCSV(ctx context.Context, contract Contract, input io.Reader, options Options, emit Handler) (Summary, error) {
	if ctx == nil || input == nil || emit == nil || !validContract(contract) || !validOptions(options) ||
		contract.LayoutVersion != options.LayoutVersion {
		return Summary{}, ErrInvalidInput
	}
	contents, err := io.ReadAll(io.LimitReader(input, MaxInputBytes+1))
	if err != nil {
		return Summary{}, ErrInvalidInput
	}
	if len(contents) > MaxInputBytes {
		return Summary{}, ErrTooLarge
	}
	if !utf8.Valid(contents) {
		return Summary{}, ErrInvalidInput
	}
	inputDigest := sha256.Sum256(contents)
	inputSHA256 := hex.EncodeToString(inputDigest[:])
	reader := csv.NewReader(bytes.NewReader(contents))
	reader.Comma = options.Delimiter
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = false
	var header []string
	for row := 1; row <= options.HeaderRow; row++ {
		header, err = reader.Read()
		if err != nil || row < options.HeaderRow && candidateCSVRecordBytes(header) > MaxRecordBytes {
			return Summary{}, ErrInvalidInput
		}
	}
	if len(header) == 0 || len(header) > MaxColumns {
		return Summary{}, ErrInvalidInput
	}
	for i := range header {
		header[i] = normalizeFieldName(header[i])
	}
	if hasDuplicates(header) || !sameFields(header, contract.Fields) {
		return Summary{}, ErrSchemaDrift
	}
	fingerprint := SchemaFingerprint(contract)
	records := make([]Record, 0)
	seen := make(map[string]struct{})
	for {
		if err := ctx.Err(); err != nil {
			return Summary{}, err
		}
		values, readErr := reader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil || len(values) != len(header) || candidateCSVRecordBytes(values) > MaxRecordBytes {
			return Summary{}, ErrInvalidInput
		}
		if len(records) >= MaxRows {
			return Summary{}, ErrTooLarge
		}
		fields := make(map[string]string, len(header))
		for i, name := range header {
			fields[name] = values[i]
		}
		amounts, dates, municipality, validateErr := validateRecord(contract, fields, options)
		if validateErr != nil {
			return Summary{}, validateErr
		}
		key, keyErr := candidateKey(contract, fields, dates)
		if keyErr != nil {
			return Summary{}, keyErr
		}
		if _, exists := seen[key]; exists {
			return Summary{}, ErrDuplicateKey
		}
		seen[key] = struct{}{}
		records = append(records, Record{
			SourceID: contract.SourceID, DatasetID: contract.DatasetID, ExternalKey: key, SourceArtifactSHA256: inputSHA256,
			CandidateType: contract.CandidateType, LayoutVersion: contract.LayoutVersion,
			RowNumber: options.HeaderRow + len(records) + 1, MunicipalityCode: municipality,
			ObservedAt: options.ObservedAt.UTC(), Fields: fields, NormalizedAmounts: amounts,
			ReferenceDates: dates, SchemaFingerprint: fingerprint, SourceSchemaVerified: false,
			Complete: false, Completeness: "unknown", Provenance: cloneProvenance(options.Provenance),
		})
	}
	if len(records) == 0 {
		return Summary{}, ErrInvalidInput
	}
	for _, record := range records {
		if err := emit(record); err != nil {
			return Summary{}, err
		}
	}
	return Summary{
		SourceID: contract.SourceID, DatasetID: contract.DatasetID, SourceArtifactSHA256: inputSHA256, Rows: len(records),
		LayoutVersion: contract.LayoutVersion, SchemaFingerprint: fingerprint,
		SourceSchemaVerified: false, Complete: false, Completeness: "unknown",
		Provenance: cloneProvenance(options.Provenance),
	}, nil
}

func validContract(contract Contract) bool {
	if contract.SourceID == "" || contract.DatasetID == "" || contract.CandidateType == "" ||
		contract.LayoutVersion != CandidateLayoutV1 || len(contract.Fields) == 0 || len(contract.Fields) > MaxColumns {
		return false
	}
	kinds := make(map[string]string, len(contract.Fields))
	fieldByName := make(map[string]Field, len(contract.Fields))
	for _, field := range contract.Fields {
		if !fieldPattern.MatchString(field.Name) || kinds[field.Name] != "" {
			return false
		}
		switch field.Kind {
		case "string", "integer", "decimal", "date", "url", "municipality":
		default:
			return false
		}
		if field.AllowNegative && field.Kind != "decimal" {
			return false
		}
		if len(field.KeyAliases) > 0 && field.Kind != "string" {
			return false
		}
		for alias, canonical := range field.KeyAliases {
			if alias == "" || alias != strings.ToLower(strings.TrimSpace(alias)) || strings.TrimSpace(canonical) == "" ||
				len(alias) > MaxRecordBytes || len(canonical) > MaxRecordBytes || strings.ContainsAny(alias+canonical, "\x00\r\n") {
				return false
			}
		}
		kinds[field.Name] = field.Kind
		fieldByName[field.Name] = field
	}
	keyFields := make(map[string]struct{})
	keySets := append([][]string{contract.KeyFields}, contract.AlternateKeyFields...)
	for _, keys := range keySets {
		if len(keys) == 0 {
			return false
		}
		for _, key := range keys {
			if kinds[key] == "" {
				return false
			}
			for _, field := range contract.Fields {
				if field.Name == key && !field.Required {
					return false
				}
			}
			keyFields[key] = struct{}{}
		}
	}
	for name, field := range fieldByName {
		if len(field.KeyAliases) > 0 {
			if _, isKey := keyFields[name]; !isKey {
				return false
			}
		}
	}
	for _, date := range contract.DateFields {
		if kinds[date] != "date" {
			return false
		}
	}
	for _, money := range contract.MoneyFields {
		if kinds[money] != "decimal" {
			return false
		}
	}
	return true
}

func validOptions(options Options) bool {
	if options.LayoutVersion != CandidateLayoutV1 || !strings.EqualFold(strings.TrimSpace(options.Encoding), "utf-8") ||
		options.Delimiter == 0 || options.Delimiter > 127 || strings.ContainsRune("\"\r\n", options.Delimiter) ||
		options.HeaderRow < 1 || options.HeaderRow > 100 ||
		options.DecimalSeparator != '.' && options.DecimalSeparator != ',' ||
		options.ThousandsSeparator != 0 && options.ThousandsSeparator != '.' && options.ThousandsSeparator != ',' ||
		options.DecimalSeparator == options.ThousandsSeparator || len(options.DateLayouts) == 0 || len(options.DateLayouts) > 8 ||
		options.ObservedAt.IsZero() || len(options.ExpectedMunicipalityCode) != 7 || !digitsPattern.MatchString(options.ExpectedMunicipalityCode) {
		return false
	}
	for _, layout := range options.DateLayouts {
		if strings.TrimSpace(layout) == "" || len(layout) > 128 {
			return false
		}
	}
	parsed, err := url.Parse(options.Provenance.SourceURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.Fragment != "" ||
		options.Provenance.ExportedAt.IsZero() || options.Provenance.Filters == nil || len(options.Provenance.Filters) > 64 ||
		len(options.Provenance.SourceURL) > 2048 || len(options.Provenance.License) > 256 {
		return false
	}
	for key, value := range options.Provenance.Filters {
		if strings.TrimSpace(key) == "" || len(key) > 128 || len(value) > 1024 {
			return false
		}
	}
	return true
}

func validateRecord(contract Contract, fields map[string]string, options Options) (map[string]string, map[string]string, string, error) {
	amounts := make(map[string]string, len(contract.MoneyFields))
	dates := make(map[string]string, len(contract.DateFields))
	municipality := ""
	for _, field := range contract.Fields {
		value := strings.TrimSpace(fields[field.Name])
		if value == "" {
			if field.Required {
				return nil, nil, "", ErrInvalidRecord
			}
			continue
		}
		if len(value) > MaxRecordBytes || !utf8.ValidString(value) || strings.ContainsAny(value, "\x00\r\n") {
			return nil, nil, "", ErrInvalidRecord
		}
		switch field.Kind {
		case "string":
		case "integer":
			if !digitsPattern.MatchString(value) || len(value) > 20 {
				return nil, nil, "", ErrInvalidRecord
			}
		case "decimal":
			normalized, ok := normalizeDecimal(value, options.DecimalSeparator, options.ThousandsSeparator, field.AllowNegative)
			if !ok {
				return nil, nil, "", ErrInvalidRecord
			}
			amounts[field.Name] = normalized
		case "date":
			parsed, ok := parseUnambiguousDate(value, options.DateLayouts)
			if !ok {
				return nil, nil, "", ErrInvalidRecord
			}
			dates[field.Name] = parsed
		case "url":
			parsed, err := url.Parse(value)
			if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
				return nil, nil, "", ErrInvalidRecord
			}
		case "municipality":
			if len(value) != 7 || !digitsPattern.MatchString(value) || value != options.ExpectedMunicipalityCode {
				return nil, nil, "", ErrInvalidRecord
			}
			municipality = value
		}
	}
	return amounts, dates, municipality, nil
}

func normalizeDecimal(value string, decimal, thousands rune, allowNegative bool) (string, bool) {
	negative := strings.HasPrefix(value, "-")
	if negative {
		if !allowNegative {
			return "", false
		}
		value = value[1:]
	}
	if value == "" || strings.HasPrefix(value, ".") || strings.HasPrefix(value, ",") || strings.ContainsAny(value, "eE+") {
		return "", false
	}
	parts := strings.Split(value, string(decimal))
	if len(parts) > 2 {
		return "", false
	}
	whole := parts[0]
	if thousands != 0 && strings.ContainsRune(whole, thousands) {
		groups := strings.Split(whole, string(thousands))
		if len(groups[0]) < 1 || len(groups[0]) > 3 || !digitsPattern.MatchString(groups[0]) {
			return "", false
		}
		for _, group := range groups[1:] {
			if len(group) != 3 || !digitsPattern.MatchString(group) {
				return "", false
			}
		}
		whole = strings.Join(groups, "")
	}
	if !digitsPattern.MatchString(whole) || len(whole) > 18 {
		return "", false
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
		if len(fraction) < 1 || len(fraction) > 2 || !digitsPattern.MatchString(fraction) {
			return "", false
		}
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	if len(fraction) == 0 {
		fraction = "00"
	} else if len(fraction) == 1 {
		fraction += "0"
	}
	if negative && (whole != "0" || fraction != "00") {
		whole = "-" + whole
	}
	return whole + "." + fraction, true
}

func parseUnambiguousDate(value string, layouts []string) (string, bool) {
	canonical := ""
	for _, layout := range layouts {
		parsed, err := time.Parse(layout, value)
		if err != nil {
			continue
		}
		candidate := parsed.Format("2006-01-02")
		if canonical != "" && canonical != candidate {
			return "", false
		}
		canonical = candidate
	}
	return canonical, canonical != ""
}

func candidateKey(contract Contract, fields, dates map[string]string) (string, error) {
	keySets := append([][]string{contract.KeyFields}, contract.AlternateKeyFields...)
	fieldByName := make(map[string]Field, len(contract.Fields))
	for _, field := range contract.Fields {
		fieldByName[field.Name] = field
	}
	for _, keys := range keySets {
		parts := make([]string, 0, len(keys))
		valid := true
		for _, field := range keys {
			definition := fieldByName[field]
			value := strings.TrimSpace(fields[field])
			if definition.Kind == "date" {
				value = dates[field]
			}
			if len(definition.KeyAliases) > 0 {
				var ok bool
				value, ok = definition.KeyAliases[strings.ToLower(value)]
				if !ok {
					valid = false
					break
				}
			}
			if value == "" || strings.ContainsAny(value, "\x00\r\n") {
				valid = false
				break
			}
			parts = append(parts, url.QueryEscape(value))
		}
		key := strings.Join(parts, ":")
		if valid && len(key) <= 512 {
			return key, nil
		}
	}
	return "", ErrInvalidRecord
}

func sameFields(header []string, fields []Field) bool {
	if len(header) != len(fields) {
		return false
	}
	wanted := make([]string, len(fields))
	for i, field := range fields {
		wanted[i] = field.Name
	}
	actual := append([]string(nil), header...)
	sort.Strings(wanted)
	sort.Strings(actual)
	for i := range wanted {
		if wanted[i] != actual[i] {
			return false
		}
	}
	return true
}

func hasDuplicates(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			return true
		}
		seen[value] = struct{}{}
	}
	return false
}

func normalizeFieldName(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func candidateCSVRecordBytes(values []string) int {
	total := 0
	for _, value := range values {
		total += len(value) + 1
		if total > MaxRecordBytes {
			return total
		}
	}
	return total
}

func cloneProvenance(value Provenance) Provenance {
	filters := make(map[string]string, len(value.Filters))
	for key, filter := range value.Filters {
		filters[key] = filter
	}
	value.Filters = filters
	return value
}

func ValidateExercise(value string) bool {
	if len(value) != 4 || !digitsPattern.MatchString(value) {
		return false
	}
	_, err := strconv.Atoi(value)
	return err == nil
}
