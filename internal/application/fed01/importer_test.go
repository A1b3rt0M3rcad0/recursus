package fed01

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	cgu "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/cgu"
	applicationsync "github.com/A1b3rt0M3rcad0/recursus/internal/application/syncjobs"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
)

const testTenantID = "00000000-0000-4000-8000-000000000001"

type ingestCall struct {
	sourceID  string
	datasetID string
	input     domainsources.UploadInput
	content   string
	contentTy string
}

type fakeIngestor struct {
	calls      []ingestCall
	duplicates map[string]bool
	errOnKey   string
}

func (fake *fakeIngestor) Ingest(_ context.Context, _ authorization.Principal, _ string, sourceID, datasetID string,
	input domainsources.UploadInput, contentType string, content io.Reader, _ audit.Event) (domainsources.IngestResult, error) {
	raw, err := io.ReadAll(content)
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	if input.ExternalKey == fake.errOnKey {
		return domainsources.IngestResult{}, errors.New("storage failed")
	}
	fake.calls = append(fake.calls, ingestCall{sourceID: sourceID, datasetID: datasetID, input: input, content: string(raw), contentTy: contentType})
	return domainsources.IngestResult{Duplicate: fake.duplicates[input.ExternalKey]}, nil
}

func TestImportCSVStagesBeforePublishingAndArchivesExactRawInput(t *testing.T) {
	raw := "exercise,amendment_code,amount_brl,amendment_author_label,amendment_type\n" +
		"2025,000001,100.00,Autoria 1,individual\n2025,000002,200.00,Autoria 2,individual\n"
	ingestor := &fakeIngestor{duplicates: map[string]bool{"2025:000002": true}}
	importer := Importer{Source: ingestor, TenantID: testTenantID}
	result, err := importer.ImportCSV(context.Background(), cgu.DatasetAmendments, strings.NewReader(raw), cgu.CSVOptions{
		Delimiter: ',', ObservedAt: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("ImportCSV() error = %v", err)
	}
	if result.Rows != 2 || result.Published != 1 || result.Duplicate != 1 || result.Coverage != "unknown" || len(ingestor.calls) != 2 {
		t.Fatalf("ImportCSV() = %#v, calls=%d", result, len(ingestor.calls))
	}
	for _, call := range ingestor.calls {
		if call.sourceID != cgu.SourceID || call.datasetID != cgu.DatasetAmendments || call.content != raw || call.contentTy != "application/octet-stream" {
			t.Fatalf("ingest call did not preserve raw FED-01 artifact: %#v", call)
		}
		if call.input.MappingVersion != cgu.CandidateMappingVersion || call.input.Coverage == nil || call.input.Locator == nil {
			t.Fatalf("candidate observation metadata missing: %#v", call.input)
		}
	}
}

func TestImportCSVRejectsMalformedTrailingRowsBeforeAnyPublish(t *testing.T) {
	goodThenBad := "exercise,amendment_code,amount_brl,amendment_author_label,amendment_type\n" +
		"2025,000001,100.00,Autoria,individual\n2025,000002,not-money,Autoria,individual\n"
	ingestor := &fakeIngestor{}
	importer := Importer{Source: ingestor, TenantID: testTenantID}
	if _, err := importer.ImportCSV(context.Background(), cgu.DatasetAmendments, strings.NewReader(goodThenBad), cgu.CSVOptions{Delimiter: ','}); !errors.Is(err, cgu.ErrInvalidRecord) {
		t.Fatalf("ImportCSV() error = %v, want invalid record", err)
	}
	if len(ingestor.calls) != 0 {
		t.Fatalf("published %d records before validation completed", len(ingestor.calls))
	}
}

func TestImportAPIWaitsForEveryPageBeforePublishing(t *testing.T) {
	page := `[ {"exercise":2025,"amendment_code":"000001","amount_brl":"100.00","amendment_author_label":"Autoria","amendment_type":"individual"} ]`
	base := "https://api.portaldatransparencia.gov.br"
	client, err := cgu.NewAPIClient(cgu.APIConfig{
		APIKeyHeader: "x-api-key", APIKey: "test-token", Transport: responseTransport(func(request *http.Request) (*http.Response, error) {
			if request.URL.Path == "/p1" {
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Link": []string{"<" + base + "/p2>; rel=\"next\""}}, Body: io.NopCloser(strings.NewReader(page)), Request: request}, nil
			}
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("unavailable")), Request: request}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	ingestor := &fakeIngestor{}
	importer := Importer{Source: ingestor, TenantID: testTenantID}
	_, err = importer.ImportAPI(context.Background(), client, cgu.DatasetAmendments, "/p1", url.Values{}, cgu.JSONOptions{})
	var upstream cgu.UpstreamError
	if !errors.As(err, &upstream) || upstream.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("ImportAPI() error = %v, want sanitized upstream status", err)
	}
	if len(ingestor.calls) != 0 {
		t.Fatalf("published %d candidate observations before pagination completed", len(ingestor.calls))
	}
}

func TestSyncHandlerPublishesThroughCoreAndReturnsSchedulerCounts(t *testing.T) {
	const payload = `[{"exercise":2025,"amendment_code":"000001","amount_brl":"100.00","amendment_author_label":"Autoria","amendment_type":"individual"}]`
	client, err := cgu.NewAPIClient(cgu.APIConfig{
		APIKeyHeader: "x-api-key", APIKey: "test-token", Transport: responseTransport(func(request *http.Request) (*http.Response, error) {
			if request.Header.Get("X-Api-Key") != "test-token" || request.URL.Query().Get("year") != "2025" {
				t.Errorf("request did not use configured credentials and partition filter: %v", request.URL)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(payload)), Request: request}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	ingestor := &fakeIngestor{}
	var requestPartition string
	handler := SyncHandler{
		Client: client,
		ImporterForJob: func(_ context.Context, claim domainsync.Claim) (Importer, error) {
			if claim.TenantID != testTenantID {
				return Importer{}, authorization.ErrDenied
			}
			return Importer{Source: ingestor, TenantID: claim.TenantID}, nil
		},
		Request: func(_ context.Context, claim domainsync.Claim) (APIRequest, error) {
			requestPartition = claim.PartitionKey
			return APIRequest{DatasetID: claim.DatasetID, Path: "/confirmed-by-deployment", Query: url.Values{"year": []string{claim.PartitionKey}}}, nil
		},
	}
	var _ applicationsync.Handler = handler
	result, err := handler.Process(context.Background(), domainsync.Claim{
		SourceID: cgu.SourceID, DatasetID: cgu.DatasetAmendments, TenantID: testTenantID, PartitionKey: "2025",
	})
	if err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if requestPartition != "2025" || len(ingestor.calls) != 1 || result.Counts.Input != 1 || result.Counts.Accepted != 1 || result.Counts.Published != 1 || string(result.NextCursor) != `{}` {
		t.Fatalf("Process() = %#v; partition=%q, ingest calls=%d", result, requestPartition, len(ingestor.calls))
	}
}

func TestSyncHandlerSanitizesUpstreamRetryStatus(t *testing.T) {
	client, err := cgu.NewAPIClient(cgu.APIConfig{
		APIKeyHeader: "x-api-key", APIKey: "test-token", Transport: responseTransport(func(request *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": []string{"30"}}, Body: io.NopCloser(strings.NewReader("private upstream body")), Request: request}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := SyncHandler{
		Client: client, Importer: Importer{Source: &fakeIngestor{}, TenantID: testTenantID},
		Request: func(context.Context, domainsync.Claim) (APIRequest, error) {
			return APIRequest{DatasetID: cgu.DatasetAmendments, Path: "/configured"}, nil
		},
	}
	_, err = handler.Process(context.Background(), domainsync.Claim{SourceID: cgu.SourceID, DatasetID: cgu.DatasetAmendments, PartitionKey: "2025"})
	var attempt domainsync.AttemptError
	if !errors.As(err, &attempt) || attempt.HTTPStatus != http.StatusTooManyRequests || attempt.RetryAfter != 30*time.Second || strings.Contains(err.Error(), "private upstream body") {
		t.Fatalf("Process() error = %v; want sanitized retryable upstream error", err)
	}
}

func TestSyncHandlerMarksCoreStoreFailuresRetryable(t *testing.T) {
	const payload = `[{"exercise":2025,"amendment_code":"000001","amount_brl":"100.00","amendment_author_label":"Autoria","amendment_type":"individual"}]`
	client, err := cgu.NewAPIClient(cgu.APIConfig{
		APIKeyHeader: "x-api-key", APIKey: "test-token", Transport: responseTransport(func(request *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(payload)), Request: request}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	ingestor := &fakeIngestor{errOnKey: "2025:000001"}
	handler := SyncHandler{
		Client: client,
		ImporterForJob: func(context.Context, domainsync.Claim) (Importer, error) {
			return Importer{Source: ingestor, TenantID: testTenantID}, nil
		},
		Request: func(_ context.Context, claim domainsync.Claim) (APIRequest, error) {
			return APIRequest{DatasetID: claim.DatasetID, Path: "/configured"}, nil
		},
	}
	_, err = handler.Process(context.Background(), domainsync.Claim{SourceID: cgu.SourceID, DatasetID: cgu.DatasetAmendments, TenantID: testTenantID})
	var attempt domainsync.AttemptError
	if !errors.As(err, &attempt) || attempt.HTTPStatus != http.StatusServiceUnavailable || attempt.Code != "core_publish_failed" {
		t.Fatalf("Process() error = %v; want retryable sanitized core publish failure", err)
	}
}

type responseTransport func(*http.Request) (*http.Response, error)

func (transport responseTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}
