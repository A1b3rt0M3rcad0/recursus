package main

import (
	"net/http"
	"testing"
	"time"
)

func TestConfiguredOIDCVerifierReturnsNilInterfaceWhenUnconfigured(t *testing.T) {
	t.Setenv("OIDC_ISSUER", "")
	t.Setenv("OIDC_AUDIENCE", "")
	t.Setenv("OIDC_JWKS_URL", "")

	verifier, err := configuredOIDCVerifier()
	if err != nil {
		t.Fatalf("configuredOIDCVerifier() error = %v", err)
	}
	if verifier != nil {
		t.Fatalf("configuredOIDCVerifier() = %#v, want nil interface", verifier)
	}
}

func TestConfiguredOIDCVerifierRejectsPartialConfiguration(t *testing.T) {
	t.Setenv("OIDC_ISSUER", "https://identity.example/tenant")
	t.Setenv("OIDC_AUDIENCE", "")
	t.Setenv("OIDC_JWKS_URL", "")

	verifier, err := configuredOIDCVerifier()
	if err == nil || verifier != nil {
		t.Fatalf("configuredOIDCVerifier() = (%#v, %v), want configuration error", verifier, err)
	}
}

func TestAPIServerBoundsRequestReadTime(t *testing.T) {
	server := newAPIServer(http.NotFoundHandler())
	if server.ReadTimeout != 15*time.Minute {
		t.Fatalf("ReadTimeout = %s, want 15 minutes", server.ReadTimeout)
	}
	if server.ReadHeaderTimeout <= 0 || server.IdleTimeout <= 0 {
		t.Fatalf("server request deadlines must be positive: header=%s idle=%s", server.ReadHeaderTimeout, server.IdleTimeout)
	}
}
