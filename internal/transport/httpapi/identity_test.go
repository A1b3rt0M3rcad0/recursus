package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	identitydomain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/identity"
	"github.com/gin-gonic/gin"
)

type identityServiceStub struct {
	compareCalls int
	rejections   []identitydomain.CandidateDecision
	assertions   []identitydomain.FieldAssertion
}

func (service *identityServiceStub) Compare(_ context.Context, entityType, leftID, rightID, actor string) (identitydomain.MatchResult, *identitydomain.Candidate, error) {
	service.compareCalls++
	return identitydomain.MatchResult{Kind: identitydomain.MatchCandidate, ReasonCode: "similar_object_text"},
		&identitydomain.Candidate{ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", EntityType: entityType,
			LeftEntityID: leftID, RightEntityID: rightID, CreatedBy: actor}, nil
}

func (service *identityServiceStub) RejectCandidate(_ context.Context, decision identitydomain.CandidateDecision) error {
	service.rejections = append(service.rejections, decision)
	return nil
}

func (*identityServiceStub) AddAlias(_ context.Context, alias identitydomain.Alias, _ string) (identitydomain.Alias, error) {
	return alias, nil
}

func (service *identityServiceStub) AddAssertion(_ context.Context, assertion identitydomain.FieldAssertion) (identitydomain.FieldAssertion, error) {
	service.assertions = append(service.assertions, assertion)
	return assertion, nil
}

func (*identityServiceStub) AddPrecedenceRule(context.Context, identitydomain.PrecedenceRule, string) error {
	return nil
}

func (*identityServiceStub) SelectAssertion(context.Context, string, string, string, int64, time.Time, string, string, string, string) (identitydomain.AssertionSelection, []identitydomain.AssertionConflict, error) {
	return identitydomain.AssertionSelection{}, nil, nil
}

func (*identityServiceStub) Merge(context.Context, identitydomain.MergeRequest) (identitydomain.Group, error) {
	return identitydomain.Group{}, nil
}

func (*identityServiceStub) Split(context.Context, identitydomain.SplitRequest) (identitydomain.Group, error) {
	return identitydomain.Group{}, nil
}

func TestIdentityCandidateRoutesEnforceAuthorizationAndAudit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	service := &identityServiceStub{}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithIdentityAndSyncRuns(fakeReadinessChecker{}, verifier, nil, auditLog, nil, nil, nil, service)
	now := time.Now().UTC().Truncate(time.Second)
	analystToken := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "analyst-1", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"analyst"}, "scope": "reconciliation:propose",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	compareResponse := performJSONRequest(router, http.MethodPost, "/v1/identity/candidates/compare",
		`{"entity_type":"amendment","left_entity_id":"11111111-1111-4111-8111-111111111111","right_entity_id":"22222222-2222-4222-8222-222222222222"}`,
		analystToken, "")
	if compareResponse.Code != http.StatusOK || service.compareCalls != 1 {
		t.Fatalf("authorized candidate comparison = %d, calls=%d body=%q", compareResponse.Code, service.compareCalls, compareResponse.Body.String())
	}
	if len(auditLog.events) != 1 || auditLog.events[0].Action != "identity.candidate.propose" || auditLog.events[0].Outcome != audit.OutcomeAllowed {
		t.Fatalf("candidate comparison audit = %#v", auditLog.events)
	}

	readerToken := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "reader-1", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"tenant_reader"}, "scope": "reconciliation:propose",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	deniedResponse := performJSONRequest(router, http.MethodPost, "/v1/identity/candidates/compare",
		`{"entity_type":"amendment","left_entity_id":"11111111-1111-4111-8111-111111111111","right_entity_id":"22222222-2222-4222-8222-222222222222"}`,
		readerToken, "")
	if deniedResponse.Code != http.StatusForbidden || service.compareCalls != 1 {
		t.Fatalf("unauthorized candidate comparison = %d, calls=%d body=%q", deniedResponse.Code, service.compareCalls, deniedResponse.Body.String())
	}
	if len(auditLog.events) != 2 || auditLog.events[1].Outcome != audit.OutcomeDenied || auditLog.events[1].ReasonCode != "policy_denied" {
		t.Fatalf("denied candidate comparison audit = %#v", auditLog.events)
	}
}

func TestIdentityCandidateRejectionRequiresPlatformAdminAndRecordsReason(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	service := &identityServiceStub{}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithIdentityAndSyncRuns(fakeReadinessChecker{}, verifier, nil, auditLog, nil, nil, nil, service)
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "admin-1", "actor_type": "user",
		"tenant_ids": []string{}, "roles": []string{"platform_admin"}, "scope": "reconciliation:approve",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	response := performJSONRequest(router, http.MethodPost,
		"/v1/identity/candidates/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/reject",
		`{"rationale":"Official records establish that the two amendments are distinct."}`, token, "")
	if response.Code != http.StatusBadRequest || len(service.rejections) != 0 {
		t.Fatalf("candidate rejection without idempotency key = %d calls=%d body=%q", response.Code, len(service.rejections), response.Body.String())
	}
	request := httptest.NewRequest(http.MethodPost,
		"/v1/identity/candidates/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/reject",
		strings.NewReader(`{"rationale":"Official records establish that the two amendments are distinct."}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Idempotency-Key", "reject-candidate-r012-0001")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || len(service.rejections) != 1 {
		t.Fatalf("candidate rejection = %d calls=%d body=%q", response.Code, len(service.rejections), response.Body.String())
	}
	decision := service.rejections[0]
	if decision.Decision != "rejected" || decision.Actor != "admin-1" || decision.Rationale == "" || len(decision.RequestID) != 32 {
		t.Fatalf("rejection decision lost its actor, reason or request ID: %#v", decision)
	}
	request = httptest.NewRequest(http.MethodPost,
		"/v1/identity/candidates/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/reject",
		strings.NewReader(`{"rationale":"Official records establish that the two amendments are distinct."}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Idempotency-Key", "reject-candidate-r012-0001")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || len(service.rejections) != 2 || service.rejections[1].RequestID != decision.RequestID {
		t.Fatalf("candidate rejection retry did not reuse request ID: status=%d decisions=%#v", response.Code, service.rejections)
	}
	if len(auditLog.events) != 3 || auditLog.events[0].ReasonCode != "invalid_idempotency_key" ||
		auditLog.events[1].Action != "identity.candidate.reject" || auditLog.events[1].Outcome != audit.OutcomeAllowed ||
		auditLog.events[2].Outcome != audit.OutcomeAllowed {
		t.Fatalf("candidate rejection audit = %#v", auditLog.events)
	}
}

func TestIdentityAssertionsRequireTrustedGlobalSourceWriter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	service := &identityServiceStub{}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithIdentityAndSyncRuns(fakeReadinessChecker{}, verifier, nil, auditLog, nil, nil, nil, service)
	now := time.Now().UTC().Truncate(time.Second)
	assertionBody := `{"id":"10000000-0000-4000-8000-000000000001","entity_type":"amendment","entity_id":"11111111-1111-4111-8111-111111111111","field":"authorized_amount","source_id":"CGU-FIXTURE","source_record_key":"cgu-record","observation_id":"92000000-0000-4000-8000-000000000001","value":100,"observed_at":"2025-01-02T00:00:00Z"}`
	operatorToken := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "source-operator", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"source_operator"}, "scope": "source:sync",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	response := performJSONRequest(router, http.MethodPost, "/v1/identity/assertions", assertionBody, operatorToken, "")
	if response.Code != http.StatusForbidden || len(service.assertions) != 0 {
		t.Fatalf("tenant source operator could write global assertion: status=%d writes=%d body=%q", response.Code, len(service.assertions), response.Body.String())
	}
	if len(auditLog.events) != 1 || auditLog.events[0].Outcome != audit.OutcomeDenied || auditLog.events[0].ReasonCode != "policy_denied" {
		t.Fatalf("denied assertion write audit = %#v", auditLog.events)
	}

	adminToken := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "admin-1", "actor_type": "user",
		"tenant_ids": []string{}, "roles": []string{"platform_admin"}, "scope": "source:sync",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	response = performJSONRequest(router, http.MethodPost, "/v1/identity/assertions", assertionBody, adminToken, "")
	if response.Code != http.StatusCreated || len(service.assertions) != 1 {
		t.Fatalf("platform-admin assertion write = status %d writes=%d body=%q", response.Code, len(service.assertions), response.Body.String())
	}
}
