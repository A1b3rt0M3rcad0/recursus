package main

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/alesc"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/doe"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_candidates"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_evidence"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_transferencias"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sef"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/tce_sc"
	applicationSources "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

type stateCandidateImportValidator struct{}

func (stateCandidateImportValidator) Validate(
	ctx context.Context,
	sourceID, datasetID string,
	input applicationSources.StateCandidateImportOptions,
	content io.Reader,
	emitKey func(applicationSources.StateCandidateImportKey) error,
) (applicationSources.StateCandidatePreflight, error) {
	if emitKey == nil || content == nil {
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	delimiter, ok := singleCandidateRune(input.Delimiter, false)
	if !ok {
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	decimal, ok := singleCandidateRune(input.DecimalSeparator, false)
	if !ok {
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	thousands, ok := singleCandidateRune(input.ThousandsSeparator, true)
	if !ok {
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	if sourceID == alesc.SourceID || sourceID == tce_sc.SourceID {
		return (stateEvidenceImportValidator{}).Validate(ctx, sourceID, datasetID, input, content, emitKey)
	}
	options := sc_candidates.Options{
		Exercise: input.Exercise, LayoutVersion: input.LayoutVersion, Encoding: input.Encoding,
		Delimiter: delimiter, HeaderRow: input.HeaderRow, DecimalSeparator: decimal,
		ThousandsSeparator: thousands, DateLayouts: append([]string(nil), input.DateLayouts...), ObservedAt: input.ObservedAt,
	}
	emit := func(record sc_candidates.Record) error {
		return emitKey(applicationSources.StateCandidateImportKey{RowNumber: record.RowNumber, ExternalKey: record.ExternalKey})
	}
	var summary sc_candidates.Summary
	var err error
	switch sourceID {
	case sc_transferencias.SourceID:
		summary, err = sc_transferencias.ImportCSV(ctx, datasetID, options, content, emit)
	case sef.SourceID:
		summary, err = sef.ImportCSV(ctx, datasetID, options, content, emit)
	default:
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	if errors.Is(err, sc_candidates.ErrTooLarge) {
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrTooLarge
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return applicationSources.StateCandidatePreflight{}, err
		}
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	return applicationSources.StateCandidatePreflight{
		SourceID: summary.SourceID, DatasetID: summary.DatasetID, Exercise: summary.Exercise,
		LayoutVersion: summary.LayoutVersion, Rows: summary.Rows, SchemaFingerprint: summary.SchemaFingerprint,
		SourceSchemaVerified: summary.SourceSchemaVerified, Complete: summary.Complete, Completeness: summary.Completeness,
	}, nil
}

type stateEvidenceImportValidator struct{}

func (stateEvidenceImportValidator) Validate(
	ctx context.Context,
	sourceID, datasetID string,
	input applicationSources.StateCandidateImportOptions,
	content io.Reader,
	emitKey func(applicationSources.StateCandidateImportKey) error,
) (applicationSources.StateCandidatePreflight, error) {
	delimiter, delimiterOK := singleCandidateRune(input.Delimiter, false)
	decimal, decimalOK := singleCandidateRune(input.DecimalSeparator, false)
	thousands, thousandsOK := singleCandidateRune(input.ThousandsSeparator, true)
	if emitKey == nil || content == nil || !delimiterOK || !decimalOK || !thousandsOK {
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	options := sc_evidence.Options{
		LayoutVersion: input.LayoutVersion, Encoding: input.Encoding, Delimiter: delimiter,
		HeaderRow: input.HeaderRow, DecimalSeparator: decimal, ThousandsSeparator: thousands,
		DateLayouts: append([]string(nil), input.DateLayouts...), ObservedAt: input.ObservedAt,
		Provenance: sc_evidence.Provenance{
			SourceURL: input.Provenance.SourceURL, SourceVersion: input.Provenance.SourceVersion,
			ExportedAt: input.Provenance.ExportedAt, Filters: input.Provenance.Filters,
			License: input.Provenance.License, DocumentURL: input.Provenance.DocumentURL,
			Edition: input.Provenance.Edition, PageNumber: input.Provenance.PageNumber,
		},
	}
	var summary sc_evidence.Summary
	var semanticRecord sc_evidence.Record
	records := 0
	emit := func(record sc_evidence.Record) error {
		if record.SourceID != sourceID || record.DatasetID != datasetID || record.CandidateType == "" || record.LayoutVersion != input.LayoutVersion {
			return sc_evidence.ErrInvalidRecord
		}
		if records == 0 {
			semanticRecord = record
		} else if record.CandidateType != semanticRecord.CandidateType ||
			record.SecondaryEvidence != semanticRecord.SecondaryEvidence || record.Mirror != semanticRecord.Mirror ||
			record.LocationRole != semanticRecord.LocationRole || record.ValueAttribution != semanticRecord.ValueAttribution {
			return sc_evidence.ErrInvalidRecord
		}
		records++
		return emitKey(applicationSources.StateCandidateImportKey{RowNumber: record.RowNumber, ExternalKey: record.ExternalKey})
	}
	var err error
	switch sourceID {
	case alesc.SourceID:
		summary, err = alesc.ImportCSV(ctx, datasetID, options, content, emit)
	case tce_sc.SourceID:
		summary, err = tce_sc.ImportCSV(ctx, datasetID, options, content, emit)
	default:
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	if errors.Is(err, sc_evidence.ErrTooLarge) {
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrTooLarge
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return applicationSources.StateCandidatePreflight{}, err
		}
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	if records != summary.Rows || records == 0 {
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	var contract sc_evidence.Contract
	var contractOK bool
	switch sourceID {
	case alesc.SourceID:
		contract, contractOK = alesc.ContractFor(datasetID)
	case tce_sc.SourceID:
		contract, contractOK = tce_sc.ContractFor(datasetID)
	}
	if !contractOK {
		return applicationSources.StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	fields := make([]applicationSources.StateCandidateField, len(contract.Fields))
	for index, field := range contract.Fields {
		fields[index] = applicationSources.StateCandidateField{Name: field.Name, Kind: field.Kind, Required: field.Required}
	}
	return applicationSources.StateCandidatePreflight{
		SourceID: summary.SourceID, DatasetID: summary.DatasetID, Exercise: input.Exercise,
		LayoutVersion: summary.LayoutVersion, Rows: summary.Rows, SchemaFingerprint: summary.SchemaFingerprint,
		SourceSchemaVerified: summary.SourceSchemaVerified, Complete: summary.Complete, Completeness: summary.Completeness,
		CandidateType: semanticRecord.CandidateType, SecondaryEvidence: semanticRecord.SecondaryEvidence,
		Mirror: semanticRecord.Mirror, LocationRole: semanticRecord.LocationRole, ValueAttribution: semanticRecord.ValueAttribution,
		Fields: fields,
	}, nil
}

func (stateCandidateImportValidator) InspectPDF(
	ctx context.Context,
	input applicationSources.StateCandidatePDFInput,
	content io.Reader,
	persist func(context.Context, string, io.Reader) (domainsources.StoredBlob, error),
) (applicationSources.StateCandidatePDFResult, error) {
	if persist == nil {
		return applicationSources.StateCandidatePDFResult{}, domainsources.ErrInvalid
	}
	evidence, err := doe.InspectManualPDF(ctx, doe.ManualPDFInput{
		SourceURL: input.SourceURL, DocumentURL: input.DocumentURL, Edition: input.Edition,
		PageNumber: input.PageNumber, CapturedAt: input.CapturedAt, Content: content,
		PersistArtifact: func(ctx context.Context, mediaType string, reader io.Reader) (doe.StoredArtifact, error) {
			if mediaType != "application/pdf" {
				return doe.StoredArtifact{}, domainsources.ErrInvalid
			}
			blob, err := persist(ctx, mediaType, reader)
			if err != nil {
				return doe.StoredArtifact{}, err
			}
			return doe.StoredArtifact{StorageKey: blob.StorageKey, SHA256: blob.SHA256, SizeBytes: blob.SizeBytes}, nil
		},
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, domainsources.ErrTooLarge) {
			return applicationSources.StateCandidatePDFResult{}, err
		}
		return applicationSources.StateCandidatePDFResult{}, domainsources.ErrInvalid
	}
	if evidence.OriginalPDFArtifactKey() == "" || evidence.OriginalPDFSHA256 == "" || evidence.OriginalPDFBytes < 1 {
		return applicationSources.StateCandidatePDFResult{}, domainsources.ErrInvalid
	}
	return applicationSources.StateCandidatePDFResult{
		DocumentURL: evidence.DocumentURL, Edition: evidence.Edition, PageNumber: evidence.PageNumber,
		CapturedAt: evidence.CapturedAt, OriginalPDFSHA256: evidence.OriginalPDFSHA256,
		OriginalPDFBytes: evidence.OriginalPDFBytes, StorageKey: evidence.OriginalPDFArtifactKey(),
		ExtractionStatus: evidence.ExtractionStatus, AutomatedExtractionValidated: evidence.AutomatedExtractionValidated,
		ValueAttribution: evidence.ValueAttributionStatus,
	}, nil
}

func singleCandidateRune(value string, allowEmpty bool) (rune, bool) {
	if value == "" && allowEmpty {
		return 0, true
	}
	runes := []rune(value)
	if len(runes) != 1 || runes[0] > 127 || runes[0] == 0 || strings.ContainsRune("\"\r\n", runes[0]) {
		return 0, false
	}
	return runes[0], true
}
