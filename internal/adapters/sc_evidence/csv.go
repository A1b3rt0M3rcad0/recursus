// Package sc_evidence validates bounded, explicitly unverified CSV candidates
// for ALESC, DOE metadata and TCE/SC. It never creates canonical facts.
package sc_evidence

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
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
	MaxInputBytes     = int64(16 << 20)
	MaxRecordBytes    = 1 << 20
	MaxRows           = 10000
	MaxColumns        = 256
)

var (
	ErrInvalidInput  = errors.New("invalid state evidence candidate input")
	ErrInvalidRecord = errors.New("invalid state evidence candidate record")
	ErrSchemaDrift   = errors.New("state evidence candidate header differs from selected layout")
	ErrTooLarge      = errors.New("state evidence candidate input exceeds configured limit")
	dateKeyPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

type Field struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	Required      bool     `json:"required"`
	AllowedValues []string `json:"allowed_values,omitempty"`
}

type Contract struct {
	SourceID           string            `json:"source_id"`
	DatasetID          string            `json:"dataset_id"`
	CandidateType      string            `json:"candidate_type"`
	LayoutVersion      string            `json:"layout_version"`
	Fields             []Field           `json:"fields"`
	KeyFields          []string          `json:"key_fields"`
	AlternateKeyFields [][]string        `json:"alternate_key_fields,omitempty"`
	DocumentHashField  string            `json:"document_hash_field,omitempty"`
	DocumentIdentity   []string          `json:"document_identity,omitempty"`
	RelationFields     []string          `json:"relationship_fields,omitempty"`
	DateFields         []string          `json:"date_fields,omitempty"`
	MoneyFields        []string          `json:"money_fields,omitempty"`
	FixedValues        map[string]string `json:"fixed_values,omitempty"`
	SecondaryEvidence  bool              `json:"secondary_evidence"`
	Mirror             bool              `json:"mirror"`
	ValueAttribution   string            `json:"value_attribution_status,omitempty"`
	LocationField      string            `json:"location_field,omitempty"`
	LocationRole       string            `json:"location_role,omitempty"`
}

type Provenance struct {
	SourceURL     string            `json:"source_url"`
	SourceVersion string            `json:"source_version,omitempty"`
	ExportedAt    time.Time         `json:"exported_at"`
	Filters       map[string]string `json:"filters"`
	License       string            `json:"license,omitempty"`
	DocumentURL   string            `json:"document_url,omitempty"`
	Edition       string            `json:"edition,omitempty"`
	PageNumber    string            `json:"page_number,omitempty"`
}

type Options struct {
	LayoutVersion      string
	Encoding           string
	Delimiter          rune
	HeaderRow          int
	DecimalSeparator   rune
	ThousandsSeparator rune
	DateLayouts        []string
	ObservedAt         time.Time
	Provenance         Provenance
}

type Record struct {
	SourceID          string            `json:"source_id"`
	DatasetID         string            `json:"dataset_id"`
	ExternalKey       string            `json:"external_key"`
	CandidateType     string            `json:"candidate_type"`
	LayoutVersion     string            `json:"layout_version"`
	RowNumber         int               `json:"row_number"`
	ObservedAt        time.Time         `json:"observed_at"`
	Fields            map[string]string `json:"source_fields"`
	NormalizedAmounts map[string]string `json:"normalized_amounts,omitempty"`
	ReferenceDates    map[string]string `json:"reference_dates,omitempty"`
	Relationships     map[string]string `json:"relationships,omitempty"`
	SourceSphere      string            `json:"source_sphere,omitempty"`
	LocationValue     string            `json:"location_value,omitempty"`
	LocationRole      string            `json:"location_role,omitempty"`
	SecondaryEvidence bool              `json:"secondary_evidence"`
	Mirror            bool              `json:"mirror"`
	ValueAttribution  string            `json:"value_attribution_status,omitempty"`
	SchemaFingerprint string            `json:"schema_fingerprint"`
	Provenance        Provenance        `json:"provenance"`
}

type Summary struct {
	SourceID             string     `json:"source_id"`
	DatasetID            string     `json:"dataset_id"`
	Rows                 int        `json:"rows"`
	LayoutVersion        string     `json:"layout_version"`
	SourceSchemaVerified bool       `json:"source_schema_verified"`
	Complete             bool       `json:"complete"`
	Completeness         string     `json:"completeness"`
	SchemaFingerprint    string     `json:"schema_fingerprint"`
	Provenance           Provenance `json:"provenance"`
}

type Handler func(Record) error

type PrimaryReference struct {
	SourceID       string
	Exercise       string
	AmendmentCode  string
	InstrumentCode string
}

type PotentialOverlap struct {
	CandidateSource   string `json:"candidate_source"`
	CandidateKey      string `json:"candidate_key"`
	PrimarySource     string `json:"primary_source"`
	MatchKey          string `json:"match_key"`
	MatchType         string `json:"match_type"`
	PrimaryMatchCount int    `json:"primary_match_count"`
	Ambiguous         bool   `json:"ambiguous"`
	Disposition       string `json:"disposition"`
}

func CloneContract(contract Contract) Contract {
	contract.Fields = append([]Field(nil), contract.Fields...)
	for index := range contract.Fields {
		contract.Fields[index].AllowedValues = append([]string(nil), contract.Fields[index].AllowedValues...)
	}
	contract.KeyFields = append([]string(nil), contract.KeyFields...)
	contract.AlternateKeyFields = append([][]string(nil), contract.AlternateKeyFields...)
	for index := range contract.AlternateKeyFields {
		contract.AlternateKeyFields[index] = append([]string(nil), contract.AlternateKeyFields[index]...)
	}
	contract.DocumentIdentity = append([]string(nil), contract.DocumentIdentity...)
	contract.RelationFields = append([]string(nil), contract.RelationFields...)
	contract.DateFields = append([]string(nil), contract.DateFields...)
	contract.MoneyFields = append([]string(nil), contract.MoneyFields...)
	if contract.FixedValues != nil {
		fixed := make(map[string]string, len(contract.FixedValues))
		for key, value := range contract.FixedValues {
			fixed[key] = value
		}
		contract.FixedValues = fixed
	}
	return contract
}

func StreamCSV(ctx context.Context, contract Contract, input io.Reader, options Options, emit Handler) (Summary, error) {
	if ctx == nil || input == nil || emit == nil || !validContract(contract) || !validOptions(options) {
		return Summary{}, ErrInvalidInput
	}
	if contract.DocumentHashField != "" {
		return Summary{}, ErrInvalidInput
	}
	limited := io.LimitReader(input, MaxInputBytes+1)
	contents, err := io.ReadAll(limited)
	if err != nil {
		return Summary{}, ErrInvalidInput
	}
	if int64(len(contents)) > MaxInputBytes {
		return Summary{}, ErrTooLarge
	}
	if !utf8.Valid(contents) {
		return Summary{}, ErrInvalidInput
	}
	reader := csv.NewReader(bytes.NewReader(contents))
	reader.Comma = options.Delimiter
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = false
	var header []string
	for row := 1; row <= options.HeaderRow; row++ {
		header, err = reader.Read()
		if err != nil {
			return Summary{}, ErrInvalidInput
		}
		if row < options.HeaderRow {
			header = nil
		}
	}
	if len(header) == 0 || len(header) > MaxColumns {
		return Summary{}, ErrInvalidInput
	}
	for index := range header {
		header[index] = normalizeName(header[index])
	}
	if hasDuplicates(header) || !sameFields(header, fieldNames(contract.Fields)) {
		return Summary{}, ErrSchemaDrift
	}
	fingerprint := SchemaFingerprint(contract)
	rows := 0
	for {
		if err := ctx.Err(); err != nil {
			return Summary{}, err
		}
		values, readErr := reader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil || len(values) != len(header) || csvRecordBytes(values) > MaxRecordBytes || rows >= MaxRows {
			if rows >= MaxRows {
				return Summary{}, ErrTooLarge
			}
			return Summary{}, ErrInvalidInput
		}
		fields := make(map[string]string, len(header))
		for index, field := range header {
			fields[field] = values[index]
		}
		amounts, dates, err := validateCandidate(contract, fields, options)
		if err != nil {
			return Summary{}, err
		}
		key, err := candidateKey(contract, fields)
		if err != nil {
			return Summary{}, err
		}
		relationships := make(map[string]string, len(contract.RelationFields))
		for _, relation := range contract.RelationFields {
			relationships[relation] = fields[relation]
		}
		record := Record{
			SourceID: contract.SourceID, DatasetID: contract.DatasetID, ExternalKey: key,
			CandidateType: contract.CandidateType, LayoutVersion: contract.LayoutVersion,
			RowNumber: options.HeaderRow + rows + 1, ObservedAt: options.ObservedAt.UTC(),
			Fields: fields, NormalizedAmounts: amounts, ReferenceDates: dates, Relationships: relationships,
			SourceSphere: fields["source_sphere"], SecondaryEvidence: contract.SecondaryEvidence,
			Mirror: contract.Mirror, ValueAttribution: contract.ValueAttribution,
			SchemaFingerprint: fingerprint, Provenance: cloneProvenance(options.Provenance),
		}
		if contract.LocationField != "" {
			record.LocationValue = fields[contract.LocationField]
			record.LocationRole = contract.LocationRole
		}
		if err := emit(record); err != nil {
			return Summary{}, err
		}
		rows++
	}
	if rows == 0 {
		return Summary{}, ErrInvalidInput
	}
	return Summary{
		SourceID: contract.SourceID, DatasetID: contract.DatasetID, Rows: rows,
		LayoutVersion: contract.LayoutVersion, Completeness: "unknown", SchemaFingerprint: fingerprint,
		Provenance: cloneProvenance(options.Provenance),
	}, nil
}

func SchemaFingerprint(contract Contract) string {
	contract = CloneContract(contract)
	sort.Slice(contract.Fields, func(i, j int) bool { return contract.Fields[i].Name < contract.Fields[j].Name })
	data, _ := json.Marshal(contract)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func FindPotentialPrimaryOverlaps(candidates []Record, primary []PrimaryReference) []PotentialOverlap {
	primaryByAmendment := make(map[string][]PrimaryReference, len(primary))
	primaryByInstrument := make(map[string][]PrimaryReference, len(primary))
	for _, reference := range primary {
		if strings.TrimSpace(reference.AmendmentCode) != "" {
			key := strings.TrimSpace(reference.AmendmentCode)
			if reference.Exercise != "" {
				key = reference.Exercise + ":" + key
			} else {
				key = "*:" + key
			}
			primaryByAmendment[key] = append(primaryByAmendment[key], reference)
		}
		if strings.TrimSpace(reference.InstrumentCode) != "" {
			key := strings.TrimSpace(reference.InstrumentCode)
			primaryByInstrument[key] = append(primaryByInstrument[key], reference)
		}
	}
	result := make([]PotentialOverlap, 0)
	for _, candidate := range candidates {
		type match struct {
			reference PrimaryReference
			key       string
			kind      string
		}
		matches := make([]match, 0, 2)
		amendmentCode := strings.TrimSpace(candidate.Fields["amendment_code"])
		if amendmentCode != "" {
			if exercise := strings.TrimSpace(candidate.Fields["exercise"]); exercise != "" {
				key := exercise + ":" + amendmentCode
				for _, reference := range primaryByAmendment[key] {
					matches = append(matches, match{reference: reference, key: key, kind: "amendment_code"})
				}
			}
			wildcard := "*:" + amendmentCode
			for _, reference := range primaryByAmendment[wildcard] {
				matches = append(matches, match{reference: reference, key: wildcard, kind: "amendment_code"})
			}
		}
		instrumentCode := strings.TrimSpace(candidate.Fields["instrument_code"])
		if instrumentCode != "" {
			for _, reference := range primaryByInstrument[instrumentCode] {
				matches = append(matches, match{reference: reference, key: instrumentCode, kind: "instrument_code"})
			}
		}
		if len(matches) > 0 {
			ambiguous := len(matches) > 1
			disposition := "REVIEW_POSSIBLE_MIRROR_NO_AUTOMATIC_DEDUP"
			if ambiguous {
				disposition = "REVIEW_AMBIGUOUS_PRIMARY_MATCH_NO_AUTOMATIC_DEDUP"
			}
			for _, hit := range matches {
				result = append(result, PotentialOverlap{CandidateSource: candidate.SourceID, CandidateKey: candidate.ExternalKey,
					PrimarySource: hit.reference.SourceID, MatchKey: hit.key, MatchType: hit.kind,
					PrimaryMatchCount: len(matches), Ambiguous: ambiguous, Disposition: disposition})
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		left, right := result[i], result[j]
		if left.CandidateKey != right.CandidateKey {
			return left.CandidateKey < right.CandidateKey
		}
		if left.MatchType != right.MatchType {
			return left.MatchType < right.MatchType
		}
		if left.PrimarySource != right.PrimarySource {
			return left.PrimarySource < right.PrimarySource
		}
		return left.MatchKey < right.MatchKey
	})
	return result
}

func validContract(contract Contract) bool {
	if contract.SourceID == "" || contract.DatasetID == "" || contract.CandidateType == "" || contract.LayoutVersion == "" ||
		len(contract.Fields) == 0 || len(contract.Fields) > MaxColumns || len(contract.KeyFields) == 0 || hasDuplicates(fieldNames(contract.Fields)) ||
		hasDuplicates(contract.KeyFields) || hasDuplicates(contract.RelationFields) || hasDuplicates(contract.DateFields) || hasDuplicates(contract.MoneyFields) {
		return false
	}
	fields := make(map[string]struct{}, len(contract.Fields))
	kinds := make(map[string]string, len(contract.Fields))
	for _, field := range contract.Fields {
		switch field.Kind {
		case "string", "integer", "decimal", "date", "url", "sha256", "boolean":
		default:
			return false
		}
		if !dateKeyPattern.MatchString(field.Name) || hasDuplicates(field.AllowedValues) {
			return false
		}
		fields[field.Name] = struct{}{}
		kinds[field.Name] = field.Kind
	}
	collections := [][]string{contract.KeyFields, contract.DocumentIdentity, contract.RelationFields, contract.DateFields, contract.MoneyFields}
	for _, alternate := range contract.AlternateKeyFields {
		if len(alternate) == 0 || hasDuplicates(alternate) {
			return false
		}
		collections = append(collections, alternate)
	}
	for _, collection := range collections {
		for _, field := range collection {
			if _, exists := fields[field]; !exists {
				return false
			}
		}
	}
	for field := range contract.FixedValues {
		if _, exists := fields[field]; !exists {
			return false
		}
		for _, definition := range contract.Fields {
			if definition.Name == field && !definition.Required {
				return false
			}
		}
	}
	if contract.DocumentHashField != "" {
		if _, exists := fields[contract.DocumentHashField]; !exists || len(contract.DocumentIdentity) == 0 || kinds[contract.DocumentHashField] != "sha256" {
			return false
		}
	}
	for _, field := range contract.MoneyFields {
		if kinds[field] != "decimal" {
			return false
		}
	}
	for _, field := range contract.DateFields {
		if kinds[field] != "date" {
			return false
		}
	}
	if contract.LocationField != "" {
		if _, exists := fields[contract.LocationField]; !exists || contract.LocationRole == "" {
			return false
		}
	}
	return true
}

func validOptions(options Options) bool {
	if options.LayoutVersion != CandidateLayoutV1 || !strings.EqualFold(strings.TrimSpace(options.Encoding), "utf-8") ||
		options.Delimiter == 0 || options.Delimiter == '"' || options.Delimiter == '\r' || options.Delimiter == '\n' ||
		options.HeaderRow < 1 || options.HeaderRow > 100 || options.DecimalSeparator != '.' && options.DecimalSeparator != ',' ||
		options.ThousandsSeparator != 0 && options.ThousandsSeparator != '.' && options.ThousandsSeparator != ',' ||
		options.DecimalSeparator == options.ThousandsSeparator || options.ObservedAt.IsZero() || len(options.DateLayouts) == 0 || len(options.DateLayouts) > 8 {
		return false
	}
	for _, layout := range options.DateLayouts {
		if strings.TrimSpace(layout) == "" || len(layout) > 128 {
			return false
		}
	}
	parsed, err := url.Parse(options.Provenance.SourceURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" ||
		len(options.Provenance.SourceURL) > 2048 || len(options.Provenance.SourceVersion) > 256 || len(options.Provenance.License) > 256 ||
		options.Provenance.ExportedAt.IsZero() || options.Provenance.Filters == nil || len(options.Provenance.Filters) > 64 ||
		len(options.Provenance.DocumentURL) > 2048 || len(options.Provenance.Edition) > 128 || len(options.Provenance.PageNumber) > 128 {
		return false
	}
	if options.Provenance.DocumentURL != "" {
		documentURL, parseErr := url.Parse(options.Provenance.DocumentURL)
		if parseErr != nil || (documentURL.Scheme != "https" && documentURL.Scheme != "http") || documentURL.Host == "" || documentURL.User != nil {
			return false
		}
	}
	for key, value := range options.Provenance.Filters {
		if strings.TrimSpace(key) == "" || len(key) > 128 || len(value) > 1024 {
			return false
		}
	}
	return true
}

func validateCandidate(contract Contract, fields map[string]string, options Options) (map[string]string, map[string]string, error) {
	for _, field := range contract.Fields {
		value := strings.TrimSpace(fields[field.Name])
		if value == "" {
			if field.Required {
				return nil, nil, ErrInvalidRecord
			}
			continue
		}
		if len(value) > MaxRecordBytes || !utf8.ValidString(value) {
			return nil, nil, ErrInvalidRecord
		}
		if fixed := contract.FixedValues[field.Name]; fixed != "" && value != fixed {
			return nil, nil, ErrInvalidRecord
		}
		switch field.Kind {
		case "string":
		case "integer":
			if _, err := strconv.Atoi(value); err != nil {
				return nil, nil, ErrInvalidRecord
			}
		case "decimal":
			if _, ok := normalizeDecimal(value, options.DecimalSeparator, options.ThousandsSeparator); !ok {
				return nil, nil, ErrInvalidRecord
			}
		case "date":
			if _, ok := parseUnambiguousDate(value, options.DateLayouts); !ok {
				return nil, nil, ErrInvalidRecord
			}
		case "url":
			parsed, err := url.Parse(value)
			if err != nil || parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https" {
				return nil, nil, ErrInvalidRecord
			}
		case "sha256":
			if len(value) != 64 {
				return nil, nil, ErrInvalidRecord
			}
			if _, err := hex.DecodeString(value); err != nil {
				return nil, nil, ErrInvalidRecord
			}
		case "boolean":
			if value != "true" && value != "false" {
				return nil, nil, ErrInvalidRecord
			}
		default:
			return nil, nil, ErrInvalidRecord
		}
		if len(field.AllowedValues) > 0 && !contains(field.AllowedValues, value) {
			return nil, nil, ErrInvalidRecord
		}
	}
	amounts := make(map[string]string, len(contract.MoneyFields))
	for _, field := range contract.MoneyFields {
		amount, ok := normalizeDecimal(fields[field], options.DecimalSeparator, options.ThousandsSeparator)
		if !ok {
			return nil, nil, ErrInvalidRecord
		}
		amounts[field] = amount
	}
	dates := make(map[string]string, len(contract.DateFields))
	for _, field := range contract.DateFields {
		parsed, ok := parseUnambiguousDate(fields[field], options.DateLayouts)
		if !ok {
			return nil, nil, ErrInvalidRecord
		}
		dates[field] = parsed.Format("2006-01-02")
	}
	return amounts, dates, nil
}

func candidateKey(contract Contract, fields map[string]string) (string, error) {
	fieldKinds := make(map[string]string, len(contract.Fields))
	for _, field := range contract.Fields {
		fieldKinds[field.Name] = field.Kind
	}
	keySets := append([][]string{contract.KeyFields}, contract.AlternateKeyFields...)
	for _, keyFields := range keySets {
		parts := make([]string, 0, len(keyFields))
		valid := true
		for _, field := range keyFields {
			value := strings.TrimSpace(fields[field])
			if fieldKinds[field] == "sha256" {
				value = strings.ToLower(value)
			}
			if value == "" || strings.ContainsAny(value, "\x00\r\n") {
				valid = false
				break
			}
			parts = append(parts, url.QueryEscape(value))
		}
		if !valid {
			continue
		}
		key := strings.Join(parts, ":")
		if len(key) <= 512 {
			return key, nil
		}
	}
	return "", ErrInvalidRecord
}

func normalizeDecimal(value string, decimalSeparator, thousandsSeparator rune) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, "eE+") {
		return "", false
	}
	negative := strings.HasPrefix(value, "-")
	if negative {
		value = value[1:]
	}
	if value == "" || strings.HasPrefix(value, ".") || strings.HasPrefix(value, ",") {
		return "", false
	}
	parts := strings.Split(value, string(decimalSeparator))
	if len(parts) > 2 {
		return "", false
	}
	whole := parts[0]
	if thousandsSeparator != 0 && strings.ContainsRune(whole, thousandsSeparator) {
		groups := strings.Split(whole, string(thousandsSeparator))
		if len(groups[0]) < 1 || len(groups[0]) > 3 {
			return "", false
		}
		for _, group := range groups[1:] {
			if len(group) != 3 {
				return "", false
			}
		}
		whole = strings.Join(groups, "")
	}
	for _, char := range whole {
		if char < '0' || char > '9' {
			return "", false
		}
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
		if len(fraction) == 0 || len(fraction) > 2 {
			return "", false
		}
		for _, char := range fraction {
			if char < '0' || char > '9' {
				return "", false
			}
		}
	}
	minor := fraction
	if len(minor) == 0 {
		minor = "00"
	} else if len(minor) == 1 {
		minor += "0"
	}
	amount, ok := new(big.Int).SetString(whole+minor, 10)
	if !ok {
		return "", false
	}
	if negative {
		amount.Neg(amount)
	}
	canonical := new(big.Rat).SetFrac(amount, big.NewInt(100)).FloatString(2)
	return canonical, true
}

func parseUnambiguousDate(value string, layouts []string) (time.Time, bool) {
	var match time.Time
	found := false
	for _, layout := range layouts {
		parsed, err := time.Parse(layout, strings.TrimSpace(value))
		if err != nil {
			continue
		}
		if found && !parsed.Equal(match) {
			return time.Time{}, false
		}
		match = parsed
		found = true
	}
	return match, found
}

func FindPrimaryOverlaps(candidates []Record, primary []PrimaryReference) []PotentialOverlap {
	return FindPotentialPrimaryOverlaps(candidates, primary)
}

func cloneProvenance(provenance Provenance) Provenance {
	if provenance.Filters != nil {
		filters := make(map[string]string, len(provenance.Filters))
		for key, value := range provenance.Filters {
			filters[key] = value
		}
		provenance.Filters = filters
	}
	return provenance
}

func fieldNames(fields []Field) []string {
	result := make([]string, len(fields))
	for index, field := range fields {
		result[index] = field.Name
	}
	return result
}

func normalizeName(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func sameFields(first, second []string) bool {
	if len(first) != len(second) {
		return false
	}
	set := make(map[string]struct{}, len(first))
	for _, value := range first {
		set[value] = struct{}{}
	}
	for _, value := range second {
		if _, ok := set[value]; !ok {
			return false
		}
	}
	return true
}

func hasDuplicates(values []string) bool {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, ok := set[value]; ok {
			return true
		}
		set[value] = struct{}{}
	}
	return false
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func csvRecordBytes(values []string) int {
	bytes := 0
	for _, value := range values {
		bytes += len(value)
	}
	return bytes + len(values)
}
