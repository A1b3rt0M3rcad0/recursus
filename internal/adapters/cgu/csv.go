package cgu

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/A1b3rt0M3rcad0/recursus/internal/ingest"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/transform"
)

const maxCSVBytes = DefaultCSVMaxBytes
const maxCSVRecords = 10_000_000

// StreamCSV decodes candidate CSV rows without joining datasets or converting
// identifiers to numbers. Consumers should stage writes until this call
// returns successfully so malformed trailing rows cannot publish a partial
// source snapshot.
func StreamCSV(ctx context.Context, datasetID string, input io.Reader, options CSVOptions, emit RecordHandler) (ImportSummary, error) {
	if input == nil || !validCSVDelimiter(options.Delimiter) {
		return ImportSummary{}, ErrInvalidInput
	}
	maxBytes := options.MaxBytes
	if maxBytes == 0 {
		maxBytes = DefaultCSVMaxBytes
	}
	maxRecords := options.MaxRecords
	if maxRecords == 0 {
		maxRecords = DefaultCSVMaxRecords
	}
	if maxBytes < 1 || maxBytes > maxCSVBytes || maxRecords < 1 || maxRecords > maxCSVRecords {
		return ImportSummary{}, ErrInvalidInput
	}
	encoding := strings.ToLower(strings.TrimSpace(options.Encoding))
	if encoding == "" {
		encoding = "utf-8"
	}
	if encoding != "utf-8" && encoding != "utf8" && encoding != "latin-1" && encoding != "latin1" {
		return ImportSummary{}, ErrInvalidInput
	}
	contract, observedAt, err := validateCommon(ctx, datasetID, options.SourceURL, options.SourceVersion, emit)
	if err != nil {
		return ImportSummary{}, err
	}
	if err := ctx.Err(); err != nil {
		return ImportSummary{}, err
	}
	if !options.ObservedAt.IsZero() {
		observedAt = options.ObservedAt.UTC()
	}

	limited := &io.LimitedReader{R: input, N: maxBytes + 1}
	var decodedInput io.Reader = limited
	if encoding == "latin-1" || encoding == "latin1" {
		decodedInput = transform.NewReader(limited, charmap.ISO8859_1.NewDecoder())
	}
	reader := csv.NewReader(newBoundedCSVRecordReader(decodedInput, ingest.MaxRecordBytes, byte(options.Delimiter), ingest.MaxColumns))
	reader.Comma = options.Delimiter
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = false
	reader.LazyQuotes = false

	headers, err := reader.Read()
	if errors.Is(err, io.EOF) || err != nil || len(headers) == 0 {
		if errors.Is(err, ErrRecordTooLarge) {
			return ImportSummary{}, ErrRecordTooLarge
		}
		if errors.Is(err, ErrTooManyColumns) {
			return ImportSummary{}, ErrTooManyColumns
		}
		return ImportSummary{}, fmt.Errorf("FED-01 CSV header is invalid: %w", ErrInvalidInput)
	}
	if len(headers) > ingest.MaxColumns {
		return ImportSummary{}, ErrInvalidInput
	}
	headerNames := make([]string, len(headers))
	seenHeaders := make(map[string]struct{}, len(headers))
	for index, header := range headers {
		name := strings.TrimSpace(header)
		if index == 0 {
			name = strings.TrimPrefix(name, "\ufeff")
		}
		if !utf8.ValidString(name) {
			return ImportSummary{}, fmt.Errorf("FED-01 CSV header encoding is invalid: %w", ErrInvalidInput)
		}
		folded := strings.ToLower(name)
		if name == "" || len(name) > 128 {
			return ImportSummary{}, fmt.Errorf("FED-01 CSV header is invalid: %w", ErrInvalidInput)
		}
		if _, exists := seenHeaders[folded]; exists {
			return ImportSummary{}, fmt.Errorf("FED-01 CSV header is ambiguous: %w", ErrInvalidInput)
		}
		seenHeaders[folded] = struct{}{}
		headerNames[index] = folded
	}
	for _, required := range contract.required {
		if _, exists := seenHeaders[strings.ToLower(required)]; !exists {
			return ImportSummary{}, fmt.Errorf("FED-01 CSV candidate columns are incomplete: %w", ErrInvalidInput)
		}
	}

	rows := 0
	exercises := make(map[string]struct{})
	rowNumber := 1
	for {
		if err := ctx.Err(); err != nil {
			return summaryFor(datasetID, rows, exercises), err
		}
		values, readErr := reader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		rowNumber++
		if readErr != nil {
			if errors.Is(readErr, ErrRecordTooLarge) {
				return summaryFor(datasetID, rows, exercises), ErrRecordTooLarge
			}
			if errors.Is(readErr, ErrTooManyColumns) {
				return summaryFor(datasetID, rows, exercises), ErrTooManyColumns
			}
			if limited.N <= 0 {
				return summaryFor(datasetID, rows, exercises), ErrInputTooLarge
			}
			return summaryFor(datasetID, rows, exercises), rowError{row: rowNumber, code: "csv_record_invalid"}
		}
		if rows >= maxRecords {
			return summaryFor(datasetID, rows, exercises), fmt.Errorf("FED-01 CSV row limit reached: %w", ErrInvalidInput)
		}
		if len(values) != len(headerNames) {
			return summaryFor(datasetID, rows, exercises), rowError{row: rowNumber, code: "column_count_invalid"}
		}
		sourceFields := make(map[string]string, len(headerNames))
		blank := true
		for index, value := range values {
			if !utf8.ValidString(value) {
				return summaryFor(datasetID, rows, exercises), rowError{row: rowNumber, code: "encoding_invalid"}
			}
			if strings.TrimSpace(value) != "" {
				blank = false
			}
			sourceFields[headerNames[index]] = value
		}
		if blank {
			continue
		}
		record, mapErr := makeRecord(datasetID, contract, sourceFields, rowNumber, 0, "csv", options.SourceURL, options.SourceVersion, observedAt)
		if mapErr != nil {
			return summaryFor(datasetID, rows, exercises), mapErr
		}
		if err := emit(record); err != nil {
			return summaryFor(datasetID, rows, exercises), sanitizeHandlerError(err)
		}
		rows++
		if exercise := strings.TrimSpace(sourceFields["exercise"]); exercise != "" {
			exercises[exercise] = struct{}{}
		}
	}
	if limited.N <= 0 {
		return summaryFor(datasetID, rows, exercises), ErrInputTooLarge
	}
	if rows == 0 {
		return ImportSummary{}, fmt.Errorf("FED-01 CSV contains no candidate records: %w", ErrInvalidInput)
	}
	return summaryFor(datasetID, rows, exercises), nil
}

type boundedCSVRecordReader struct {
	input      *bufio.Reader
	max        int
	delimiter  byte
	maxColumns int
	pending    []byte
	err        error
}

type rawArchiveWriter struct {
	writer io.Writer
	err    error
}

func (writer *rawArchiveWriter) Write(data []byte) (int, error) {
	if writer.err != nil {
		return 0, writer.err
	}
	written, err := writer.writer.Write(data)
	if err == nil && written != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		writer.err = err
	}
	return written, err
}

// ImportCSV stages the exact input bytes in archive while streaming the
// candidate mapping. The caller must commit the staged bytes and observations
// only after this call succeeds, and discard the stage on any error.
func ImportCSV(ctx context.Context, datasetID string, input io.Reader, archive io.Writer, options CSVOptions, emit RecordHandler) (ImportSummary, error) {
	if input == nil || archive == nil {
		return ImportSummary{}, ErrInvalidInput
	}
	stagedArchive := &rawArchiveWriter{writer: archive}
	summary, err := StreamCSV(ctx, datasetID, io.TeeReader(input, stagedArchive), options, emit)
	if stagedArchive.err != nil {
		return summary, ErrRawArchiveFailed
	}
	return summary, err
}

func newBoundedCSVRecordReader(input io.Reader, maxRecordBytes int, delimiter byte, maxColumns int) *boundedCSVRecordReader {
	return &boundedCSVRecordReader{input: bufio.NewReader(input), max: maxRecordBytes, delimiter: delimiter, maxColumns: maxColumns}
}

func (reader *boundedCSVRecordReader) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	if reader.err != nil {
		return 0, reader.err
	}
	if len(reader.pending) == 0 {
		record, err := reader.readRecord()
		if err != nil {
			reader.err = err
			return 0, err
		}
		reader.pending = record
	}
	count := copy(buffer, reader.pending)
	reader.pending = reader.pending[count:]
	if len(reader.pending) == 0 {
		reader.pending = nil
	}
	return count, nil
}

func (reader *boundedCSVRecordReader) readRecord() ([]byte, error) {
	record := make([]byte, 0, min(reader.max, 4096))
	inQuotes := false
	quoteMayClose := false
	columns := 1
	for {
		value, err := reader.input.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) && len(record) > 0 {
				return record, nil
			}
			return nil, err
		}
		record = append(record, value)
		if len(record) > reader.max {
			return nil, ErrRecordTooLarge
		}
		if inQuotes {
			if quoteMayClose {
				if value == '"' {
					quoteMayClose = false
					continue
				}
				inQuotes = false
				quoteMayClose = false
			} else if value == '"' {
				quoteMayClose = true
				continue
			}
		}
		if !inQuotes {
			if value == '"' {
				inQuotes = true
				continue
			}
			if value == reader.delimiter {
				columns++
				if columns > reader.maxColumns {
					return nil, ErrTooManyColumns
				}
				continue
			}
			if value == '\n' {
				return record, nil
			}
		}
	}
}

func validCSVDelimiter(delimiter rune) bool {
	return delimiter > 0 && delimiter <= 0x7e && delimiter != '"' && delimiter != '\r' && delimiter != '\n' &&
		(delimiter >= 0x20 || delimiter == '\t')
}
