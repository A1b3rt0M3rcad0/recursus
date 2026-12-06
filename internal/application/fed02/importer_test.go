package fed02

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	transferegov "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transferegov_especiais"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

const testTenantID = "00000000-0000-4000-8000-000000000001"

type storedCall struct {
	sourceID  string
	datasetID string
	input     domainsources.UploadInput
	contentTy string
	content   []byte
	event     audit.Event
}

type fakeSource struct {
	calls        []storedCall
	duplicates   map[string]bool
	failOnKey    string
	failWith     error
	requestCount *int
}

func (source *fakeSource) Ingest(_ context.Context, _ authorization.Principal, tenantID, sourceID, datasetID string,
	input domainsources.UploadInput, contentType string, content io.Reader, event audit.Event) (domainsources.IngestResult, error) {
	if source.requestCount != nil && *source.requestCount < 2 {
		return domainsources.IngestResult{}, errors.New("published before the pagination chain finished")
	}
	if input.ExternalKey == source.failOnKey {
		return domainsources.IngestResult{}, source.failWith
	}
	raw, err := io.ReadAll(content)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	source.calls = append(source.calls, storedCall{
		sourceID: sourceID, datasetID: datasetID, input: input, contentTy: contentType, content: raw, event: event,
	})
	return domainsources.IngestResult{Duplicate: source.duplicates[input.ExternalKey]}, nil
}

func TestImporterStagesAllPagesAndPreservesRawArtifactsAndCounts(t *testing.T) {
	firstBody := `[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`
	secondBody := `[{"action_plan_id":"000018","amendment_code":"000052","planned_amount_brl":300.10}]`
	requestCount := 0
	client, err := transferegov.NewAPIClient(transferegov.APIConfig{Transport: importerTransport(func(request *http.Request) (*http.Response, error) {
		requestCount++
		headers := make(http.Header)
		headers.Set("Content-Type", "application/json")
		headers.Set("ETag", `"snapshot-1"`)
		body := firstBody
		if request.URL.Query().Get("page") == "2" {
			body = secondBody
			headers.Del("Link")
		} else {
			headers.Set("Link", `</api/v1/plans?page=2>; rel="next"`)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: headers, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	source := &fakeSource{duplicates: map[string]bool{"000017": true}, requestCount: &requestCount}
	event := audit.Event{RequestID: "request-1", Transport: "worker", Action: "source.fed02_import"}
	importer := Importer{Source: source, TenantID: testTenantID, Event: event}
	result, err := importer.ImportAPI(context.Background(), client, transferegov.DatasetActionPlans, "/api/v1/plans",
		url.Values{"exercise": {"2025"}}, transferegov.APICollectionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != 2 || result.Pages != 2 || result.Published != 1 || result.Duplicate != 1 || result.Coverage != "unknown" || len(source.calls) != 2 {
		t.Fatalf("import summary=%#v calls=%#v", result, source.calls)
	}
	for index, call := range source.calls {
		if call.sourceID != transferegov.SourceID || call.datasetID != transferegov.DatasetActionPlans ||
			call.contentTy != "application/json" || call.event != event || call.input.MappingVersion != transferegov.CandidateMappingVersion {
			t.Fatalf("core call lost source contract or event metadata: %#v", call)
		}
		wantRaw := firstBody
		if index == 1 {
			wantRaw = secondBody
		}
		if !bytes.Equal(call.content, []byte(wantRaw)) {
			t.Fatalf("raw page %d changed: %s", index+1, call.content)
		}
		var metadata map[string]string
		if err := json.Unmarshal(call.input.ResponseMetadata, &metadata); err != nil {
			t.Fatal(err)
		}
		if metadata["content_type"] != "application/json" || metadata["etag"] != `"snapshot-1"` {
			t.Fatalf("HTTP provenance not stored: %#v", metadata)
		}
	}
}

func TestImporterDoesNotPublishWhenLaterPageFails(t *testing.T) {
	requests := 0
	client, err := transferegov.NewAPIClient(transferegov.APIConfig{Transport: importerTransport(func(request *http.Request) (*http.Response, error) {
		requests++
		if requests == 1 {
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Link": {`</api/v1/plans?page=2>; rel="next"`}},
				Body: io.NopCloser(strings.NewReader(`[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`)), Request: request}, nil
		}
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader("sensitive upstream response")), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	source := &fakeSource{}
	importer := Importer{Source: source, TenantID: testTenantID}
	_, err = importer.ImportAPI(context.Background(), client, transferegov.DatasetActionPlans, "/api/v1/plans", nil, transferegov.APICollectionOptions{})
	if !errors.Is(err, transferegov.ErrUpstreamStatus) || len(source.calls) != 0 || requests != 2 || strings.Contains(err.Error(), "sensitive upstream response") {
		t.Fatalf("partial page chain was published or error leaked: err=%v calls=%d requests=%d", err, len(source.calls), requests)
	}
}

func TestImporterSanitizesCoreFailureAndRequiresTenant(t *testing.T) {
	client, err := transferegov.NewAPIClient(transferegov.APIConfig{Transport: importerTransport(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(`[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	secretErr := errors.New("database connection contained private details")
	importer := Importer{Source: &fakeSource{failOnKey: "000017", failWith: secretErr}, TenantID: testTenantID}
	_, err = importer.ImportAPI(context.Background(), client, transferegov.DatasetActionPlans, "/api/v1/plans", nil, transferegov.APICollectionOptions{})
	if !errors.Is(err, ErrCorePublishFailed) || strings.Contains(err.Error(), secretErr.Error()) {
		t.Fatalf("core publication error was not sanitized: %v", err)
	}
	importer.TenantID = "invalid"
	_, err = importer.ImportAPI(context.Background(), client, transferegov.DatasetActionPlans, "/api/v1/plans", nil, transferegov.APICollectionOptions{})
	if !errors.Is(err, transferegov.ErrInvalidInput) {
		t.Fatalf("invalid tenant was accepted: %v", err)
	}
}

func importerTransport(handler func(*http.Request) (*http.Response, error)) http.RoundTripper {
	return importerRoundTripFunc(handler)
}

type importerRoundTripFunc func(*http.Request) (*http.Response, error)

func (transport importerRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}
