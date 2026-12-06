// Package fed01 stages candidate FED-01 records and publishes them through
// the source core only after parsing or API pagination has completed.
package fed01

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"

	cgu "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/cgu"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

var ErrCorePublishFailed = errors.New("FED-01 core publication failed")

type SourceIngestor interface {
	IngestBatch(context.Context, authorization.Principal, string, string, string, []domainsources.UploadInput, string, io.Reader, audit.Event) ([]domainsources.IngestResult, error)
}

type Importer struct {
	Source    SourceIngestor
	Principal authorization.Principal
	TenantID  string
	Event     audit.Event
}

type Result struct {
	SourceID  string `json:"source_id"`
	DatasetID string `json:"dataset_id"`
	Rows      int    `json:"rows"`
	Published int    `json:"published"`
	Duplicate int    `json:"duplicate"`
	Pages     int    `json:"pages,omitempty"`
	Coverage  string `json:"coverage"`
}

const (
	MaxStagedRecords = 100_000
	MaxStagedBytes   = int64(cgu.DefaultJSONMaxBytes)
)

type stagedRecord struct {
	record cgu.Record
	page   int
}

func (importer Importer) ImportCSV(ctx context.Context, datasetID string, input io.Reader, options cgu.CSVOptions) (Result, error) {
	if ctx == nil || input == nil {
		return Result{}, cgu.ErrInvalidInput
	}
	stagedFile, err := os.CreateTemp("", "recursus-fed01-*.csv")
	if err != nil {
		return Result{}, cgu.ErrInvalidInput
	}
	stagedPath := stagedFile.Name()
	defer os.Remove(stagedPath)
	limited := &io.LimitedReader{R: contextReader{ctx: ctx, reader: input}, N: cgu.DefaultCSVMaxBytes + 1}
	if _, err := io.Copy(stagedFile, limited); err != nil {
		stagedFile.Close()
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{}, cgu.ErrInvalidInput
	}
	if limited.N <= 0 {
		stagedFile.Close()
		return Result{}, cgu.ErrInputTooLarge
	}
	if _, err := stagedFile.Seek(0, io.SeekStart); err != nil {
		stagedFile.Close()
		return Result{}, cgu.ErrInvalidInput
	}
	staged := make([]stagedRecord, 0)
	stagingLimitExceeded := false
	summary, err := cgu.StreamCSV(ctx, datasetID, stagedFile, options, func(record cgu.Record) error {
		if len(staged) >= MaxStagedRecords {
			stagingLimitExceeded = true
			return cgu.ErrInputTooLarge
		}
		record.SourceFields = nil
		staged = append(staged, stagedRecord{record: record, page: 1})
		return nil
	})
	closeErr := stagedFile.Close()
	if err != nil {
		if stagingLimitExceeded {
			return Result{SourceID: cgu.SourceID, DatasetID: datasetID, Rows: summary.Rows, Coverage: "unknown"}, cgu.ErrInputTooLarge
		}
		return Result{SourceID: cgu.SourceID, DatasetID: datasetID, Rows: summary.Rows, Coverage: "unknown"}, err
	}
	if closeErr != nil {
		return Result{}, cgu.ErrInvalidInput
	}
	return importer.publish(ctx, datasetID, staged, map[int]func() (io.ReadCloser, error){
		1: func() (io.ReadCloser, error) { return os.Open(stagedPath) },
	}, "text/csv", 0, "")
}

func (importer Importer) ImportAPI(ctx context.Context, client *cgu.APIClient, datasetID, path string, query url.Values, options cgu.JSONOptions) (Result, error) {
	if ctx == nil || client == nil {
		return Result{}, cgu.ErrInvalidInput
	}
	pages := make(map[int]cgu.APIPage)
	records := make(map[int][]cgu.Record)
	stagedBytes := int64(0)
	stagedRows := 0
	stagingLimitExceeded := false
	filterHash := requestFilterHash(query)
	apiSummary, err := client.ImportJSON(ctx, datasetID, path, query, options, func(page cgu.APIPage) error {
		if int64(len(page.Body)) > MaxStagedBytes-stagedBytes {
			stagingLimitExceeded = true
			return cgu.ErrResponseTooLarge
		}
		stagedBytes += int64(len(page.Body))
		pages[page.Index] = page
		return nil
	}, func(record cgu.Record) error {
		if stagedRows >= MaxStagedRecords {
			stagingLimitExceeded = true
			return cgu.ErrInputTooLarge
		}
		var locator struct {
			PageNumber int `json:"page_number"`
		}
		if json.Unmarshal(record.Locator, &locator) != nil || locator.PageNumber < 1 {
			return cgu.ErrInvalidRecord
		}
		record.SourceFields = nil
		records[locator.PageNumber] = append(records[locator.PageNumber], record)
		stagedRows++
		return nil
	})
	if err != nil {
		if stagingLimitExceeded {
			return Result{SourceID: cgu.SourceID, DatasetID: datasetID, Rows: apiSummary.Rows, Pages: apiSummary.Pages, Coverage: "unknown"}, cgu.ErrInputTooLarge
		}
		return Result{SourceID: cgu.SourceID, DatasetID: datasetID, Rows: apiSummary.Rows, Pages: apiSummary.Pages, Coverage: "unknown"}, err
	}
	if len(pages) != apiSummary.Pages {
		return Result{}, errors.New("FED-01 API page staging is incomplete")
	}
	staged := make([]stagedRecord, 0, apiSummary.Rows)
	rawPages := make(map[int]func() (io.ReadCloser, error), len(pages))
	for pageNumber := 1; pageNumber <= apiSummary.Pages; pageNumber++ {
		page, ok := pages[pageNumber]
		if !ok {
			return Result{}, errors.New("FED-01 API page staging is incomplete")
		}
		body := page.Body
		rawPages[pageNumber] = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
		for _, record := range records[pageNumber] {
			staged = append(staged, stagedRecord{record: record, page: pageNumber})
		}
	}
	result, err := importer.publish(ctx, datasetID, staged, rawPages, "application/json", apiSummary.Pages, filterHash)
	if err != nil {
		return result, err
	}
	return result, nil
}

func (importer Importer) publish(ctx context.Context, datasetID string, staged []stagedRecord,
	rawPages map[int]func() (io.ReadCloser, error), contentType string, pages int, filterHash string) (Result, error) {
	result := Result{SourceID: cgu.SourceID, DatasetID: datasetID, Rows: len(staged), Pages: pages, Coverage: "unknown"}
	if importer.Source == nil || importer.TenantID == "" || len(staged) == 0 {
		return result, cgu.ErrInvalidInput
	}
	grouped := make(map[int][]domainsources.UploadInput)
	pageOrder := make([]int, 0, len(rawPages))
	seenPages := make(map[int]bool, len(rawPages))
	for _, item := range staged {
		input, err := item.record.UploadInput(importer.TenantID)
		if err != nil {
			return result, err
		}
		if filterHash != "" {
			input.Coverage, err = withRequestFilterHash(input.Coverage, filterHash)
			if err != nil {
				return result, err
			}
		}
		grouped[item.page] = append(grouped[item.page], input)
		if !seenPages[item.page] {
			pageOrder = append(pageOrder, item.page)
			seenPages[item.page] = true
		}
	}
	for _, page := range pageOrder {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		open, exists := rawPages[page]
		if !exists || open == nil || len(grouped[page]) == 0 {
			return result, cgu.ErrInvalidInput
		}
		content, err := open()
		if err != nil {
			return result, ErrCorePublishFailed
		}
		stored, ingestErr := importer.Source.IngestBatch(ctx, importer.Principal, importer.TenantID,
			cgu.SourceID, datasetID, grouped[page], contentType, content, importer.Event)
		closeErr := content.Close()
		if ingestErr == nil && closeErr != nil {
			ingestErr = closeErr
		}
		for _, item := range stored {
			if item.Duplicate {
				result.Duplicate++
			} else {
				result.Published++
			}
		}
		if ingestErr != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			if errors.Is(ingestErr, authorization.ErrDenied) {
				return result, authorization.ErrDenied
			}
			if errors.Is(ingestErr, domainsources.ErrInvalid) {
				return result, domainsources.ErrInvalid
			}
			return result, ErrCorePublishFailed
		}
	}
	return result, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (reader contextReader) Read(buffer []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.reader.Read(buffer)
}

func requestFilterHash(query url.Values) string {
	sum := sha256.Sum256([]byte(query.Encode()))
	return hex.EncodeToString(sum[:])
}

func withRequestFilterHash(raw json.RawMessage, filterHash string) (json.RawMessage, error) {
	var coverage map[string]any
	if json.Unmarshal(raw, &coverage) != nil || coverage == nil {
		return nil, cgu.ErrInvalidRecord
	}
	coverage["request_filter_sha256"] = filterHash
	encoded, err := json.Marshal(coverage)
	if err != nil {
		return nil, cgu.ErrInvalidRecord
	}
	return encoded, nil
}
