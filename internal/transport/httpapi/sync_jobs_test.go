package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/tenants"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
	"github.com/gin-gonic/gin"
)

const syncRunTestID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

type syncRunReaderStub struct {
	run      domainsync.Run
	err      error
	calls    int
	tenantID string
}

func (reader *syncRunReaderStub) GetRun(_ context.Context, _, tenantID string) (domainsync.Run, error) {
	reader.calls++
	reader.tenantID = tenantID
	return reader.run, reader.err
}

type syncRunEnqueuerStub struct {
	request domainsync.EnqueueRequest
	event   audit.Event
	run     domainsync.Run
	err     error
	calls   int
}

func (enqueuer *syncRunEnqueuerStub) EnqueueManualRunAudited(_ context.Context, request domainsync.EnqueueRequest, event audit.Event) (domainsync.Run, bool, error) {
	enqueuer.calls++
	enqueuer.request = request
	enqueuer.event = event
	return enqueuer.run, true, enqueuer.err
}

func TestSyncRunReaderReturnsCountsAndAuditsTenantOperator(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	reader := &syncRunReaderStub{run: domainsync.Run{
		ID: syncRunTestID, SourceID: "SYNTHETIC", DatasetID: "fixture", TenantID: httpTenantA,
		RunKey: "manual:2026-12-04", Status: domainsync.RunSucceeded, PartitionCount: 2,
		Partitions: []domainsync.PartitionProgress{{
			ID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", Key: "page:1", Status: domainsync.PartitionSucceeded,
			Attempts: 2, MaxAttempts: 3,
		}},
		Counts:   domainsync.Counts{Input: 10, Accepted: 8, Rejected: 2, Published: 8},
		Coverage: []byte(`{"window":"2026"}`), CreatedAt: time.Now().UTC(),
	}}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithSyncRuns(fakeReadinessChecker{}, verifier, tenants.NewService(&fakeTenantReader{}), auditLog, nil, reader)
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "source-operator", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"source_operator"}, "scope": "source:sync",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	request := httptest.NewRequest(http.MethodGet, "/v1/sync/runs/"+syncRunTestID+"?tenant_id="+httpTenantA, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"input":10`) ||
		!strings.Contains(response.Body.String(), `"partition_count":2`) ||
		!strings.Contains(response.Body.String(), `"attempts":2`) ||
		!strings.Contains(response.Body.String(), `"status":"succeeded"`) {
		t.Fatalf("authorized sync run response = %d %q", response.Code, response.Body.String())
	}
	if len(auditLog.events) != 1 || auditLog.events[0].Action != "sync.run.read" || auditLog.events[0].Outcome != audit.OutcomeAllowed || auditLog.events[0].TenantID != httpTenantA {
		t.Fatalf("sync run read was not audited: %#v", auditLog.events)
	}
	if reader.tenantID != httpTenantA {
		t.Fatalf("tenant scope was not passed to storage before reading: %q", reader.tenantID)
	}
}

func TestSyncRunReaderConcealsCrossTenantRuns(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	reader := &syncRunReaderStub{run: domainsync.Run{ID: syncRunTestID, TenantID: httpTenantB}}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithSyncRuns(fakeReadinessChecker{}, verifier, tenants.NewService(&fakeTenantReader{}), auditLog, nil, reader)
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "source-operator", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"source_operator"}, "scope": "source:sync",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	request := httptest.NewRequest(http.MethodGet, "/v1/sync/runs/"+syncRunTestID+"?tenant_id="+httpTenantB, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || strings.Contains(response.Body.String(), "run_key") || reader.calls != 0 {
		t.Fatalf("cross-tenant sync run was not concealed: %d %q", response.Code, response.Body.String())
	}
	if len(auditLog.events) != 1 || auditLog.events[0].Outcome != audit.OutcomeDenied || auditLog.events[0].ReasonCode != "policy_denied" {
		t.Fatalf("cross-tenant denial was not audited: %#v", auditLog.events)
	}
}

func TestSyncRunReaderRequiresSourceSyncScopeBeforeStorage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	reader := &syncRunReaderStub{run: domainsync.Run{ID: syncRunTestID, TenantID: httpTenantA}}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithSyncRuns(fakeReadinessChecker{}, verifier, tenants.NewService(&fakeTenantReader{}), auditLog, nil, reader)
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "reader", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"source_operator"}, "scope": "tenant:read",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	request := httptest.NewRequest(http.MethodGet, "/v1/sync/runs/"+syncRunTestID+"?tenant_id="+httpTenantA, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || reader.calls != 0 {
		t.Fatalf("read without source:sync scope status=%d calls=%d", response.Code, reader.calls)
	}
}

func TestSyncRunReaderMapsMissingRunAndAuditFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	reader := &syncRunReaderStub{err: domainsync.ErrNotFound}
	goodAudit := &memoryAudit{}
	router := NewSecureRouterWithSyncRuns(fakeReadinessChecker{}, verifier, tenants.NewService(&fakeTenantReader{}), goodAudit, nil, reader)
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "platform-admin", "actor_type": "user",
		"tenant_ids": []string{}, "roles": []string{"platform_admin"}, "scope": "source:sync",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	request := httptest.NewRequest(http.MethodGet, "/v1/sync/runs/"+syncRunTestID, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing run status = %d, want 404", response.Code)
	}
	failedAudit := &memoryAudit{err: errors.New("audit offline")}
	router = NewSecureRouterWithSyncRuns(fakeReadinessChecker{}, verifier, tenants.NewService(&fakeTenantReader{}), failedAudit, nil,
		&syncRunReaderStub{run: domainsync.Run{ID: syncRunTestID}})
	response = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodGet, "/v1/sync/runs/"+syncRunTestID, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	router.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("audit failure status = %d, want 503", response.Code)
	}
}

func TestSyncRunEnqueueRequiresTenantScopeAndIsAudited(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	reader := &syncRunReaderStub{}
	enqueuer := &syncRunEnqueuerStub{run: domainsync.Run{ID: syncRunTestID, Status: domainsync.RunQueued}}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithSyncRuns(fakeReadinessChecker{}, verifier, tenants.NewService(&fakeTenantReader{}), auditLog, nil, reader, enqueuer)
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "source-operator", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"source_operator"}, "scope": "source:sync",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	request := httptest.NewRequest(http.MethodPost, "/v1/source-syncs", strings.NewReader(`{"source_id":"SYNTHETIC","dataset_id":"private-fixture","partitions":["all"]}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Idempotency-Key", "request-idempotency-1234")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"state":"queued"`) ||
		enqueuer.calls != 1 || enqueuer.request.TenantID != httpTenantA || enqueuer.request.RunKey != "request-idempotency-1234" ||
		enqueuer.request.MaxAttempts != domainsync.MaxSyncAttempts {
		t.Fatalf("tenant sync enqueue = %d %q; request=%+v calls=%d", response.Code, response.Body.String(), enqueuer.request, enqueuer.calls)
	}
	if enqueuer.event.Action != "sync.run.enqueue" || enqueuer.event.Outcome != audit.OutcomeAllowed ||
		enqueuer.event.TenantID != httpTenantA || enqueuer.event.RequestID == "" {
		t.Fatalf("tenant sync enqueue did not carry its transactional audit event: %#v", enqueuer.event)
	}
	if len(auditLog.events) != 0 {
		t.Fatalf("successful enqueue was audited outside its transaction: %#v", auditLog.events)
	}
	request = httptest.NewRequest(http.MethodPost, "/v1/source-syncs", strings.NewReader(`{"source_id":"SYNTHETIC","dataset_id":"private-fixture","max_attempts":4}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Idempotency-Key", "request-idempotency-attempts")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || enqueuer.calls != 1 || len(auditLog.events) != 1 || auditLog.events[0].ReasonCode != "invalid_request" {
		t.Fatalf("invalid max attempts were not rejected before storage and audited: status=%d calls=%d events=%#v", response.Code, enqueuer.calls, auditLog.events)
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/source-syncs", strings.NewReader(`{"source_id":"SYNTHETIC","dataset_id":"private-fixture"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Tenant-ID", httpTenantB)
	request.Header.Set("Idempotency-Key", "request-idempotency-denied")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || enqueuer.calls != 1 || len(auditLog.events) != 2 || auditLog.events[1].Outcome != audit.OutcomeDenied {
		t.Fatalf("cross-tenant enqueue was not denied before storage: status=%d calls=%d events=%#v", response.Code, enqueuer.calls, auditLog.events)
	}
}

func TestSyncRunEnqueueMapsQueueAdmissionToAudited429(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, server, verifier := httpTestVerifier(t)
	defer server.Close()
	enqueuer := &syncRunEnqueuerStub{err: domainsync.ErrQueueFull}
	auditLog := &memoryAudit{}
	router := NewSecureRouterWithSyncRuns(fakeReadinessChecker{}, verifier, tenants.NewService(&fakeTenantReader{}), auditLog, nil,
		&syncRunReaderStub{}, enqueuer)
	now := time.Now().UTC().Truncate(time.Second)
	token := httpSignedToken(t, key, map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "source-operator", "actor_type": "user",
		"tenant_ids": []string{httpTenantA}, "roles": []string{"source_operator"}, "scope": "source:sync",
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	})
	request := httptest.NewRequest(http.MethodPost, "/v1/source-syncs", strings.NewReader(`{"source_id":"SYNTHETIC","dataset_id":"private-fixture"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Idempotency-Key", "request-idempotency-queue-full")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusTooManyRequests || !strings.Contains(response.Body.String(), `"code":"queue_full"`) ||
		len(auditLog.events) != 1 || auditLog.events[0].Outcome != audit.OutcomeDenied || auditLog.events[0].ReasonCode != "queue_full" {
		t.Fatalf("queue admission response was not audited as 429: status=%d body=%q events=%#v", response.Code, response.Body.String(), auditLog.events)
	}
}

var _ SyncRunReader = (*syncRunReaderStub)(nil)
var _ SyncRunEnqueuer = (*syncRunEnqueuerStub)(nil)
