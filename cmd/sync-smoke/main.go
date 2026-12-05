package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	applicationsync "github.com/A1b3rt0M3rcad0/recursus/internal/application/syncjobs"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	sourceID  = "SMOKE-SYNC"
	datasetID = "unstable-source"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL: scheduler smoke:", err)
		os.Exit(1)
	}
	fmt.Println("PASS: registered-handler cadence, tenant admission, concurrent admission and quotas, transactional audit, retry states, auth fail-fast, atomic checkpoint, crash recovery, idempotent replay and snapshots")
}

func run() error {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return errors.New("create smoke database pool")
	}
	defer pool.Close()
	store := postgres.NewSyncStore(pool)
	if err := exerciseSchedulerDue(ctx, store); err != nil {
		return err
	}
	if err := exerciseUnstableReplay(ctx, store); err != nil {
		return err
	}
	if err := exerciseRunRetryWaitStatus(ctx, store, pool); err != nil {
		return err
	}
	previousSnapshot, err := exercisePartialSnapshot(ctx, store)
	if err != nil {
		return err
	}
	if err := exerciseFailedCommit(ctx, store, previousSnapshot); err != nil {
		return err
	}
	currentSnapshot, err := store.GetCurrentSnapshotRunID(ctx, sourceID, datasetID, "")
	if err != nil || currentSnapshot == previousSnapshot {
		return errors.New("completed run did not atomically promote its snapshot")
	}
	if err := exercisePermanentFailurePreservesSnapshot(ctx, store, currentSnapshot); err != nil {
		return err
	}
	if err := exerciseConcurrentClaims(ctx, store); err != nil {
		return err
	}
	if err := exerciseSourceQuota(ctx, store); err != nil {
		return err
	}
	if err := exerciseConcurrentQuotas(ctx, store); err != nil {
		return err
	}
	if err := exerciseAuthenticationFailureStopsRun(ctx, store, pool); err != nil {
		return err
	}
	if err := exerciseLeaseRestartAndDeadLetter(ctx, store, pool); err != nil {
		return err
	}
	if err := exerciseCrashAtMaxAttempts(ctx, store, pool); err != nil {
		return err
	}
	if err := exerciseQueueAdmission(ctx, pool); err != nil {
		return err
	}
	if err := exerciseConcurrentQueueAdmission(ctx, pool); err != nil {
		return err
	}
	if err := exerciseTenantEnqueue(ctx, store); err != nil {
		return err
	}
	if err := exerciseAuditedEnqueueRollback(ctx, store); err != nil {
		return err
	}
	return nil
}

func exerciseUnstableReplay(ctx context.Context, store postgres.SyncStore) error {
	request := newRequest("smoke:unstable-replay", []string{"page:1", "page:2"})
	run, created, err := store.EnqueueRun(ctx, request)
	if err != nil || !created {
		return errors.New("could not enqueue synthetic source run")
	}
	var firstPageAttempts atomic.Int32
	registry := applicationsync.NewRegistry()
	if err := registry.Register(sourceID, datasetID, applicationsync.HandlerFunc(func(_ context.Context, claim domainsync.Claim) (domainsync.Result, error) {
		if claim.PartitionKey == "page:1" && firstPageAttempts.Add(1) == 1 {
			return domainsync.Result{}, domainsync.AttemptError{Code: "rate_limited", HTTPStatus: 429, RetryAfter: 50 * time.Millisecond}
		}
		return domainsync.Result{
			NextCursor: []byte(`{"page":"complete"}`),
			Counts:     domainsync.Counts{Input: 2, Accepted: 2, Published: 2},
		}, nil
	})); err != nil {
		return err
	}
	if err := registry.Register(sourceID, "scheduled-fixture", applicationsync.HandlerFunc(func(context.Context, domainsync.Claim) (domainsync.Result, error) {
		return domainsync.Result{NextCursor: []byte(`{"scheduled":true}`), Counts: domainsync.Counts{Input: 1, Accepted: 1, Published: 1}}, nil
	})); err != nil {
		return err
	}
	worker := applicationsync.Worker{Store: store, Registry: registry, ID: "sync-smoke", LeaseDuration: 9 * time.Second, PollInterval: 20 * time.Millisecond}
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := worker.RunOnce(ctx); err != nil {
			return err
		}
		current, err := store.GetRun(ctx, run.ID, "")
		if err != nil {
			return err
		}
		if current.Status == domainsync.RunSucceeded {
			if current.PartitionCount != 2 || current.Counts.Input != 4 || current.Counts.Accepted != 4 || current.Counts.Published != 4 || firstPageAttempts.Load() != 2 {
				return errors.New("synthetic retries or execution counts were not idempotent")
			}
			break
		}
		if current.Status == domainsync.RunFailed || current.Status == domainsync.RunDeadLetter {
			return errors.New("synthetic replay ended in a terminal state")
		}
		time.Sleep(20 * time.Millisecond)
	}
	current, err := store.GetRun(ctx, run.ID, "")
	if err != nil || current.Status != domainsync.RunSucceeded {
		return errors.New("synthetic retry did not complete before its deadline")
	}
	if len(current.Partitions) != 2 || current.Partitions[0].Key != "page:1" ||
		current.Partitions[0].Attempts != 2 || current.Partitions[0].MaxAttempts != 3 ||
		current.Partitions[0].Status != domainsync.PartitionSucceeded {
		return errors.New("partition attempts and terminal status were not exposed")
	}
	replayed, created, err := store.EnqueueRun(ctx, request)
	if err != nil || created || replayed.ID != run.ID || replayed.PartitionCount != 2 {
		return errors.New("idempotent run replay created duplicate partitions")
	}
	for _, key := range []string{"page:1", "page:2"} {
		cursor, err := store.GetCheckpoint(ctx, sourceID, datasetID, "", key)
		var checkpoint map[string]string
		if err != nil || json.Unmarshal(cursor, &checkpoint) != nil || checkpoint["page"] != "complete" {
			return errors.New("successful replay did not persist its checkpoint")
		}
	}
	return nil
}

func exerciseRunRetryWaitStatus(ctx context.Context, store postgres.SyncStore, pool *pgxpool.Pool) error {
	run, _, err := store.EnqueueRun(ctx, newRequest("smoke:retry-wait-status", []string{"retry:only"}))
	if err != nil {
		return err
	}
	claim, found, err := store.Claim(ctx, "retry-wait-worker", 9*time.Second, domainsync.ClaimLimits{})
	if err != nil || !found || claim.RunID != run.ID {
		return errors.New("could not claim synthetic retry-wait partition")
	}
	failure, err := store.Fail(ctx, claim, domainsync.AttemptError{
		Code: "rate_limited", HTTPStatus: 429, RetryAfter: time.Minute,
	}, time.Now().UTC())
	if err != nil || failure.Status != domainsync.PartitionRetryWait || failure.RunStatus != domainsync.RunRetryWait {
		return errors.New("run status did not reflect a partition waiting for retry")
	}
	observed, err := store.GetRun(ctx, run.ID, "")
	if err != nil || observed.Status != domainsync.RunRetryWait || observed.Partitions[0].Status != domainsync.PartitionRetryWait {
		return errors.New("retry-wait status was not visible on the run and partition")
	}
	if err := makePartitionAvailable(ctx, pool, observed.Partitions[0].ID); err != nil {
		return err
	}
	resume, found, err := store.Claim(ctx, "retry-resume-worker", 9*time.Second, domainsync.ClaimLimits{})
	if err != nil || !found || resume.RunID != run.ID {
		return errors.New("retry-wait partition did not become claimable after its delay")
	}
	if _, err := store.Complete(ctx, resume, domainsync.Result{
		NextCursor: []byte(`{"retry":"complete"}`), Counts: domainsync.Counts{Input: 1, Accepted: 1, Published: 1},
	}); err != nil {
		return errors.New("retry-wait partition could not settle successfully")
	}
	return nil
}

func exerciseAuditedEnqueueRollback(ctx context.Context, store postgres.SyncStore) error {
	request := newRequest("smoke:audit-rollback", []string{"audit:partition"})
	request.DatasetID = "private-fixture"
	request.TenantID = "11111111-1111-4111-8111-111111111111"
	_, _, err := store.EnqueueManualRunAudited(ctx, request, audit.Event{
		RequestID: "invalid", Transport: "rest", ActorSubject: "smoke-operator", ActorType: "user",
		TenantID: request.TenantID, Action: "sync.run.enqueue", ResourceType: "sync-run",
		Outcome: audit.OutcomeAllowed, ReasonCode: "success",
	})
	if !errors.Is(err, audit.ErrInvalidEvent) {
		return errors.New("invalid transactional audit event was unexpectedly accepted")
	}
	if _, created, err := store.EnqueueManualRun(ctx, request); err != nil || !created {
		return errors.New("enqueue remained committed after its audit record failed")
	}
	return nil
}

func exerciseQueueAdmission(ctx context.Context, pool *pgxpool.Pool) error {
	store := postgres.NewSyncStoreWithAdmissionLimits(pool, domainsync.AdmissionLimits{
		MaxActivePartitionsPerSource: 2,
		MaxActivePartitionsPerTenant: 1,
	})
	private := newRequest("smoke:admission-private", []string{"private:1"})
	private.SourceID = "SMOKE-ADMISSION"
	private.DatasetID = "private-fixture"
	private.TenantID = "11111111-1111-4111-8111-111111111111"
	event := audit.Event{
		RequestID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Transport: "rest", ActorSubject: "smoke-operator", ActorType: "user",
		TenantID: private.TenantID, Action: "sync.run.enqueue", ResourceType: "sync-run",
		Outcome: audit.OutcomeAllowed, ReasonCode: "success",
	}
	run, created, err := store.EnqueueManualRunAudited(ctx, private, event)
	if err != nil || !created || run.TenantID != private.TenantID {
		return errors.New("audited private enqueue did not use the scoped queue transaction")
	}
	replayed, created, err := store.EnqueueManualRunAudited(ctx, private, event)
	if err != nil || created || replayed.ID != run.ID {
		return errors.New("idempotent replay was rejected after reaching the queue limit")
	}
	private.RunKey = "smoke:admission-tenant-full"
	if _, _, err := store.EnqueueManualRun(ctx, private); !errors.Is(err, domainsync.ErrQueueFull) {
		return errors.New("tenant active-partition admission limit was not enforced")
	}

	public := newRequest("smoke:admission-public", []string{"public:1"})
	public.SourceID = "SMOKE-ADMISSION"
	public.DatasetID = "public-fixture"
	if _, created, err := store.EnqueueManualRun(ctx, public); err != nil || !created {
		return errors.New("public run could not use remaining source admission capacity")
	}
	public.RunKey = "smoke:admission-source-full"
	if _, _, err := store.EnqueueManualRun(ctx, public); !errors.Is(err, domainsync.ErrQueueFull) {
		return errors.New("source active-partition admission limit was not enforced")
	}
	return nil
}

func exerciseConcurrentQueueAdmission(ctx context.Context, pool *pgxpool.Pool) error {
	store := postgres.NewSyncStoreWithAdmissionLimits(pool, domainsync.AdmissionLimits{
		MaxActivePartitionsPerSource: 1,
		MaxActivePartitionsPerTenant: 1,
	})
	const workers = 8
	start := make(chan struct{})
	var wait sync.WaitGroup
	var mu sync.Mutex
	accepted, full, unexpected := 0, 0, 0
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			<-start
			request := newRequest(fmt.Sprintf("smoke:admission-race:%d", index), []string{fmt.Sprintf("partition:%d", index)})
			request.SourceID = "SMOKE-ADMISSION-RACE"
			request.DatasetID = "public-fixture"
			_, created, err := store.EnqueueManualRun(ctx, request)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, domainsync.ErrQueueFull):
				full++
			case err != nil || !created:
				unexpected++
			default:
				accepted++
			}
		}(index)
	}
	close(start)
	wait.Wait()
	if accepted != 1 || full != workers-1 || unexpected != 0 {
		return fmt.Errorf("concurrent admission accepted %d runs, rejected %d, unexpected %d", accepted, full, unexpected)
	}
	return nil
}

func exerciseSchedulerDue(ctx context.Context, store postgres.SyncStore) error {
	now := time.Now().UTC()
	created, err := store.ScheduleDue(ctx, now, nil)
	if err != nil || created != 0 {
		return errors.New("scheduler enqueued a dataset without a registered handler")
	}
	registered := []domainsync.AdapterKey{{SourceID: sourceID, DatasetID: "scheduled-fixture"}}
	created, err = store.ScheduleDue(ctx, now, registered)
	if err != nil || created != 1 {
		return errors.New("daily cadence did not enqueue the verified synthetic dataset")
	}
	created, err = store.ScheduleDue(ctx, now, registered)
	if err != nil || created != 0 {
		return errors.New("daily cadence duplicated its run window")
	}
	return nil
}

func exerciseTenantEnqueue(ctx context.Context, store postgres.SyncStore) error {
	request := newRequest("smoke:private-tenant-run", []string{"private:all"})
	request.DatasetID = "private-fixture"
	request.TenantID = "11111111-1111-4111-8111-111111111111"
	run, created, err := store.EnqueueManualRun(ctx, request)
	if err != nil || !created || run.TenantID != request.TenantID {
		return errors.New("tenant-scoped private dataset run was not enqueued")
	}
	visible, err := store.GetRun(ctx, run.ID, request.TenantID)
	if err != nil || visible.ID != run.ID || visible.PartitionCount != 1 {
		return errors.New("tenant-scoped RLS did not expose the authorized run and partitions")
	}
	if _, err := store.GetRun(ctx, run.ID, "22222222-2222-4222-8222-222222222222"); !errors.Is(err, domainsync.ErrNotFound) {
		return errors.New("tenant-scoped RLS exposed another tenant's run")
	}
	if _, err := store.GetRun(ctx, run.ID, ""); !errors.Is(err, domainsync.ErrNotFound) {
		return errors.New("public run query returned a private tenant run")
	}
	publicRequest := request
	publicRequest.RunKey = "smoke:private-run-on-public-dataset"
	publicRequest.DatasetID = datasetID
	if _, _, err := store.EnqueueManualRun(ctx, publicRequest); !errors.Is(err, domainsync.ErrNotFound) {
		return errors.New("tenant-scoped request was allowed for a public dataset")
	}
	publicRequest.RunKey = "smoke:public-platform-run"
	publicRequest.TenantID = ""
	publicRequest.DatasetID = datasetID
	if _, created, err := store.EnqueueManualRun(ctx, publicRequest); err != nil || !created {
		return errors.New("platform-scoped public dataset run was not enqueued")
	}
	return nil
}

func exerciseFailedCommit(ctx context.Context, store postgres.SyncStore, previousSnapshot string) error {
	run, _, err := store.EnqueueRun(ctx, newRequest("smoke:commit-rollback", []string{"commit:1"}))
	if err != nil {
		return err
	}
	claim, found, err := store.Claim(ctx, "commit-worker", 9*time.Second, domainsync.ClaimLimits{})
	if err != nil || !found || claim.RunID != run.ID {
		return errors.New("could not claim synthetic commit failure partition")
	}
	result := domainsync.Result{NextCursor: []byte(`{"commit":"ok"}`), Counts: domainsync.Counts{Input: 1, Accepted: 1, Published: 1}}
	if _, err := store.CompleteWithApply(ctx, claim, result, func(context.Context, pgx.Tx) error { return errors.New("synthetic publish transaction failure") }); err == nil {
		return errors.New("synthetic publish failure unexpectedly committed")
	}
	if _, err := store.GetCheckpoint(ctx, sourceID, datasetID, "", "commit:1"); !errors.Is(err, domainsync.ErrNotFound) {
		return errors.New("checkpoint advanced after the publish transaction failed")
	}
	if previousSnapshot != "" {
		current, err := store.GetCurrentSnapshotRunID(ctx, sourceID, datasetID, "")
		if err != nil || current != previousSnapshot {
			return errors.New("failed transaction replaced the prior current snapshot")
		}
	}
	if _, err := store.Complete(ctx, claim, result); err != nil {
		return errors.New("partition could not resume after a rolled back publish")
	}
	return nil
}

func exercisePartialSnapshot(ctx context.Context, store postgres.SyncStore) (string, error) {
	previous, err := store.GetCurrentSnapshotRunID(ctx, sourceID, datasetID, "")
	if err != nil {
		return "", err
	}
	run, _, err := store.EnqueueRun(ctx, newRequest("smoke:partial-snapshot", []string{"refresh:1", "refresh:2"}))
	if err != nil {
		return "", err
	}
	registry := applicationsync.NewRegistry()
	if err := registry.Register(sourceID, datasetID, applicationsync.HandlerFunc(func(context.Context, domainsync.Claim) (domainsync.Result, error) {
		return domainsync.Result{NextCursor: []byte(`{"refreshed":true}`), Counts: domainsync.Counts{Input: 1, Accepted: 1, Published: 1}}, nil
	})); err != nil {
		return "", err
	}
	worker := applicationsync.Worker{Store: store, Registry: registry, ID: "partial-snapshot-worker", LeaseDuration: 9 * time.Second}
	worked, err := worker.RunOnce(ctx)
	if err != nil || !worked {
		return "", errors.New("could not complete the first synthetic partition")
	}
	partial, err := store.GetRun(ctx, run.ID, "")
	if err != nil || partial.Status != domainsync.RunRunning {
		return "", errors.New("partially completed run was not left in progress")
	}
	current, err := store.GetCurrentSnapshotRunID(ctx, sourceID, datasetID, "")
	if err != nil || current != previous {
		return "", errors.New("partial run replaced the previous current snapshot")
	}
	worked, err = worker.RunOnce(ctx)
	if err != nil || !worked {
		return "", errors.New("could not complete the final synthetic partition")
	}
	completed, err := store.GetRun(ctx, run.ID, "")
	if err != nil || completed.Status != domainsync.RunSucceeded {
		return "", errors.New("complete synthetic refresh did not succeed")
	}
	current, err = store.GetCurrentSnapshotRunID(ctx, sourceID, datasetID, "")
	if err != nil || current != run.ID {
		return "", errors.New("complete run did not promote its snapshot")
	}
	return current, nil
}

func exercisePermanentFailurePreservesSnapshot(ctx context.Context, store postgres.SyncStore, snapshotID string) error {
	run, _, err := store.EnqueueRun(ctx, newRequest("smoke:permanent-failure", []string{"failure:422", "failure:sibling"}))
	if err != nil {
		return err
	}
	claim, found, err := store.Claim(ctx, "failure-worker", 9*time.Second, domainsync.ClaimLimits{})
	if err != nil || !found || claim.RunID != run.ID {
		return errors.New("could not claim synthetic permanent failure partition")
	}
	failedPartitionKey := claim.PartitionKey
	if _, err := store.Fail(ctx, claim, domainsync.AttemptError{Code: "schema_invalid", HTTPStatus: 422}, time.Now().UTC()); err != nil {
		return err
	}
	partial, err := store.GetRun(ctx, run.ID, "")
	if err != nil || partial.Status != domainsync.RunRunning {
		return errors.New("terminal partition failure stopped its pending sibling")
	}
	registry := applicationsync.NewRegistry()
	if err := registry.Register(sourceID, datasetID, applicationsync.HandlerFunc(func(context.Context, domainsync.Claim) (domainsync.Result, error) {
		return domainsync.Result{NextCursor: []byte(`{"sibling":"complete"}`), Counts: domainsync.Counts{Input: 1, Accepted: 1, Published: 1}}, nil
	})); err != nil {
		return err
	}
	worker := applicationsync.Worker{Store: store, Registry: registry, ID: "failure-sibling-worker", LeaseDuration: 9 * time.Second}
	worked, err := worker.RunOnce(ctx)
	if err != nil || !worked {
		return errors.New("terminal partition failure orphaned its sibling")
	}
	completed, err := store.GetRun(ctx, run.ID, "")
	if err != nil || completed.Status != domainsync.RunFailed {
		return errors.New("run did not become terminal after all partitions settled")
	}
	current, err := store.GetCurrentSnapshotRunID(ctx, sourceID, datasetID, "")
	if err != nil || current != snapshotID {
		return errors.New("failed run replaced the previous published snapshot")
	}
	if _, err := store.GetCheckpoint(ctx, sourceID, datasetID, "", failedPartitionKey); !errors.Is(err, domainsync.ErrNotFound) {
		return errors.New("permanently failed run advanced its cursor")
	}
	return nil
}

func exerciseAuthenticationFailureStopsRun(ctx context.Context, store postgres.SyncStore, pool *pgxpool.Pool) error {
	run, _, err := store.EnqueueRun(ctx, newRequest("smoke:auth-failure-stops-run", []string{"auth:1", "auth:2"}))
	if err != nil {
		return err
	}
	claim, found, err := store.Claim(ctx, "auth-failure-worker", 9*time.Second, domainsync.ClaimLimits{})
	if err != nil || !found || claim.RunID != run.ID {
		return errors.New("could not claim synthetic authentication failure partition")
	}
	sibling, found, err := store.Claim(ctx, "auth-failure-sibling-worker", 9*time.Second, domainsync.ClaimLimits{})
	if err != nil || !found || sibling.RunID != run.ID || sibling.PartitionID == claim.PartitionID {
		return errors.New("could not claim a second active authentication failure sibling")
	}
	failure, err := store.Fail(ctx, claim, domainsync.AttemptError{Code: "authentication_rejected", HTTPStatus: 403}, time.Now().UTC())
	if err != nil || failure.Status != domainsync.PartitionFailed || failure.RunStatus != domainsync.RunRunning {
		return errors.New("authentication rejection did not stop new work while active sibling settles")
	}
	if _, found, err := store.Claim(ctx, "auth-failure-no-retry-worker", 9*time.Second, domainsync.ClaimLimits{}); err != nil || found {
		return errors.New("authentication rejection allowed another partition claim")
	}
	if err := expireLease(ctx, pool, sibling.PartitionID); err != nil {
		return err
	}
	if _, found, err := store.Claim(ctx, "auth-failure-recovery-worker", 9*time.Second, domainsync.ClaimLimits{}); err != nil || found {
		return errors.New("expired authentication sibling was re-claimed")
	}
	observed, err := store.GetRun(ctx, run.ID, "")
	if err != nil || observed.Status != domainsync.RunFailed || len(observed.Partitions) != 2 {
		return errors.New("expired authentication sibling left the run non-terminal")
	}
	for _, partition := range observed.Partitions {
		if partition.Status != domainsync.PartitionFailed {
			return errors.New("authentication rejection left an eligible or active sibling")
		}
		if partition.Key == sibling.PartitionKey && partition.LastErrorCode != "run_stopped_authentication" {
			return errors.New("expired authentication sibling did not record its stop reason")
		}
	}
	return nil
}

func exerciseConcurrentClaims(ctx context.Context, store postgres.SyncStore) error {
	run, _, err := store.EnqueueRun(ctx, newRequest("smoke:concurrent-claim", []string{"exclusive:1"}))
	if err != nil {
		return err
	}
	const workers = 12
	start := make(chan struct{})
	var wait sync.WaitGroup
	var mu sync.Mutex
	var claims []domainsync.Claim
	var failures int
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			<-start
			claim, found, err := store.Claim(ctx, fmt.Sprintf("parallel-%d", index), 9*time.Second, domainsync.ClaimLimits{})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures++
			} else if found && claim.RunID == run.ID {
				claims = append(claims, claim)
			}
		}(index)
	}
	close(start)
	wait.Wait()
	if failures != 0 || len(claims) != 1 {
		return errors.New("concurrent workers claimed one partition more than once")
	}
	if _, err := store.Fail(ctx, claims[0], domainsync.AttemptError{Code: "synthetic_invalid", HTTPStatus: 422}, time.Now().UTC()); err != nil {
		return err
	}
	return nil
}

func exerciseSourceQuota(ctx context.Context, store postgres.SyncStore) error {
	firstRun, _, err := store.EnqueueRun(ctx, newRequest("smoke:quota:first", []string{"quota:first"}))
	if err != nil {
		return err
	}
	secondRun, _, err := store.EnqueueRun(ctx, newRequest("smoke:quota:second", []string{"quota:second"}))
	if err != nil {
		return err
	}
	limits := domainsync.ClaimLimits{MaxPerSource: 1}
	first, found, err := store.Claim(ctx, "quota-worker-a", 9*time.Second, limits)
	if err != nil || !found || first.RunID != firstRun.ID {
		return errors.New("source quota did not claim the first run")
	}
	if _, found, err := store.Claim(ctx, "quota-worker-b", 9*time.Second, limits); err != nil || found {
		return errors.New("source quota allowed a second active run")
	}
	if _, err := store.Fail(ctx, first, domainsync.AttemptError{Code: "synthetic_invalid", HTTPStatus: 422}, time.Now().UTC()); err != nil {
		return err
	}
	second, found, err := store.Claim(ctx, "quota-worker-b", 9*time.Second, limits)
	if err != nil || !found || second.RunID != secondRun.ID {
		return errors.New("source quota was not released after the first run stopped")
	}
	_, err = store.Fail(ctx, second, domainsync.AttemptError{Code: "synthetic_invalid", HTTPStatus: 422}, time.Now().UTC())
	return err
}

func exerciseConcurrentQuotas(ctx context.Context, store postgres.SyncStore) error {
	request := newRequest("smoke:quota:source-concurrent", []string{"source:1", "source:2", "source:3", "source:4"})
	if err := exerciseConcurrentQuotaFor(ctx, store, request, domainsync.ClaimLimits{MaxPerSource: 1}, "source-quota"); err != nil {
		return err
	}
	tenantRequest := newRequest("smoke:quota:tenant-concurrent", []string{"tenant:1", "tenant:2", "tenant:3", "tenant:4"})
	tenantRequest.TenantID = "11111111-1111-4111-8111-111111111111"
	if err := exerciseConcurrentQuotaFor(ctx, store, tenantRequest, domainsync.ClaimLimits{MaxPerTenant: 1}, "tenant-quota"); err != nil {
		return err
	}
	return nil
}

func exerciseConcurrentQuotaFor(ctx context.Context, store postgres.SyncStore, request domainsync.EnqueueRequest,
	limits domainsync.ClaimLimits, prefix string) error {
	run, created, err := store.EnqueueRun(ctx, request)
	if err != nil || !created {
		return errors.New("could not enqueue concurrent quota fixture")
	}
	const workers = 8
	start := make(chan struct{})
	var wait sync.WaitGroup
	var mu sync.Mutex
	var claims []domainsync.Claim
	var failures int
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			<-start
			claim, found, err := store.Claim(ctx, fmt.Sprintf("%s-%d", prefix, index), 9*time.Second, limits)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures++
			} else if found && claim.RunID == run.ID {
				claims = append(claims, claim)
			}
		}(index)
	}
	close(start)
	wait.Wait()
	if failures != 0 || len(claims) != 1 {
		return fmt.Errorf("concurrent %s quota allowed %d active claims (failures=%d)", prefix, len(claims), failures)
	}
	claim := claims[0]
	var found bool
	for completed := 0; completed < len(request.Partitions); completed++ {
		if claim.RunID != run.ID {
			return fmt.Errorf("concurrent %s quota claimed a different run", prefix)
		}
		if _, err := store.Fail(ctx, claim, domainsync.AttemptError{Code: "synthetic_invalid", HTTPStatus: 422}, time.Now().UTC()); err != nil {
			return err
		}
		if completed+1 < len(request.Partitions) {
			claim, found, err = store.Claim(ctx, prefix+"-sequential", 9*time.Second, limits)
			if err != nil || !found {
				return fmt.Errorf("%s quota did not release after a failed partition", prefix)
			}
		}
	}
	return nil
}

func exerciseLeaseRestartAndDeadLetter(ctx context.Context, store postgres.SyncStore, pool *pgxpool.Pool) error {
	run, _, err := store.EnqueueRun(ctx, newRequest("smoke:lease-restart", []string{"crash:1"}))
	if err != nil {
		return err
	}
	first, found, err := store.Claim(ctx, "crashed-worker", 9*time.Second, domainsync.ClaimLimits{})
	if err != nil || !found || first.RunID != run.ID {
		return errors.New("could not claim synthetic crash partition")
	}
	if err := expireLease(ctx, pool, first.PartitionID); err != nil {
		return err
	}
	resumed, found, err := store.Claim(ctx, "restarted-worker", 9*time.Second, domainsync.ClaimLimits{})
	if err != nil || !found || resumed.RunID != run.ID || resumed.Attempt != 2 || string(resumed.Cursor) != `{}` {
		return errors.New("expired lease did not recover the partition from its last committed checkpoint")
	}
	if _, err := store.Fail(ctx, resumed, domainsync.AttemptError{Code: "upstream_unavailable", HTTPStatus: 503}, time.Now().UTC()); err != nil {
		return err
	}
	if err := makePartitionAvailable(ctx, pool, resumed.PartitionID); err != nil {
		return err
	}
	last, found, err := store.Claim(ctx, "last-attempt-worker", 9*time.Second, domainsync.ClaimLimits{})
	if err != nil || !found || last.Attempt != 3 {
		return errors.New("retry count did not reach the configured maximum")
	}
	failure, err := store.Fail(ctx, last, domainsync.AttemptError{Code: "upstream_unavailable", HTTPStatus: 503}, time.Now().UTC())
	if err != nil || failure.Status != domainsync.PartitionDeadLetter || failure.RunStatus != domainsync.RunDeadLetter {
		return errors.New("retry exhaustion did not route the partition to the dead letter state")
	}
	if _, err := store.GetCheckpoint(ctx, sourceID, datasetID, "", "crash:1"); !errors.Is(err, domainsync.ErrNotFound) {
		return errors.New("recovered but failed partition advanced its cursor")
	}
	return nil
}

func exerciseCrashAtMaxAttempts(ctx context.Context, store postgres.SyncStore, pool *pgxpool.Pool) error {
	previousSnapshot, err := store.GetCurrentSnapshotRunID(ctx, sourceID, datasetID, "")
	if err != nil {
		return err
	}
	request := newRequest("smoke:crash-at-max", []string{"crash:max-attempt"})
	request.MaxAttempts = 1
	run, _, err := store.EnqueueRun(ctx, request)
	if err != nil {
		return err
	}
	claim, found, err := store.Claim(ctx, "crashed-at-max-worker", 9*time.Second, domainsync.ClaimLimits{})
	if err != nil || !found || claim.RunID != run.ID || claim.Attempt != 1 {
		return errors.New("could not claim final allowed attempt")
	}
	if err := expireLease(ctx, pool, claim.PartitionID); err != nil {
		return err
	}
	if _, found, err := store.Claim(ctx, "recovery-at-max-worker", 9*time.Second, domainsync.ClaimLimits{}); err != nil || found {
		return errors.New("expired lease exceeded the configured maximum attempts")
	}
	completed, err := store.GetRun(ctx, run.ID, "")
	if err != nil || completed.Status != domainsync.RunDeadLetter || len(completed.Partitions) != 1 ||
		completed.Partitions[0].Attempts != 1 || completed.Partitions[0].Status != domainsync.PartitionDeadLetter {
		return errors.New("crash at maximum attempts was not dead-lettered")
	}
	currentSnapshot, err := store.GetCurrentSnapshotRunID(ctx, sourceID, datasetID, "")
	if err != nil || currentSnapshot != previousSnapshot {
		return errors.New("crash at maximum attempts replaced the prior snapshot")
	}
	if _, err := store.GetCheckpoint(ctx, sourceID, datasetID, "", "crash:max-attempt"); !errors.Is(err, domainsync.ErrNotFound) {
		return errors.New("crash at maximum attempts advanced the cursor")
	}
	return nil
}

func expireLease(ctx context.Context, pool *pgxpool.Pool, partitionID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.platform_admin', 'true', true)`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE sync_partition_lease SET lease_expires_at = clock_timestamp() - interval '1 second' WHERE partition_id = $1::uuid`, partitionID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func makePartitionAvailable(ctx context.Context, pool *pgxpool.Pool, partitionID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.platform_admin', 'true', true)`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE sync_partition SET available_at = clock_timestamp() WHERE id = $1::uuid`, partitionID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func newRequest(runKey string, partitions []string) domainsync.EnqueueRequest {
	return domainsync.EnqueueRequest{
		SourceID: sourceID, DatasetID: datasetID, RunKey: runKey,
		Partitions: partitions, MaxAttempts: domainsync.MaxSyncAttempts, Coverage: []byte(`{"synthetic":true}`),
	}
}
