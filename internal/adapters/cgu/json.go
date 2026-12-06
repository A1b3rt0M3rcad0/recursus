package cgu

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/A1b3rt0M3rcad0/recursus/internal/ingest"
)

// StreamJSONRecords maps a JSON object or array of candidate records using the
// same field contract as CSV. The actual Portal API envelope remains unknown;
// callers must pass a verified endpoint response shape before enabling it.
func StreamJSONRecords(ctx context.Context, datasetID string, input io.Reader, options JSONOptions, emit RecordHandler) (ImportSummary, error) {
	if input == nil {
		return ImportSummary{}, ErrInvalidInput
	}
	maxBytes := options.MaxBytes
	if maxBytes == 0 {
		maxBytes = DefaultJSONMaxBytes
	}
	maxRecords := options.MaxRecords
	if maxRecords == 0 {
		maxRecords = DefaultJSONMaxRecords
	}
	if maxBytes < 1 || maxBytes > int64(ingest.MaxInputBytes) || maxRecords < 1 || maxRecords > maxCSVRecords || options.PageNumber < 0 {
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
	limited := &io.LimitedReader{R: bytes.NewReader(payload), N: maxBytes + 1}
	reader := bufio.NewReader(limited)
	rows := 0
	exercises := make(map[string]struct{})
	rowNumber := 0
	consume := func(sourceFields map[string]string) error {
		rowNumber++
		if rowNumber > maxRecords {
			return fmt.Errorf("FED-01 JSON row limit reached: %w", ErrInvalidInput)
		}
		record, mapErr := makeRecord(datasetID, contract, sourceFields, rowNumber, options.PageNumber, "json", options.SourceURL, options.SourceVersion, observedAt)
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

	root, err := nextJSONNonWhitespace(reader)
	if err != nil {
		if limited.N <= 0 {
			return ImportSummary{}, ErrResponseTooLarge
		}
		return ImportSummary{}, fmt.Errorf("FED-01 JSON response is invalid: %w", ErrInvalidInput)
	}
	switch root {
	case '[':
		first := true
		for {
			if err := ctx.Err(); err != nil {
				return summaryFor(datasetID, rows, exercises), err
			}
			separator, readErr := nextJSONNonWhitespace(reader)
			if readErr != nil {
				if limited.N <= 0 {
					return summaryFor(datasetID, rows, exercises), ErrResponseTooLarge
				}
				return summaryFor(datasetID, rows, exercises), fmt.Errorf("FED-01 JSON array is invalid: %w", ErrInvalidInput)
			}
			if separator == ']' {
				break
			}
			if !first {
				if separator != ',' {
					return summaryFor(datasetID, rows, exercises), fmt.Errorf("FED-01 JSON array is invalid: %w", ErrInvalidInput)
				}
				separator, readErr = nextJSONNonWhitespace(reader)
				if readErr != nil || separator == ']' {
					if limited.N <= 0 {
						return summaryFor(datasetID, rows, exercises), ErrResponseTooLarge
					}
					return summaryFor(datasetID, rows, exercises), fmt.Errorf("FED-01 JSON array is invalid: %w", ErrInvalidInput)
				}
			}
			if separator != '{' {
				return summaryFor(datasetID, rows, exercises), fmt.Errorf("FED-01 JSON array must contain objects: %w", ErrInvalidInput)
			}
			sourceFields, rowErr := readJSONRecord(reader, separator, ingest.MaxRecordBytes)
			if rowErr != nil {
				if errors.Is(rowErr, ErrRecordTooLarge) {
					return summaryFor(datasetID, rows, exercises), ErrRecordTooLarge
				}
				if limited.N <= 0 {
					return summaryFor(datasetID, rows, exercises), ErrResponseTooLarge
				}
				return summaryFor(datasetID, rows, exercises), rowError{row: rowNumber + 1, code: "json_record_invalid"}
			}
			if err := consume(sourceFields); err != nil {
				return summaryFor(datasetID, rows, exercises), err
			}
			first = false
		}
	case '{':
		sourceFields, rowErr := readJSONRecord(reader, root, ingest.MaxRecordBytes)
		if rowErr != nil {
			if errors.Is(rowErr, ErrRecordTooLarge) {
				return ImportSummary{}, ErrRecordTooLarge
			}
			if limited.N <= 0 {
				return ImportSummary{}, ErrResponseTooLarge
			}
			return ImportSummary{}, rowError{row: 1, code: "json_record_invalid"}
		}
		if err := consume(sourceFields); err != nil {
			return ImportSummary{}, err
		}
	default:
		return ImportSummary{}, fmt.Errorf("FED-01 JSON root must be an object or array: %w", ErrInvalidInput)
	}
	if _, trailingErr := nextJSONNonWhitespace(reader); trailingErr == nil || !errors.Is(trailingErr, io.EOF) {
		if limited.N <= 0 {
			return summaryFor(datasetID, rows, exercises), ErrResponseTooLarge
		}
		return summaryFor(datasetID, rows, exercises), fmt.Errorf("FED-01 JSON response has trailing data: %w", ErrInvalidInput)
	}
	if limited.N <= 0 {
		return summaryFor(datasetID, rows, exercises), ErrResponseTooLarge
	}
	if rows == 0 {
		return ImportSummary{}, fmt.Errorf("FED-01 JSON response contains no candidate records: %w", ErrInvalidInput)
	}
	return summaryFor(datasetID, rows, exercises), nil
}

func nextJSONNonWhitespace(reader *bufio.Reader) (byte, error) {
	for {
		value, err := reader.ReadByte()
		if err != nil {
			return 0, err
		}
		if value != ' ' && value != '\t' && value != '\r' && value != '\n' {
			return value, nil
		}
	}
}

func readJSONRecord(reader *bufio.Reader, first byte, maxRecordBytes int) (map[string]string, error) {
	record := make([]byte, 0, min(maxRecordBytes, 4096))
	record = append(record, first)
	depth := 1
	inString := false
	escaped := false
	for depth > 0 {
		value, err := reader.ReadByte()
		if err != nil {
			return nil, err
		}
		record = append(record, value)
		if len(record) > maxRecordBytes {
			return nil, ErrRecordTooLarge
		}
		if inString {
			if escaped {
				escaped = false
			} else if value == '\\' {
				escaped = true
			} else if value == '"' {
				inString = false
			}
			continue
		}
		switch value {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(record))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, ErrInvalidRecord
	}
	fields, err := decodeJSONObject(decoder)
	if err != nil {
		return nil, err
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return nil, ErrInvalidRecord
	}
	return fields, nil
}

func decodeJSONObject(decoder *json.Decoder) (map[string]string, error) {
	fields := make(map[string]string)
	encodedBytes := 2
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyToken.(string)
		if !ok || strings.TrimSpace(key) == "" || len(key) > 128 {
			return nil, ErrInvalidRecord
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if _, exists := fields[key]; exists {
			return nil, ErrInvalidRecord
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, err
		}
		encodedBytes += len(key) + len(raw) + 4
		if encodedBytes > ingest.MaxRecordBytes {
			return nil, ErrRecordTooLarge
		}
		value, err := jsonScalarString(raw)
		if err != nil {
			return nil, err
		}
		fields[key] = value
		if len(fields) > ingest.MaxColumns {
			return nil, ErrInvalidRecord
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return nil, ErrInvalidRecord
	}
	return fields, nil
}

func jsonScalarString(raw []byte) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	if trimmed[0] == '"' {
		var value string
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return "", err
		}
		return value, nil
	}
	if bytes.Equal(trimmed, []byte("true")) || bytes.Equal(trimmed, []byte("false")) {
		return string(trimmed), nil
	}
	var number json.Number
	if err := json.Unmarshal(trimmed, &number); err != nil || number.String() == "" {
		return "", ErrInvalidRecord
	}
	// Numbers stay in their JSON lexical form (for example 1.20), never float64.
	return number.String(), nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err == io.EOF {
		return nil
	} else if err != nil {
		return err
	}
	return errors.New("multiple JSON values")
}
