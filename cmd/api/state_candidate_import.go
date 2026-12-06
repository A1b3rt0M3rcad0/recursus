package main

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_candidates"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_transferencias"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sef"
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
