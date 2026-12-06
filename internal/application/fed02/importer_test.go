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
	inputs    []domainsources.UploadInput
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

func (source *fakeSource) IngestBatch(_ context.Context, _ authorization.Principal, tenantID, sourceID, datasetID string,
	inputs []domainsources.UploadInput, contentType string, content io.Reader, event audit.Event) ([]domainsources.IngestResult, error) {
	if source.requestCount != nil && *source.requestCount < 2 {
		return nil, errors.New("published before the pagination chain finished")
	}
	for _, input := range inputs {
		if input.ExternalKey == source.failOnKey {
			return nil, source.failWith
		}
	}
	raw, err := io.ReadAll(content)
	if err != nil {
		return nil, err
	}
	source.calls = append(source.calls, storedCall{
		sourceID: sourceID, datasetID: datasetID, inputs: append([]domainsources.UploadInput(nil), inputs...), contentTy: contentType, content: raw, event: event,
	})
	results := make([]domainsources.IngestResult, len(inputs))
	for index, input := range inputs {
		results[index].Duplicate = source.duplicates[input.ExternalKey]
	}
	return results, nil
}

func TestImporterStagesAllPagesAndPreservesRawArtifactsAndCounts(t *testing.T) {
	firstBody := `[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10},{"action_plan_id":"000019","amendment_code":"000053","planned_amount_brl":150.00}]`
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
	if result.Rows != 3 || result.Pages != 2 || result.Published != 2 || result.Duplicate != 1 || result.Coverage != "unknown" || len(source.calls) != 2 {
		t.Fatalf("import summary=%#v calls=%#v", result, source.calls)
	}
	for index, call := range source.calls {
		wantInputs := 1
		if index == 0 {
			wantInputs = 2
		}
		if call.sourceID != transferegov.SourceID || call.datasetID != transferegov.DatasetActionPlans ||
			call.contentTy != "application/json" || call.event != event || len(call.inputs) != wantInputs {
			t.Fatalf("core call lost source contract or event metadata: %#v", call)
		}
		wantRaw := firstBody
		if index == 1 {
			wantRaw = secondBody
		}
		if !bytes.Equal(call.content, []byte(wantRaw)) {
			t.Fatalf("raw page %d changed: %s", index+1, call.content)
		}
		for _, input := range call.inputs {
			if input.MappingVersion != transferegov.CandidateMappingVersion {
				t.Fatalf("candidate mapping version missing: %#v", input)
			}
			var metadata map[string]string
			if err := json.Unmarshal(input.ResponseMetadata, &metadata); err != nil {
				t.Fatal(err)
			}
			if metadata["content_type"] != "application/json" || metadata["etag"] != `"snapshot-1"` {
				t.Fatalf("HTTP provenance not stored: %#v", metadata)
			}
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

func TestImporterRejectsMalformedNextLinkWithoutPublishing(t *testing.T) {
	requests := 0
	client, err := transferegov.NewAPIClient(transferegov.APIConfig{Transport: importerTransport(func(request *http.Request) (*http.Response, error) {
		requests++
		headers := http.Header{}
		if requests == 1 {
			headers.Set("Link", `</api/v1/plans?page=2>; rel="next"`)
		} else {
			headers.Set("Link", `bad-url; rel="next"`)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: headers,
			Body: io.NopCloser(strings.NewReader(`[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	source := &fakeSource{}
	importer := Importer{Source: source, TenantID: testTenantID}
	_, err = importer.ImportAPI(context.Background(), client, transferegov.DatasetActionPlans, "/api/v1/plans", nil, transferegov.APICollectionOptions{})
	if !errors.Is(err, transferegov.ErrInvalidPagination) || len(source.calls) != 0 || requests != 2 {
		t.Fatalf("malformed next link was accepted or partial pages were published: err=%v calls=%d requests=%d", err, len(source.calls), requests)
	}
}

func TestImporterRejectsUnterminatedLinkTitleWithoutPublishing(t *testing.T) {
	requests := 0
	client, err := transferegov.NewAPIClient(transferegov.APIConfig{Transport: importerTransport(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: http.StatusOK,
			Header: http.Header{"Link": {`</api/v1/plans?page=1>; rel="prev"; title="x, </api/v1/plans?page=2>; rel="next"`}},
			Body:   io.NopCloser(strings.NewReader(`[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	source := &fakeSource{}
	importer := Importer{Source: source, TenantID: testTenantID}
	_, err = importer.ImportAPI(context.Background(), client, transferegov.DatasetActionPlans, "/api/v1/plans", nil, transferegov.APICollectionOptions{})
	if !errors.Is(err, transferegov.ErrInvalidPagination) || len(source.calls) != 0 || requests != 1 {
		t.Fatalf("unterminated Link title hid pagination or published data: err=%v calls=%d requests=%d", err, len(source.calls), requests)
	}
}

func TestImporterRejectsMalformedLinkBracketsWithoutPublishing(t *testing.T) {
	requests := 0
	client, err := transferegov.NewAPIClient(transferegov.APIConfig{Transport: importerTransport(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: http.StatusOK,
			Header: http.Header{"Link": {`</api/v1/plans?page=2>>; rel="next"`}},
			Body:   io.NopCloser(strings.NewReader(`[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	source := &fakeSource{}
	importer := Importer{Source: source, TenantID: testTenantID}
	_, err = importer.ImportAPI(context.Background(), client, transferegov.DatasetActionPlans, "/api/v1/plans", nil, transferegov.APICollectionOptions{})
	if !errors.Is(err, transferegov.ErrInvalidPagination) || len(source.calls) != 0 || requests != 1 {
		t.Fatalf("malformed Link target was accepted or published: err=%v calls=%d requests=%d", err, len(source.calls), requests)
	}
}

func TestImporterRejectsJSONBIncompatiblePageBeforePublishing(t *testing.T) {
	requests := 0
	client, err := transferegov.NewAPIClient(transferegov.APIConfig{Transport: importerTransport(func(request *http.Request) (*http.Response, error) {
		requests++
		body := `[{"action_plan_id":"plan-1","beneficiary_municipality_code":"4207304","beneficiary_label":"beneficiary A","planned_amount_brl":1},{"action_plan_id":"plan-2","beneficiary_municipality_code":"4207304","beneficiary_label":"A\u0000B","planned_amount_brl":2}]`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	source := &fakeSource{}
	importer := Importer{Source: source, TenantID: testTenantID}
	_, err = importer.ImportAPI(context.Background(), client, transferegov.DatasetBeneficiaries, "/api/v1/beneficiaries", nil, transferegov.APICollectionOptions{})
	if !errors.Is(err, transferegov.ErrInvalidRecord) || len(source.calls) != 0 || requests != 1 {
		t.Fatalf("JSONB-incompatible page was published or accepted: err=%v calls=%d requests=%d", err, len(source.calls), requests)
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
