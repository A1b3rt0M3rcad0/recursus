package httpapi

import (
	"context"
	"crypto/rsa"
	"encoding/csv"
	"encoding/json"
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
	"github.com/gin-gonic/gin"
)

const readAmendmentID = "123e4567-e89b-42d3-a456-426614174000"

type readQueryStub struct {
	requests []queries.Request
	result   queries.Result
	err      error
}

func (stub *readQueryStub) Search(_ context.Context, request queries.Request) (queries.Result, error) {
	stub.requests = append(stub.requests, request)
	return stub.result, stub.err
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
	}}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, auditLog, nil, nil, nil, nil, query, nil)

	list := performReadRequest(router, http.MethodGet, "/v1/amendments?origin_sphere=municipal&uf=SC&municipality_ibge=3550308&budget_year=2025&limit=1", token)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"total":1`) {
		t.Fatalf("list status/body = %d %q", list.Code, list.Body.String())
	}
	if len(query.requests) != 1 || query.requests[0].Filters.Municipality != "4207304" ||
		query.requests[0].Filters.OriginSphere != "municipal" || query.requests[0].Filters.UF != "SC" ||
		query.requests[0].Filters.ExerciseFrom != 2025 || query.requests[0].Filters.ExerciseTo != 2025 || query.requests[0].Limit != 1 {
		t.Fatalf("list filters did not apply canonical parsing and principal territory: %#v", query.requests)
	}

	detail := performReadRequest(router, http.MethodGet, "/v1/amendments/"+readAmendmentID, token)
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), `"item"`) ||
		query.requests[1].Filters.AmendmentID != readAmendmentID || query.requests[1].Filters.Municipality != "4207304" {
		t.Fatalf("detail status/body or request filters mismatch: status=%d body=%q request=%#v", detail.Code, detail.Body.String(), query.requests[1])
	}

	summary := performReadRequest(router, http.MethodGet, "/v1/summary?origin_sphere=municipal", token)
	if summary.Code != http.StatusOK || strings.Contains(summary.Body.String(), `"items"`) || !strings.Contains(summary.Body.String(), `"metrics"`) {
		t.Fatalf("summary status/body = %d %q", summary.Code, summary.Body.String())
	}
	if len(query.requests) != 3 || query.requests[2].Filters.Municipality != "4207304" || query.requests[2].Limit != 1 {
		t.Fatalf("summary request does not use canonical scoped query: %#v", query.requests)
	}
	if len(auditLog.events) != 3 {
		t.Fatalf("successful read routes wrote %d audit events, want 3", len(auditLog.events))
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
	if denied.Code != http.StatusForbidden || len(query.requests) != 0 {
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
	notFound := performReadRequest(router, http.MethodGet, "/v1/amendments/"+readAmendmentID, publicToken)
	if notFound.Code != http.StatusNotFound || len(query.requests) != 1 {
		t.Fatalf("out-of-scope detail status=%d query calls=%d", notFound.Code, len(query.requests))
	}
	if len(auditLog.events) != 4 || auditLog.events[0].Outcome != "denied" || auditLog.events[1].ReasonCode != "invalid_request" {
		t.Fatalf("denials were not audited consistently: %#v", auditLog.events)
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
	}}, Total: 1, NextCursor: "next"}}
	catalog := &sourceCatalogStub{page: sourceapplication.SourcePage{
		Items:      []domainsources.DataSource{{ID: "SYNTHETIC", Name: "Synthetic source", Metadata: json.RawMessage(`{"internal_marker":"internal-marker"}`)}},
		NextCursor: "next", AsOf: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
	}}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, auditLog, nil, nil, nil, nil, query, catalog)

	sources := performReadRequest(router, http.MethodGet, "/v1/sources?limit=1", token)
	if sources.Code != http.StatusOK || strings.Contains(sources.Body.String(), "internal-marker") ||
		catalog.calls != 1 || catalog.limit != 1 || !catalog.principal.HasScope(authorization.ScopeFundingRead) {
		t.Fatalf("source catalog leaked metadata or missed paging: status=%d body=%q catalog=%#v", sources.Code, sources.Body.String(), catalog)
	}

	export := performReadRequest(router, http.MethodGet, "/v1/amendments/export.csv?limit=1", token)
	if export.Code != http.StatusOK || export.Header().Get("Content-Type") != "text/csv; charset=utf-8" || export.Header().Get("X-Next-Cursor") != "next" {
		t.Fatalf("CSV status/headers mismatch: status=%d headers=%v body=%q", export.Code, export.Header(), export.Body.String())
	}
	rows, err := csv.NewReader(strings.NewReader(export.Body.String())).ReadAll()
	if err != nil || len(rows) != 2 || !strings.HasPrefix(rows[1][7], "'") || !strings.HasPrefix(strings.TrimLeft(rows[1][7][1:], " \t\r\n"), "=") {
		t.Fatalf("CSV formula cell was not escaped: rows=%#v err=%v", rows, err)
	}
	if strings.Contains(export.Body.String(), "raw_artifact") || strings.Contains(export.Body.String(), "storage_key") || strings.Contains(export.Body.String(), "credential_ref") {
		t.Fatalf("CSV exposed non-canonical/internal fields: %q", export.Body.String())
	}
}

func TestReadAPIOpenAPISchemaMatchesImplementedRoutesAndSafeSourceFields(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "planning", "recursos", "contracts", "openapi.v1.json")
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
	for _, path := range []string{"/v1/amendments", "/v1/amendments/{amendmentID}", "/v1/summary", "/v1/sources", "/v1/amendments/export.csv"} {
		operations, exists := paths[path].(map[string]any)
		if !exists {
			t.Fatalf("OpenAPI is missing route %s", path)
		}
		get, exists := operations["get"].(map[string]any)
		if !exists {
			t.Fatalf("OpenAPI route %s is missing GET", path)
		}
		responses, exists := get["responses"].(map[string]any)
		if !exists || responses["200"] == nil || responses["400"] == nil || responses["401"] == nil || responses["403"] == nil {
			t.Fatalf("OpenAPI route %s lacks response/error schema coverage", path)
		}
		if !strings.Contains(get["description"].(string)+get["summary"].(string), "funding:read") {
			t.Fatalf("OpenAPI route %s does not document funding:read", path)
		}
	}
	components := document["components"].(map[string]any)
	schemas := components["schemas"].(map[string]any)
	source := schemas["Source"].(map[string]any)
	sourceProps := source["properties"].(map[string]any)
	if sourceProps["metadata"] != nil || sourceProps["auth_ref"] != nil || sourceProps["storage_key"] != nil {
		t.Fatal("OpenAPI exposes internal source metadata")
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
