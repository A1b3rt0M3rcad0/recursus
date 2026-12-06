package fed02

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	transferegov "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transferegov_especiais"
	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
)

type APIRequest struct {
	DatasetID  string
	Path       string
	Query      url.Values
	Collection transferegov.APICollectionOptions
}

// RequestFactory returns only deployment-confirmed paths and filters. It sees
// the scheduled partition so callers can map a verified exercise partition
// without the adapter guessing parameter names.
type RequestFactory func(context.Context, domainsync.Claim) (APIRequest, error)
type ImporterFactory func(context.Context, domainsync.Claim) (Importer, error)

type SyncHandler struct {
	Importer       Importer
	ImporterForJob ImporterFactory
	Client         *transferegov.APIClient
	Request        RequestFactory
}

func (handler SyncHandler) Process(ctx context.Context, claim domainsync.Claim) (domainsync.Result, error) {
	if ctx == nil || handler.Client == nil || handler.Request == nil || claim.SourceID != transferegov.SourceID ||
		!isSupportedDataset(claim.DatasetID) {
		return domainsync.Result{}, domainsync.AttemptError{Code: "adapter_unavailable"}
	}
	request, err := handler.Request(ctx, claim)
	if err != nil || request.DatasetID != claim.DatasetID || request.Path == "" {
		return domainsync.Result{}, domainsync.AttemptError{Code: "source_request_configuration_failed"}
	}
	importer := handler.Importer
	if handler.ImporterForJob != nil {
		importer, err = handler.ImporterForJob(ctx, claim)
		if err != nil {
			return domainsync.Result{}, domainsync.AttemptError{Code: "source_import_configuration_failed"}
		}
	}
	imported, err := importer.ImportAPI(ctx, handler.Client, request.DatasetID, request.Path, request.Query, request.Collection)
	if err != nil {
		var upstream transferegov.UpstreamError
		attempt := domainsync.AttemptError{Code: "candidate_import_failed"}
		if errors.As(err, &upstream) {
			attempt.HTTPStatus = upstream.StatusCode
			attempt.RetryAfter = upstream.RetryAfter
			attempt.Code = "upstream_status"
		} else if errors.Is(err, ErrCorePublishFailed) {
			attempt.HTTPStatus = 503
			attempt.Code = "core_publish_failed"
		}
		return domainsync.Result{}, attempt
	}
	accepted := int64(imported.Published + imported.Duplicate)
	counts := domainsync.Counts{
		Input: int64(imported.Rows), Accepted: accepted,
		Duplicate: int64(imported.Duplicate), Published: int64(imported.Published),
	}
	return domainsync.Result{Counts: counts, NextCursor: json.RawMessage(`{"version":1,"complete":true}`)}, nil
}

func isSupportedDataset(datasetID string) bool {
	switch datasetID {
	case transferegov.DatasetAmendments, transferegov.DatasetActionPlans, transferegov.DatasetInstallments,
		transferegov.DatasetBeneficiaries, transferegov.DatasetExecutionDocuments:
		return true
	default:
		return false
	}
}
