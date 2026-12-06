package read_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/queries"
	sourceapplication "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/transport/httpapi"
	mcpread "github.com/A1b3rt0M3rcad0/recursus/internal/transport/mcp/read"
	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	testToken     = "mcp-test-token"
	testAmendment = "123e4567-e89b-42d3-a456-426614174000"
	testMunicipal = "4207304"
	fakeMunicipal = "3550308"
)

type verifierStub struct {
	mu        sync.Mutex
	principal authorization.Principal
	err       error
	calls     int
}

func (stub *verifierStub) Verify(_ context.Context, token string) (authorization.Principal, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.calls++
	if token != testToken {
		return authorization.Principal{}, errors.New("invalid token")
	}
	return stub.principal, stub.err
}

type queryStub struct {
	mu       sync.Mutex
	requests []queries.Request
	result   queries.Result
	err      error
}

func (stub *queryStub) Search(_ context.Context, request queries.Request) (queries.Result, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.requests = append(stub.requests, request)
	return stub.result, stub.err
}

func (stub *queryStub) Series(_ context.Context, _ queries.Filters) (queries.SeriesResult, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	return queries.SeriesResult{Items: []queries.SeriesPoint{}}, stub.err
}

func (stub *queryStub) Trace(_ context.Context, _, _ string) (queries.AmendmentTrace, error) {
	return queries.AmendmentTrace{
		Authors: []queries.TraceAuthor{}, Instruments: []queries.TraceInstrument{}, Transfers: []queries.TraceTransfer{}, Events: []queries.TraceEvent{},
		Documents: []queries.TraceDocument{}, History: []queries.TraceRevision{}, Sources: []queries.TraceSource{},
	}, stub.err
}

func (stub *queryStub) TraceCatalog(_ context.Context, request queries.TraceCatalogRequest) (queries.TraceCatalogResult, error) {
	return queries.TraceCatalogResult{Kind: request.Kind, Items: []queries.TraceCatalogItem{}, AsOf: time.Time{}}, stub.err
}

type sourceCatalogStub struct {
	mu        sync.Mutex
	page      sourceapplication.SourcePage
	principal authorization.Principal
	limit     int
	cursor    string
	calls     int
	err       error
}

func (stub *sourceCatalogStub) ListSources(_ context.Context, principal authorization.Principal, limit int, cursor string) (sourceapplication.SourcePage, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.principal, stub.limit, stub.cursor, stub.calls = principal, limit, cursor, stub.calls+1
	page := stub.page
	page.Items = append([]domainsources.DataSource(nil), page.Items...)
	return page, stub.err
}

type auditStub struct {
	mu     sync.Mutex
	events []audit.Event
	err    error
}

func (stub *auditStub) Record(_ context.Context, event audit.Event) error {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.events = append(stub.events, event)
	return stub.err
}

type bearerRoundTripper struct {
	base  http.RoundTripper
	token string
}

func (transport bearerRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	copy := request.Clone(request.Context())
	copy.Header = request.Header.Clone()
	copy.Header.Set("Authorization", "Bearer "+transport.token)
	return transport.base.RoundTrip(copy)
}

func TestMCPReadToolsMatchRESTResponsesAndTerritory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 6, 12, 30, 0, 0, time.UTC)
	principal := authorization.Principal{
		Subject: "read-user", ActorType: authorization.ActorUser, Roles: []authorization.Role{authorization.RolePublicReader},
		Scopes: []string{authorization.ScopeFundingRead}, MunicipalityIBGE: testMunicipal,
	}
	verifier := &verifierStub{principal: principal}
	auditLog := &auditStub{}
	item := queries.Amendment{ID: testAmendment, OriginSphere: "municipal", OriginJurisdiction: "SC", BudgetYear: 2025,
		Status: "authorized", Authors: []queries.Author{}, Allocations: []queries.Allocation{}}
	result := queries.Result{
		Items: []queries.Amendment{item}, Total: 1, NextCursor: "next-page", AsOf: now,
		Metrics: queries.Metrics{AmendmentCount: 1, Authorized: queries.AmountMetric{
			Value: stringPointer("100.00"), Currency: "BRL", Completeness: "complete", KnownRecords: 1, EligibleRecords: 1,
		}}, Coverage: queries.Coverage{EligibleAllocations: 1, SourceNamespaces: []string{"synthetic"}},
	}
	query := &queryStub{result: result}
	sources := &sourceCatalogStub{page: sourceapplication.SourcePage{
		Items: []domainsources.DataSource{{ID: "SOURCE-A", Name: "Fonte sintética", Scope: "municipal", DiscoveryStatus: "verified",
			OfficialURL: "https://example.gov.br/data", ProposedMethod: "api", License: "CC0", AdapterVerified: true,
			Metadata: json.RawMessage(`{"operational_secret":"hidden"}`), CreatedAt: now}},
		NextCursor: "source-next", AsOf: now,
		Coverage: sourceapplication.SourceCatalogCoverage{SourceCount: 1, VerifiedAdapters: 1},
	}}
	router := httpapi.NewSecureRouterWithReadAPI(nil, verifier, nil, auditLog, nil, nil, nil, nil, query, sources)
	router.Any("/mcp", gin.WrapH(mcpread.NewHandler(verifier, query, sources, auditLog)))
	server := httptest.NewServer(router)
	defer server.Close()

	client, session := connectMCP(t, server.URL+"/mcp", testToken)
	defer session.Close()
	if got := session.InitializeResult().ProtocolVersion; got != mcpread.ProtocolVersion {
		t.Fatalf("negotiated protocol = %q, want %q", got, mcpread.ProtocolVersion)
	}
	tools, err := session.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list MCP tools: %v", err)
	}
	wantTools := []string{"get_amendment", "get_municipality_summary", "list_data_sources", "search_amendments"}
	gotTools := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		gotTools = append(gotTools, tool.Name)
		inputSchema, ok := tool.InputSchema.(map[string]any)
		if !ok || inputSchema["type"] != "object" {
			t.Fatalf("tool %q has no object input schema: %#v", tool.Name, tool.InputSchema)
		}
		outputSchema, ok := tool.OutputSchema.(map[string]any)
		if !ok || outputSchema["type"] != "object" {
			t.Fatalf("tool %q has no object output schema: %#v", tool.Name, tool.OutputSchema)
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
			t.Fatalf("tool %q is missing read-only annotations: %#v", tool.Name, tool.Annotations)
		}
	}
	if !reflect.DeepEqual(gotTools, wantTools) {
		t.Fatalf("tools/list = %#v, want %#v", gotTools, wantTools)
	}

	searchArgs := map[string]any{"municipality_ibge": fakeMunicipal, "budget_year": 2025, "origin_sphere": "municipal", "limit": 1}
	mcpSearch := callMCPTool(t, session, "search_amendments", searchArgs)
	var mcpSearchOutput queries.Result
	decodeStructured(t, mcpSearch, &mcpSearchOutput)
	restSearch := getREST(t, client, server.URL+"/v1/amendments?municipality_ibge="+fakeMunicipal+"&budget_year=2025&origin_sphere=municipal&limit=1")
	var restSearchOutput queries.Result
	if err := json.Unmarshal(restSearch, &restSearchOutput); err != nil {
		t.Fatalf("decode REST search: %v", err)
	}
	assertJSONEqual(t, mcpSearchOutput, restSearchOutput, "search")

	summaryArgs := map[string]any{"municipality_ibge": fakeMunicipal, "budget_year": 2025, "origin_sphere": "municipal"}
	mcpSummary := callMCPTool(t, session, "get_municipality_summary", summaryArgs)
	var mcpSummaryOutput mcpread.SummaryOutput
	decodeStructured(t, mcpSummary, &mcpSummaryOutput)
	restSummary := getREST(t, client, server.URL+"/v1/summary?municipality_ibge="+fakeMunicipal+"&budget_year=2025&origin_sphere=municipal")
	var restSummaryOutput mcpread.SummaryOutput
	if err := json.Unmarshal(restSummary, &restSummaryOutput); err != nil {
		t.Fatalf("decode REST summary: %v", err)
	}
	assertJSONEqual(t, mcpSummaryOutput, restSummaryOutput, "summary")

	mcpDetail := callMCPTool(t, session, "get_amendment", map[string]any{"id": testAmendment})
	var mcpDetailOutput mcpread.DetailOutput
	decodeStructured(t, mcpDetail, &mcpDetailOutput)
	restDetail := getREST(t, client, server.URL+"/v1/amendments/"+testAmendment)
	var restDetailOutput mcpread.DetailOutput
	if err := json.Unmarshal(restDetail, &restDetailOutput); err != nil {
		t.Fatalf("decode REST detail: %v", err)
	}
	assertJSONEqual(t, mcpDetailOutput, restDetailOutput, "detail")

	mcpSources := callMCPTool(t, session, "list_data_sources", map[string]any{"limit": 1})
	var mcpSourceOutput mcpread.SourceOutput
	decodeStructured(t, mcpSources, &mcpSourceOutput)
	restSources := getREST(t, client, server.URL+"/v1/sources?limit=1")
	var restSourceOutput mcpread.SourceOutput
	if err := json.Unmarshal(restSources, &restSourceOutput); err != nil {
		t.Fatalf("decode REST sources: %v", err)
	}
	assertJSONEqual(t, mcpSourceOutput, restSourceOutput, "sources")
	if len(mcpSourceOutput.Items) != 1 || mcpSourceOutput.Items[0].ID != "SOURCE-A" {
		t.Fatalf("unexpected public source output: %#v", mcpSourceOutput.Items)
	}
	sourceJSON, err := json.Marshal(mcpSources.StructuredContent)
	if err != nil || strings.Contains(string(sourceJSON), "operational_secret") {
		t.Fatalf("MCP source output leaked metadata: %s (error %v)", sourceJSON, err)
	}

	query.mu.Lock()
	if len(query.requests) != 6 {
		query.mu.Unlock()
		t.Fatalf("canonical query service saw %d calls, want six REST/MCP reads", len(query.requests))
	}
	for _, request := range query.requests {
		if request.Filters.Municipality != testMunicipal {
			query.mu.Unlock()
			t.Fatalf("client municipality escaped principal territory: %#v", request.Filters)
		}
	}
	if query.requests[1].Filters.ExerciseFrom != 2025 || query.requests[1].Filters.ExerciseTo != 2025 || query.requests[1].Limit != 1 {
		query.mu.Unlock()
		t.Fatalf("MCP search did not match REST filter mapping: %#v", query.requests[1])
	}
	query.mu.Unlock()
	sources.mu.Lock()
	if sources.calls != 2 || sources.limit != 1 || sources.principal.Subject != principal.Subject || sources.cursor != "" {
		sources.mu.Unlock()
		t.Fatalf("source catalog calls do not match authenticated REST/MCP request: %#v", sources)
	}
	sources.mu.Unlock()

	auditLog.mu.Lock()
	var mcpAudits int
	for _, event := range auditLog.events {
		if event.Transport == "mcp" && event.Outcome == audit.OutcomeAllowed && event.Action == "mcp.tool.call" {
			mcpAudits++
			if event.RequestID == "" || event.ActorSubject != principal.Subject || event.ResourceType != "mcp_tool" {
				auditLog.mu.Unlock()
				t.Fatalf("MCP audit event is missing request or actor data: %#v", event)
			}
		}
	}
	auditLog.mu.Unlock()
	if mcpAudits != 4 {
		t.Fatalf("got %d successful MCP tool audit events, want four", mcpAudits)
	}
	verifier.mu.Lock()
	defer verifier.mu.Unlock()
	if verifier.calls < 8 {
		t.Fatalf("verifier ran %d times for MCP requests; token must be revalidated per request", verifier.calls)
	}
}

func TestMCPReadEndpointRejectsMissingScopeAndUnknownInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	principal := authorization.Principal{
		Subject: "read-user", ActorType: authorization.ActorUser, Roles: []authorization.Role{authorization.RolePublicReader},
		Scopes: []string{"source:read"},
	}
	verifier := &verifierStub{principal: principal}
	auditLog := &auditStub{}
	query := &queryStub{result: queries.Result{Total: 1}}
	sources := &sourceCatalogStub{}
	router := gin.New()
	router.Any("/mcp", gin.WrapH(mcpread.NewHandler(verifier, query, sources, auditLog)))
	server := httptest.NewServer(router)
	defer server.Close()

	request, err := http.NewRequest(http.MethodGet, server.URL+"/mcp", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var authError struct {
		Code      string         `json:"code"`
		RequestID string         `json:"request_id"`
		Details   map[string]any `json:"details"`
	}
	if err := json.NewDecoder(response.Body).Decode(&authError); err != nil {
		response.Body.Close()
		t.Fatalf("decode missing-token response: %v", err)
	}
	requestID := response.Header.Get("X-Request-ID")
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized || authError.Code != "unauthorized" || authError.RequestID == "" ||
		authError.RequestID != requestID || authError.Details == nil {
		t.Fatalf("request without bearer token response = status %d, %#v, want audited 401", response.StatusCode, authError)
	}

	request, err = http.NewRequest(http.MethodGet, server.URL+"/mcp", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+testToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var scopeError struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(response.Body).Decode(&scopeError); err != nil {
		response.Body.Close()
		t.Fatalf("decode scope-denied response: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden || scopeError.Code != "forbidden" {
		t.Fatalf("request with unrelated source:read scope = status %d, %#v, want 403", response.StatusCode, scopeError)
	}

	verifier.mu.Lock()
	verifier.principal.Scopes = []string{authorization.ScopeFundingRead}
	verifier.mu.Unlock()
	_, session := connectMCP(t, server.URL+"/mcp", testToken)
	defer session.Close()
	tools, err := session.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil || len(tools.Tools) != 4 {
		t.Fatalf("authorized tools/list returned %d tools, error %v", len(tools.Tools), err)
	}
	result := callMCPTool(t, session, "search_amendments", map[string]any{"official_code": "unsupported"})
	if !result.IsError {
		t.Fatal("unknown input property was accepted by the MCP schema")
	}
	result = callMCPTool(t, session, "search_amendments", map[string]any{"limit": 101})
	if !result.IsError {
		t.Fatal("page size above the contract maximum was accepted")
	}
	query.mu.Lock()
	defer query.mu.Unlock()
	if len(query.requests) != 0 {
		t.Fatalf("query service ran for invalid input: %#v", query.requests)
	}
	auditLog.mu.Lock()
	var invalidCallAudits int
	for _, event := range auditLog.events {
		if event.Action == "mcp.tool.call" && event.ResourceID == "search_amendments" && event.Outcome == audit.OutcomeError {
			invalidCallAudits++
			if event.RequestID == "" || event.ReasonCode != "tool_failed" {
				auditLog.mu.Unlock()
				t.Fatalf("invalid MCP tool call audit is incomplete: %#v", event)
			}
		}
	}
	auditLog.mu.Unlock()
	if invalidCallAudits != 2 {
		t.Fatalf("got %d invalid MCP tool call audit events, want two", invalidCallAudits)
	}
}

func connectMCP(t *testing.T, endpoint, token string) (*http.Client, *mcp.ClientSession) {
	t.Helper()
	client := &http.Client{Transport: bearerRoundTripper{base: http.DefaultTransport, token: token}}
	transport := &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "recursos-test-client", Version: "1.0.0"}, nil).Connect(ctx, transport,
		&mcp.ClientSessionOptions{ProtocolVersion: mcpread.ProtocolVersion})
	if err != nil {
		t.Fatalf("connect MCP client: %v", err)
	}
	return client, session
}

func callMCPTool(t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("call MCP tool %s: %v", name, err)
	}
	return result
}

func decodeStructured(t *testing.T, result *mcp.CallToolResult, target any) {
	t.Helper()
	if result.IsError {
		t.Fatalf("MCP tool returned an error: %#v", result.Content)
	}
	structured, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured MCP content: %v", err)
	}
	if err := json.Unmarshal(structured, target); err != nil {
		t.Fatalf("decode structured MCP content: %v (%s)", err, structured)
	}
	if len(result.Content) == 0 {
		t.Fatal("MCP result omitted JSON text fallback")
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("MCP fallback content has type %T, want text", result.Content[0])
	}
	var fallback, structuredValue any
	if err := json.Unmarshal([]byte(text.Text), &fallback); err != nil {
		t.Fatalf("decode MCP text fallback: %v (%s)", err, text.Text)
	}
	if err := json.Unmarshal(structured, &structuredValue); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fallback, structuredValue) {
		t.Fatalf("MCP fallback differs from structured content: %#v != %#v", fallback, structuredValue)
	}
}

func getREST(t *testing.T, client *http.Client, endpoint string) []byte {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+testToken)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("REST request status = %d", response.StatusCode)
	}
	var body json.RawMessage
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode REST response: %v", err)
	}
	return body
}

func assertJSONEqual(t *testing.T, got, want any, name string) {
	t.Helper()
	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal MCP %s output: %v", name, err)
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal REST %s output: %v", name, err)
	}
	var gotValue, wantValue any
	if err := json.Unmarshal(gotJSON, &gotValue); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(wantJSON, &wantValue); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Fatalf("%s response differs: MCP=%s REST=%s", name, gotJSON, wantJSON)
	}
}

func stringPointer(value string) *string { return &value }
