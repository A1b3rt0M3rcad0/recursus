package fed02

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	transferegov "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transferegov_especiais"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
)

func TestSyncHandlerUsesConfiguredPartitionAndReturnsCompleteCheckpoint(t *testing.T) {
	requests := 0
	client, err := transferegov.NewAPIClient(transferegov.APIConfig{Transport: importerTransport(func(request *http.Request) (*http.Response, error) {
		requests++
		if request.URL.Query().Get("exercise") != "2025" {
			t.Fatalf("request did not use configured partition filter: %s", request.URL.RawQuery)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(`[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	source := &fakeSource{}
	handler := SyncHandler{
		Client: client, Importer: Importer{Source: source, TenantID: testTenantID},
		Request: func(_ context.Context, claim syncjobs.Claim) (APIRequest, error) {
			if claim.PartitionKey != "2025" {
				t.Fatalf("partition key=%q", claim.PartitionKey)
			}
			return APIRequest{DatasetID: claim.DatasetID, Path: "/confirmed/plans", Query: url.Values{"exercise": {claim.PartitionKey}}}, nil
		},
	}
	claim := syncjobs.Claim{SourceID: transferegov.SourceID, DatasetID: transferegov.DatasetActionPlans,
		TenantID: testTenantID, PartitionKey: "2025"}
	result, err := handler.Process(context.Background(), claim)
	if err != nil {
		t.Fatal(err)
	}
	if requests != 1 || result.Counts.Input != 1 || result.Counts.Accepted != 1 || result.Counts.Published != 1 || len(source.calls) != 1 {
		t.Fatalf("handler result=%#v requests=%d calls=%d", result, requests, len(source.calls))
	}
	var checkpoint map[string]any
	if err := json.Unmarshal(result.NextCursor, &checkpoint); err != nil {
		t.Fatal(err)
	}
	if checkpoint["complete"] != true || checkpoint["version"] != float64(1) {
		t.Fatalf("handler did not return a complete whole-chain checkpoint: %s", result.NextCursor)
	}
}

func TestSyncHandlerMapsRetryableUpstreamStatusAndRejectsMismatchedRequest(t *testing.T) {
	requests := 0
	client, err := transferegov.NewAPIClient(transferegov.APIConfig{Transport: importerTransport(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"7"}},
			Body: io.NopCloser(strings.NewReader("source details")), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	handler := SyncHandler{
		Client: client, Importer: Importer{Source: &fakeSource{}, TenantID: testTenantID},
		Request: func(context.Context, syncjobs.Claim) (APIRequest, error) {
			return APIRequest{DatasetID: transferegov.DatasetActionPlans, Path: "/confirmed/plans"}, nil
		},
	}
	claim := syncjobs.Claim{SourceID: transferegov.SourceID, DatasetID: transferegov.DatasetActionPlans, TenantID: testTenantID}
	_, err = handler.Process(context.Background(), claim)
	var attempt syncjobs.AttemptError
	if !errors.As(err, &attempt) || attempt.HTTPStatus != http.StatusTooManyRequests || attempt.RetryAfter.Seconds() != 7 {
		t.Fatalf("upstream retry metadata lost: %#v err=%v", attempt, err)
	}
	if strings.Contains(err.Error(), "source details") {
		t.Fatalf("upstream body leaked: %v", err)
	}
	handler.Request = func(context.Context, syncjobs.Claim) (APIRequest, error) {
		return APIRequest{DatasetID: transferegov.DatasetInstallments, Path: "/confirmed/plans"}, nil
	}
	_, err = handler.Process(context.Background(), claim)
	if !errors.As(err, &attempt) || attempt.Code != "source_request_configuration_failed" || requests != 1 {
		t.Fatalf("mismatched request executed: err=%v requests=%d", err, requests)
	}
}
