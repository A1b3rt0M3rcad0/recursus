package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	sourceapplication "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	reconciliation "github.com/A1b3rt0M3rcad0/recursus/internal/domain/reconciliation"
	syncjobs "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
	mcpread "github.com/A1b3rt0M3rcad0/recursus/internal/transport/mcp/read"
	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	mcpWriteTenant     = "11111111-1111-4111-8111-111111111111"
	mcpWriteRecID      = "33333333-3333-4333-8333-333333333333"
	mcpWriteEvidenceID = "44444444-4444-4444-8444-444444444444"
	mcpWriteLinkID     = "55555555-5555-4555-8555-555555555555"
	mcpWriteObsID      = "66666666-6666-4666-8666-666666666666"
	mcpWriteBeforeHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	mcpWriteAfterHash  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func mcpWriteTestIdempotencyKey(purpose string) string {
	return "mcp-test-idempotency-000000-" + purpose
}

func TestMCPCommandToolsRequireHumanApprovalAndOnlyRecordExternalResults(t *testing.T) {
	gin.SetMode(gin.TestMode)
	analyst := authorization.Principal{
		Subject: "agent-analyst", ActorType: authorization.ActorServiceAccount, TenantIDs: []string{mcpWriteTenant},
		Roles:  []authorization.Role{authorization.RoleAnalyst},
		Scopes: []string{authorization.ScopeReconciliationPropose, authorization.ScopeReconciliationApply},
	}
	approver := authorization.Principal{
		Subject: "human-approver", ActorType: authorization.ActorUser, TenantIDs: []string{mcpWriteTenant},
		Roles: []authorization.Role{authorization.RoleApprover}, Scopes: []string{authorization.ScopeReconciliationApprove},
	}
	readOnly := authorization.Principal{
		Subject: "read-only-user", ActorType: authorization.ActorUser, TenantIDs: []string{mcpWriteTenant},
		Roles: []authorization.Role{authorization.RoleAnalyst}, Scopes: []string{authorization.ScopeFundingRead},
	}
	platformAdmin := authorization.Principal{
		Subject: "platform-admin", ActorType: authorization.ActorUser, TenantIDs: []string{mcpWriteTenant},
		Roles:  []authorization.Role{authorization.RolePlatformAdmin},
		Scopes: []string{authorization.ScopeReconciliationPropose, authorization.ScopeReconciliationApply, authorization.ScopeSourceSync},
	}
	sourceOperator := authorization.Principal{
		Subject: "sync-operator", ActorType: authorization.ActorServiceAccount, TenantIDs: []string{mcpWriteTenant},
		Roles: []authorization.Role{authorization.RoleSourceOperator}, Scopes: []string{authorization.ScopeSourceSync},
	}
	verifier := &mcpWriteVerifier{principals: map[string]authorization.Principal{
		"agent-token": analyst, "approver-token": approver, "platform-admin-token": platformAdmin,
		"read-only-token": readOnly, "sync-token": sourceOperator,
	}}
	auditLog := &mcpWriteAuditSink{}
	reconciliationService := &mcpWriteReconciliationStub{}
	syncRuns := &mcpWriteSyncStub{}
	sourceCatalog := &mcpWriteSourceCatalogStub{}
	router := gin.New()
	registerReconciliationRoutes(router, verifier, reconciliationService, auditLog)
	router.Any("/mcp", gin.WrapH(mcpread.NewHandlerWithCommands(verifier, nil, sourceCatalog, auditLog, syncRuns, reconciliationService)))
	server := httptest.NewServer(router)
	defer server.Close()

	agentSession := connectMCPWrite(t, server.URL+"/mcp", "agent-token")
	defer agentSession.Close()
	tools, err := agentSession.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools without funding:read: %v", err)
	}
	toolNames := make(map[string]bool, len(tools.Tools))
	toolSchemas := make(map[string]json.RawMessage, len(tools.Tools))
	for _, tool := range tools.Tools {
		toolNames[tool.Name] = true
		toolSchemas[tool.Name], err = json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("marshal input schema for %s: %v", tool.Name, err)
		}
	}
	for _, name := range []string{"sync_source", "create_reconciliation", "add_reconciliation_evidence", "propose_reconciliation", "create_external_link", "record_external_result", "revoke_external_link"} {
		if !toolNames[name] {
			t.Errorf("MCP tool %q is missing", name)
		}
	}
	if toolNames["decide_reconciliation"] {
		t.Fatal("MCP exposes an agent approval tool")
	}
	var createSchema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(toolSchemas["create_reconciliation"], &createSchema); err != nil {
		t.Fatalf("decode create input schema: %v", err)
	}
	if _, hasActor := createSchema.Properties["actor"]; hasActor {
		t.Fatal("MCP create schema accepts a caller-supplied actor")
	}
	unclaimedTenant := callMCPWrite(t, agentSession, "create_reconciliation", map[string]any{
		"tenant_id": "99999999-9999-4999-8999-999999999999", "allocation_id": "22222222-2222-4222-8222-222222222222",
		"external_system": "congres", "external_entity_id": "project-1", "external_snapshot_hash": mcpWriteBeforeHash,
		"rationale": "tentativa fora das claims", "idempotency_key": mcpWriteTestIdempotencyKey("foreign"),
	})
	if !unclaimedTenant.IsError {
		t.Fatal("MCP accepted a tenant outside the signed claims")
	}
	adminSession := connectMCPWrite(t, server.URL+"/mcp", "platform-admin-token")
	defer adminSession.Close()
	adminUnclaimedTenant := callMCPWrite(t, adminSession, "create_reconciliation", map[string]any{
		"tenant_id": "99999999-9999-4999-8999-999999999999", "allocation_id": "22222222-2222-4222-8222-222222222222",
		"external_system": "congres", "external_entity_id": "project-1", "external_snapshot_hash": mcpWriteBeforeHash,
		"rationale": "platform admin fora das claims", "idempotency_key": "reconciliation-admin-foreign-001",
	})
	if !adminUnclaimedTenant.IsError {
		t.Fatal("platform admin selected a tenant outside the signed claims")
	}
	reconciliationService.mu.Lock()
	adminCreateCalls := reconciliationService.createCalls
	reconciliationService.mu.Unlock()
	if adminCreateCalls != 0 {
		t.Fatal("unclaimed platform-admin tenant reached the reconciliation service")
	}

	create := callMCPWrite(t, agentSession, "create_reconciliation", map[string]any{
		"allocation_id": "22222222-2222-4222-8222-222222222222", "external_system": "congres",
		"external_entity_id": "project-1", "external_snapshot_hash": mcpWriteBeforeHash,
		"rationale": "vínculo documental candidato", "idempotency_key": "reconciliation-create-001",
	})
	if create.IsError {
		t.Fatalf("create reconciliation failed: %#v", create.Content)
	}
	createResult := decodeMCPWriteResult(t, create)
	if createResult.ID != mcpWriteRecID || createResult.State != string(reconciliation.StateCandidate) || createResult.RequestID == "" {
		t.Fatalf("create result = %#v", createResult)
	}
	reconciliationService.mu.Lock()
	createdActor, createKey := reconciliationService.createdActor, reconciliationService.createIdempotencyKey
	reconciliationService.mu.Unlock()
	if createdActor != analyst.Subject || createKey != "reconciliation-create-001" {
		t.Fatalf("create identity/key = %q/%q, want authenticated actor and supplied idempotency key", createdActor, createKey)
	}

	for _, test := range []struct {
		key     string
		locator map[string]any
	}{
		{"reconciliation-evidence-unsafe-01", map[string]any{"url": "https://official.example/record?access_token=synthetic"}},
		{"reconciliation-evidence-unsafe-02", map[string]any{"metadata": map[string]any{"chave": "synthetic"}}},
		{"reconciliation-evidence-unsafe-03", map[string]any{"headers": []any{map[string]any{"client_auth": "synthetic"}}}},
		{"reconciliation-evidence-unsafe-04", map[string]any{"url": "https://official.example/record?access_token=synthetic%ZZ"}},
		{"reconciliation-evidence-unsafe-05", map[string]any{"url": "/record%ZZ?access_token=synthetic"}},
		{"reconciliation-evidence-unsafe-06", map[string]any{"url": "http:/record%ZZ"}},
		{"reconciliation-evidence-unsafe-07", map[string]any{"url": "record%ZZ"}},
		{"reconciliation-evidence-unsafe-08", map[string]any{"url": "bad\nvalue"}},
	} {
		unsafeLocator := callMCPWrite(t, agentSession, "add_reconciliation_evidence", map[string]any{
			"id": mcpWriteRecID, "expected_version": 1, "expected_current_snapshot_hash": mcpWriteBeforeHash,
			"idempotency_key": test.key, "external_locator": test.locator,
			"rationale": "não persistir locador com credenciais",
		})
		if !unsafeLocator.IsError {
			t.Fatalf("MCP accepted a credential-bearing locator for key %s", test.key)
		}
	}
	reconciliationService.mu.Lock()
	evidenceCalls := reconciliationService.evidenceCalls
	reconciliationService.mu.Unlock()
	if evidenceCalls != 0 {
		t.Fatal("MCP persisted a credential-bearing external locator")
	}

	evidence := callMCPWrite(t, agentSession, "add_reconciliation_evidence", map[string]any{
		"id": mcpWriteRecID, "expected_version": 1, "expected_current_snapshot_hash": mcpWriteBeforeHash,
		"idempotency_key": mcpWriteTestIdempotencyKey("evidence"), "observation_id": mcpWriteObsID,
		"rationale": "referência observada pelo agente",
	})
	if evidence.IsError {
		t.Fatalf("add evidence failed: %#v", evidence.Content)
	}
	staleProposal := callMCPWrite(t, agentSession, "propose_reconciliation", map[string]any{
		"id": mcpWriteRecID, "expected_version": 1, "idempotency_key": "reconciliation-propose-stale",
		"amount": "100.00", "rationale": "versão obsoleta", "evidence_ids": []string{mcpWriteEvidenceID},
	})
	if !staleProposal.IsError {
		t.Fatal("MCP accepted a proposal against a stale version")
	}
	proposal := callMCPWrite(t, agentSession, "propose_reconciliation", map[string]any{
		"id": mcpWriteRecID, "expected_version": 2, "idempotency_key": mcpWriteTestIdempotencyKey("proposal"),
		"amount": "100.00", "rationale": "proposta sujeita à revisão humana", "evidence_ids": []string{mcpWriteEvidenceID},
	})
	if proposal.IsError || decodeMCPWriteResult(t, proposal).State != string(reconciliation.StateProposed) {
		t.Fatalf("propose result = %#v", proposal.Content)
	}

	prematureLink := callMCPWrite(t, agentSession, "create_external_link", map[string]any{
		"id": mcpWriteRecID, "expected_version": 3, "idempotency_key": "external-link-before-approval",
		"amount": "100.00", "external_snapshot_hash": mcpWriteBeforeHash,
	})
	if !prematureLink.IsError {
		t.Fatal("external link was created before a human decision")
	}

	approvalRequest, err := http.NewRequest(http.MethodPost, server.URL+"/v1/reconciliations/"+mcpWriteRecID+"/decisions",
		strings.NewReader(`{"expected_version":3,"decision":"approve","rationale":"aprovado por pessoa autenticada"}`))
	if err != nil {
		t.Fatal(err)
	}
	approvalRequest.Header.Set("Authorization", "Bearer approver-token")
	approvalRequest.Header.Set("X-Tenant-ID", mcpWriteTenant)
	approvalRequest.Header.Set("Idempotency-Key", "human-approval-0001")
	approvalResponse, err := http.DefaultClient.Do(approvalRequest)
	if err != nil {
		t.Fatalf("human approval REST request: %v", err)
	}
	approvalResponse.Body.Close()
	if approvalResponse.StatusCode != http.StatusOK {
		t.Fatalf("human approval REST status = %d, want 200", approvalResponse.StatusCode)
	}

	link := callMCPWrite(t, agentSession, "create_external_link", map[string]any{
		"id": mcpWriteRecID, "expected_version": 4, "idempotency_key": "external-link-create-001",
		"amount": "100.00", "external_snapshot_hash": mcpWriteBeforeHash,
	})
	if link.IsError || decodeMCPWriteResult(t, link).ID != mcpWriteLinkID {
		t.Fatalf("create link result = %#v", link.Content)
	}
	result := callMCPWrite(t, agentSession, "record_external_result", map[string]any{
		"id": mcpWriteLinkID, "expected_version": 5, "idempotency_key": "external-result-record-001",
		"external_result": "applied", "before_hash": mcpWriteBeforeHash, "after_hash": mcpWriteAfterHash,
		"no_effect_confirmed": false, "rationale": "resultado mock informado pelo consumidor externo",
	})
	if result.IsError || decodeMCPWriteResult(t, result).State != string(reconciliation.LinkExternalAppliedPendingRecord) {
		t.Fatalf("record external result = %#v", result.Content)
	}

	operatorSession := connectMCPWrite(t, server.URL+"/mcp", "sync-token")
	defer operatorSession.Close()
	wrongTenantSync := callMCPWrite(t, operatorSession, "sync_source", map[string]any{
		"source_id": "MUN-01", "dataset_id": "despesas", "tenant_id": "99999999-9999-4999-8999-999999999999",
		"idempotency_key": "sync-wrong-tenant-001",
	})
	if !wrongTenantSync.IsError {
		t.Fatal("sync_source accepted a tenant outside the signed claims")
	}
	invalidIdempotencyKey := callMCPWrite(t, operatorSession, "sync_source", map[string]any{
		"source_id": "MUN-01", "dataset_id": "despesas", "idempotency_key": "short",
	})
	if !invalidIdempotencyKey.IsError {
		t.Fatal("sync_source accepted an invalid idempotency key")
	}
	adminWrongTenantSync := callMCPWrite(t, adminSession, "sync_source", map[string]any{
		"source_id": "MUN-01", "dataset_id": "despesas", "tenant_id": "99999999-9999-4999-8999-999999999999",
		"idempotency_key": "sync-admin-wrong-tenant-001",
	})
	if !adminWrongTenantSync.IsError {
		t.Fatal("platform admin sync selected a tenant outside the signed claims")
	}
	syncResult := callMCPWrite(t, operatorSession, "sync_source", map[string]any{
		"source_id": "MUN-01", "dataset_id": "despesas", "partitions": []string{"municipality:4207304"},
		"idempotency_key": "sync-municipality-0001",
	})
	if syncResult.IsError || decodeMCPWriteResult(t, syncResult).State != string(syncjobs.RunQueued) {
		t.Fatalf("sync result = %#v", syncResult.Content)
	}
	syncRuns.mu.Lock()
	if len(syncRuns.requests) != 1 || syncRuns.requests[0].TenantID != mcpWriteTenant || syncRuns.requests[0].RunKey != "sync-municipality-0001" ||
		len(syncRuns.requests[0].Partitions) != 1 || syncRuns.events[0].ActorSubject != sourceOperator.Subject {
		syncRuns.mu.Unlock()
		t.Fatalf("sync request/audit = %#v / %#v", syncRuns.requests, syncRuns.events)
	}
	syncRuns.mu.Unlock()

	readAttempt := callMCPWrite(t, agentSession, "list_data_sources", map[string]any{})
	if !readAttempt.IsError {
		t.Fatal("agent without funding:read could call a read tool")
	}
	if sourceCatalog.callCount() != 0 {
		t.Fatalf("read service received %d calls from an agent without funding:read", sourceCatalog.callCount())
	}
	readOnlySession := connectMCPWrite(t, server.URL+"/mcp", "read-only-token")
	defer readOnlySession.Close()
	readResult := callMCPWrite(t, readOnlySession, "list_data_sources", map[string]any{})
	if readResult.IsError || sourceCatalog.callCount() != 1 {
		t.Fatal("read-only principal could not use a permitted MCP read tool")
	}
	writeResult := callMCPWrite(t, readOnlySession, "create_reconciliation", map[string]any{
		"allocation_id": "22222222-2222-4222-8222-222222222222", "external_system": "congres",
		"external_entity_id": "project-1", "external_snapshot_hash": mcpWriteBeforeHash,
		"rationale": "read-only token write attempt", "idempotency_key": "reconciliation-readonly-001",
	})
	if !writeResult.IsError {
		t.Fatal("funding:read-only principal could call a write tool")
	}
	reconciliationService.mu.Lock()
	createCalls := reconciliationService.createCalls
	reconciliationService.mu.Unlock()
	if createCalls != 1 {
		t.Fatalf("read-only write reached the application service; create calls = %d", createCalls)
	}

	auditLog.mu.Lock()
	defer auditLog.mu.Unlock()
	var agentToolAudits, humanApprovals, deniedToolAudits int
	for _, event := range auditLog.events {
		if event.Action == "mcp.tool.call" && event.ActorSubject == analyst.Subject {
			agentToolAudits++
			if event.Outcome == audit.OutcomeDenied {
				deniedToolAudits++
			}
			if event.RequestID == "" || event.Transport != "mcp" {
				t.Fatalf("MCP tool audit lacks request/actor metadata: %#v", event)
			}
		}
		if event.Action == "mcp.tool.call" && event.ActorSubject == readOnly.Subject && event.Outcome == audit.OutcomeDenied {
			deniedToolAudits++
		}
		if event.Action == "reconciliation.decide" && event.ActorSubject == approver.Subject && event.Outcome == audit.OutcomeAllowed {
			humanApprovals++
		}
	}
	if agentToolAudits < 6 || humanApprovals != 1 || deniedToolAudits < 2 {
		t.Fatalf("audit totals = agent tool calls %d, human approvals %d, denied tool calls %d", agentToolAudits, humanApprovals, deniedToolAudits)
	}
}

type mcpWriteVerifier struct {
	principals map[string]authorization.Principal
}

func (verifier *mcpWriteVerifier) Verify(_ context.Context, token string) (authorization.Principal, error) {
	principal, ok := verifier.principals[token]
	if !ok {
		return authorization.Principal{}, errors.New("invalid token")
	}
	return principal, nil
}

type mcpWriteAuditSink struct {
	mu     sync.Mutex
	events []audit.Event
}

func (sink *mcpWriteAuditSink) Record(_ context.Context, event audit.Event) error {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	sink.events = append(sink.events, event)
	return nil
}

type mcpWriteSyncStub struct {
	mu       sync.Mutex
	requests []syncjobs.EnqueueRequest
	events   []audit.Event
}

type mcpWriteSourceCatalogStub struct {
	mu    sync.Mutex
	calls int
}

func (stub *mcpWriteSourceCatalogStub) ListSources(context.Context, authorization.Principal, int, string) (sourceapplication.SourcePage, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.calls++
	return sourceapplication.SourcePage{}, nil
}

func (stub *mcpWriteSourceCatalogStub) callCount() int {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	return stub.calls
}

func (stub *mcpWriteSyncStub) EnqueueManualRunAudited(_ context.Context, request syncjobs.EnqueueRequest, event audit.Event) (syncjobs.Run, bool, error) {
	if err := request.Validate(); err != nil {
		return syncjobs.Run{}, false, err
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.requests = append(stub.requests, request)
	stub.events = append(stub.events, event)
	return syncjobs.Run{ID: "77777777-7777-4777-8777-777777777777", Status: syncjobs.RunQueued}, true, nil
}

type mcpWriteReconciliationStub struct {
	mu                   sync.Mutex
	state                string
	version              int64
	evidenceCalls        int
	recID                string
	evidenceID           string
	linkID               string
	snapshotHash         string
	createCalls          int
	createdActor         string
	createIdempotencyKey string
}

func (stub *mcpWriteReconciliationStub) Create(_ context.Context, principal authorization.Principal, tenantID, idempotencyKey string, request reconciliation.CreateRequest) (reconciliation.CommandResult, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.createCalls++
	if err := validateCommand(principal, authorization.ScopeReconciliationPropose, tenantID); err != nil {
		return reconciliation.CommandResult{}, err
	}
	request.TenantID, request.Actor, request.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if request.Validate() != nil || stub.state != "" {
		return reconciliation.CommandResult{}, reconciliation.ErrInvalid
	}
	stub.createdActor, stub.createIdempotencyKey = request.Actor, request.IdempotencyKey
	stub.state, stub.version, stub.recID, stub.snapshotHash = string(reconciliation.StateCandidate), 1, mcpWriteRecID, request.ExternalSnapshotHash
	return reconciliation.CommandResult{ID: stub.recID, Version: stub.version, State: stub.state}, nil
}

func (stub *mcpWriteReconciliationStub) RefreshExternalSnapshot(context.Context, authorization.Principal, string, string, reconciliation.RefreshExternalSnapshotRequest) (reconciliation.CommandResult, error) {
	return reconciliation.CommandResult{}, reconciliation.ErrInvalid
}

func (stub *mcpWriteReconciliationStub) AddEvidence(_ context.Context, principal authorization.Principal, tenantID, idempotencyKey string, request reconciliation.AddEvidenceRequest) (reconciliation.CommandResult, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.evidenceCalls++
	if err := validateCommand(principal, authorization.ScopeReconciliationPropose, tenantID); err != nil {
		return reconciliation.CommandResult{}, err
	}
	request.TenantID, request.Actor, request.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if request.Validate() != nil || request.ExpectedVersion != stub.version || request.ExpectedCurrentSnapshotHash != stub.snapshotHash {
		return reconciliation.CommandResult{}, reconciliation.ErrStale
	}
	stub.version++
	stub.evidenceID, stub.state = mcpWriteEvidenceID, string(reconciliation.StateInvestigating)
	return reconciliation.CommandResult{ID: stub.recID, Version: stub.version, State: stub.state}, nil
}

func (stub *mcpWriteReconciliationStub) Propose(_ context.Context, principal authorization.Principal, tenantID, idempotencyKey string, request reconciliation.ProposeRequest) (reconciliation.CommandResult, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if err := validateCommand(principal, authorization.ScopeReconciliationPropose, tenantID); err != nil {
		return reconciliation.CommandResult{}, err
	}
	request.TenantID, request.Actor, request.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if request.Validate() != nil || request.ExpectedVersion != stub.version || len(request.EvidenceIDs) != 1 || request.EvidenceIDs[0] != stub.evidenceID {
		return reconciliation.CommandResult{}, reconciliation.ErrStale
	}
	stub.version++
	stub.state = string(reconciliation.StateProposed)
	return reconciliation.CommandResult{ID: stub.recID, Version: stub.version, State: stub.state}, nil
}

func (stub *mcpWriteReconciliationStub) Decide(_ context.Context, principal authorization.Principal, tenantID, idempotencyKey string, request reconciliation.DecideRequest) (reconciliation.CommandResult, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if err := validateCommand(principal, authorization.ScopeReconciliationApprove, tenantID); err != nil {
		return reconciliation.CommandResult{}, err
	}
	request.TenantID, request.Actor, request.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if request.Validate() != nil || request.ExpectedVersion != stub.version || stub.state != string(reconciliation.StateProposed) {
		return reconciliation.CommandResult{}, reconciliation.ErrStale
	}
	if request.Decision != "approve" {
		return reconciliation.CommandResult{}, reconciliation.ErrInvalid
	}
	stub.version++
	stub.state = string(reconciliation.StateApproved)
	return reconciliation.CommandResult{ID: stub.recID, Version: stub.version, State: stub.state}, nil
}

func (stub *mcpWriteReconciliationStub) CreateExternalLink(_ context.Context, principal authorization.Principal, tenantID, idempotencyKey string, request reconciliation.CreateExternalLinkRequest) (reconciliation.CommandResult, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if err := validateCommand(principal, authorization.ScopeReconciliationApply, tenantID); err != nil {
		return reconciliation.CommandResult{}, err
	}
	request.TenantID, request.Actor, request.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if request.Validate() != nil {
		return reconciliation.CommandResult{}, reconciliation.ErrInvalid
	}
	if stub.state != string(reconciliation.StateApproved) || request.ExpectedVersion != stub.version || request.ExpectedSnapshotHash != stub.snapshotHash {
		return reconciliation.CommandResult{}, reconciliation.ErrConflict
	}
	stub.version++
	stub.linkID, stub.state = mcpWriteLinkID, string(reconciliation.LinkPendingExternal)
	return reconciliation.CommandResult{ID: stub.linkID, Version: stub.version, State: stub.state}, nil
}

func (stub *mcpWriteReconciliationStub) RecordExternalResult(_ context.Context, principal authorization.Principal, tenantID, idempotencyKey string, request reconciliation.RecordExternalResultRequest) (reconciliation.CommandResult, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if err := validateCommand(principal, authorization.ScopeReconciliationApply, tenantID); err != nil {
		return reconciliation.CommandResult{}, err
	}
	request.TenantID, request.Actor, request.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if request.Validate() != nil {
		return reconciliation.CommandResult{}, reconciliation.ErrInvalid
	}
	if stub.state != string(reconciliation.LinkPendingExternal) || request.LinkID != stub.linkID || request.ExpectedVersion != stub.version {
		return reconciliation.CommandResult{}, reconciliation.ErrConflict
	}
	stub.version++
	stub.state = string(reconciliation.LinkExternalAppliedPendingRecord)
	return reconciliation.CommandResult{ID: stub.linkID, Version: stub.version, State: stub.state}, nil
}

func (stub *mcpWriteReconciliationStub) RevokeExternalLink(_ context.Context, principal authorization.Principal, tenantID, idempotencyKey string, request reconciliation.RevokeExternalLinkRequest) (reconciliation.CommandResult, error) {
	if err := validateCommand(principal, authorization.ScopeReconciliationApply, tenantID); err != nil {
		return reconciliation.CommandResult{}, err
	}
	return reconciliation.CommandResult{}, reconciliation.ErrConflict
}

func (stub *mcpWriteReconciliationStub) Get(context.Context, authorization.Principal, string, string) (reconciliation.Reconciliation, error) {
	return reconciliation.Reconciliation{}, reconciliation.ErrNotFound
}

func (stub *mcpWriteReconciliationStub) GetExternalLink(context.Context, authorization.Principal, string, string) (reconciliation.ExternalLink, error) {
	return reconciliation.ExternalLink{}, reconciliation.ErrNotFound
}

func validateCommand(principal authorization.Principal, scope, tenantID string) error {
	return (authorization.Policy{}).Authorize(principal, authorization.Permission{Scope: scope, TenantID: tenantID})
}

type mcpWriteBearerTransport struct {
	base  http.RoundTripper
	token string
}

func (transport mcpWriteBearerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header = request.Header.Clone()
	clone.Header.Set("Authorization", "Bearer "+transport.token)
	return transport.base.RoundTrip(clone)
}

func connectMCPWrite(t *testing.T, endpoint, token string) *mcp.ClientSession {
	t.Helper()
	client := &http.Client{Transport: mcpWriteBearerTransport{base: http.DefaultTransport, token: token}}
	transport := &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "recursos-write-test", Version: "1.0.0"}, nil).Connect(ctx, transport,
		&mcp.ClientSessionOptions{ProtocolVersion: mcpread.ProtocolVersion})
	if err != nil {
		t.Fatalf("connect MCP client: %v", err)
	}
	return session
}

func callMCPWrite(t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("call MCP tool %s: %v", name, err)
	}
	return result
}

func decodeMCPWriteResult(t *testing.T, result *mcp.CallToolResult) reconciliation.CommandResult {
	t.Helper()
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal command result: %v", err)
	}
	var output reconciliation.CommandResult
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatalf("decode command result: %v (%s)", err, data)
	}
	return output
}
