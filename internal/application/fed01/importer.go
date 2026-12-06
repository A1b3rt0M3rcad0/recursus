// Package fed01 stages candidate FED-01 records and publishes them through
// the source core only after parsing or API pagination has completed.
package fed01

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"

	cgu "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/cgu"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

var ErrCorePublishFailed = errors.New("FED-01 core publication failed")

type SourceIngestor interface {
	Ingest(context.Context, authorization.Principal, string, string, string, domainsources.UploadInput, string, io.Reader, audit.Event) (domainsources.IngestResult, error)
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
	raw    []byte
}

func (importer Importer) ImportCSV(ctx context.Context, datasetID string, input io.Reader, options cgu.CSVOptions) (Result, error) {
	if ctx == nil || input == nil {
		return Result{}, cgu.ErrInvalidInput
	}
	raw, err := io.ReadAll(io.LimitReader(input, cgu.DefaultCSVMaxBytes+1))
	if err != nil {
		return Result{}, cgu.ErrInvalidInput
	}
	if int64(len(raw)) > cgu.DefaultCSVMaxBytes {
		return Result{}, cgu.ErrInputTooLarge
	}
	staged := make([]stagedRecord, 0)
	stagingLimitExceeded := false
	summary, err := cgu.StreamCSV(ctx, datasetID, bytes.NewReader(raw), options, func(record cgu.Record) error {
		if len(staged) >= MaxStagedRecords {
			stagingLimitExceeded = true
			return cgu.ErrInputTooLarge
		}
		record.SourceFields = nil
		staged = append(staged, stagedRecord{record: record, raw: raw})
		return nil
	})
	if err != nil {
		if stagingLimitExceeded {
			return Result{SourceID: cgu.SourceID, DatasetID: datasetID, Rows: summary.Rows, Coverage: "unknown"}, cgu.ErrInputTooLarge
		}
		return Result{SourceID: cgu.SourceID, DatasetID: datasetID, Rows: summary.Rows, Coverage: "unknown"}, err
	}
	return importer.publish(ctx, datasetID, staged, 0)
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
	for pageNumber := 1; pageNumber <= apiSummary.Pages; pageNumber++ {
		page, ok := pages[pageNumber]
		if !ok {
			return Result{}, errors.New("FED-01 API page staging is incomplete")
		}
		for _, record := range records[pageNumber] {
			staged = append(staged, stagedRecord{record: record, raw: page.Body})
		}
	}
	result, err := importer.publish(ctx, datasetID, staged, apiSummary.Pages)
	if err != nil {
		return result, err
	}
	return result, nil
}

func (importer Importer) publish(ctx context.Context, datasetID string, staged []stagedRecord, pages int) (Result, error) {
	result := Result{SourceID: cgu.SourceID, DatasetID: datasetID, Rows: len(staged), Pages: pages, Coverage: "unknown"}
	if importer.Source == nil || importer.TenantID == "" || len(staged) == 0 {
		return result, cgu.ErrInvalidInput
	}
	inputs := make([]domainsources.UploadInput, len(staged))
	for index, item := range staged {
		input, err := item.record.UploadInput(importer.TenantID)
		if err != nil {
			return result, err
		}
		inputs[index] = input
	}
	for index, item := range staged {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		stored, err := importer.Source.Ingest(ctx, importer.Principal, importer.TenantID,
			cgu.SourceID, datasetID, inputs[index], "application/octet-stream", bytes.NewReader(item.raw), importer.Event)
		if err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			if errors.Is(err, authorization.ErrDenied) {
				return result, authorization.ErrDenied
			}
			if errors.Is(err, domainsources.ErrInvalid) {
				return result, domainsources.ErrInvalid
			}
			return result, ErrCorePublishFailed
		}
		if stored.Duplicate {
			result.Duplicate++
		} else {
			result.Published++
		}
	}
	return result, nil
}
