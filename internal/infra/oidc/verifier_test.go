package oidc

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
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
)

func TestVerifierValidatesOIDCClaimsAndMapsServiceAccount(t *testing.T) {
	key, server, verifier := testVerifier(t)
	defer server.Close()

	now := time.Now().UTC().Truncate(time.Second)
	verifier.now = func() time.Time { return now }
	token := signedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": []string{"recursus-api", "other-client"},
		"sub": "service-sync", "client_id": "service-sync", "actor_type": "service_account",
		"tenant_ids": []string{"11111111-1111-4111-8111-111111111111"},
		"roles":      []string{"source_operator"}, "scope": "source:sync tenant:read",
		"iat": now.Unix(), "exp": now.Add(10 * time.Minute).Unix(),
	})

	principal, err := verifier.Verify(context.Background(), token)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if principal.Subject != "service-sync" || principal.ClientID != "service-sync" || principal.ActorType != "service_account" {
		t.Fatalf("unexpected principal identity: %#v", principal)
	}
	if len(principal.TenantIDs) != 1 || principal.TenantIDs[0] != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("unexpected tenant assignment: %#v", principal.TenantIDs)
	}
	if !principal.HasScope("source:sync") || !principal.HasRole("source_operator") {
		t.Fatalf("scope or role was not mapped: %#v", principal)
	}
}

func TestVerifierRejectsInvalidOrExpiredTokens(t *testing.T) {
	key, server, verifier := testVerifier(t)
	defer server.Close()
	now := time.Now().UTC().Truncate(time.Second)
	verifier.now = func() time.Time { return now }

	base := map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "user-1", "actor_type": "user",
		"tenant_ids": []string{"11111111-1111-4111-8111-111111111111"}, "roles": []string{"tenant_reader"},
		"scope": "tenant:read", "iat": now.Unix(), "exp": now.Add(30 * time.Minute).Unix(),
	}
	tests := []struct {
		name   string
		change func(map[string]any)
	}{
		{name: "wrong issuer", change: func(c map[string]any) { c["iss"] = "https://attacker.example" }},
		{name: "wrong audience", change: func(c map[string]any) { c["aud"] = "another-api" }},
		{name: "expired", change: func(c map[string]any) { c["exp"] = now.Unix() }},
		{name: "future not before", change: func(c map[string]any) { c["nbf"] = now.Add(time.Minute).Unix() }},
		{name: "unsupported role", change: func(c map[string]any) { c["roles"] = []string{"root"} }},
		{name: "missing subject", change: func(c map[string]any) { delete(c, "sub") }},
		{name: "missing tenant assignment", change: func(c map[string]any) { delete(c, "tenant_ids") }},
		{name: "invalid tenant id", change: func(c map[string]any) { c["tenant_ids"] = []string{"not-a-uuid"} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			claims := cloneMap(base)
			test.change(claims)
			if _, err := verifier.Verify(context.Background(), signedToken(t, key, claims)); err == nil {
				t.Fatal("Verify() accepted invalid token")
			}
		})
	}

	t.Run("service account lifetime is bounded", func(t *testing.T) {
		claims := cloneMap(base)
		claims["actor_type"] = "service_account"
		claims["client_id"] = "sync-agent"
		claims["roles"] = []string{"source_operator"}
		claims["scope"] = "source:sync"
		claims["exp"] = now.Add(16 * time.Minute).Unix()
		if _, err := verifier.Verify(context.Background(), signedToken(t, key, claims)); err == nil {
			t.Fatal("Verify() accepted a service account token longer than its TTL limit")
		}
	})

	t.Run("bad signature", func(t *testing.T) {
		otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := verifier.Verify(context.Background(), signedToken(t, otherKey, base)); err == nil {
			t.Fatal("Verify() accepted a token signed by a different key")
		}
	})
}

func TestVerifierAllowsGlobalPublicFundingReaderWithoutTenant(t *testing.T) {
	key, server, verifier := testVerifier(t)
	defer server.Close()
	now := time.Now().UTC().Truncate(time.Second)
	claims := map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "public-user", "actor_type": "user",
		"tenant_ids": []string{}, "roles": []string{"public_reader"}, "scope": "funding:read",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	}
	principal, err := verifier.Verify(context.Background(), signedToken(t, key, claims))
	if err != nil {
		t.Fatalf("Verify() rejected global public funding reader: %v", err)
	}
	if len(principal.TenantIDs) != 0 || !principal.HasRole(authorization.RolePublicReader) || !principal.HasScope(authorization.ScopeFundingRead) {
		t.Fatalf("unexpected global public principal: %#v", principal)
	}
}

func TestVerifierRejectsDuplicateJSONClaims(t *testing.T) {
	key, server, verifier := testVerifier(t)
	defer server.Close()
	if _, err := verifier.Verify(context.Background(), duplicateIssuerToken(t, key)); err == nil {
		t.Fatal("Verify() accepted duplicate issuer claims")
	}
}

func TestVerifierSeparatesUnavailableJWKSFromInvalidToken(t *testing.T) {
	key, server, verifier := testVerifier(t)
	defer server.Close()
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
	})
	now := time.Now().UTC().Truncate(time.Second)
	verifier.now = func() time.Time { return now }
	token := signedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "user-1", "actor_type": "user",
		"tenant_ids": []string{"11111111-1111-4111-8111-111111111111"}, "roles": []string{"tenant_reader"},
		"scope": "tenant:read", "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	if _, err := verifier.Verify(context.Background(), token); !errors.Is(err, authorization.ErrIdentityProviderUnavailable) {
		t.Fatalf("Verify() error = %v, want identity provider unavailable", err)
	}
}

func TestVerifierRefreshesJWKSWhenSigningKeyRotates(t *testing.T) {
	oldKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	newKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	oldJWKS := jwksFor(t, "old-key", &oldKey.PublicKey)
	newJWKS := jwksFor(t, "new-key", &newKey.PublicKey)
	currentJWKS := oldJWKS
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(currentJWKS))
	}))
	defer server.Close()
	verifier, err := NewVerifier(Config{Issuer: "https://identity.example/tenant", Audience: "recursus-api", JWKSURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	verifier.now = func() time.Time { return now }
	claims := map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "user-1", "actor_type": "user",
		"tenant_ids": []string{"11111111-1111-4111-8111-111111111111"}, "roles": []string{"tenant_reader"},
		"scope": "tenant:read", "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	}
	if _, err := verifier.Verify(context.Background(), signedTokenWithKeyID(t, oldKey, "old-key", claims)); err != nil {
		t.Fatalf("Verify() with original signing key failed: %v", err)
	}
	currentJWKS = newJWKS
	if _, err := verifier.Verify(context.Background(), signedTokenWithKeyID(t, newKey, "new-key", claims)); err != nil {
		t.Fatalf("Verify() did not refresh the rotated JWKS key: %v", err)
	}
}

func TestVerifierRateLimitsUnknownKeyRefreshes(t *testing.T) {
	key, server, verifier := testVerifier(t)
	defer server.Close()
	requests := 0
	jwks := jwksFor(t, "test-key", &key.PublicKey)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(jwks))
	})
	now := time.Now().UTC().Truncate(time.Second)
	verifier.now = func() time.Time { return now }
	claims := map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "user-1", "actor_type": "user",
		"tenant_ids": []string{"11111111-1111-4111-8111-111111111111"}, "roles": []string{"tenant_reader"},
		"scope": "tenant:read", "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	}
	if _, err := verifier.Verify(context.Background(), signedTokenWithKeyID(t, key, "test-key", claims)); err != nil {
		t.Fatalf("Verify() with cached key failed: %v", err)
	}
	for _, keyID := range []string{"unknown-one", "unknown-two"} {
		if _, err := verifier.Verify(context.Background(), signedTokenWithKeyID(t, key, keyID, claims)); err == nil {
			t.Fatalf("Verify() accepted unknown key %q", keyID)
		}
	}
	if requests != 2 {
		t.Fatalf("JWKS fetched %d times, want initial fetch and one rate-limited refresh", requests)
	}
}

func testVerifier(t *testing.T) (*rsa.PrivateKey, *httptest.Server, *Verifier) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := fmt.Sprintf(`{"keys":[{"kty":"RSA","use":"sig","alg":"RS256","kid":"test-key","n":"%s","e":"%s"}]}`,
		base64.RawURLEncoding.EncodeToString(key.N.Bytes()), base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(jwks))
	}))
	verifier, err := NewVerifier(Config{Issuer: "https://identity.example/tenant", Audience: "recursus-api", JWKSURL: server.URL})
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	return key, server, verifier
}

func signedToken(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	return signedTokenWithKeyID(t, key, "test-key", claims)
}

func signedTokenWithKeyID(t *testing.T, key *rsa.PrivateKey, keyID string, claims map[string]any) string {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": keyID, "typ": "JWT"})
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

func jwksFor(t *testing.T, keyID string, publicKey *rsa.PublicKey) string {
	t.Helper()
	document := map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": keyID,
		"n": base64.RawURLEncoding.EncodeToString(publicKey.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(publicKey.E)).Bytes()),
	}}}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func duplicateIssuerToken(t *testing.T, key *rsa.PrivateKey) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"test-key"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"https://identity.example/tenant","iss":"https://attacker.example","aud":"recursus-api","sub":"user","actor_type":"user","tenant_ids":["11111111-1111-4111-8111-111111111111"],"roles":["tenant_reader"],"scope":"tenant:read","iat":1,"exp":9999999999}`))
	input := header + "." + payload
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
