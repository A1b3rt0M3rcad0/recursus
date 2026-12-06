package transferegov_especiais

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (transport roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestStreamJSONRecordsMapsCandidateDatasetsWithoutMergingAmounts(t *testing.T) {
	tests := []struct {
		name       string
		dataset    string
		input      string
		entityType string
		key        string
		amountKey  string
		amount     string
	}{
		{
			name: "special transfer amendment", dataset: DatasetAmendments,
			input:      `[{"exercise":2025,"amendment_code":"000051","municipality_ibge_code":"4207304","planned_amount_brl":10000.50}]`,
			entityType: "amendment", key: "2025:000051", amountKey: "planned_amount", amount: "10000.50",
		},
		{
			name: "action plan", dataset: DatasetActionPlans,
			input:      `[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`,
			entityType: "instrument", key: "000017", amountKey: "planned_amount", amount: "200.10",
		},
		{
			name: "transfer installment", dataset: DatasetInstallments,
			input:      `[{"transfer_event_id":"000001","action_plan_id":"000017","transferred_amount_brl":50.05}]`,
			entityType: "transfer", key: "000017:000001", amountKey: "transferred_amount", amount: "50.05",
		},
		{
			name: "beneficiary", dataset: DatasetBeneficiaries,
			input:      `[{"action_plan_id":"000017","beneficiary_municipality_code":"4207304","beneficiary_label":"Imbituba","planned_amount_brl":200.10}]`,
			entityType: "allocation", amountKey: "planned_amount", amount: "200.10",
		},
		{
			name: "execution document", dataset: DatasetExecutionDocuments,
			input:      `[{"execution_document_id":"000041","action_plan_id":"000017","record_kind":"documento","document_amount_brl":10.25}]`,
			entityType: "document", key: "000017:000041", amountKey: "document_amount", amount: "10.25",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var records []Record
			fingerprint := strings.Repeat("a", 64)
			summary, err := StreamJSONRecords(context.Background(), test.dataset, strings.NewReader(test.input), JSONOptions{
				PageNumber: 3, CursorFingerprint: fingerprint,
			}, func(record Record) error {
				records = append(records, record)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if summary.Rows != 1 || summary.SourceSchemaVerified || summary.Complete || len(records) != 1 {
				t.Fatalf("candidate source coverage was overstated: summary=%#v records=%#v", summary, records)
			}
			got := records[0]
			if got.SourceID != SourceID || got.DatasetID != test.dataset || got.EntityType != test.entityType ||
				(test.key != "" && got.ExternalKey != test.key) || got.ExternalKey == "" {
				t.Fatalf("mapped identity = %#v", got)
			}
			var fields map[string]any
			if err := json.Unmarshal(got.Fields, &fields); err != nil {
				t.Fatal(err)
			}
			if fields[test.amountKey] != test.amount {
				t.Fatalf("mapped %s = %#v; want %s", test.amountKey, fields[test.amountKey], test.amount)
			}
			if _, exists := fields["amount"]; exists {
				t.Fatalf("different financial stages were collapsed into a generic amount: %s", got.Fields)
			}
			if test.dataset == DatasetBeneficiaries {
				if !strings.HasPrefix(got.ExternalKey, "page:3:cursor:") || !strings.Contains(got.ExternalKey, ":row:1:") ||
					fields["candidate_identity_stability"] != "page_row_locator_unverified" || strings.Contains(got.ExternalKey, "Imbitura") {
					t.Fatalf("beneficiary candidate must avoid a label-based identity: key=%q fields=%s", got.ExternalKey, got.Fields)
				}
			}
			if test.dataset == DatasetAmendments && (fields["source_municipality_code"] != "4207304" || fields["municipality_ibge_code"] != nil) {
				t.Fatalf("source municipality code was lost or promoted into a verified field: %s", got.Fields)
			}
			var locator struct {
				PageNumber        int    `json:"page_number"`
				RowNumber         int    `json:"row_number"`
				CursorFingerprint string `json:"cursor_fingerprint"`
				RowSHA256         string `json:"row_sha256"`
			}
			if err := json.Unmarshal(got.Locator, &locator); err != nil {
				t.Fatal(err)
			}
			if locator.PageNumber != 3 || locator.RowNumber != 1 || locator.CursorFingerprint != fingerprint || len(locator.RowSHA256) != 64 {
				t.Fatalf("page locator = %#v", locator)
			}
		})
	}
}

func TestStreamJSONRecordsRejectsInvalidUTF8BeforeMapping(t *testing.T) {
	input := []byte(`[{"action_plan_id":"`)
	input = append(input, 0xff)
	input = append(input, []byte(`000017","amendment_code":"000051","planned_amount_brl":1}]`)...)
	emitted := 0
	_, err := StreamJSONRecords(context.Background(), DatasetActionPlans, bytes.NewReader(input), JSONOptions{}, func(Record) error {
		emitted++
		return nil
	})
	if !errors.Is(err, ErrInvalidInput) || emitted != 0 {
		t.Fatalf("invalid UTF-8 must be rejected before decoding: emitted=%d err=%v", emitted, err)
	}
}

func TestStreamJSONRecordsRejectsUnpairedJSONSurrogatesBeforeMapping(t *testing.T) {
	for _, input := range []string{
		`[{"action_plan_id":"\uD800","amendment_code":"000051","planned_amount_brl":1}]`,
		`[{"action_plan_id":"\uDC00","amendment_code":"000051","planned_amount_brl":1}]`,
		`[{"action_plan_id":"\uD800\u0041","amendment_code":"000051","planned_amount_brl":1}]`,
	} {
		emitted := 0
		_, err := StreamJSONRecords(context.Background(), DatasetActionPlans, strings.NewReader(input), JSONOptions{}, func(Record) error {
			emitted++
			return nil
		})
		if !errors.Is(err, ErrInvalidInput) || emitted != 0 {
			t.Fatalf("unpaired JSON surrogate must be rejected before mapping: input=%s emitted=%d err=%v", input, emitted, err)
		}
	}

	var actionPlanID string
	_, err := StreamJSONRecords(context.Background(), DatasetActionPlans, strings.NewReader(
		`[{"action_plan_id":"\uD83D\uDE80","amendment_code":"000051","planned_amount_brl":1}]`), JSONOptions{}, func(record Record) error {
		actionPlanID = record.SourceFields["action_plan_id"]
		return nil
	})
	if err != nil || actionPlanID != "🚀" {
		t.Fatalf("valid surrogate pair was not preserved: action_plan_id=%q err=%v", actionPlanID, err)
	}
}

func TestStreamJSONRecordsRejectsJSONBIncompatibleStringsBeforeMapping(t *testing.T) {
	for _, input := range []string{
		`[{"action_plan_id":"plan-1","beneficiary_municipality_code":"4207304","beneficiary_label":"A\u0000B","planned_amount_brl":1}]`,
		`[{"action_plan_id":"plan-1","beneficiary_municipality_code":"4207304","beneficiary_label":"ok","planned_amount_brl":1,"extra":{"nested":["A\u0000B"]}}]`,
		`[{"action_plan_id":"plan-1","beneficiary_municipality_code":"4207304","beneficiary_label":"ok","planned_amount_brl":1,"bad\u0000key":"value"}]`,
	} {
		emitted := 0
		_, err := StreamJSONRecords(context.Background(), DatasetBeneficiaries, strings.NewReader(input), JSONOptions{}, func(Record) error {
			emitted++
			return nil
		})
		if !errors.Is(err, ErrInvalidRecord) || emitted != 0 {
			t.Fatalf("JSONB-incompatible U+0000 must be rejected before mapping: input=%s emitted=%d err=%v", input, emitted, err)
		}
	}
}

func TestStreamJSONRecordsRejectsCandidateTypeMismatches(t *testing.T) {
	for _, test := range []struct {
		name    string
		dataset string
		input   string
	}{
		{
			name: "identifier object", dataset: DatasetActionPlans,
			input: `[{"action_plan_id":{},"amendment_code":"000051","planned_amount_brl":1}]`,
		},
		{
			name: "identifier number", dataset: DatasetActionPlans,
			input: `[{"action_plan_id":17,"amendment_code":"000051","planned_amount_brl":1}]`,
		},
		{
			name: "reference boolean", dataset: DatasetActionPlans,
			input: `[{"action_plan_id":"000017","amendment_code":true,"planned_amount_brl":1}]`,
		},
		{
			name: "money array", dataset: DatasetActionPlans,
			input: `[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":[]}]`,
		},
		{
			name: "money string", dataset: DatasetActionPlans,
			input: `[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":"1.00"}]`,
		},
		{
			name: "exercise string", dataset: DatasetAmendments,
			input: `[{"exercise":"2025","amendment_code":"000051","municipality_ibge_code":"4207304","planned_amount_brl":1}]`,
		},
		{
			name: "municipality object", dataset: DatasetAmendments,
			input: `[{"exercise":2025,"amendment_code":"000051","municipality_ibge_code":{},"planned_amount_brl":1}]`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			emitted := 0
			_, err := StreamJSONRecords(context.Background(), test.dataset, strings.NewReader(test.input), JSONOptions{}, func(Record) error {
				emitted++
				return nil
			})
			if !errors.Is(err, ErrInvalidRecord) || emitted != 0 {
				t.Fatalf("candidate field type mismatch accepted: emitted=%d err=%v", emitted, err)
			}
		})
	}
}

func TestStreamJSONRecordsChecksMaxRecordsDuringArrayIteration(t *testing.T) {
	var input strings.Builder
	input.WriteByte('[')
	for index := 0; index < 20000; index++ {
		if index > 0 {
			input.WriteByte(',')
		}
		input.WriteString(`{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":1}`)
	}
	input.WriteByte(']')
	emitted := 0
	summary, err := StreamJSONRecords(context.Background(), DatasetActionPlans, strings.NewReader(input.String()), JSONOptions{
		MaxBytes: int64(input.Len()), MaxRecords: 1,
	}, func(Record) error {
		emitted++
		return nil
	})
	if !errors.Is(err, ErrInvalidInput) || emitted != 1 || summary.Rows != 1 {
		t.Fatalf("max records result summary=%#v emitted=%d err=%v", summary, emitted, err)
	}
}

func TestBeneficiaryLocatorKeysDoNotCollapseEqualLabels(t *testing.T) {
	input := `[{"action_plan_id":"000017","beneficiary_municipality_code":"4207304","beneficiary_label":"Same","planned_amount_brl":20},{"action_plan_id":"000017","beneficiary_municipality_code":"4207304","beneficiary_label":"Same","planned_amount_brl":20}]`
	var keys []string
	_, err := StreamJSONRecords(context.Background(), DatasetBeneficiaries, strings.NewReader(input), JSONOptions{PageNumber: 2}, func(record Record) error {
		keys = append(keys, record.ExternalKey)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] == keys[1] {
		t.Fatalf("duplicate labels collapsed to same candidate key: %v", keys)
	}
}

func TestBeneficiaryLocatorKeysDoNotCollideAcrossCursorPages(t *testing.T) {
	input := `[{"action_plan_id":"000017","beneficiary_municipality_code":"4207304","beneficiary_label":"Same","planned_amount_brl":20}]`
	keyFor := func(cursor string) string {
		var key string
		_, err := StreamJSONRecords(context.Background(), DatasetBeneficiaries, strings.NewReader(input), JSONOptions{
			PageNumber: 1, CursorFingerprint: cursor,
		}, func(record Record) error {
			key = record.ExternalKey
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	first := keyFor(strings.Repeat("a", 64))
	second := keyFor(strings.Repeat("b", 64))
	if first == second {
		t.Fatalf("identical row at page 1 on distinct cursor pages collided: %q", first)
	}
}

func TestStreamJSONRecordsRejectsOversizedRowBeforeEmit(t *testing.T) {
	largeValue := strings.Repeat("x", (1<<20)+1)
	input := `[{"action_plan_id":"000017","amendment_code":"` + largeValue + `","planned_amount_brl":1}]`
	emitted := 0
	_, err := StreamJSONRecords(context.Background(), DatasetActionPlans, strings.NewReader(input), JSONOptions{
		MaxBytes: int64(len(input)),
	}, func(Record) error {
		emitted++
		return nil
	})
	if !errors.Is(err, ErrInvalidInput) || emitted != 0 {
		t.Fatalf("oversized row must be rejected before decoding/emitting: emitted=%d err=%v", emitted, err)
	}
}

func TestStreamJSONRecordsRejectsDuplicateKeysAndInvalidRelations(t *testing.T) {
	input := `[{"action_plan_id":"000017","action_plan_id":"000018","amendment_code":"000051","planned_amount_brl":200.10}]`
	_, err := StreamJSONRecords(context.Background(), DatasetActionPlans, strings.NewReader(input), JSONOptions{}, func(Record) error {
		return nil
	})
	if !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("duplicate JSON key error = %v; want ErrInvalidRecord", err)
	}

	input = `[{"transfer_event_id":"000001","action_plan_id":"","transferred_amount_brl":50.05}]`
	_, err = StreamJSONRecords(context.Background(), DatasetInstallments, strings.NewReader(input), JSONOptions{}, func(Record) error {
		return nil
	})
	if !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("missing related plan error = %v; want ErrInvalidRecord", err)
	}
}

func TestAPIClientCarriesSameOriginLinkAsCheckpoint(t *testing.T) {
	var requests []string
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests = append(requests, request.URL.String())
		body := `[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`
		headers := make(http.Header)
		if request.URL.Query().Get("page") == "" {
			headers.Set("Link", `</api/v1/planos?page=2>; rel="next"`)
		}
		headers.Set("ETag", `"same-snapshot"`)
		return &http.Response{StatusCode: http.StatusOK, Header: headers, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})
	client, err := NewAPIClient(APIConfig{Transport: transport, Headers: http.Header{"X-Request-ID": {"safe-id"}}})
	if err != nil {
		t.Fatal(err)
	}
	query := url.Values{"exercicio": {"2025"}}
	first, err := client.FetchPage(context.Background(), "/api/v1/planos", query, "")
	if err != nil {
		t.Fatal(err)
	}
	if first.NextCursor == "" || first.SourceURL != "https://"+OfficialAPIHost+"/api/v1/planos" || first.CursorFingerprint == "" {
		t.Fatalf("first page metadata = %#v", first)
	}
	second, err := client.FetchPage(context.Background(), "/api/v1/planos", query, first.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	if second.NextCursor != "" || len(requests) != 2 || !strings.Contains(requests[0], "exercicio=2025") || !strings.Contains(requests[1], "page=2") {
		t.Fatalf("cursor did not resume the next official-host page: requests=%v second=%#v", requests, second)
	}
	if first.CursorFingerprint == second.CursorFingerprint || first.ETag != second.ETag {
		t.Fatalf("page identity must remain distinct even when validators repeat: first=%#v second=%#v", first, second)
	}
}

func TestNextPageCursorParsesQuotedLinkParameters(t *testing.T) {
	current, err := url.Parse("https://" + OfficialAPIHost + "/api/v1/plans")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name     string
		header   string
		wantNext bool
		wantErr  bool
	}{
		{
			name:     "semicolon in quoted title is not a next relation",
			header:   `</api/v1/previous>; rel="prev"; title="archive; rel=next"`,
			wantNext: false,
		},
		{
			name:     "escaped quote keeps semicolon in quoted title",
			header:   `</api/v1/previous>; rel="prev"; title="archive\"; rel=next"`,
			wantNext: false,
		},
		{
			name:     "real next relation remains recognized",
			header:   `</api/v1/plans?page=2>; rel="next"; title="archive; rel=prev"`,
			wantNext: true,
		},
		{
			name:    "unterminated title cannot hide a next relation",
			header:  `</api/v1/previous>; rel="prev"; title="x, </api/v1/plans?page=2>; rel="next"`,
			wantErr: true,
		},
		{
			name:    "stray target closing delimiter is invalid",
			header:  `</api/v1/plans?page=2>>; rel="next"`,
			wantErr: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			cursor, err := nextPageCursor([]string{test.header}, current)
			if test.wantErr {
				if !errors.Is(err, ErrInvalidPagination) || cursor != "" {
					t.Fatalf("nextPageCursor(%q) = %q, %v; want ErrInvalidPagination", test.header, cursor, err)
				}
				return
			}
			if err != nil || (cursor != "") != test.wantNext {
				t.Fatalf("nextPageCursor(%q) = %q, %v; want next=%t", test.header, cursor, err, test.wantNext)
			}
		})
	}
}

func TestAPIClientRejectsCrossOriginCursorAndCredentialQuery(t *testing.T) {
	requests := 0
	client, err := NewAPIClient(APIConfig{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`[]`)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.FetchPage(context.Background(), "/api/v1/planos", nil, "https://attacker.invalid/steal")
	if !errors.Is(err, ErrInvalidPagination) || requests != 0 {
		t.Fatalf("cross-origin cursor error=%v requests=%d", err, requests)
	}
	_, err = client.FetchPage(context.Background(), "/api/v1/planos", url.Values{"api_key": {"never-log"}}, "")
	if !errors.Is(err, ErrInvalidAPIConfig) || requests != 0 {
		t.Fatalf("credential query error=%v requests=%d", err, requests)
	}
}

func TestAPIClientRejectsRedirectsBoundsResponsesAndSanitizesStatus(t *testing.T) {
	for _, test := range []struct {
		name     string
		status   int
		body     string
		headers  http.Header
		maxBytes int64
		want     error
	}{
		{name: "redirect", status: http.StatusFound, body: "private", headers: http.Header{"Location": {"https://attacker.invalid/"}}, want: ErrUnexpectedRedirect},
		{name: "oversized", status: http.StatusOK, body: "123456", maxBytes: 5, want: ErrResponseTooLarge},
		{name: "compressed", status: http.StatusOK, body: "private", headers: http.Header{"Content-Encoding": {"gzip"}}, want: ErrUnsupportedEncoding},
		{name: "upstream failure", status: http.StatusUnauthorized, body: "private-response", want: ErrUpstreamStatus},
	} {
		t.Run(test.name, func(t *testing.T) {
			client, err := NewAPIClient(APIConfig{MaxResponseBytes: test.maxBytes, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: test.status, Header: test.headers, Body: io.NopCloser(strings.NewReader(test.body)), Request: request}, nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.FetchPage(context.Background(), "/api/v1/planos", nil, "")
			if !errors.Is(err, test.want) || strings.Contains(fmt.Sprint(err), test.body) {
				t.Fatalf("error=%v; want sanitized %v", err, test.want)
			}
		})
	}
}

func TestAPIClientRejectsCredentialHeadersAndCanceledContext(t *testing.T) {
	if _, err := NewAPIClient(APIConfig{Headers: http.Header{"Cookie": {"session"}}}); !errors.Is(err, ErrInvalidAPIConfig) {
		t.Fatalf("cookie header error = %v", err)
	}
	client, err := NewAPIClient(APIConfig{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.FetchPage(ctx, "/api/v1/planos", nil, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request error = %v", err)
	}
}

func TestImportJSONPageArchivesBeforeMappingAndPreservesParserBytes(t *testing.T) {
	body := `[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`
	client, err := NewAPIClient(APIConfig{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Link": {`</api/v1/planos?page=2>; rel="next"`}}, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	var order []string
	var records []Record
	result, err := client.ImportJSONPage(context.Background(), DatasetActionPlans, "/api/v1/planos", nil, "", JSONOptions{}, func(page APIPage) error {
		archive.Write(page.Body)
		page.Body[0] = '!'
		order = append(order, "archive")
		return nil
	}, func(record Record) error {
		records = append(records, record)
		order = append(order, "record")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if archive.String() != body || len(records) != 1 || result.Rows != 1 || result.NextCursor == "" || strings.Join(order, ",") != "archive,record" {
		t.Fatalf("archive/import order or result mismatch: archived=%q records=%#v summary=%#v order=%v", archive.String(), records, result, order)
	}
}

func TestImportJSONPagesStagesCompletePaginationChainBeforePublishing(t *testing.T) {
	firstBody := `[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`
	secondBody := `[{"action_plan_id":"000018","amendment_code":"000052","planned_amount_brl":300.10}]`
	archiveCalls := 0
	requests := 0
	client, err := NewAPIClient(APIConfig{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		headers := make(http.Header)
		body := firstBody
		if request.URL.Query().Get("page") == "2" {
			body = secondBody
		} else {
			headers.Set("Link", `</api/v1/planos?page=2>; rel="next"`)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: headers, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	var records []Record
	result, err := client.ImportJSONPages(context.Background(), DatasetActionPlans, "/api/v1/planos", nil, "", APICollectionOptions{}, func(page APIPage) error {
		archiveCalls++
		if archiveCalls == 1 && string(page.Body) != firstBody {
			t.Fatalf("first archived page = %q", page.Body)
		}
		page.Body[0] = '!'
		return nil
	}, func(record Record) error {
		if archiveCalls != 2 {
			t.Fatalf("record emitted before all pages were archived: archive calls=%d", archiveCalls)
		}
		records = append(records, record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if requests != 2 || archiveCalls != 2 || result.Pages != 2 || !result.PaginationComplete ||
		result.TotalBytes != int64(len(firstBody)+len(secondBody)) ||
		result.Rows != 2 || len(records) != 2 || records[0].ExternalKey != "000017" || records[1].ExternalKey != "000018" {
		t.Fatalf("collection did not complete and stage the page chain: result=%#v requests=%d archives=%d records=%#v", result, requests, archiveCalls, records)
	}
	var firstLocator, secondLocator struct {
		PageNumber int `json:"page_number"`
	}
	if err := json.Unmarshal(records[0].Locator, &firstLocator); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(records[1].Locator, &secondLocator); err != nil {
		t.Fatal(err)
	}
	if firstLocator.PageNumber != 1 || secondLocator.PageNumber != 2 {
		t.Fatalf("page-aware locators lost pagination order: %d, %d", firstLocator.PageNumber, secondLocator.PageNumber)
	}
	if records[0].SourceFields != nil || records[1].SourceFields != nil {
		t.Fatalf("default collector retained unneeded raw source columns in memory: %#v", records)
	}
}

func TestImportJSONPagesPaginationFailurePublishesNoStagedRecords(t *testing.T) {
	archiveCalls := 0
	recordCalls := 0
	requests := 0
	client, err := NewAPIClient(APIConfig{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		headers := make(http.Header)
		if requests == 1 {
			headers.Set("Link", `</api/v1/planos?page=2>; rel="next"`)
			return &http.Response{StatusCode: http.StatusOK, Header: headers,
				Body: io.NopCloser(strings.NewReader(`[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`)), Request: request}, nil
		}
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: headers,
			Body: io.NopCloser(strings.NewReader("private upstream detail")), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ImportJSONPages(context.Background(), DatasetActionPlans, "/api/v1/planos", nil, "", APICollectionOptions{}, func(APIPage) error {
		archiveCalls++
		return nil
	}, func(Record) error {
		recordCalls++
		return nil
	})
	if !errors.Is(err, ErrUpstreamStatus) || archiveCalls != 1 || recordCalls != 0 || requests != 2 || strings.Contains(fmt.Sprint(err), "private upstream detail") {
		t.Fatalf("incomplete pagination published data or leaked upstream details: err=%v archives=%d records=%d requests=%d", err, archiveCalls, recordCalls, requests)
	}
}

func TestImportJSONPagesRetainsSourceFieldsOnlyWhenRequested(t *testing.T) {
	client, err := NewAPIClient(APIConfig{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body := `[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10,"unmapped_label":"source-only"}]`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	var retained Record
	_, err = client.ImportJSONPages(context.Background(), DatasetActionPlans, "/api/v1/plans", nil, "",
		APICollectionOptions{KeepSourceFields: true}, func(APIPage) error { return nil }, func(record Record) error {
			retained = record
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if retained.SourceFields["unmapped_label"] != "source-only" {
		t.Fatalf("explicit source field retention failed: %#v", retained.SourceFields)
	}
}

func TestImportJSONPagesStopsCursorCyclesAndEnforcesGlobalLimits(t *testing.T) {
	pageBody := `[{"action_plan_id":"000017","amendment_code":"000051","planned_amount_brl":200.10}]`
	for _, test := range []struct {
		name      string
		options   APICollectionOptions
		transport func(*http.Request) *http.Response
		want      error
	}{
		{
			name: "cursor cycle",
			transport: func(request *http.Request) *http.Response {
				headers := make(http.Header)
				if request.URL.Query().Get("page") == "2" {
					headers.Set("Link", `</api/v1/planos>; rel="next"`)
				} else {
					headers.Set("Link", `</api/v1/planos?page=2>; rel="next"`)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: headers, Body: io.NopCloser(strings.NewReader(pageBody)), Request: request}
			},
			want: ErrInvalidPagination,
		},
		{
			name:    "page limit",
			options: APICollectionOptions{MaxPages: 1},
			transport: func(request *http.Request) *http.Response {
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Link": {`</api/v1/planos?page=2>; rel="next"`}}, Body: io.NopCloser(strings.NewReader(pageBody)), Request: request}
			},
			want: ErrTooManyPages,
		},
		{
			name:    "total byte limit",
			options: APICollectionOptions{MaxTotalBytes: 8},
			transport: func(request *http.Request) *http.Response {
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(pageBody)), Request: request}
			},
			want: ErrCollectionTooLarge,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			client, err := NewAPIClient(APIConfig{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				return test.transport(request), nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			published := 0
			_, err = client.ImportJSONPages(context.Background(), DatasetActionPlans, "/api/v1/planos", nil, "", test.options, func(APIPage) error {
				return nil
			}, func(Record) error {
				published++
				return nil
			})
			if !errors.Is(err, test.want) || published != 0 {
				t.Fatalf("bounded collection error=%v published=%d; want %v with no publication", err, published, test.want)
			}
		})
	}
}
