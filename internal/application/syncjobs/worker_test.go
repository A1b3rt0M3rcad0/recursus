package syncjobs

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
)

type workerStore struct {
	claim       domainsync.Claim
	found       bool
	claimCalls  int
	complete    int
	fail        int
	heartbeats  int
	lastFailure domainsync.AttemptError
}

func (s *workerStore) ScheduleDue(context.Context, time.Time, []domainsync.AdapterKey) (int, error) {
	return 0, nil
}
func (s *workerStore) ClaimSupported(context.Context, string, time.Duration, domainsync.ClaimLimits, []domainsync.AdapterKey) (domainsync.Claim, bool, error) {
	s.claimCalls++
	return s.claim, s.found, nil
}
func (s *workerStore) Heartbeat(context.Context, domainsync.Claim, time.Duration) (time.Time, error) {
	s.heartbeats++
	return time.Now().Add(time.Minute), nil
}
func (s *workerStore) Complete(_ context.Context, _ domainsync.Claim, _ domainsync.Result) (domainsync.Run, error) {
	s.complete++
	return domainsync.Run{Status: domainsync.RunSucceeded}, nil
}
func (s *workerStore) Fail(_ context.Context, _ domainsync.Claim, failure domainsync.AttemptError, _ time.Time) (domainsync.FailureResult, error) {
	s.fail++
	s.lastFailure = failure
	return domainsync.FailureResult{Status: domainsync.PartitionRetryWait}, nil
}

func testClaim() domainsync.Claim {
	return domainsync.Claim{
		RunID: "run-id", PartitionID: "partition-id", SourceID: "SYNTHETIC", DatasetID: "unstable",
		RunKey: "daily:2026-12-04", PartitionKey: "page:1", WorkerID: "worker-a", Attempt: 1,
		MaxAttempts: 3, Cursor: []byte(`{}`), LeaseUntil: time.Now().Add(time.Minute),
	}
}

func TestRunOncePersistsRetryableFailure(t *testing.T) {
	store := &workerStore{claim: testClaim(), found: true}
	registry := NewRegistry()
	if err := registry.Register("SYNTHETIC", "unstable", HandlerFunc(func(context.Context, domainsync.Claim) (domainsync.Result, error) {
		return domainsync.Result{}, domainsync.AttemptError{Code: "rate_limited", HTTPStatus: 429, RetryAfter: time.Second}
	})); err != nil {
		t.Fatal(err)
	}
	worker := Worker{Store: store, Registry: registry, ID: "worker-a", LeaseDuration: 9 * time.Second}
	worked, err := worker.RunOnce(context.Background())
	if err != nil || !worked {
		t.Fatalf("RunOnce = worked %v, error %v", worked, err)
	}
	if store.fail != 1 || store.complete != 0 || store.lastFailure.HTTPStatus != 429 {
		t.Fatalf("unexpected retry handling: fail=%d complete=%d error=%+v", store.fail, store.complete, store.lastFailure)
	}
}

func TestRunOnceCompletesSyntheticPartition(t *testing.T) {
	store := &workerStore{claim: testClaim(), found: true}
	registry := NewRegistry()
	if err := registry.Register("SYNTHETIC", "unstable", HandlerFunc(func(_ context.Context, claim domainsync.Claim) (domainsync.Result, error) {
		if string(claim.Cursor) != `{}` {
			t.Fatalf("unexpected initial checkpoint: %s", claim.Cursor)
		}
		return domainsync.Result{
			NextCursor: []byte(`{"page":2}`),
			Counts:     domainsync.Counts{Input: 2, Accepted: 2, Published: 2},
		}, nil
	})); err != nil {
		t.Fatal(err)
	}
	worker := Worker{Store: store, Registry: registry, ID: "worker-a", LeaseDuration: 9 * time.Second}
	worked, err := worker.RunOnce(context.Background())
	if err != nil || !worked || store.complete != 1 || store.fail != 0 {
		t.Fatalf("RunOnce = worked %v, error %v, complete=%d, fail=%d", worked, err, store.complete, store.fail)
	}
}

func TestRunOnceWithEmptyRegistryLeavesJobsUnclaimed(t *testing.T) {
	store := &workerStore{claim: testClaim(), found: true}
	worker := Worker{Store: store, Registry: NewRegistry(), ID: "worker-a", LeaseDuration: 9 * time.Second}
	worked, err := worker.RunOnce(context.Background())
	if err != nil || worked || store.claimCalls != 0 || store.fail != 0 {
		t.Fatalf("worker with no registered handlers claimed jobs: worked=%v error=%v calls=%d failures=%d", worked, err, store.claimCalls, store.fail)
	}
}

func TestRunOnceLeavesLeaseForRecoveryAfterShutdown(t *testing.T) {
	store := &workerStore{claim: testClaim(), found: true}
	registry := NewRegistry()
	if err := registry.Register("SYNTHETIC", "unstable", HandlerFunc(func(ctx context.Context, _ domainsync.Claim) (domainsync.Result, error) {
		<-ctx.Done()
		return domainsync.Result{}, ctx.Err()
	})); err != nil {
		t.Fatal(err)
	}
	worker := Worker{Store: store, Registry: registry, ID: "worker-a", LeaseDuration: 9 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()
	worked, err := worker.RunOnce(ctx)
	if err != nil || !worked || store.fail != 0 || store.complete != 0 {
		t.Fatalf("shutdown must leave recovery to lease expiry: worked=%v err=%v fail=%d complete=%d", worked, err, store.fail, store.complete)
	}
}

func TestRegistryRejectsDuplicateHandlerAndInvalidInput(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register("", "dataset", HandlerFunc(func(context.Context, domainsync.Claim) (domainsync.Result, error) { return domainsync.Result{}, nil })); !errors.Is(err, domainsync.ErrInvalid) {
		t.Fatalf("empty source id registration error = %v", err)
	}
	noOp := HandlerFunc(func(context.Context, domainsync.Claim) (domainsync.Result, error) { return domainsync.Result{}, nil })
	if err := registry.Register("SYNTHETIC", "unstable", noOp); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("SYNTHETIC", "unstable", noOp); err == nil {
		t.Fatal("duplicate adapter registration accepted")
	}
}

func TestParseRetryAfterSupportsSecondsAndHTTPDates(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	if got := ParseRetryAfter("7", now); got != 7*time.Second {
		t.Fatalf("seconds Retry-After = %s", got)
	}
	if got := ParseRetryAfter(now.Add(30*time.Second).Format(http.TimeFormat), now); got != 30*time.Second {
		t.Fatalf("date Retry-After = %s", got)
	}
	if got := ParseRetryAfter(now.Add(-time.Second).Format(http.TimeFormat), now); got != 0 {
		t.Fatalf("past Retry-After = %s", got)
	}
	if got := ParseRetryAfter("999999", now); got != 24*time.Hour {
		t.Fatalf("Retry-After was not bounded: %s", got)
	}
	if got := ParseRetryAfter("not-a-date", now); got != 0 {
		t.Fatalf("invalid Retry-After = %s", got)
	}
}
