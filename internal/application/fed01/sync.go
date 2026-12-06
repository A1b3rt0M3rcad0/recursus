package fed01

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	cgu "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/cgu"
	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
)

type APIRequest struct {
	DatasetID string
	Path      string
	Query     url.Values
	Options   cgu.JSONOptions
}

// RequestFactory supplies only endpoint/filter values discovered and
// authorized for the deployment. It receives the scheduled partition so a
// caller can map it to a confirmed source filter without guessing here.
type RequestFactory func(context.Context, domainsync.Claim) (APIRequest, error)
type ImporterFactory func(context.Context, domainsync.Claim) (Importer, error)

// SyncHandler connects the FED-01 importer to the scheduler's handler
// contract. It is deliberately inert until a deployment supplies an API
// client and a request factory based on authorized source discovery.
type SyncHandler struct {
	Importer       Importer
	ImporterForJob ImporterFactory
	Client         *cgu.APIClient
	Request        RequestFactory
}

func (handler SyncHandler) Process(ctx context.Context, claim domainsync.Claim) (domainsync.Result, error) {
	if ctx == nil || handler.Client == nil || handler.Request == nil ||
		claim.SourceID != cgu.SourceID || !isSupportedDataset(claim.DatasetID) {
		return domainsync.Result{}, domainsync.AttemptError{Code: "adapter_unavailable"}
	}
	request, err := handler.Request(ctx, claim)
	if err != nil {
		return domainsync.Result{}, domainsync.AttemptError{Code: "source_request_configuration_failed"}
	}
	if request.DatasetID != claim.DatasetID || request.Path == "" {
		return domainsync.Result{}, domainsync.AttemptError{Code: "source_request_configuration_failed"}
	}
	importer := handler.Importer
	if handler.ImporterForJob != nil {
		importer, err = handler.ImporterForJob(ctx, claim)
		if err != nil {
			return domainsync.Result{}, domainsync.AttemptError{Code: "source_import_configuration_failed"}
		}
	}
	imported, err := importer.ImportAPI(ctx, handler.Client, request.DatasetID, request.Path, request.Query, request.Options)
	if err != nil {
		var upstream cgu.UpstreamError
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
	return domainsync.Result{Counts: counts, NextCursor: json.RawMessage(`{}`)}, nil
}

func isSupportedDataset(datasetID string) bool {
	switch datasetID {
	case cgu.DatasetAmendments, cgu.DatasetBeneficiaries, cgu.DatasetExpenseDocuments:
		return true
	default:
		return false
	}
}
