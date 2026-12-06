package httpapi

import (
	"context"
	"crypto/rsa"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/queries"
	sourceapplication "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/gin-gonic/gin"
)

const readAmendmentID = "123e4567-e89b-42d3-a456-426614174000"

type readQueryStub struct {
	requests            []queries.Request
	seriesFilters       []queries.Filters
	result              queries.Result
	seriesResult        queries.SeriesResult
	traceResult         queries.AmendmentTrace
	traceIDs            []string
	traceMunicipalities []string
	catalogRequests     []queries.TraceCatalogRequest
	catalogResult       queries.TraceCatalogResult
	err                 error
}

func (stub *readQueryStub) Search(_ context.Context, request queries.Request) (queries.Result, error) {
	stub.requests = append(stub.requests, request)
	return stub.result, stub.err
}

func (stub *readQueryStub) Series(_ context.Context, filters queries.Filters) (queries.SeriesResult, error) {
	stub.seriesFilters = append(stub.seriesFilters, filters)
	return stub.seriesResult, stub.err
}

func (stub *readQueryStub) Trace(_ context.Context, id, municipality string) (queries.AmendmentTrace, error) {
	stub.traceIDs = append(stub.traceIDs, id)
	stub.traceMunicipalities = append(stub.traceMunicipalities, municipality)
	return stub.traceResult, stub.err
}

func (stub *readQueryStub) TraceCatalog(_ context.Context, request queries.TraceCatalogRequest) (queries.TraceCatalogResult, error) {
	stub.catalogRequests = append(stub.catalogRequests, request)
	return stub.catalogResult, stub.err
}

type sourceCatalogStub struct {
	page      sourceapplication.SourcePage
	principal authorization.Principal
	limit     int
	cursor    string
	calls     int
	err       error
}

func (stub *sourceCatalogStub) ListSources(_ context.Context, principal authorization.Principal, limit int, cursor string) (sourceapplication.SourcePage, error) {
	stub.calls++
	stub.principal, stub.limit, stub.cursor = principal, limit, cursor
	return stub.page, stub.err
}

func TestReadAPIRoutesShareCanonicalFiltersAndPrincipalTerritory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	token := readAPIToken(t, key, []string{}, []string{"public_reader"}, "funding:read", "4207304")
	auditLog := &memoryAudit{}
	item := queries.Amendment{ID: readAmendmentID, OriginSphere: "municipal", BudgetYear: 2025}
	query := &readQueryStub{result: queries.Result{
		Items: []queries.Amendment{item}, Total: 1, AsOf: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
		Metrics:  queries.Metrics{AmendmentCount: 1, Authorized: queries.AmountMetric{Value: readString("100.00"), Currency: "BRL", Completeness: "complete"}},
		Coverage: queries.Coverage{EligibleAllocations: 1, SourceNamespaces: []string{"synthetic"}},
	}, traceResult: queries.AmendmentTrace{Events: []queries.TraceEvent{{ID: "323e4567-e89b-42d3-a456-426614174000", Stage: "paid", Phase: "local", Amount: "25.00"}}},
		seriesResult: queries.SeriesResult{Items: []queries.SeriesPoint{{Dimension: "area", Key: "unknown", Label: "Área não classificada"}}}}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, auditLog, nil, nil, nil, nil, query, nil)

	list := performReadRequest(router, http.MethodGet, "/v1/amendments?origin_sphere=municipal&uf=SC&municipality_ibge=3550308&budget_year=2025&amendment_type=transfer&status=authorized&beneficiary=Prefeitura&object=Hospital&source_id=SOURCE-A&updated_since=2026-01-02T03%3A04%3A05Z&limit=1", token)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"total":1`) {
		t.Fatalf("list status/body = %d %q", list.Code, list.Body.String())
	}
	if len(query.requests) != 1 || query.requests[0].Filters.Municipality != "4207304" ||
		query.requests[0].Filters.OriginSphere != "municipal" || query.requests[0].Filters.UF != "SC" ||
		query.requests[0].Filters.ExerciseFrom != 2025 || query.requests[0].Filters.ExerciseTo != 2025 || query.requests[0].Limit != 1 ||
		query.requests[0].Filters.AmendmentType != "transfer" || query.requests[0].Filters.Status != "authorized" ||
		query.requests[0].Filters.Beneficiary != "prefeitura" || query.requests[0].Filters.Object != "hospital" ||
		query.requests[0].Filters.SourceID != "SOURCE-A" || query.requests[0].Filters.UpdatedSince == nil {
		t.Fatalf("list filters did not apply canonical parsing and principal territory: %#v", query.requests)
	}

	detail := performReadRequest(router, http.MethodGet, "/v1/amendments/"+readAmendmentID, token)
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), `"item"`) ||
		!strings.Contains(detail.Body.String(), `"trace"`) || !strings.Contains(detail.Body.String(), `"stage":"paid"`) ||
		query.requests[1].Filters.AmendmentID != readAmendmentID || query.requests[1].Filters.Municipality != "4207304" ||
		len(query.traceIDs) != 1 || query.traceIDs[0] != readAmendmentID ||
		len(query.traceMunicipalities) != 1 || query.traceMunicipalities[0] != "4207304" {
		t.Fatalf("detail status/body or request filters mismatch: status=%d body=%q request=%#v", detail.Code, detail.Body.String(), query.requests[1])
	}

	summary := performReadRequest(router, http.MethodGet, "/v1/summary?origin_sphere=municipal", token)
	if summary.Code != http.StatusOK || strings.Contains(summary.Body.String(), `"items"`) || !strings.Contains(summary.Body.String(), `"metrics"`) {
		t.Fatalf("summary status/body = %d %q", summary.Code, summary.Body.String())
	}
	if len(query.requests) != 3 || query.requests[2].Filters.Municipality != "4207304" || query.requests[2].Limit != 1 {
		t.Fatalf("summary request does not use canonical scoped query: %#v", query.requests)
	}
	series := performReadRequest(router, http.MethodGet, "/v1/summary/series?origin_sphere=municipal", token)
	if series.Code != http.StatusOK || !strings.Contains(series.Body.String(), `"dimension":"area"`) ||
		len(query.seriesFilters) != 1 || query.seriesFilters[0].Municipality != "4207304" || query.seriesFilters[0].OriginSphere != "municipal" {
		t.Fatalf("series status/body or canonical scoped filters mismatch: status=%d body=%q filters=%#v", series.Code, series.Body.String(), query.seriesFilters)
	}
	if len(auditLog.events) != 4 {
		t.Fatalf("successful read routes wrote %d audit events, want 4", len(auditLog.events))
	}
}

func TestReadAPIRoutesRejectMissingScopeMalformedQueriesAndOutOfScopeDetail(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	publicToken := readAPIToken(t, key, []string{}, []string{"public_reader"}, "funding:read", "")
	tenantToken := readAPIToken(t, key, []string{httpTenantA}, []string{"tenant_reader"}, "tenant:read", "")
	auditLog := &memoryAudit{}
	query := &readQueryStub{result: queries.Result{Total: 0}}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, auditLog, nil, nil, nil, nil, query, nil)

	denied := performReadRequest(router, http.MethodGet, "/v1/amendments", tenantToken)
	if denied.Code != http.StatusForbidden || len(query.requests) != 0 || !strings.Contains(denied.Body.String(), `"details":{}`) {
		t.Fatalf("missing funding scope status=%d query calls=%d", denied.Code, len(query.requests))
	}
	repeated := performReadRequest(router, http.MethodGet, "/v1/amendments?limit=1&limit=2", publicToken)
	if repeated.Code != http.StatusBadRequest || len(query.requests) != 0 {
		t.Fatalf("repeated query parameter status=%d query calls=%d body=%q", repeated.Code, len(query.requests), repeated.Body.String())
	}
	unknown := performReadRequest(router, http.MethodGet, "/v1/summary?private=true", publicToken)
	if unknown.Code != http.StatusBadRequest || len(query.requests) != 0 {
		t.Fatalf("unknown query parameter status=%d query calls=%d body=%q", unknown.Code, len(query.requests), unknown.Body.String())
	}
	badTimestamp := performReadRequest(router, http.MethodGet, "/v1/summary?updated_since=last-week", publicToken)
	if badTimestamp.Code != http.StatusBadRequest || !strings.Contains(badTimestamp.Body.String(), `"details":{}`) || len(query.requests) != 0 {
		t.Fatalf("invalid updated_since status=%d query calls=%d body=%q", badTimestamp.Code, len(query.requests), badTimestamp.Body.String())
	}
	badSeriesFilter := performReadRequest(router, http.MethodGet, "/v1/summary/series?private=true", publicToken)
	if badSeriesFilter.Code != http.StatusBadRequest || len(query.requests) != 0 || len(query.seriesFilters) != 0 {
		t.Fatalf("invalid series filter status=%d search calls=%d series calls=%d", badSeriesFilter.Code, len(query.requests), len(query.seriesFilters))
	}
	notFound := performReadRequest(router, http.MethodGet, "/v1/amendments/"+readAmendmentID, publicToken)
	if notFound.Code != http.StatusNotFound || len(query.requests) != 1 || len(query.traceIDs) != 0 {
		t.Fatalf("out-of-scope detail status=%d query calls=%d", notFound.Code, len(query.requests))
	}
	deniedSeries := performReadRequest(router, http.MethodGet, "/v1/summary/series", tenantToken)
	if deniedSeries.Code != http.StatusForbidden || len(query.seriesFilters) != 0 {
		t.Fatalf("summary series without funding scope status=%d series calls=%d", deniedSeries.Code, len(query.seriesFilters))
	}
	if len(auditLog.events) != 7 || auditLog.events[0].Outcome != "denied" || auditLog.events[1].ReasonCode != "invalid_request" {
		t.Fatalf("denials were not audited consistently: %#v", auditLog.events)
	}
}

func TestTraceCatalogRoutesApplyPrincipalScopeStatusAndPaging(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	token := readAPIToken(t, key, []string{}, []string{"public_reader"}, "funding:read", "4207304")
	auditLog := &memoryAudit{}
	query := &readQueryStub{catalogResult: queries.TraceCatalogResult{
		Kind:       queries.TraceCatalogInstruments,
		Items:      []queries.TraceCatalogItem{{ID: readAmendmentID, RelationID: "223e4567-e89b-42d3-a456-426614174000", Label: "Acordo sintético", Kind: "agreement", AmendmentID: readAmendmentID}},
		NextCursor: "next-catalog-page", AsOf: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
	}}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, auditLog, nil, nil, nil, nil, query, nil)

	response := performReadRequest(router, http.MethodGet, "/v1/catalog/instruments?municipality_ibge=4207305&query=Hospital&status=active&limit=1", token)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"next_cursor":"next-catalog-page"`) || len(query.catalogRequests) != 1 {
		t.Fatalf("catalog response status/body/calls mismatch: status=%d body=%q calls=%d", response.Code, response.Body.String(), len(query.catalogRequests))
	}
	request := query.catalogRequests[0]
	if request.Kind != queries.TraceCatalogInstruments || request.ResourceStatus != "active" || request.Filters.Municipality != "4207304" ||
		request.Filters.Query != "hospital" || request.Limit != 1 {
		t.Fatalf("catalog did not apply normalized filters and principal territory: %#v", request)
	}

	detail := performReadRequest(router, http.MethodGet, "/v1/catalog/instruments/"+readAmendmentID+"?limit=1", token)
	if detail.Code != http.StatusOK || len(query.catalogRequests) != 2 || query.catalogRequests[1].ResourceID != readAmendmentID {
		t.Fatalf("catalog detail route did not pass the requested resource: status=%d calls=%#v body=%q", detail.Code, query.catalogRequests, detail.Body.String())
	}
	invalidStatus := performReadRequest(router, http.MethodGet, "/v1/catalog/authors?status=active", token)
	if invalidStatus.Code != http.StatusOK || len(query.catalogRequests) != 3 || query.catalogRequests[2].ResourceStatus != "active" {
		t.Fatalf("catalog status filter was not passed to the application service: status=%d calls=%#v", invalidStatus.Code, query.catalogRequests)
	}
	unknownKind := performReadRequest(router, http.MethodGet, "/v1/catalog/private", token)
	if unknownKind.Code != http.StatusBadRequest || len(query.catalogRequests) != 3 {
		t.Fatalf("unknown catalog kind was accepted: status=%d calls=%d", unknownKind.Code, len(query.catalogRequests))
	}
}

func TestSourceCatalogRouteRedactsMetadataAndCSVGuardsFormulaCells(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	token := readAPIToken(t, key, []string{}, []string{"public_reader"}, "funding:read", "")
	auditLog := &memoryAudit{}
	query := &readQueryStub{result: queries.Result{Items: []queries.Amendment{{
		ID: readAmendmentID, OriginSphere: "municipal", OriginJurisdiction: "SC", BudgetYear: 2025,
		ObjectOriginal: readString(` =HYPERLINK("https://evil.invalid","click")`),
	}}, Total: 1, NextCursor: "next", AsOf: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
		Coverage: queries.Coverage{EligibleAllocations: 7, SourceNamespaces: []string{"SYNTHETIC"}}}}
	catalog := &sourceCatalogStub{page: sourceapplication.SourcePage{
		Items:      []domainsources.DataSource{{ID: "SYNTHETIC", Name: "Synthetic source", Metadata: json.RawMessage(`{"internal_marker":"internal-marker"}`)}},
		NextCursor: "next", AsOf: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
		Coverage: sourceapplication.SourceCatalogCoverage{SourceCount: 13, VerifiedAdapters: 2, Unverified: 11},
	}}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, auditLog, nil, nil, nil, nil, query, catalog)

	sources := performReadRequest(router, http.MethodGet, "/v1/sources?limit=1", token)
	if sources.Code != http.StatusOK || strings.Contains(sources.Body.String(), "internal-marker") || !strings.Contains(sources.Body.String(), `"coverage":{"source_count":13,"verified_adapters":2,"unverified_adapters":11}`) ||
		catalog.calls != 1 || catalog.limit != 1 || !catalog.principal.HasScope(authorization.ScopeFundingRead) {
		t.Fatalf("source catalog leaked metadata or missed paging: status=%d body=%q catalog=%#v", sources.Code, sources.Body.String(), catalog)
	}

	export := performReadRequest(router, http.MethodGet, "/v1/amendments/export.csv?limit=1&status=%20AUTHORIZED%20&municipality_ibge=%204207304%20", token)
	if export.Code != http.StatusOK || export.Header().Get("Content-Type") != "text/csv; charset=utf-8" || export.Header().Get("X-Next-Cursor") != "next" {
		t.Fatalf("CSV status/headers mismatch: status=%d headers=%v body=%q", export.Code, export.Header(), export.Body.String())
	}
	if !strings.HasPrefix(export.Body.String(), "\uFEFF") {
		t.Fatal("CSV export is missing its UTF-8 BOM")
	}
	csvReader := csv.NewReader(strings.NewReader(strings.TrimPrefix(export.Body.String(), "\uFEFF")))
	csvReader.FieldsPerRecord = -1
	rows, err := csvReader.ReadAll()
	if err != nil || len(rows) != 3 || rows[0][0] != "# recursus_metadata" || !strings.HasPrefix(rows[2][7], "'") || !strings.HasPrefix(strings.TrimLeft(rows[2][7][1:], " \t\r\n"), "=") {
		t.Fatalf("CSV formula cell was not escaped: rows=%#v err=%v", rows, err)
	}
	var metadata struct {
		SchemaVersion string           `json:"schema_version"`
		AsOf          time.Time        `json:"as_of"`
		Currency      string           `json:"currency"`
		Filters       queries.Filters  `json:"filters"`
		Coverage      queries.Coverage `json:"coverage"`
	}
	if err := json.Unmarshal([]byte(rows[0][1]), &metadata); err != nil || metadata.SchemaVersion != "1" || metadata.AsOf.IsZero() ||
		metadata.Currency != "BRL" || metadata.Filters.Status != "authorized" || metadata.Filters.Municipality != "4207304" ||
		metadata.Coverage.EligibleAllocations != 7 || len(metadata.Coverage.SourceNamespaces) != 1 || rows[1][0] != "id" {
		t.Fatalf("CSV metadata missing cutoff, currency, effective filters, or coverage: %#v err=%v rows=%#v", metadata, err, rows)
	}
	if strings.Contains(export.Body.String(), "raw_artifact") || strings.Contains(export.Body.String(), "storage_key") || strings.Contains(export.Body.String(), "credential_ref") {
		t.Fatalf("CSV exposed non-canonical/internal fields: %q", export.Body.String())
	}
}

func TestReadAPIOpenAPISchemaMatchesImplementedRoutesAndSafeSourceFields(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "planning", "recursos", "contracts", "openapi.v1.json")
	loader := openapi3.NewLoader()
	openAPIDocument, err := loader.LoadFromFile(path)
	if err != nil {
		t.Fatalf("OpenAPI 3.1 document failed to parse: %v", err)
	}
	if err := openAPIDocument.Validate(context.Background()); err != nil {
		t.Fatalf("OpenAPI 3.1 validation failed: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatalf("OpenAPI is not valid JSON: %v", err)
	}
	if document["openapi"] != "3.1.0" {
		t.Fatalf("OpenAPI version = %v", document["openapi"])
	}
	paths, ok := document["paths"].(map[string]any)
	if !ok {
		t.Fatalf("OpenAPI paths have type %T", document["paths"])
	}
	for _, path := range []string{"/v1/amendments", "/v1/amendments/{amendmentID}", "/v1/summary", "/v1/summary/series", "/v1/sources", "/v1/amendments/export.csv"} {
		operations, exists := paths[path].(map[string]any)
		if !exists {
			t.Fatalf("OpenAPI is missing route %s", path)
		}
		get, exists := operations["get"].(map[string]any)
		if !exists {
			t.Fatalf("OpenAPI route %s is missing GET", path)
		}
		responses, exists := get["responses"].(map[string]any)
		if !exists || responses["200"] == nil || responses["400"] == nil || responses["401"] == nil || responses["403"] == nil || responses["500"] == nil {
			t.Fatalf("OpenAPI route %s lacks response/error schema coverage", path)
		}
		if !strings.Contains(get["description"].(string)+get["summary"].(string), "funding:read") {
			t.Fatalf("OpenAPI route %s does not document funding:read", path)
		}
	}
	components := document["components"].(map[string]any)
	contractResponses := components["responses"].(map[string]any)
	internalError := contractResponses["InternalError"].(map[string]any)
	internalContent := internalError["content"].(map[string]any)
	internalJSON := internalContent["application/json"].(map[string]any)
	internalSchema := internalJSON["schema"].(map[string]any)
	if internalSchema["$ref"] != "#/components/schemas/APIError" {
		t.Fatalf("OpenAPI 500 response is not linked to APIError: %#v", internalSchema)
	}
	parameters := components["parameters"].(map[string]any)
	for _, name := range []string{"amendmentType", "status", "beneficiary", "object", "sourceID", "updatedSince"} {
		if parameters[name] == nil {
			t.Fatalf("OpenAPI is missing the %s query filter", name)
		}
	}
	schemas := components["schemas"].(map[string]any)
	errorSchema := schemas["APIError"].(map[string]any)
	errorRequired := fmt.Sprint(errorSchema["required"])
	if !strings.Contains(errorRequired, "details") {
		t.Fatalf("OpenAPI error schema is missing details: %s", errorRequired)
	}
	sourceList := schemas["SourceList"].(map[string]any)
	sourceListProps := sourceList["properties"].(map[string]any)
	if sourceListProps["coverage"] == nil {
		t.Fatal("OpenAPI source list is missing catalog coverage")
	}
	source := schemas["Source"].(map[string]any)
	sourceProps := source["properties"].(map[string]any)
	if sourceProps["metadata"] != nil || sourceProps["auth_ref"] != nil || sourceProps["storage_key"] != nil {
		t.Fatal("OpenAPI exposes internal source metadata")
	}
	seriesPoint := schemas["SummarySeriesPoint"].(map[string]any)
	seriesPointProps := seriesPoint["properties"].(map[string]any)
	if seriesPointProps["dimension"] == nil || seriesPointProps["authorized"] == nil || seriesPointProps["destined"] == nil {
		t.Fatal("OpenAPI summary series is missing dimensions or canonical amounts")
	}
}

func readAPIToken(t *testing.T, key *rsa.PrivateKey, tenantIDs, roles []string, scope, municipality string) string {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	claims := map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "reader", "actor_type": "user",
		"tenant_ids": tenantIDs, "roles": roles, "scope": scope, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	}
	if municipality != "" {
		claims["municipality_ibge"] = municipality
	}
	return httpSignedToken(t, key, claims)
}

func performReadRequest(router http.Handler, method, path, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func readString(value string) *string { return &value }
