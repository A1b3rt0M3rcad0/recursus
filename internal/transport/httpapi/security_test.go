package httpapi

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/tenants"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domaintenant "github.com/A1b3rt0M3rcad0/recursus/internal/domain/tenant"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/oidc"
	"github.com/gin-gonic/gin"
)

const (
	httpTenantA = "11111111-1111-4111-8111-111111111111"
	httpTenantB = "22222222-2222-4222-8222-222222222222"
)

type fakeTenantReader struct {
	rows  map[string]domaintenant.Tenant
	calls int
}

func (reader *fakeTenantReader) GetByID(_ context.Context, id string, access authorization.TenantAccess) (domaintenant.Tenant, error) {
	reader.calls++
	if !access.PlatformAdmin {
		permitted := false
		for _, tenantID := range access.TenantIDs {
			if tenantID == id {
				permitted = true
				break
			}
		}
		if !permitted {
			return domaintenant.Tenant{}, tenants.ErrNotFound
		}
	}
	row, exists := reader.rows[id]
	if !exists {
		return domaintenant.Tenant{}, tenants.ErrNotFound
	}
	if access.MunicipalityIBGE != "" && (row.MunicipalityIBGE == nil || *row.MunicipalityIBGE != access.MunicipalityIBGE) {
		return domaintenant.Tenant{}, tenants.ErrNotFound
	}
	return row, nil
}

type memoryAudit struct {
	events []audit.Event
	err    error
}

func (sink *memoryAudit) Record(_ context.Context, event audit.Event) error {
	if sink.err != nil {
		return sink.err
	}
	sink.events = append(sink.events, event)
	return nil
}

func TestAuthenticatedTenantReadAndCrossTenantDenialAreAudited(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "user-123", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"tenant_reader"}, "scope": "tenant:read",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	reader := &fakeTenantReader{rows: map[string]domaintenant.Tenant{
		httpTenantA: {ID: httpTenantA, Name: "Tenant A"},
		httpTenantB: {ID: httpTenantB, Name: "Tenant B confidential"},
	}}
	auditLog := &memoryAudit{}
	router := NewSecureRouter(fakeReadinessChecker{}, verifier, tenants.NewService(reader), auditLog)

	allowed := performTenantRequest(router, httpTenantA, token)
	if allowed.Code != http.StatusOK || !strings.Contains(allowed.Body.String(), `"name":"Tenant A"`) {
		t.Fatalf("authorized tenant response = %d %q", allowed.Code, allowed.Body.String())
	}
	denied := performTenantRequest(router, httpTenantB, token)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant status = %d, want 403; body=%q", denied.Code, denied.Body.String())
	}
	if strings.Contains(denied.Body.String(), "Tenant B confidential") || reader.calls != 1 {
		t.Fatalf("cross-tenant data leaked or reached storage: body=%q, calls=%d", denied.Body.String(), reader.calls)
	}
	if len(auditLog.events) != 2 || auditLog.events[0].Outcome != audit.OutcomeAllowed || auditLog.events[1].Outcome != audit.OutcomeDenied {
		t.Fatalf("unexpected audit outcomes: %#v", auditLog.events)
	}
	if auditLog.events[0].ActorSubject != "user-123" || auditLog.events[1].ReasonCode != "policy_denied" {
		t.Fatalf("audit events lack actor or denial reason: %#v", auditLog.events)
	}
	if strings.Contains(fmt.Sprintf("%#v", auditLog.events), token) {
		t.Fatal("audit event contains bearer token")
	}
}

func TestInvalidTenantIdentifierAuditIncludesAuthenticatedActor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "user-123", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"tenant_reader"}, "scope": "tenant:read",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	reader := &fakeTenantReader{rows: map[string]domaintenant.Tenant{}}
	auditLog := &memoryAudit{}
	router := NewSecureRouter(fakeReadinessChecker{}, verifier, tenants.NewService(reader), auditLog)
	response := performTenantRequest(router, "not-a-tenant-id", token)
	if response.Code != http.StatusBadRequest || reader.calls != 0 {
		t.Fatalf("invalid tenant response = %d, storage calls = %d", response.Code, reader.calls)
	}
	if len(auditLog.events) != 1 {
		t.Fatalf("got %d audit events, want one", len(auditLog.events))
	}
	event := auditLog.events[0]
	if event.ActorSubject != "user-123" || event.ActorType != "user" || event.ReasonCode != "invalid_tenant_id" ||
		event.TenantID != "" || event.ResourceID != "" {
		t.Fatalf("invalid-tenant audit event lacks authenticated actor or contains malformed ID: %#v", event)
	}
}

func TestExpiredTokenIsRejectedAndAuditFailureFailsClosed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	now := time.Now().UTC().Truncate(time.Second)
	claims := map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "user-123", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"tenant_reader"}, "scope": "tenant:read",
		"iat": now.Add(-10 * time.Minute).Unix(), "exp": now.Add(-time.Minute).Unix(),
	}
	expiredToken := httpSignedToken(t, key, claims)
	auditLog := &memoryAudit{}
	reader := &fakeTenantReader{rows: map[string]domaintenant.Tenant{httpTenantA: {ID: httpTenantA, Name: "Tenant A"}}}
	router := NewSecureRouter(fakeReadinessChecker{}, verifier, tenants.NewService(reader), auditLog)
	response := performTenantRequest(router, httpTenantA, expiredToken)
	if response.Code != http.StatusUnauthorized || strings.Contains(response.Body.String(), "Tenant A") {
		t.Fatalf("expired token response = %d %q", response.Code, response.Body.String())
	}
	if len(auditLog.events) != 1 || auditLog.events[0].ReasonCode != "invalid_token" || auditLog.events[0].ActorSubject != "" {
		t.Fatalf("unexpected invalid-token audit event: %#v", auditLog.events)
	}
	if strings.Contains(fmt.Sprintf("%#v", auditLog.events), expiredToken) {
		t.Fatal("audit event contains rejected bearer token")
	}

	auditLog.err = errors.New("audit store unavailable")
	validClaims := cloneHTTPMap(claims)
	validClaims["iat"] = now.Unix()
	validClaims["exp"] = now.Add(5 * time.Minute).Unix()
	validToken := httpSignedToken(t, key, validClaims)
	response = performTenantRequest(router, httpTenantA, validToken)
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "Tenant A") {
		t.Fatalf("audit failure must fail closed, response = %d %q", response.Code, response.Body.String())
	}
}

func TestProtectedTenantRouteFailsClosedWithoutOIDCConfiguration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reader := &fakeTenantReader{rows: map[string]domaintenant.Tenant{httpTenantA: {ID: httpTenantA, Name: "Tenant A"}}}
	auditLog := &memoryAudit{}
	router := NewSecureRouter(fakeReadinessChecker{}, nil, tenants.NewService(reader), auditLog)
	response := performTenantRequest(router, httpTenantA, "")
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "Tenant A") || reader.calls != 0 {
		t.Fatalf("unconfigured auth did not fail closed: status=%d body=%q calls=%d", response.Code, response.Body.String(), reader.calls)
	}
	if len(auditLog.events) != 1 || auditLog.events[0].ReasonCode != "auth_not_configured" {
		t.Fatalf("missing auth configuration was not audited: %#v", auditLog.events)
	}
}

func TestIdentityProviderOutageReturns503InsteadOfInvalidToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
	})
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "user-123", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"tenant_reader"}, "scope": "tenant:read",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	auditLog := &memoryAudit{}
	router := NewSecureRouter(fakeReadinessChecker{}, verifier, tenants.NewService(&fakeTenantReader{}), auditLog)
	response := performTenantRequest(router, httpTenantA, token)
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "JWKS endpoint") {
		t.Fatalf("JWKS outage response = %d %q, want sanitized 503", response.Code, response.Body.String())
	}
	if len(auditLog.events) != 1 || auditLog.events[0].ReasonCode != "identity_provider_unavailable" {
		t.Fatalf("JWKS outage was not audited correctly: %#v", auditLog.events)
	}
}

func httpTestVerifier(t *testing.T) (*rsa.PrivateKey, *httptest.Server, *oidc.Verifier) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := fmt.Sprintf(`{"keys":[{"kty":"RSA","use":"sig","alg":"RS256","kid":"http-test","n":"%s","e":"%s"}]}`,
		base64.RawURLEncoding.EncodeToString(key.N.Bytes()), base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(jwks))
	}))
	verifier, err := oidc.NewVerifier(oidc.Config{Issuer: "https://identity.example/tenant", Audience: "recursus-api", JWKSURL: server.URL})
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	return key, server, verifier
}

func httpSignedToken(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": "http-test", "typ": "JWT"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func performTenantRequest(router http.Handler, id, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/v1/tenants/"+id, nil)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func cloneHTTPMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
