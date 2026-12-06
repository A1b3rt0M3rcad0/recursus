package read

import (
	"fmt"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
)

func TestFixedWindowLimiterEnforcesPerIdentityWindow(t *testing.T) {
	limiter := newFixedWindowLimiter()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	for request := 0; request < requestsPerWindow; request++ {
		if !limiter.allow("identity-a", now) {
			t.Fatalf("request %d was denied before the limit", request+1)
		}
	}
	if limiter.allow("identity-a", now) {
		t.Fatal("request beyond the configured window limit was allowed")
	}
	if !limiter.allow("identity-b", now) {
		t.Fatal("one identity consumed another identity's quota")
	}
	if !limiter.allow("identity-a", now.Add(requestRateWindow)) {
		t.Fatal("identity quota did not reset at the next window")
	}
}

func TestFixedWindowLimiterBoundsRememberedIdentities(t *testing.T) {
	limiter := newFixedWindowLimiter()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	for identity := 0; identity < maxRememberedSubjects; identity++ {
		if !limiter.allow(fmt.Sprintf("identity-%d", identity), now) {
			t.Fatalf("identity %d was denied before the memory bound", identity)
		}
	}
	if limiter.allow("new-identity", now) {
		t.Fatal("new identity was accepted after the rate-limit map reached its cap")
	}
	if !limiter.allow("new-identity", now.Add(requestRateWindow)) {
		t.Fatal("expired identities were not pruned")
	}
}

func TestRateLimitKeyIsStableAndDoesNotExposeClaims(t *testing.T) {
	principal := authorization.Principal{
		Subject: "private-subject", ClientID: "private-client", MunicipalityIBGE: "4207304",
		TenantIDs: []string{"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"},
	}
	key := rateLimitKey(principal)
	if len(key) != 64 || key == "private-subject" || key == "private-client" {
		t.Fatalf("rate limit key is not an opaque SHA-256 value: %q", key)
	}
	principal.TenantIDs[0], principal.TenantIDs[1] = principal.TenantIDs[1], principal.TenantIDs[0]
	if got := rateLimitKey(principal); got != key {
		t.Fatalf("rate limit key depends on claim order: %q != %q", got, key)
	}
}
