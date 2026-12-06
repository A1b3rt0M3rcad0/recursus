// Package google_sheets imports private municipal spreadsheet snapshots
// through a read-only interface. It never publishes resource IDs, ranges,
// credentials, or raw unapproved sheet rows.
package google_sheets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	SourceID                   = "MUN-03"
	LayoutVersion              = "mun03-reported-v1"
	SheetsReadOnlyScope        = "https://www.googleapis.com/auth/spreadsheets.readonly"
	DriveMetadataReadOnlyScope = "https://www.googleapis.com/auth/drive.metadata.readonly"
	MaxRows                    = 10000
	MaxColumns                 = 64
	MaxCellBytes               = 1 << 20
	MaxResponseBytes           = 16 << 20
	MaxSnapshotAttempts        = 2
)

var (
	ErrInvalidConfig      = errors.New("invalid private read-only spreadsheet configuration")
	ErrSchemaDrift        = errors.New("spreadsheet header differs from the selected candidate layout")
	ErrAmbiguousHeader    = errors.New("spreadsheet header maps to multiple candidate fields")
	ErrInvalidLayout      = errors.New("invalid spreadsheet candidate layout")
	ErrTooLarge           = errors.New("spreadsheet snapshot exceeds configured limit")
	ErrSnapshotChanged    = errors.New("spreadsheet changed during bounded snapshot attempts")
	ErrDuplicateCandidate = errors.New("spreadsheet contains indistinguishable candidate rows")
	ErrReadFailed         = errors.New("authorized spreadsheet read failed")
	tenantPattern         = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	spreadsheetIDPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{20,128}$`)
	credentialRefPattern  = regexp.MustCompile(`^(secret|workload-identity)://[A-Za-z0-9._:/-]{1,256}$`)
)

// Config is private runtime configuration. Its sensitive fields are omitted
// from JSON so a diagnostic or snapshot cannot serialize IDs, ranges, or
// credential bindings accidentally.
type Config struct {
	TenantID            string            `json:"-"`
	SpreadsheetID       string            `json:"-"`
	CredentialReference string            `json:"-"`
	ReadOnly            bool              `json:"-"`
	Scopes              []string          `json:"-"`
	Ranges              map[string]string `json:"-"`
}

func (config Config) Validate() error {
	if !tenantPattern.MatchString(config.TenantID) || !spreadsheetIDPattern.MatchString(config.SpreadsheetID) ||
		!validCredentialReference(config.CredentialReference, config.TenantID) || !config.ReadOnly ||
		!sameScopes(config.Scopes) || len(config.Ranges) != len(layouts) {
		return ErrInvalidConfig
	}
	for _, layout := range layouts {
		configuredRange, exists := config.Ranges[layout.DatasetID]
		if !exists || !parseConfiguredRange(layout, configuredRange) {
			return ErrInvalidConfig
		}
	}
	return nil
}

func validCredentialReference(reference, tenantID string) bool {
	if !credentialRefPattern.MatchString(reference) {
		return false
	}
	_, path, found := strings.Cut(reference, "://")
	if !found {
		return false
	}
	segments := strings.Split(path, "/")
	if len(segments) < 2 || segments[0] != tenantID {
		return false
	}
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func sameScopes(scopes []string) bool {
	if len(scopes) != 2 {
		return false
	}
	actual := append([]string(nil), scopes...)
	sort.Strings(actual)
	wanted := []string{DriveMetadataReadOnlyScope, SheetsReadOnlyScope}
	sort.Strings(wanted)
	return actual[0] == wanted[0] && actual[1] == wanted[1]
}

// SnapshotReader intentionally exposes only revision metadata and cell reads.
// The production HTTP adapter below sends GET requests exclusively.
type SnapshotReader interface {
	GetRevision(context.Context, string) (string, error)
	GetValues(context.Context, string, string) ([][]string, error)
}

type AccessTokenSource interface {
	AccessToken(context.Context) (string, error)
	BindingReference() string
}

type GoogleSheetsReader struct {
	tokens               AccessTokenSource
	client               *http.Client
	sheetsBaseURL        string
	driveBaseURL         string
	allowedSpreadsheetID string
	allowedRanges        map[string]struct{}
}

func NewAuthorizedReader(config Config, tokens AccessTokenSource, client *http.Client) (*GoogleSheetsReader, error) {
	if config.Validate() != nil || tokens == nil || tokens.BindingReference() != config.CredentialReference {
		return nil, ErrInvalidConfig
	}
	reader, err := newGoogleSheetsReader(tokens, client, "https://sheets.googleapis.com", "https://www.googleapis.com")
	if err != nil {
		return nil, err
	}
	reader.allowedSpreadsheetID = config.SpreadsheetID
	reader.allowedRanges = make(map[string]struct{}, len(config.Ranges))
	for _, configuredRange := range config.Ranges {
		reader.allowedRanges[configuredRange] = struct{}{}
	}
	return reader, nil
}

func newGoogleSheetsReader(tokens AccessTokenSource, client *http.Client, sheetsBaseURL, driveBaseURL string) (*GoogleSheetsReader, error) {
	sheetsURL, sheetsErr := url.Parse(sheetsBaseURL)
	driveURL, driveErr := url.Parse(driveBaseURL)
	if tokens == nil || sheetsErr != nil || driveErr != nil || sheetsURL.Host == "" || driveURL.Host == "" ||
		(sheetsURL.Scheme != "https" && sheetsURL.Scheme != "http") ||
		(driveURL.Scheme != "https" && driveURL.Scheme != "http") || sheetsURL.User != nil || driveURL.User != nil {
		return nil, ErrInvalidConfig
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	} else {
		clone := *client
		client = &clone
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &GoogleSheetsReader{
		tokens: tokens, client: client,
		sheetsBaseURL: strings.TrimRight(sheetsBaseURL, "/"), driveBaseURL: strings.TrimRight(driveBaseURL, "/"),
	}, nil
}

func (reader *GoogleSheetsReader) GetRevision(ctx context.Context, spreadsheetID string) (string, error) {
	if ctx == nil || !spreadsheetIDPattern.MatchString(spreadsheetID) ||
		reader.allowedSpreadsheetID != "" && spreadsheetID != reader.allowedSpreadsheetID {
		return "", ErrInvalidConfig
	}
	token, err := reader.tokens.AccessToken(ctx)
	if err != nil || strings.TrimSpace(token) == "" {
		return "", ErrReadFailed
	}
	endpoint := reader.driveBaseURL + "/drive/v3/files/" + url.PathEscape(spreadsheetID) + "?fields=version"
	body, err := reader.get(ctx, endpoint, token)
	if err != nil {
		return "", err
	}
	var response struct {
		Version json.RawMessage `json:"version"`
	}
	if err := json.Unmarshal(body, &response); err != nil || len(response.Version) == 0 {
		return "", ErrReadFailed
	}
	version := ""
	if err := json.Unmarshal(response.Version, &version); err != nil {
		version = strings.TrimSpace(string(response.Version))
	}
	if _, err := strconv.ParseUint(version, 10, 64); err != nil {
		return "", ErrReadFailed
	}
	return version, nil
}

func (reader *GoogleSheetsReader) GetValues(ctx context.Context, spreadsheetID, configuredRange string) ([][]string, error) {
	if ctx == nil || !spreadsheetIDPattern.MatchString(spreadsheetID) || len(configuredRange) > 256 ||
		strings.ContainsAny(configuredRange, "\r\n\x00") ||
		reader.allowedSpreadsheetID != "" && spreadsheetID != reader.allowedSpreadsheetID {
		return nil, ErrInvalidConfig
	}
	if reader.allowedRanges != nil {
		if _, allowed := reader.allowedRanges[configuredRange]; !allowed {
			return nil, ErrInvalidConfig
		}
	}
	if reader.tokens == nil {
		return nil, ErrInvalidConfig
	}
	token, err := reader.tokens.AccessToken(ctx)
	if err != nil || strings.TrimSpace(token) == "" {
		return nil, ErrReadFailed
	}
	endpoint := reader.sheetsBaseURL + "/v4/spreadsheets/" + url.PathEscape(spreadsheetID) + "/values/" + url.PathEscape(configuredRange) +
		"?valueRenderOption=FORMATTED_VALUE&majorDimension=ROWS"
	body, err := reader.get(ctx, endpoint, token)
	if err != nil {
		return nil, err
	}
	var response struct {
		Values [][]json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, ErrReadFailed
	}
	if len(response.Values) > MaxRows {
		return nil, ErrTooLarge
	}
	rows := make([][]string, len(response.Values))
	for rowIndex, row := range response.Values {
		if len(row) > MaxColumns {
			return nil, ErrTooLarge
		}
		rows[rowIndex] = make([]string, len(row))
		for columnIndex, cell := range row {
			value, err := decodeCell(cell)
			if err != nil || len(value) > MaxCellBytes {
				return nil, ErrReadFailed
			}
			rows[rowIndex][columnIndex] = value
		}
	}
	return rows, nil
}

func (reader *GoogleSheetsReader) get(ctx context.Context, endpoint, token string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, ErrReadFailed
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	response, err := reader.client.Do(request)
	if err != nil {
		return nil, ErrReadFailed
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, ErrReadFailed
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, MaxResponseBytes+1))
	if err != nil || len(body) > MaxResponseBytes {
		return nil, ErrTooLarge
	}
	return body, nil
}

func decodeCell(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text, nil
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return "", ErrReadFailed
	}
	switch typed := value.(type) {
	case bool:
		return strconv.FormatBool(typed), nil
	case json.Number:
		return typed.String(), nil
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	default:
		return "", ErrReadFailed
	}
}

type Snapshot struct {
	SourceID             string            `json:"source_id"`
	LayoutVersion        string            `json:"layout_version"`
	ObservedAt           time.Time         `json:"observed_at"`
	SnapshotSHA256       string            `json:"snapshot_sha256"`
	RevisionFingerprint  string            `json:"revision_fingerprint"`
	ReadOnly             bool              `json:"read_only"`
	Visibility           string            `json:"visibility"`
	SourceSchemaVerified bool              `json:"source_schema_verified"`
	Complete             bool              `json:"complete"`
	Completeness         string            `json:"completeness"`
	Datasets             []DatasetSnapshot `json:"datasets"`
}

type DatasetSnapshot struct {
	DatasetID        string         `json:"dataset_id"`
	HeaderRow        int            `json:"header_row"`
	RowsRead         int            `json:"rows_read"`
	RowsSkippedBlank int            `json:"rows_skipped_blank"`
	RedactedValues   int            `json:"redacted_values"`
	MappingWarnings  []string       `json:"mapping_warnings,omitempty"`
	Interpretation   string         `json:"interpretation"`
	Candidates       []RowCandidate `json:"candidates"`
}

type RowCandidate struct {
	DatasetID            string                `json:"dataset_id"`
	ExternalKey          string                `json:"external_key"`
	IdentityKind         string                `json:"identity_kind"`
	RowNumber            int                   `json:"source_row_number"`
	Fields               map[string]string     `json:"source_values"`
	NormalizedAmounts    map[string]string     `json:"normalized_amounts,omitempty"`
	AmountStatus         map[string]string     `json:"amount_status,omitempty"`
	AmountAttribution    string                `json:"amount_attribution,omitempty"`
	RedactionCount       int                   `json:"redaction_count"`
	ExerciseStatus       string                `json:"exercise_status"`
	IdentifierCandidates []IdentifierCandidate `json:"identifier_candidates,omitempty"`
	Claims               []AdministrativeClaim `json:"administrative_claims,omitempty"`
	ValidationIssues     []string              `json:"validation_issues,omitempty"`
	RedactedFields       []string              `json:"redacted_fields,omitempty"`
	MappingConfidence    string                `json:"mapping_confidence"`
	SourceSchemaVerified bool                  `json:"source_schema_verified"`
	Complete             bool                  `json:"complete"`
}

type IdentifierCandidate struct {
	Field    string `json:"field"`
	Value    string `json:"value"`
	Ordinal  int    `json:"ordinal"`
	GroupKey string `json:"group_key"`
}

type AdministrativeClaim struct {
	Field    string `json:"field"`
	Value    string `json:"value"`
	Meaning  string `json:"meaning"`
	Verified bool   `json:"verified"`
}

func Capture(ctx context.Context, reader SnapshotReader, config Config) (Snapshot, error) {
	if ctx == nil || reader == nil || config.Validate() != nil {
		return Snapshot{}, ErrInvalidConfig
	}
	for attempt := 0; attempt < MaxSnapshotAttempts; attempt++ {
		before, err := reader.GetRevision(ctx, config.SpreadsheetID)
		if err != nil || before == "" {
			return Snapshot{}, ErrReadFailed
		}
		rawDatasets := make([][][]string, 0, len(layouts))
		totalBytes := 0
		for _, layout := range layouts {
			rows, err := reader.GetValues(ctx, config.SpreadsheetID, config.Ranges[layout.DatasetID])
			if err != nil {
				return Snapshot{}, ErrReadFailed
			}
			for _, row := range rows {
				for _, cell := range row {
					totalBytes += len(cell)
					if totalBytes > MaxResponseBytes {
						return Snapshot{}, ErrTooLarge
					}
				}
			}
			rawDatasets = append(rawDatasets, rows)
		}
		after, err := reader.GetRevision(ctx, config.SpreadsheetID)
		if err != nil || after == "" {
			return Snapshot{}, ErrReadFailed
		}
		if before != after {
			continue
		}
		datasets := make([]DatasetSnapshot, 0, len(layouts))
		for index, layout := range layouts {
			dataset, err := parseDataset(layout, rawDatasets[index])
			if err != nil {
				return Snapshot{}, err
			}
			datasets = append(datasets, dataset)
		}
		snapshot := Snapshot{
			SourceID: SourceID, LayoutVersion: LayoutVersion, ObservedAt: time.Now().UTC(),
			RevisionFingerprint: digestString(after), ReadOnly: true, Visibility: "PRIVATE",
			SourceSchemaVerified: false, Complete: false, Completeness: "unknown", Datasets: datasets,
		}
		encoded, err := json.Marshal(snapshot)
		if err != nil || len(encoded) > MaxResponseBytes {
			return Snapshot{}, ErrReadFailed
		}
		snapshot.SnapshotSHA256 = "sha256:" + digestBytes(encoded)
		return snapshot, nil
	}
	return Snapshot{}, ErrSnapshotChanged
}

func parseDataset(layout SheetLayout, rows [][]string) (DatasetSnapshot, error) {
	if layout.DatasetID == "" || layout.HeaderRow < 1 || layout.HeaderRow > 2 || layout.EndColumn < 1 || layout.EndColumn > MaxColumns ||
		len(rows) < layout.HeaderRow || len(rows) > MaxRows {
		return DatasetSnapshot{}, ErrSchemaDrift
	}
	for _, row := range rows {
		if len(row) > layout.EndColumn || len(row) > MaxColumns {
			return DatasetSnapshot{}, ErrTooLarge
		}
		for _, cell := range row {
			if len(cell) > MaxCellBytes || strings.ContainsRune(cell, '\x00') {
				return DatasetSnapshot{}, ErrTooLarge
			}
		}
	}
	header := rows[layout.HeaderRow-1]
	columns, warnings, err := mapHeaders(layout, header)
	if err != nil {
		return DatasetSnapshot{}, err
	}
	dataset := DatasetSnapshot{
		DatasetID: layout.DatasetID, HeaderRow: layout.HeaderRow, Interpretation: layout.Interpretation,
		RowsRead: 0, MappingWarnings: warnings, Candidates: make([]RowCandidate, 0),
	}
	seenKeys := make(map[string]struct{})
	for rowIndex := layout.HeaderRow; rowIndex < len(rows); rowIndex++ {
		row := rows[rowIndex]
		candidate, blank, err := parseRow(layout, columns, row, rowIndex+1, warnings)
		if err != nil {
			return DatasetSnapshot{}, err
		}
		if blank {
			dataset.RowsSkippedBlank++
			continue
		}
		if _, duplicate := seenKeys[candidate.ExternalKey]; duplicate {
			return DatasetSnapshot{}, ErrDuplicateCandidate
		}
		seenKeys[candidate.ExternalKey] = struct{}{}
		dataset.RowsRead++
		dataset.RedactedValues += candidate.RedactionCount
		dataset.Candidates = append(dataset.Candidates, candidate)
	}
	return dataset, nil
}

func parseRow(layout SheetLayout, columns map[string]int, row []string, rowNumber int, mappingWarnings []string) (RowCandidate, bool, error) {
	fields := make(map[string]string, len(columns))
	normalizedAmounts := make(map[string]string)
	amountStatus := make(map[string]string)
	issues := make([]string, 0)
	redactedFields := make([]string, 0)
	references := make([]IdentifierCandidate, 0)
	claims := make([]AdministrativeClaim, 0)
	redactions := 0
	excludedRedactions := 0
	allBlank := true
	for _, field := range layout.Fields {
		position, exists := columns[field.Name]
		if !exists {
			continue
		}
		value := ""
		if position < len(row) {
			value = strings.TrimSpace(row[position])
		}
		if value != "" {
			allBlank = false
		}
		clean, redacted := redactSensitiveText(value)
		if redacted {
			redactions++
			redactedFields = append(redactedFields, field.Name)
		}
		if clean != "" {
			fields[field.Name] = clean
		}
		if field.Kind == KindExercise && value != "" && !validExercise(value) {
			issues = append(issues, "EXERCISE_NOT_FOUR_DIGIT_YEAR")
		}
		if field.Kind == KindMoney && value != "" {
			normalized, status := normalizeMoney(value)
			amountStatus[field.Name] = status
			if normalized != "" {
				normalizedAmounts[field.Name] = normalized
			} else {
				issues = append(issues, "AMOUNT_REQUIRES_REVIEW")
			}
		}
		if field.Reference && clean != "" {
			for ordinal, identifier := range splitIdentifiers(clean) {
				references = append(references, IdentifierCandidate{Field: field.Name, Value: identifier, Ordinal: ordinal + 1})
			}
		}
		if field.Name == "status_label" || field.Name == "sgpe_status_label" {
			if clean != "" {
				claims = append(claims, AdministrativeClaim{Field: field.Name, Value: clean, Meaning: "ADMINISTRATIVE_STATUS_LABEL", Verified: false})
			}
		}
		if field.Name == "payment_column_date_candidate" && clean != "" {
			claims = append(claims, AdministrativeClaim{Field: field.Name, Value: clean, Meaning: "NOT_PAYMENT_AMOUNT", Verified: false})
		}
	}
	if allBlank {
		return RowCandidate{}, true, nil
	}
	for position := 0; position < layout.EndColumn; position++ {
		if isExcluded(layout, position) && position < len(row) && strings.TrimSpace(row[position]) != "" {
			// Restricted columns are counted but their values are never copied or classified.
			redactions++
			excludedRedactions++
		}
	}
	key, identityKind := candidateKey(layout, fields)
	if key == "" {
		return RowCandidate{}, false, ErrInvalidLayout
	}
	for index := range references {
		references[index].GroupKey = key
	}
	exerciseStatus := "NOT_PRESENT_UNVERIFIED"
	if value, exists := fields["exercise"]; exists {
		if validExercise(value) {
			exerciseStatus = "FOUR_DIGIT_CANDIDATE_UNVERIFIED"
		} else {
			exerciseStatus = "INVALID_CANDIDATE"
		}
	}
	confidence := "NAME_POSITION_CANDIDATE"
	for _, warning := range mappingWarnings {
		if strings.HasPrefix(warning, "POSITION_FALLBACK:") {
			confidence = "POSITION_ONLY_CANDIDATE"
			break
		}
	}
	if identityKind == "CONTENT_FINGERPRINT" {
		issues = append(issues, "NO_VERIFIED_SOURCE_IDENTIFIER")
	}
	amountAttribution := ""
	if len(amountStatus) > 0 {
		amountAttribution = "ROW_TOTAL_NOT_ALLOCATED_TO_IDENTIFIERS"
	}
	if _, exists := columns["exercise"]; !exists && containsField(layout, "exercise") {
		issues = append(issues, "EXERCISE_NOT_PRESENT_IN_SOURCE_COLUMNS")
	}
	sort.Strings(issues)
	sort.Strings(redactedFields)
	if len(issues) > 0 && containsDuplicate(issues) {
		issues = uniqueStrings(issues)
	}
	if len(references) > 0 {
		for index := range references {
			references[index].Ordinal = index + 1
		}
	}
	if excludedRedactions > 0 {
		redactedFields = append(redactedFields, "excluded_columns")
	}
	return RowCandidate{
		DatasetID: layout.DatasetID, ExternalKey: key, IdentityKind: identityKind, RowNumber: rowNumber,
		Fields: fields, NormalizedAmounts: normalizedAmounts, AmountStatus: amountStatus,
		AmountAttribution: amountAttribution, RedactionCount: redactions, ExerciseStatus: exerciseStatus,
		IdentifierCandidates: references, Claims: claims, ValidationIssues: issues,
		RedactedFields: redactedFields, MappingConfidence: confidence,
		SourceSchemaVerified: false, Complete: false,
	}, false, nil
}

func candidateKey(layout SheetLayout, fields map[string]string) (string, string) {
	type keyField struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	parts := make([]keyField, 0, len(layout.KeyFields))
	complete := len(layout.KeyFields) > 0
	for _, name := range layout.KeyFields {
		value := strings.TrimSpace(fields[name])
		if value == "" || name == "exercise" && !validExercise(value) {
			complete = false
			break
		}
		parts = append(parts, keyField{Name: name, Value: value})
	}
	identityKind := "CANDIDATE_SOURCE_IDENTIFIERS_UNVERIFIED"
	if !complete {
		identityKind = "CONTENT_FINGERPRINT"
		parts = make([]keyField, 0, len(fields))
		names := make([]string, 0, len(fields))
		for name := range fields {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			parts = append(parts, keyField{Name: name, Value: fields[name]})
		}
	}
	material, err := json.Marshal(struct {
		DatasetID string     `json:"dataset_id"`
		Identity  string     `json:"identity_kind"`
		Fields    []keyField `json:"fields"`
	}{DatasetID: layout.DatasetID, Identity: identityKind, Fields: parts})
	if err != nil {
		return "", identityKind
	}
	return "sha256:" + digestBytes(material), identityKind
}

func normalizeMoney(value string) (string, string) {
	cleaned := strings.ToUpper(strings.TrimSpace(value))
	cleaned = strings.ReplaceAll(cleaned, "R$", "")
	cleaned = strings.ReplaceAll(cleaned, "\u00a0", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	if cleaned == "" || strings.ContainsAny(cleaned, "eE()") || strings.Count(cleaned, ",") > 1 || strings.Count(cleaned, ".") > 1 {
		return "", "UNPARSED_TEXT_REVIEW"
	}
	negative := strings.HasPrefix(cleaned, "-")
	if negative {
		cleaned = strings.TrimPrefix(cleaned, "-")
	}
	decimalSeparator := byte(0)
	comma := strings.LastIndexByte(cleaned, ',')
	dot := strings.LastIndexByte(cleaned, '.')
	if comma >= 0 && dot >= 0 {
		if comma > dot {
			decimalSeparator = ','
		} else {
			decimalSeparator = '.'
		}
	} else if comma >= 0 {
		decimalSeparator = ','
	} else if dot >= 0 {
		fractionLength := len(cleaned) - dot - 1
		if fractionLength == 2 {
			decimalSeparator = '.'
		} else {
			return "", "AMBIGUOUS_SEPARATOR_REVIEW"
		}
	}
	whole := cleaned
	fraction := "00"
	if decimalSeparator != 0 {
		parts := strings.Split(cleaned, string(decimalSeparator))
		if len(parts) != 2 || len(parts[1]) < 1 || len(parts[1]) > 2 || !digitsOnly(parts[1]) {
			return "", "UNPARSED_TEXT_REVIEW"
		}
		whole, fraction = parts[0], parts[1]
		if len(fraction) == 1 {
			fraction += "0"
		}
		thousandsSeparator := byte('.')
		if decimalSeparator == '.' {
			thousandsSeparator = ','
		}
		if strings.ContainsRune(whole, rune(thousandsSeparator)) {
			groups := strings.Split(whole, string(thousandsSeparator))
			if len(groups[0]) < 1 || len(groups[0]) > 3 || !digitsOnly(groups[0]) {
				return "", "UNPARSED_TEXT_REVIEW"
			}
			for _, group := range groups[1:] {
				if len(group) != 3 || !digitsOnly(group) {
					return "", "UNPARSED_TEXT_REVIEW"
				}
			}
			whole = strings.Join(groups, "")
		}
	} else if !digitsOnly(whole) {
		return "", "UNPARSED_TEXT_REVIEW"
	}
	if !digitsOnly(whole) || len(whole) > 18 {
		return "", "UNPARSED_TEXT_REVIEW"
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	if negative && (whole != "0" || fraction != "00") {
		whole = "-" + whole
	}
	return whole + "." + fraction, "PARSED_EXACT_DECIMAL"
}

func redactSensitiveText(value string) (string, bool) {
	cleaned := value
	redacted := false
	for _, pattern := range sensitiveTextPatterns {
		if pattern.MatchString(cleaned) {
			cleaned = pattern.ReplaceAllString(cleaned, "[REDACTED]")
			redacted = true
		}
	}
	if sensitiveAccountPattern.MatchString(cleaned) {
		cleaned = "[REDACTED]"
		redacted = true
	}
	return cleaned, redacted
}

var identifierSeparator = regexp.MustCompile(`(?i)\s+e\s+`)

func splitIdentifiers(value string) []string {
	parts := identifierSeparator.Split(value, -1)
	identifiers := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		candidate := strings.TrimSpace(part)
		if candidate == "" {
			continue
		}
		if _, exists := seen[candidate]; exists {
			continue
		}
		seen[candidate] = struct{}{}
		identifiers = append(identifiers, candidate)
	}
	return identifiers
}

func validExercise(value string) bool {
	if len(value) != 4 || !digitsOnly(value) {
		return false
	}
	_, err := strconv.Atoi(value)
	return err == nil
}

func digitsOnly(value string) bool {
	if value == "" {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func containsField(layout SheetLayout, name string) bool {
	for _, field := range layout.Fields {
		if field.Name == name {
			return true
		}
	}
	return false
}

func containsDuplicate(values []string) bool {
	for index := 1; index < len(values); index++ {
		if values[index] == values[index-1] {
			return true
		}
	}
	return false
}

func uniqueStrings(values []string) []string {
	if len(values) == 0 {
		return values
	}
	result := values[:1]
	for _, value := range values[1:] {
		if value != result[len(result)-1] {
			result = append(result, value)
		}
	}
	return result
}

func digestString(value string) string { return "sha256:" + digestBytes([]byte(value)) }

func digestBytes(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}
