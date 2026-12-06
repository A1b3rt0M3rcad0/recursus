// Package fed02 stages FED-02 candidate records and publishes them through
// the shared source core after the complete API pagination chain is read.
package fed02

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"

	transferegov "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transferegov_especiais"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

var ErrCorePublishFailed = errors.New("FED-02 core publication failed")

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
	Pages     int    `json:"pages"`
	Coverage  string `json:"coverage"`
}

const (
	MaxStagedRecords = transferegov.DefaultMaxRecords
	MaxStagedBytes   = transferegov.DefaultMaxDatasetBytes
)

type stagedRecord struct {
	record transferegov.Record
	raw    []byte
}

func (importer Importer) ImportAPI(ctx context.Context, client *transferegov.APIClient, datasetID, path string,
	query url.Values, options transferegov.APICollectionOptions) (Result, error) {
	if ctx == nil || client == nil {
		return Result{}, transferegov.ErrInvalidInput
	}
	pages := make([]transferegov.APIPage, 0)
	records := make([]transferegov.Record, 0)
	stagedBytes := int64(0)
	stagingLimitExceeded := false
	collection, err := client.ImportJSONPages(ctx, datasetID, path, query, "", options, func(page transferegov.APIPage) error {
		pageBytes := int64(len(page.Body))
		if pageBytes > MaxStagedBytes-stagedBytes {
			stagingLimitExceeded = true
			return transferegov.ErrCollectionTooLarge
		}
		stagedBytes += pageBytes
		page.Body = bytes.Clone(page.Body)
		pages = append(pages, page)
		return nil
	}, func(record transferegov.Record) error {
		if len(records) >= MaxStagedRecords {
			stagingLimitExceeded = true
			return transferegov.ErrInvalidInput
		}
		records = append(records, record)
		return nil
	})
	if err != nil {
		result := Result{SourceID: transferegov.SourceID, DatasetID: datasetID, Rows: collection.Rows, Pages: collection.Pages, Coverage: "unknown"}
		if stagingLimitExceeded {
			return result, transferegov.ErrCollectionTooLarge
		}
		return result, err
	}
	if len(pages) != collection.Pages || len(records) != collection.Rows {
		return Result{}, errors.New("FED-02 API page staging is incomplete")
	}

	staged := make([]stagedRecord, 0, collection.Rows)
	for _, record := range records {
		var locator struct {
			PageNumber int `json:"page_number"`
		}
		if json.Unmarshal(record.Locator, &locator) != nil || locator.PageNumber < 1 || locator.PageNumber > len(pages) {
			return Result{}, transferegov.ErrInvalidRecord
		}
		staged = append(staged, stagedRecord{record: record, raw: pages[locator.PageNumber-1].Body})
	}
	return importer.publish(ctx, datasetID, staged, collection.Pages)
}

func (importer Importer) publish(ctx context.Context, datasetID string, staged []stagedRecord, pages int) (Result, error) {
	result := Result{SourceID: transferegov.SourceID, DatasetID: datasetID, Rows: len(staged), Pages: pages, Coverage: "unknown"}
	if importer.Source == nil || !authorization.ValidTenantID(importer.TenantID) || len(staged) == 0 {
		return result, transferegov.ErrInvalidInput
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
			transferegov.SourceID, datasetID, inputs[index], "application/json", bytes.NewReader(item.raw), importer.Event)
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
