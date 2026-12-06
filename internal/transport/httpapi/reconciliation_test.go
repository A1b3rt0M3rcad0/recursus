package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/reconciliation"
	"github.com/gin-gonic/gin"
)

type reconciliationServiceStub struct {
	ReconciliationService
	createCalls   int
	refreshCalls  int
	evidenceCalls int
	resultCalls   int
	tenantID      string
	idempotency   string
	refreshInput  domain.RefreshExternalSnapshotRequest
	evidenceInput domain.AddEvidenceRequest
	resultInput   domain.RecordExternalResultRequest
}

func (service *reconciliationServiceStub) Create(_ context.Context, _ authorization.Principal, tenantID, idempotencyKey string, _ domain.CreateRequest) (domain.CommandResult, error) {
	service.createCalls++
	service.tenantID, service.idempotency = tenantID, idempotencyKey
	return domain.CommandResult{ID: "33333333-3333-4333-8333-333333333333", Version: 1, State: "candidate"}, nil
}

func (service *reconciliationServiceStub) RefreshExternalSnapshot(_ context.Context, _ authorization.Principal, tenantID, idempotencyKey string, input domain.RefreshExternalSnapshotRequest) (domain.CommandResult, error) {
	service.refreshCalls++
	service.tenantID, service.idempotency, service.refreshInput = tenantID, idempotencyKey, input
	return domain.CommandResult{ID: input.ReconciliationID, Version: input.ExpectedVersion + 1, State: string(domain.StateInvestigating)}, nil
}

func (service *reconciliationServiceStub) AddEvidence(_ context.Context, _ authorization.Principal, tenantID, idempotencyKey string, input domain.AddEvidenceRequest) (domain.CommandResult, error) {
	service.evidenceCalls++
	service.tenantID, service.idempotency, service.evidenceInput = tenantID, idempotencyKey, input
	return domain.CommandResult{ID: input.ReconciliationID, Version: input.ExpectedVersion + 1, State: string(domain.StateInvestigating)}, nil
}

func (service *reconciliationServiceStub) RecordExternalResult(_ context.Context, _ authorization.Principal, tenantID, idempotencyKey string, input domain.RecordExternalResultRequest) (domain.CommandResult, error) {
	service.resultCalls++
	service.tenantID, service.idempotency, service.resultInput = tenantID, idempotencyKey, input
	return domain.CommandResult{ID: input.LinkID, Version: input.ExpectedVersion + 1, State: string(domain.LinkVerified)}, nil
}

func TestReconciliationRESTRequiresTenantAndIdempotencyAndAudits(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "analyst-9", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"analyst"}, "scope": "reconciliation:propose",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	service := &reconciliationServiceStub{}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, auditLog,
		nil, nil, nil, nil, nil, nil, service)

	request := httptest.NewRequest(http.MethodPost, "/v1/reconciliations", strings.NewReader(`{"allocation_id":"44444444-4444-4444-8444-444444444444","external_system":"congres","external_entity_id":"project-18","external_snapshot_hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","rationale":"synthetic candidate"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Idempotency-Key", "reconciliation-create-0001")
	request.Header.Set("Content-Type", "application/json")
	allowed := httptest.NewRecorder()
	router.ServeHTTP(allowed, request)
	if allowed.Code != http.StatusCreated || !strings.Contains(allowed.Body.String(), `"state":"candidate"`) {
		t.Fatalf("authorized create response = %d %q", allowed.Code, allowed.Body.String())
	}
	if service.createCalls != 1 || service.tenantID != httpTenantA || service.idempotency != "reconciliation-create-0001" {
		t.Fatalf("service call = %d, tenant=%q idempotency=%q", service.createCalls, service.tenantID, service.idempotency)
	}

	missingKey := httptest.NewRequest(http.MethodPost, "/v1/reconciliations", strings.NewReader(`{}`))
	missingKey.Header.Set("Authorization", "Bearer "+token)
	missingKey.Header.Set("X-Tenant-ID", httpTenantA)
	missingKey.Header.Set("Content-Type", "application/json")
	denied := httptest.NewRecorder()
	router.ServeHTTP(denied, missingKey)
	if denied.Code != http.StatusBadRequest || service.createCalls != 1 {
		t.Fatalf("missing idempotency key response = %d, service calls=%d, body=%q", denied.Code, service.createCalls, denied.Body.String())
	}
	if len(auditLog.events) != 2 || auditLog.events[0].Outcome != "allowed" || auditLog.events[1].Outcome != "denied" {
		t.Fatalf("unexpected audit events: %+v", auditLog.events)
	}
}

func TestExternalLinkErrorsAreAuditedAgainstExternalLink(t *testing.T) {
	gin.SetMode(gin.TestMode)
	response := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(response)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/external-links", nil)
	auditLog := &memoryAudit{}

	linkID := "55555555-5555-4555-8555-555555555555"
	writeReconciliationError(ctx, auditLog, "external_link.create", linkID, httpTenantA, domain.ErrInvalid)

	if response.Code != http.StatusBadRequest || len(auditLog.events) != 1 {
		t.Fatalf("response=%d events=%+v", response.Code, auditLog.events)
	}
	if auditLog.events[0].ResourceType != "external_link" || auditLog.events[0].ResourceID != linkID {
		t.Fatalf("audit event = %+v", auditLog.events[0])
	}
}

func TestReconciliationSnapshotRefreshForwardsCompareAndSwapHash(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "analyst-9", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"analyst"}, "scope": "reconciliation:propose",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	service := &reconciliationServiceStub{}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, auditLog,
		nil, nil, nil, nil, nil, nil, service)
	reconciliationID := "33333333-3333-4333-8333-333333333333"
	currentSnapshotHash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	newSnapshotHash := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	request := httptest.NewRequest(http.MethodPost, "/v1/reconciliations/"+reconciliationID+"/external-snapshot", strings.NewReader(
		`{"expected_version":3,"expected_current_snapshot_hash":"`+currentSnapshotHash+`","snapshot_hash":"`+newSnapshotHash+`","rationale":"synthetic refresh"}`,
	))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Idempotency-Key", "reconciliation-refresh-0001")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.refreshCalls != 1 {
		t.Fatalf("snapshot refresh response = %d %q, service calls=%d", response.Code, response.Body.String(), service.refreshCalls)
	}
	if service.refreshInput.ExpectedCurrentSnapshotHash != currentSnapshotHash || service.refreshInput.SnapshotHash != newSnapshotHash ||
		service.refreshInput.ExpectedVersion != 3 || service.tenantID != httpTenantA || service.idempotency != "reconciliation-refresh-0001" {
		t.Fatalf("snapshot refresh service input = %+v tenant=%q idempotency=%q", service.refreshInput, service.tenantID, service.idempotency)
	}
}

func TestReconciliationEvidenceForwardsSnapshotHash(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "analyst-9", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"analyst"}, "scope": "reconciliation:propose",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	service := &reconciliationServiceStub{}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, auditLog,
		nil, nil, nil, nil, nil, nil, service)
	reconciliationID := "33333333-3333-4333-8333-333333333333"
	currentSnapshotHash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	body := `{"expected_version":3,"expected_current_snapshot_hash":"` + currentSnapshotHash +
		`","external_locator":{"source":"synthetic"},"rationale":"synthetic evidence"}`
	request := httptest.NewRequest(http.MethodPost, "/v1/reconciliations/"+reconciliationID+"/evidence", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Idempotency-Key", "r022-r022-r022-r022")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.evidenceCalls != 1 {
		t.Fatalf("evidence response = %d %q, service calls=%d", response.Code, response.Body.String(), service.evidenceCalls)
	}
	if service.evidenceInput.ExpectedCurrentSnapshotHash != currentSnapshotHash ||
		service.evidenceInput.ExpectedVersion != 3 || service.evidenceInput.ReconciliationID != reconciliationID ||
		service.tenantID != httpTenantA || service.idempotency != "r022-r022-r022-r022" {
		t.Fatalf("evidence service input = %+v tenant=%q idempotency=%q", service.evidenceInput, service.tenantID, service.idempotency)
	}
}

func TestExternalResultForwardsCompareAndSwapHash(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "operator-9", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"analyst"}, "scope": "reconciliation:apply",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	service := &reconciliationServiceStub{}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, auditLog,
		nil, nil, nil, nil, nil, nil, service)
	linkID := "55555555-5555-4555-8555-555555555555"
	currentSnapshotHash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	newSnapshotHash := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	body := `{"expected_version":4,"outcome":"reversed","expected_current_snapshot_hash":"` + currentSnapshotHash +
		`","snapshot_hash":"` + newSnapshotHash + `","readback_amount":"0.00","no_effect_confirmed":false,"rationale":"synthetic reversal"}`
	request := httptest.NewRequest(http.MethodPost, "/v1/external-links/"+linkID+"/results", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Idempotency-Key", "external-result-reversal-01")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.resultCalls != 1 {
		t.Fatalf("external result response = %d %q, service calls=%d", response.Code, response.Body.String(), service.resultCalls)
	}
	if service.resultInput.ExpectedCurrentSnapshotHash != currentSnapshotHash || service.resultInput.SnapshotHash != newSnapshotHash ||
		service.resultInput.Outcome != "reversed" || service.resultInput.ExpectedVersion != 4 ||
		service.resultInput.NoEffectConfirmed ||
		service.tenantID != httpTenantA || service.idempotency != "external-result-reversal-01" {
		t.Fatalf("external result service input = %+v tenant=%q idempotency=%q", service.resultInput, service.tenantID, service.idempotency)
	}
}

func TestExternalResultRequiresExplicitNoEffectConfirmationField(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "operator-9", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"analyst"}, "scope": "reconciliation:apply",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	service := &reconciliationServiceStub{}
	router := NewSecureRouterWithReadAPI(fakeReadinessChecker{}, verifier, nil, &memoryAudit{},
		nil, nil, nil, nil, nil, nil, service)
	request := httptest.NewRequest(http.MethodPost, "/v1/external-links/55555555-5555-4555-8555-555555555555/results",
		strings.NewReader(`{"expected_version":1,"outcome":"applied","rationale":"synthetic result"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Idempotency-Key", "external-result-confirmation-01")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || service.resultCalls != 0 {
		t.Fatalf("external result without explicit confirmation field = %d %q, service calls=%d",
			response.Code, response.Body.String(), service.resultCalls)
	}
}
