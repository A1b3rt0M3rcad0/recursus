// Package ingest parses bounded manual source files into deterministic, typed
// rows. It never mutates the source bytes and reports row-level failures
// without including source values in the report.
package ingest

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/transform"
)

const (
	MaxRows                 = 10000
	MaxColumns              = 4096
	MaxCells                = 250000
	MaxRecordBytes          = 1 << 20
	MaxSampleRows           = 3
	MaxInputBytes           = 64 << 20
	MaxXLSXEntries          = 256
	MaxXLSXEntryBytes       = 32 << 20
	MaxXLSXTotalBytes       = 64 << 20
	MaxXLSXCompressionRatio = 200
)

var (
	ErrInvalidFile   = errors.New("invalid import file")
	ErrInputTooLarge = errors.New("import file exceeds parser size limit")
	ErrZipBomb       = errors.New("xlsx archive exceeds safe limits")
	ErrMunicipality  = errors.New("import file has missing or mixed municipality codes")
	targetName       = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]{0,63}$")
	moneyDigits      = regexp.MustCompile("^[0-9]{1,18}([.,][0-9]{1,2})?$")
	integerValue     = regexp.MustCompile("^-?[0-9]{1,20}$")
	cellReference    = regexp.MustCompile("^[A-Za-z]+[1-9][0-9]*$")
)

type FieldMapping struct {
	Target      string   `json:"target"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	DateLayouts []string `json:"date_layouts,omitempty"`
}

type Options struct {
	ContentType       string                  `json:"content_type"`
	Encoding          string                  `json:"encoding"`
	Delimiter         string                  `json:"delimiter,omitempty"`
	HeaderRow         int                     `json:"header_row,omitempty"`
	SheetName         string                  `json:"sheet_name,omitempty"`
	ExternalKeyColumn string                  `json:"external_key_column"`
	ObservedAtColumn  string                  `json:"observed_at_column"`
	ObservedAt        time.Time               `json:"observed_at,omitempty"`
	ObservedAtLayouts []string                `json:"observed_at_layouts,omitempty"`
	Columns           map[string]FieldMapping `json:"columns"`
}

type Row struct {
	Number       int             `json:"row_number"`
	ExternalKey  string          `json:"-"`
	ObservedAt   time.Time       `json:"-"`
	Municipality string          `json:"-"`
	Status       string          `json:"status"`
	ErrorCodes   []string        `json:"error_codes,omitempty"`
	Fields       json.RawMessage `json:"-"`
}

type Report struct {
	ContentSHA256   string      `json:"content_sha256"`
	InputCount      int         `json:"input_count"`
	AcceptedCount   int         `json:"accepted_count"`
	RejectedCount   int         `json:"rejected_count"`
	IgnoredCount    int         `json:"ignored_count"`
	DuplicateCount  int         `json:"duplicate_count"`
	PublishedCount  int         `json:"published_count"`
	Columns         []string    `json:"columns"`
	UnmappedColumns []string    `json:"unmapped_columns"`
	Sample          []SampleRow `json:"sample"`
	Rows            []Row       `json:"rows"`
}

type SampleField struct {
	Target string `json:"target"`
	Type   string `json:"type"`
}

type SampleRow struct {
	Number     int           `json:"row_number"`
	Status     string        `json:"status"`
	Fields     []SampleField `json:"fields"`
	ErrorCodes []string      `json:"error_codes,omitempty"`
}

type Result struct {
	Rows         []Row
	Report       Report
	Municipality string
}

type inputRecord struct {
	number int
	values map[string]any
}

type xlsxNumber string

func Parse(data []byte, options Options) (Result, error) {
	return ParseReader(bytes.NewReader(data), options)
}

func ParseReader(input io.Reader, options Options) (Result, error) {
	return ParseReaderWithExternalKeys(input, options, nil)
}

// ParseReaderWithExternalKeys applies externally validated keys by physical
// CSV row number before deduplication. Non-CSV formats keep their normal key
// handling; callers should only supply overrides for a validated CSV import.
func ParseReaderWithExternalKeys(input io.Reader, options Options, externalKeys map[int]string) (Result, error) {
	if input == nil {
		return Result{}, ErrInvalidFile
	}
	if options.HeaderRow == 0 {
		options.HeaderRow = 1
	}
	if err := validateOptions(options); err != nil {
		return Result{}, err
	}
	reader, ok := input.(io.ReadSeeker)
	if !ok {
		data, err := io.ReadAll(io.LimitReader(input, MaxInputBytes+1))
		if err != nil || len(data) == 0 {
			return Result{}, ErrInvalidFile
		}
		if int64(len(data)) > MaxInputBytes {
			return Result{}, ErrInputTooLarge
		}
		return ParseReaderWithExternalKeys(bytes.NewReader(data), options, externalKeys)
	}
	size, err := reader.Seek(0, io.SeekEnd)
	if err != nil || size < 1 {
		return Result{}, ErrInvalidFile
	}
	if size > MaxInputBytes {
		return Result{}, ErrInputTooLarge
	}
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return Result{}, ErrInvalidFile
	}
	hasher := sha256.New()
	if copied, err := io.Copy(hasher, reader); err != nil || copied != size {
		return Result{}, ErrInvalidFile
	}
	fileID := hex.EncodeToString(hasher.Sum(nil))
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return Result{}, ErrInvalidFile
	}
	var records []inputRecord
	var columns []string
	var municipality string
	switch options.ContentType {
	case "text/csv":
		records, columns, municipality, err = parseCSV(reader, options)
	case "application/json":
		records, columns, err = parseJSON(reader, options)
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		readerAt, ok := reader.(io.ReaderAt)
		if !ok {
			return Result{}, ErrInvalidFile
		}
		records, columns, err = parseXLSX(readerAt, size, options)
	default:
		err = ErrInvalidFile
	}
	if err != nil {
		return Result{}, err
	}
	if len(records) == 0 || len(records) > MaxRows || len(columns) == 0 || len(columns) > MaxColumns {
		return Result{}, ErrInvalidFile
	}
	result, err := normalize(records, columns, fileID, options, externalKeys)
	if err != nil {
		return Result{}, err
	}
	if options.ContentType != "text/csv" {
		if result.Municipality != "" {
			return Result{}, ErrMunicipality
		}
	} else if municipality != "" && result.Municipality != "" && municipality != result.Municipality {
		return Result{}, ErrMunicipality
	} else if municipality != "" {
		result.Municipality = municipality
	}
	if result.Municipality != "" {
		for i := range result.Rows {
			result.Rows[i].Municipality = result.Municipality
			if result.Rows[i].Status == "accepted" {
				fields, addErr := withMunicipality(result.Rows[i].Fields, result.Municipality)
				if addErr != nil {
					return Result{}, ErrInvalidFile
				}
				result.Rows[i].Fields = fields
			}
			result.Report.Rows[i] = result.Rows[i]
		}
	}
	return result, nil
}

func validateOptions(options Options) error {
	switch options.ContentType {
	case "text/csv", "application/json", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
	default:
		return ErrInvalidFile
	}
	switch strings.ToLower(strings.TrimSpace(options.Encoding)) {
	case "", "auto", "utf-8", "utf8", "latin-1", "latin1":
	default:
		return ErrInvalidFile
	}
	if options.HeaderRow < 1 || options.HeaderRow > 1000 || len(options.Columns) == 0 || len(options.Columns) > 64 {
		return ErrInvalidFile
	}
	if len(options.SheetName) > 128 {
		return ErrInvalidFile
	}
	if options.ContentType == "text/csv" {
		if options.Delimiter == "" {
			return ErrInvalidFile
		}
		delimiter := []rune(options.Delimiter)
		if len(delimiter) != 1 || delimiter[0] == '"' || delimiter[0] == '\r' || delimiter[0] == '\n' {
			return ErrInvalidFile
		}
	} else if options.ContentType != "application/json" && strings.TrimSpace(options.Encoding) != "" &&
		!strings.EqualFold(options.Encoding, "auto") && !strings.EqualFold(options.Encoding, "utf-8") && !strings.EqualFold(options.Encoding, "utf8") {
		return ErrInvalidFile
	}
	if !validColumnName(options.ExternalKeyColumn) ||
		options.ObservedAt.IsZero() && !validColumnName(options.ObservedAtColumn) ||
		!options.ObservedAt.IsZero() && options.ObservedAtColumn != "" ||
		options.ObservedAtColumn != "" && normalizeName(options.ExternalKeyColumn) == normalizeName(options.ObservedAtColumn) {
		return ErrInvalidFile
	}
	targets := make(map[string]struct{}, len(options.Columns))
	for source, mapping := range options.Columns {
		if !validColumnName(source) || !targetName.MatchString(mapping.Target) {
			return ErrInvalidFile
		}
		kind := mapping.Type
		if kind == "" {
			kind = "string"
		}
		switch kind {
		case "string", "identifier", "date", "money", "integer", "boolean":
		default:
			return ErrInvalidFile
		}
		if kind != "date" && len(mapping.DateLayouts) > 0 {
			return ErrInvalidFile
		}
		if len(mapping.DateLayouts) > 16 {
			return ErrInvalidFile
		}
		for _, layout := range mapping.DateLayouts {
			if !validDateLayout(layout) {
				return ErrInvalidFile
			}
		}
		target := strings.ToLower(mapping.Target)
		if _, exists := targets[target]; exists {
			return ErrInvalidFile
		}
		targets[target] = struct{}{}
		if options.ContentType != "text/csv" && (target == "municipality_ibge" || target == "municipality_ibge_code") {
			return ErrMunicipality
		}
	}
	for _, layout := range options.ObservedAtLayouts {
		if !validDateLayout(layout) {
			return ErrInvalidFile
		}
	}
	if len(options.ObservedAtLayouts) > 16 {
		return ErrInvalidFile
	}
	return nil
}

func validDateLayout(layout string) bool {
	return strings.TrimSpace(layout) != "" && len(layout) <= 64
}

func validColumnName(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= 128 && !strings.ContainsAny(value, "\x00\r\n")
}

func normalizeName(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func parseCSV(input io.ReadSeeker, options Options) ([]inputRecord, []string, string, error) {
	text, err := decodeTextReader(input, options.Encoding)
	if err != nil {
		return nil, nil, "", err
	}
	csvReader := csv.NewReader(text)
	csvReader.Comma = []rune(options.Delimiter)[0]
	csvReader.FieldsPerRecord = -1
	csvReader.ReuseRecord = false
	var header []string
	for row := 1; row <= options.HeaderRow; row++ {
		header, err = csvReader.Read()
		if err != nil {
			return nil, nil, "", ErrInvalidFile
		}
		if row < options.HeaderRow {
			header = nil
		}
	}
	header, err = validateHeaders(header)
	if err != nil {
		return nil, nil, "", err
	}
	var records []inputRecord
	municipalityIndexes := make([]int, 0, 2)
	for i, column := range header {
		if column == "municipality_ibge" || column == "municipality_ibge_code" {
			municipalityIndexes = append(municipalityIndexes, i)
		}
	}
	municipality := ""
	for rowNo := options.HeaderRow + 1; ; rowNo++ {
		values, readErr := csvReader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil || len(values) != len(header) || recordSize(values) > MaxRecordBytes {
			return nil, nil, "", ErrInvalidFile
		}
		if len(records) >= MaxRows || (len(records)+1)*len(header) > MaxCells {
			return nil, nil, "", ErrInvalidFile
		}
		record := make(map[string]any, len(header))
		for i, column := range header {
			record[column] = values[i]
		}
		if len(municipalityIndexes) > 0 {
			rowMunicipality := ""
			for _, index := range municipalityIndexes {
				value := strings.TrimSpace(values[index])
				if len(value) != 7 || !allDigits(value) || (rowMunicipality != "" && rowMunicipality != value) {
					return nil, nil, "", ErrMunicipality
				}
				rowMunicipality = value
			}
			if municipality != "" && municipality != rowMunicipality {
				return nil, nil, "", ErrMunicipality
			}
			municipality = rowMunicipality
		}
		records = append(records, inputRecord{number: rowNo, values: record})
	}
	return records, header, municipality, nil
}

func parseJSON(input io.ReadSeeker, options Options) ([]inputRecord, []string, error) {
	text, err := decodeTextReader(input, options.Encoding)
	if err != nil {
		return nil, nil, err
	}
	decoder := json.NewDecoder(text)
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil || token != json.Delim('[') {
		return nil, nil, ErrInvalidFile
	}
	var records []inputRecord
	columnSet := map[string]struct{}{}
	for decoder.More() {
		if len(records) >= MaxRows {
			return nil, nil, ErrInvalidFile
		}
		value, readErr := readJSONValue(decoder, 0)
		if readErr != nil {
			return nil, nil, ErrInvalidFile
		}
		object, ok := value.(map[string]any)
		if !ok || len(object) == 0 || len(object) > MaxColumns {
			return nil, nil, ErrInvalidFile
		}
		if encoded, encodeErr := json.Marshal(object); encodeErr != nil || len(encoded) > MaxRecordBytes {
			return nil, nil, ErrInvalidFile
		}
		for key := range object {
			if key == "municipality_ibge" || key == "municipality_ibge_code" {
				return nil, nil, ErrMunicipality
			}
			columnSet[key] = struct{}{}
		}
		if len(columnSet) > MaxColumns {
			return nil, nil, ErrInvalidFile
		}
		if (len(records)+1)*len(columnSet) > MaxCells {
			return nil, nil, ErrInvalidFile
		}
		records = append(records, inputRecord{number: len(records) + 1, values: object})
	}
	if _, err := decoder.Token(); err != nil {
		return nil, nil, ErrInvalidFile
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, nil, ErrInvalidFile
	}
	columns := make([]string, 0, len(columnSet))
	for name := range columnSet {
		columns = append(columns, name)
	}
	sort.Strings(columns)
	return records, columns, nil
}

func readJSONValue(decoder *json.Decoder, depth int) (any, error) {
	if depth > 64 {
		return nil, ErrInvalidFile
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch value := token.(type) {
	case json.Delim:
		switch value {
		case '{':
			object := map[string]any{}
			for decoder.More() {
				keyToken, keyErr := decoder.Token()
				key, ok := keyToken.(string)
				if keyErr != nil || !ok {
					return nil, ErrInvalidFile
				}
				canonical := normalizeName(key)
				if _, exists := object[canonical]; exists {
					return nil, ErrInvalidFile
				}
				child, childErr := readJSONValue(decoder, depth+1)
				if childErr != nil {
					return nil, childErr
				}
				object[canonical] = child
			}
			_, err := decoder.Token()
			return object, err
		case '[':
			values := make([]any, 0)
			for decoder.More() {
				child, childErr := readJSONValue(decoder, depth+1)
				if childErr != nil {
					return nil, childErr
				}
				values = append(values, child)
				if len(values) > MaxColumns {
					return nil, ErrInvalidFile
				}
			}
			_, err := decoder.Token()
			return values, err
		default:
			return nil, ErrInvalidFile
		}
	default:
		return token, nil
	}
}

func parseXLSX(input io.ReaderAt, size int64, options Options) ([]inputRecord, []string, error) {
	reader, err := zip.NewReader(input, size)
	if err != nil || len(reader.File) == 0 || len(reader.File) > MaxXLSXEntries {
		return nil, nil, ErrInvalidFile
	}
	files := make(map[string]*zip.File, len(reader.File))
	totalUncompressed := uint64(0)
	for _, file := range reader.File {
		name := file.Name
		clean := path.Clean(name)
		if strings.Contains(name, "\\") || path.IsAbs(name) || clean == ".." || strings.HasPrefix(clean, "../") ||
			clean != name && !strings.HasSuffix(name, "/") {
			return nil, nil, ErrInvalidFile
		}
		if _, exists := files[name]; exists {
			return nil, nil, ErrInvalidFile
		}
		if file.UncompressedSize64 > MaxXLSXEntryBytes {
			return nil, nil, ErrZipBomb
		}
		totalUncompressed += file.UncompressedSize64
		if totalUncompressed > MaxXLSXTotalBytes {
			return nil, nil, ErrZipBomb
		}
		if file.UncompressedSize64 > 0 && (file.CompressedSize64 == 0 ||
			file.UncompressedSize64 > file.CompressedSize64*MaxXLSXCompressionRatio) {
			return nil, nil, ErrZipBomb
		}
		files[name] = file
	}
	sheets, err := parseXLSXWorkbook(files["xl/workbook.xml"])
	if err != nil || len(sheets) == 0 {
		return nil, nil, ErrInvalidFile
	}
	relationshipTarget, err := parseXLSXRelationships(files["xl/_rels/workbook.xml.rels"])
	if err != nil {
		return nil, nil, ErrInvalidFile
	}
	selected := sheets[0]
	if options.SheetName != "" {
		found := false
		for _, sheet := range sheets {
			if sheet.name == options.SheetName {
				selected, found = sheet, true
				break
			}
		}
		if !found {
			return nil, nil, ErrInvalidFile
		}
	}
	target := relationshipTarget[selected.id]
	if strings.HasPrefix(target, "/xl/") {
		target = strings.TrimPrefix(target, "/")
	} else {
		target = path.Clean(path.Join("xl", target))
	}
	target = path.Clean(target)
	if !strings.HasPrefix(target, "xl/worksheets/") || target == "xl/worksheets/" {
		return nil, nil, ErrInvalidFile
	}
	sharedStrings, err := parseXLSXSharedStrings(files["xl/sharedStrings.xml"])
	if err != nil {
		return nil, nil, ErrInvalidFile
	}
	return parseXLSXWorksheet(files[target], sharedStrings, options)
}

type xlsxSheet struct {
	name string
	id   string
}

const xlsxRelationshipsNamespace = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"

func xlsxDecoder(file *zip.File) (*xml.Decoder, io.ReadCloser, error) {
	if file == nil || file.UncompressedSize64 > MaxXLSXEntryBytes {
		return nil, nil, ErrInvalidFile
	}
	reader, err := file.Open()
	if err != nil {
		return nil, nil, err
	}
	return xml.NewDecoder(reader), reader, nil
}

func parseXLSXWorkbook(file *zip.File) ([]xlsxSheet, error) {
	decoder, reader, err := xlsxDecoder(file)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	sheets := make([]xlsxSheet, 0, 4)
	for {
		token, tokenErr := decoder.Token()
		if errors.Is(tokenErr, io.EOF) {
			break
		}
		if tokenErr != nil {
			return nil, ErrInvalidFile
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "sheet" {
			continue
		}
		var sheet xlsxSheet
		for _, attribute := range start.Attr {
			switch {
			case attribute.Name.Local == "name":
				sheet.name = attribute.Value
			case attribute.Name.Local == "id" && attribute.Name.Space == xlsxRelationshipsNamespace:
				sheet.id = attribute.Value
			}
		}
		if len(sheets) >= MaxXLSXEntries || sheet.name == "" || len(sheet.name) > 128 || sheet.id == "" || len(sheet.id) > 256 {
			return nil, ErrInvalidFile
		}
		sheets = append(sheets, sheet)
	}
	return sheets, nil
}

func parseXLSXRelationships(file *zip.File) (map[string]string, error) {
	decoder, reader, err := xlsxDecoder(file)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	relationships := make(map[string]string)
	for {
		token, tokenErr := decoder.Token()
		if errors.Is(tokenErr, io.EOF) {
			break
		}
		if tokenErr != nil {
			return nil, ErrInvalidFile
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Relationship" {
			continue
		}
		id, target := "", ""
		for _, attribute := range start.Attr {
			switch attribute.Name.Local {
			case "Id":
				id = attribute.Value
			case "Target":
				target = attribute.Value
			}
		}
		if id == "" || len(id) > 256 || target == "" || len(target) > 1024 || len(relationships) >= MaxXLSXEntries {
			return nil, ErrInvalidFile
		}
		if _, exists := relationships[id]; exists {
			return nil, ErrInvalidFile
		}
		relationships[id] = target
	}
	return relationships, nil
}

func parseXLSXSharedStrings(file *zip.File) ([]string, error) {
	if file == nil {
		return nil, nil
	}
	decoder, reader, err := xlsxDecoder(file)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	values := make([]string, 0)
	for {
		token, tokenErr := decoder.Token()
		if errors.Is(tokenErr, io.EOF) {
			break
		}
		if tokenErr != nil {
			return nil, ErrInvalidFile
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "si" {
			continue
		}
		if len(values) >= MaxCells {
			return nil, ErrInvalidFile
		}
		value, readErr := readXLSXRichText(decoder, "si")
		if readErr != nil {
			return nil, readErr
		}
		values = append(values, value)
	}
	return values, nil
}

func readXLSXRichText(decoder *xml.Decoder, container string) (string, error) {
	var value strings.Builder
	depth := 1
	inText := false
	for depth > 0 {
		token, err := decoder.Token()
		if err != nil {
			return "", ErrInvalidFile
		}
		switch item := token.(type) {
		case xml.StartElement:
			depth++
			if item.Name.Local == "t" {
				inText = true
			}
		case xml.EndElement:
			if item.Name.Local == "t" {
				inText = false
			}
			depth--
			if depth == 0 && item.Name.Local != container {
				return "", ErrInvalidFile
			}
		case xml.CharData:
			if inText {
				if value.Len()+len(item) > MaxRecordBytes {
					return "", ErrInvalidFile
				}
				value.Write(item)
			}
		}
	}
	return value.String(), nil
}

func readXLSXElementText(decoder *xml.Decoder, element string) (string, error) {
	var value strings.Builder
	for {
		token, err := decoder.Token()
		if err != nil {
			return "", ErrInvalidFile
		}
		switch item := token.(type) {
		case xml.StartElement:
			return "", ErrInvalidFile
		case xml.EndElement:
			if item.Name.Local != element {
				return "", ErrInvalidFile
			}
			return value.String(), nil
		case xml.CharData:
			if value.Len()+len(item) > MaxRecordBytes {
				return "", ErrInvalidFile
			}
			value.Write(item)
		}
	}
}

func skipXLSXElement(decoder *xml.Decoder) error {
	depth := 1
	for depth > 0 {
		token, err := decoder.Token()
		if err != nil {
			return ErrInvalidFile
		}
		switch token.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return nil
}

func parseXLSXCell(decoder *xml.Decoder, start xml.StartElement, sharedStrings []string, rowNumber int) (int, any, error) {
	reference, cellType := "", ""
	for _, attribute := range start.Attr {
		switch attribute.Name.Local {
		case "r":
			reference = attribute.Value
		case "t":
			cellType = attribute.Value
		}
	}
	column, err := columnIndex(reference)
	if err != nil || column >= MaxColumns {
		return 0, nil, ErrInvalidFile
	}
	rowStart := len(reference)
	for rowStart > 0 && reference[rowStart-1] >= '0' && reference[rowStart-1] <= '9' {
		rowStart--
	}
	cellRow, parseErr := strconv.Atoi(reference[rowStart:])
	if parseErr != nil || cellRow != rowNumber {
		return 0, nil, ErrInvalidFile
	}
	cellValue, inlineValue := "", ""
	seenValue, seenInline := false, false
	for {
		token, tokenErr := decoder.Token()
		if tokenErr != nil {
			return 0, nil, ErrInvalidFile
		}
		switch item := token.(type) {
		case xml.StartElement:
			switch item.Name.Local {
			case "v":
				if seenValue {
					return 0, nil, ErrInvalidFile
				}
				cellValue, err = readXLSXElementText(decoder, "v")
				seenValue = true
			case "is":
				if seenInline {
					return 0, nil, ErrInvalidFile
				}
				inlineValue, err = readXLSXRichText(decoder, "is")
				seenInline = true
			default:
				err = skipXLSXElement(decoder)
			}
			if err != nil {
				return 0, nil, err
			}
		case xml.EndElement:
			if item.Name.Local != "c" {
				return 0, nil, ErrInvalidFile
			}
			var value any = cellValue
			switch cellType {
			case "s":
				index, indexErr := strconv.Atoi(cellValue)
				if indexErr != nil || index < 0 || index >= len(sharedStrings) || seenInline {
					return 0, nil, ErrInvalidFile
				}
				value = sharedStrings[index]
			case "inlineStr":
				if !seenInline || seenValue {
					return 0, nil, ErrInvalidFile
				}
				value = inlineValue
			case "", "n":
				if seenInline {
					return 0, nil, ErrInvalidFile
				}
				value = xlsxNumber(cellValue)
			case "str", "b":
				if seenInline {
					return 0, nil, ErrInvalidFile
				}
			default:
				return 0, nil, ErrInvalidFile
			}
			return column, value, nil
		}
	}
}

func parseXLSXWorksheet(file *zip.File, sharedStrings []string, options Options) ([]inputRecord, []string, error) {
	decoder, reader, err := xlsxDecoder(file)
	if err != nil {
		return nil, nil, err
	}
	defer reader.Close()
	var header []string
	rawRows := make([]inputRecord, 0)
	seenRows := make(map[int]struct{})
	var currentRowNumber int
	var rowValues map[int]any
	maxColumn := -1
	totalRows, totalCells, lastRowNumber := 0, 0, 0
	inSheetData := false
	for {
		token, tokenErr := decoder.Token()
		if errors.Is(tokenErr, io.EOF) {
			break
		}
		if tokenErr != nil {
			return nil, nil, ErrInvalidFile
		}
		switch item := token.(type) {
		case xml.StartElement:
			switch item.Name.Local {
			case "sheetData":
				if inSheetData {
					return nil, nil, ErrInvalidFile
				}
				inSheetData = true
			case "row":
				if !inSheetData {
					continue
				}
				if currentRowNumber != 0 {
					return nil, nil, ErrInvalidFile
				}
				rowNumber := 0
				for _, attribute := range item.Attr {
					if attribute.Name.Local == "r" {
						rowNumber, _ = strconv.Atoi(attribute.Value)
					}
				}
				if rowNumber < 1 || rowNumber > options.HeaderRow+MaxRows || rowNumber <= lastRowNumber {
					return nil, nil, ErrInvalidFile
				}
				totalRows++
				if totalRows > options.HeaderRow+MaxRows {
					return nil, nil, ErrInvalidFile
				}
				if _, exists := seenRows[rowNumber]; exists {
					return nil, nil, ErrInvalidFile
				}
				seenRows[rowNumber] = struct{}{}
				lastRowNumber, currentRowNumber = rowNumber, rowNumber
				rowValues = make(map[int]any)
				maxColumn = -1
			case "c":
				if currentRowNumber == 0 {
					continue
				}
				if totalCells >= MaxCells {
					return nil, nil, ErrInvalidFile
				}
				totalCells++
				column, value, cellErr := parseXLSXCell(decoder, item, sharedStrings, currentRowNumber)
				if cellErr != nil {
					return nil, nil, cellErr
				}
				if _, exists := rowValues[column]; exists {
					return nil, nil, ErrInvalidFile
				}
				rowValues[column] = value
				if column > maxColumn {
					maxColumn = column
				}
			}
		case xml.EndElement:
			switch item.Name.Local {
			case "row":
				if currentRowNumber == 0 {
					continue
				}
				if currentRowNumber == options.HeaderRow {
					if maxColumn < 0 {
						return nil, nil, ErrInvalidFile
					}
					rawHeader := make([]string, maxColumn+1)
					for index, value := range rowValues {
						rawHeader[index], _ = scalarString(value)
					}
					header, err = validateHeaders(rawHeader)
					if err != nil {
						return nil, nil, err
					}
					for _, column := range header {
						if column == "municipality_ibge" || column == "municipality_ibge_code" {
							return nil, nil, ErrMunicipality
						}
					}
				} else if currentRowNumber > options.HeaderRow && maxColumn >= 0 {
					if len(header) == 0 || maxColumn >= len(header) {
						return nil, nil, ErrInvalidFile
					}
					rowBytes := 0
					for _, value := range rowValues {
						text, _ := scalarString(value)
						rowBytes += len(text)
					}
					if len(rawRows) >= MaxRows || (len(rawRows)+1)*len(header) > MaxCells || rowBytes > MaxRecordBytes {
						return nil, nil, ErrInvalidFile
					}
					record := make(map[string]any, len(header))
					for index, name := range header {
						record[name] = rowValues[index]
					}
					rawRows = append(rawRows, inputRecord{number: currentRowNumber, values: record})
				}
				currentRowNumber = 0
				rowValues = nil
			case "sheetData":
				inSheetData = false
			}
		}
	}
	if currentRowNumber != 0 || inSheetData || len(header) == 0 || len(rawRows) == 0 {
		return nil, nil, ErrInvalidFile
	}
	return rawRows, header, nil
}

func columnIndex(reference string) (int, error) {
	if !cellReference.MatchString(reference) {
		return 0, ErrInvalidFile
	}
	i := 0
	found := false
	for _, value := range reference {
		letter := 0
		if value >= 'A' && value <= 'Z' {
			letter = int(value - 'A' + 1)
		}
		if value >= 'a' && value <= 'z' {
			letter = int(value - 'a' + 1)
		}
		if letter == 0 {
			break
		}
		if i > (MaxColumns-letter)/26 {
			return 0, ErrInvalidFile
		}
		i = i*26 + letter
		if i > MaxColumns {
			return 0, ErrInvalidFile
		}
		found = true
	}
	if !found || i < 1 {
		return 0, ErrInvalidFile
	}
	return i - 1, nil
}

func validateHeaders(header []string) ([]string, error) {
	if len(header) == 0 || len(header) > MaxColumns {
		return nil, ErrInvalidFile
	}
	result := make([]string, len(header))
	seen := map[string]struct{}{}
	for i, value := range header {
		name := normalizeName(value)
		if name == "" || len(name) > 128 {
			return nil, ErrInvalidFile
		}
		if _, exists := seen[name]; exists {
			return nil, ErrInvalidFile
		}
		seen[name] = struct{}{}
		result[i] = name
	}
	return result, nil
}

func normalize(records []inputRecord, columns []string, fileID string, options Options, externalKeys map[int]string) (Result, error) {
	columnMap := make(map[string]FieldMapping, len(options.Columns))
	for source, mapping := range options.Columns {
		name := normalizeName(source)
		if _, exists := columnMap[name]; exists {
			return Result{}, ErrInvalidFile
		}
		mapping.Target = strings.ToLower(mapping.Target)
		if mapping.Type == "" {
			mapping.Type = "string"
		}
		columnMap[name] = mapping
	}
	sampleFields := make([]SampleField, 0, len(columnMap))
	for _, mapping := range columnMap {
		sampleFields = append(sampleFields, SampleField{Target: mapping.Target, Type: mapping.Type})
	}
	sort.Slice(sampleFields, func(i, j int) bool { return sampleFields[i].Target < sampleFields[j].Target })
	requiresMunicipality := false
	for _, mapping := range columnMap {
		if mapping.Target == "municipality_ibge" || mapping.Target == "municipality_ibge_code" {
			requiresMunicipality = true
		}
	}
	keyColumn := normalizeName(options.ExternalKeyColumn)
	observedColumn := normalizeName(options.ObservedAtColumn)
	hasColumn := map[string]struct{}{}
	for _, column := range columns {
		hasColumn[column] = struct{}{}
	}
	if _, ok := hasColumn[keyColumn]; !ok {
		return Result{}, ErrInvalidFile
	}
	if observedColumn != "" {
		if _, ok := hasColumn[observedColumn]; !ok {
			return Result{}, ErrInvalidFile
		}
	} else if options.ObservedAt.IsZero() {
		return Result{}, ErrInvalidFile
	}
	mapped := map[string]struct{}{keyColumn: {}}
	if observedColumn != "" {
		mapped[observedColumn] = struct{}{}
	}
	for name := range columnMap {
		if _, ok := hasColumn[name]; !ok {
			return Result{}, ErrInvalidFile
		}
		mapped[name] = struct{}{}
	}
	report := Report{
		ContentSHA256: fileID, InputCount: len(records),
		Columns: append([]string{}, columns...), Rows: make([]Row, 0, len(records)),
	}
	for _, column := range columns {
		if _, ok := mapped[column]; !ok {
			report.UnmappedColumns = append(report.UnmappedColumns, column)
		}
	}
	seenKeys := map[string]string{}
	result := Result{}
	for _, input := range records {
		row := Row{Number: input.number, Status: "accepted"}
		if !options.ObservedAt.IsZero() {
			row.ObservedAt = options.ObservedAt.UTC()
		} else {
			observedRaw := input.values[observedColumn]
			observedValue, observedOK := scalarString(observedRaw)
			if _, ok := observedRaw.(string); !ok {
				observedOK = false
			}
			if !observedOK || strings.TrimSpace(observedValue) == "" {
				row.ErrorCodes = append(row.ErrorCodes, "observed_at_missing")
			} else if parsed, parseErr := parseDate(observedValue, options.ObservedAtLayouts); parseErr != nil {
				row.ErrorCodes = append(row.ErrorCodes, parseErr.Error())
			} else {
				row.ObservedAt = parsed
			}
		}
		keyRaw := input.values[keyColumn]
		externalKey, keyOK := scalarString(keyRaw)
		if _, ok := keyRaw.(string); !ok {
			keyOK = false
			if keyRaw != nil {
				row.ErrorCodes = append(row.ErrorCodes, "external_key_not_string")
			}
		}
		externalKey = strings.TrimSpace(externalKey)
		if !keyOK || externalKey == "" {
			externalKey = fmt.Sprintf("manual:%s:%d", fileID, input.number)
		}
		if override, exists := externalKeys[input.number]; exists {
			externalKey = strings.TrimSpace(override)
			keyOK = externalKey != "" && !strings.ContainsAny(externalKey, "\x00\r\n")
			if !keyOK {
				row.ErrorCodes = append(row.ErrorCodes, "external_key_invalid")
			}
		}
		if len(externalKey) > 512 {
			row.ErrorCodes = append(row.ErrorCodes, "external_key_too_long")
			externalKey = fmt.Sprintf("manual:%s:%d", fileID, input.number)
		}
		row.ExternalKey = externalKey
		fields := make(map[string]any, len(columnMap))
		for source, mapping := range columnMap {
			raw, found := input.values[source]
			if !found {
				raw = nil
			}
			value, ok := scalarString(raw)
			if !ok && raw != nil {
				row.ErrorCodes = append(row.ErrorCodes, "field_not_scalar")
				continue
			}
			if mapping.Type == "identifier" {
				if _, isString := raw.(string); !isString && raw != nil {
					row.ErrorCodes = append(row.ErrorCodes, "identifier_not_string")
					continue
				}
			}
			if strings.TrimSpace(value) == "" {
				if mapping.Required {
					row.ErrorCodes = append(row.ErrorCodes, "required_field_missing")
				} else {
					fields[mapping.Target] = nil
				}
				continue
			}
			normalizedValue, normalizeErr := normalizeValue(value, mapping)
			if normalizeErr != nil {
				row.ErrorCodes = append(row.ErrorCodes, normalizeErr.Error())
				continue
			}
			fields[mapping.Target] = normalizedValue
		}
		for target := range fields {
			if target != "municipality_ibge" && target != "municipality_ibge_code" {
				continue
			}
			value, ok := fields[target].(string)
			if !ok || value == "" || len(value) != 7 || !allDigits(value) {
				return Result{}, ErrMunicipality
			}
		}
		for _, municipalityField := range []string{"municipality_ibge", "municipality_ibge_code"} {
			value, ok := fields[municipalityField].(string)
			if !ok || value == "" {
				continue
			}
			if len(value) != 7 || !allDigits(value) || (row.Municipality != "" && row.Municipality != value) {
				return Result{}, ErrMunicipality
			}
			row.Municipality = value
		}
		if requiresMunicipality && row.Municipality == "" {
			return Result{}, ErrMunicipality
		}
		if row.Municipality != "" && result.Municipality != "" && result.Municipality != row.Municipality {
			return Result{}, ErrMunicipality
		}
		if row.Municipality != "" {
			result.Municipality = row.Municipality
		}
		sort.Strings(row.ErrorCodes)
		row.ErrorCodes = deduplicate(row.ErrorCodes)
		if len(row.ErrorCodes) > 0 {
			row.Status = "rejected"
			report.RejectedCount++
		} else {
			encoded, encodeErr := json.Marshal(fields)
			if encodeErr != nil || len(encoded) > MaxRecordBytes {
				row.Status = "rejected"
				row.ErrorCodes = []string{"normalized_row_too_large"}
				report.RejectedCount++
			} else if fingerprint, fingerprintErr := json.Marshal(struct {
				Fields       json.RawMessage `json:"fields"`
				ObservedAt   time.Time       `json:"observed_at"`
				Municipality string          `json:"municipality_ibge"`
			}{encoded, row.ObservedAt, row.Municipality}); fingerprintErr != nil {
				row.Status = "rejected"
				row.ErrorCodes = []string{"normalized_row_invalid"}
				report.RejectedCount++
			} else if digest, keyExists := seenKeys[externalKey]; keyExists {
				if digest == string(fingerprint) {
					row.Status = "duplicate"
					row.ErrorCodes = []string{"duplicate_external_key"}
					report.IgnoredCount++
					report.DuplicateCount++
				} else {
					row.Status = "rejected"
					row.ErrorCodes = []string{"external_key_conflict"}
					report.RejectedCount++
				}
			} else {
				seenKeys[externalKey] = string(fingerprint)
				row.Fields = encoded
				report.AcceptedCount++
			}
		}
		report.Rows = append(report.Rows, row)
		if len(report.Sample) < MaxSampleRows {
			report.Sample = append(report.Sample, SampleRow{
				Number: row.Number, Status: row.Status,
				Fields: append([]SampleField(nil), sampleFields...), ErrorCodes: append([]string(nil), row.ErrorCodes...),
			})
		}
		result.Rows = append(result.Rows, row)
	}
	result.Report = report
	return result, nil
}

func normalizeValue(value string, mapping FieldMapping) (string, error) {
	switch mapping.Type {
	case "", "string", "identifier":
		return value, nil
	case "date":
		parsed, err := parseDate(value, mapping.DateLayouts)
		if err != nil {
			return "", err
		}
		return parsed.Format("2006-01-02"), nil
	case "money":
		return normalizeMoney(value)
	case "integer":
		value = strings.TrimSpace(value)
		if !integerValue.MatchString(value) {
			return "", errors.New("integer_invalid")
		}
		return value, nil
	case "boolean":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "1", "sim", "yes":
			return "true", nil
		case "false", "0", "não", "nao", "no":
			return "false", nil
		default:
			return "", errors.New("boolean_invalid")
		}
	default:
		return "", ErrInvalidFile
	}
}

func withMunicipality(fields json.RawMessage, municipality string) (json.RawMessage, error) {
	object := map[string]any{}
	if json.Unmarshal(fields, &object) != nil || object == nil {
		return nil, ErrInvalidFile
	}
	for _, name := range []string{"municipality_ibge", "municipality_ibge_code"} {
		value, exists := object[name]
		if !exists || value == nil {
			continue
		}
		code, ok := value.(string)
		if !ok || code != municipality {
			return nil, ErrMunicipality
		}
	}
	object["municipality_ibge"] = municipality
	return json.Marshal(object)
}

func parseDate(value string, layouts []string) (time.Time, error) {
	layouts = append([]string{}, layouts...)
	if len(layouts) == 0 {
		layouts = []string{"2006-01-02"}
	}
	var first time.Time
	found := false
	for _, layout := range layouts {
		parsed, err := time.Parse(layout, strings.TrimSpace(value))
		if err != nil {
			continue
		}
		parsed = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)
		if found && !first.Equal(parsed) {
			return time.Time{}, errors.New("date_ambiguous")
		}
		first, found = parsed, true
	}
	if !found {
		return time.Time{}, errors.New("date_invalid")
	}
	return first, nil
}

func normalizeMoney(value string) (string, error) {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\u00a0", " "))
	if strings.HasPrefix(strings.ToLower(value), "r$") {
		value = strings.TrimSpace(value[2:])
	}
	sign := ""
	if strings.HasPrefix(value, "-") {
		sign, value = "-", strings.TrimPrefix(value, "-")
	} else if strings.HasPrefix(value, "+") {
		value = strings.TrimPrefix(value, "+")
	}
	commaCount, dotCount := strings.Count(value, ","), strings.Count(value, ".")
	whole, fraction := value, "00"
	switch {
	case commaCount > 0 && dotCount > 0:
		decimalSeparator, groupingSeparator := ",", "."
		if strings.LastIndex(value, ".") > strings.LastIndex(value, ",") {
			decimalSeparator, groupingSeparator = ".", ","
		}
		parts := strings.Split(value, decimalSeparator)
		if len(parts) != 2 || len(parts[1]) < 1 || len(parts[1]) > 2 {
			return "", errors.New("money_invalid")
		}
		var ok bool
		whole, ok = normalizeGroupedInteger(parts[0], groupingSeparator)
		if !ok {
			return "", errors.New("money_invalid")
		}
		fraction = parts[1]
	case commaCount > 1:
		var ok bool
		whole, ok = normalizeGroupedInteger(value, ",")
		if !ok {
			return "", errors.New("money_invalid")
		}
	case commaCount == 1:
		parts := strings.Split(value, ",")
		if len(parts[1]) == 3 {
			return "", errors.New("money_ambiguous")
		}
		if len(parts[1]) < 1 || len(parts[1]) > 2 || !allDigits(parts[0]) {
			return "", errors.New("money_invalid")
		}
		whole, fraction = parts[0], parts[1]
	case dotCount > 1:
		var ok bool
		whole, ok = normalizeGroupedInteger(value, ".")
		if !ok {
			return "", errors.New("money_invalid")
		}
	case dotCount == 1:
		parts := strings.Split(value, ".")
		if len(parts[1]) == 3 {
			return "", errors.New("money_ambiguous")
		}
		if len(parts[1]) < 1 || len(parts[1]) > 2 || !allDigits(parts[0]) {
			return "", errors.New("money_invalid")
		}
		whole, fraction = parts[0], parts[1]
	default:
		if !allDigits(value) {
			return "", errors.New("money_invalid")
		}
	}
	if !moneyDigits.MatchString(whole + "." + fraction) {
		return "", errors.New("money_invalid")
	}
	if len(fraction) == 1 {
		fraction += "0"
	}
	return sign + whole + "." + fraction, nil
}

// NormalizeMoney exposes the parser's exact BRL normalization for source
// adapters that map independently downloaded official datasets.
func NormalizeMoney(value string) (string, error) {
	return normalizeMoney(value)
}

func normalizeGroupedInteger(value, separator string) (string, bool) {
	parts := strings.Split(value, separator)
	if len(parts) < 2 || len(parts[0]) < 1 || len(parts[0]) > 3 || !allDigits(parts[0]) {
		return "", false
	}
	whole := parts[0]
	for _, part := range parts[1:] {
		if len(part) != 3 || !allDigits(part) {
			return "", false
		}
		whole += part
	}
	return whole, true
}

func decodeText(data []byte, encoding string) (string, error) {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "latin-1", "latin1":
		decoded, err := charmap.ISO8859_1.NewDecoder().Bytes(data)
		if err != nil {
			return "", ErrInvalidFile
		}
		return string(decoded), nil
	case "", "auto":
		if utf8.Valid(data) {
			return string(data), nil
		}
		decoded, err := charmap.ISO8859_1.NewDecoder().Bytes(data)
		if err != nil {
			return "", ErrInvalidFile
		}
		return string(decoded), nil
	case "utf-8", "utf8":
		if !utf8.Valid(data) {
			return "", ErrInvalidFile
		}
		return string(data), nil
	default:
		return "", ErrInvalidFile
	}
}

func decodeTextReader(input io.ReadSeeker, encoding string) (io.Reader, error) {
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		return nil, ErrInvalidFile
	}
	encoding = strings.ToLower(strings.TrimSpace(encoding))
	switch encoding {
	case "", "auto", "utf-8", "utf8":
		valid := validUTF8Reader(input)
		if !valid && encoding != "" && encoding != "auto" {
			return nil, ErrInvalidFile
		}
		if valid {
			encoding = "utf-8"
		} else {
			encoding = "latin-1"
		}
	case "latin-1", "latin1":
		encoding = "latin-1"
	default:
		return nil, ErrInvalidFile
	}
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		return nil, ErrInvalidFile
	}
	buffered := bufio.NewReader(input)
	if prefix, err := buffered.Peek(3); err == nil && bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		if _, err := buffered.Discard(3); err != nil {
			return nil, ErrInvalidFile
		}
	}
	if encoding == "latin-1" {
		return transform.NewReader(buffered, charmap.ISO8859_1.NewDecoder()), nil
	}
	return buffered, nil
}

func validUTF8Reader(input io.Reader) bool {
	buffer := make([]byte, 32<<10)
	pending := make([]byte, 0, utf8.UTFMax)
	for {
		n, err := input.Read(buffer)
		chunk := append(pending, buffer[:n]...)
		index := 0
		for index < len(chunk) {
			if !utf8.FullRune(chunk[index:]) {
				break
			}
			r, size := utf8.DecodeRune(chunk[index:])
			if r == utf8.RuneError && size == 1 {
				return false
			}
			index += size
		}
		pending = append(pending[:0], chunk[index:]...)
		if err == io.EOF {
			return len(pending) == 0
		}
		if err != nil {
			return false
		}
	}
}

func scalarString(value any) (string, bool) {
	switch value := value.(type) {
	case nil:
		return "", true
	case string:
		return value, true
	case json.Number:
		return string(value), true
	case xlsxNumber:
		return string(value), true
	case bool:
		return strconv.FormatBool(value), true
	default:
		return "", false
	}
}

func recordSize(values []string) int {
	total := 0
	for _, value := range values {
		total += len(value)
	}
	return total
}

func allDigits(value string) bool {
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func deduplicate(values []string) []string {
	if len(values) < 2 {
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
