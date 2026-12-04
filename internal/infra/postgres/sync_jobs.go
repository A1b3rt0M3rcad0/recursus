package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
	_ "time/tzdata"

	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var syncErrorCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_.:-]{0,63}$`)

type SyncStore struct {
	pool *pgxpool.Pool
}

type PartitionCommit func(context.Context, pgx.Tx) error

func NewSyncStore(pool *pgxpool.Pool) SyncStore {
	return SyncStore{pool: pool}
}

func (store SyncStore) EnqueueRun(ctx context.Context, request domainsync.EnqueueRequest) (domainsync.Run, bool, error) {
	if request.MaxAttempts == 0 {
		request.MaxAttempts = 3
	}
	if request.Validate() != nil {
		return domainsync.Run{}, false, domainsync.ErrInvalid
	}
	hash, err := domainsync.RequestHash(request)
	if err != nil {
		return domainsync.Run{}, false, err
	}
	coverage := request.Coverage
	if len(coverage) == 0 {
		coverage = json.RawMessage(`{}`)
	}
	tx, err := store.beginWorkerTx(ctx)
	if err != nil {
		return domainsync.Run{}, false, err
	}
	defer tx.Rollback(ctx)

	var runID string
	err = tx.QueryRow(ctx,
		`INSERT INTO sync_run (source_id, dataset_id, tenant_id, run_key, request_hash, priority, max_attempts, coverage)
		 VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5, $6, $7, $8::jsonb)
		 ON CONFLICT (source_id, dataset_id, tenant_id, run_key) DO NOTHING
		 RETURNING id::text`,
		request.SourceID, request.DatasetID, request.TenantID, request.RunKey, hash,
		request.Priority, request.MaxAttempts, coverage,
	).Scan(&runID)
	created := err == nil
	if errors.Is(err, pgx.ErrNoRows) {
		var existingHash string
		err = tx.QueryRow(ctx,
			`SELECT id::text, request_hash FROM sync_run
			 WHERE source_id = $1 AND dataset_id = $2
			   AND tenant_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid AND run_key = $4`,
			request.SourceID, request.DatasetID, request.TenantID, request.RunKey,
		).Scan(&runID, &existingHash)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainsync.Run{}, false, domainsync.ErrNotFound
		}
		if err != nil {
			return domainsync.Run{}, false, err
		}
		if existingHash != hash {
			return domainsync.Run{}, false, domainsync.ErrIdempotencyConflict
		}
	} else if err != nil {
		return domainsync.Run{}, false, err
	}
	if created {
		for _, partition := range request.Partitions {
			if _, err := tx.Exec(ctx, `INSERT INTO sync_partition (run_id, partition_key) VALUES ($1::uuid, $2)`, runID, partition); err != nil {
				return domainsync.Run{}, false, err
			}
		}
	}
	run, err := scanSyncRun(tx.QueryRow(ctx, syncRunSelect+` WHERE r.id = $1::uuid`, runID))
	if err != nil {
		return domainsync.Run{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsync.Run{}, false, err
	}
	return run, created, nil
}

func (store SyncStore) Claim(ctx context.Context, workerID string, leaseDuration time.Duration, limits domainsync.ClaimLimits) (domainsync.Claim, bool, error) {
	if workerID == "" || len(workerID) > 128 || leaseDuration < 5*time.Second || leaseDuration > 15*time.Minute ||
		limits.MaxPerSource < 0 || limits.MaxPerTenant < 0 {
		return domainsync.Claim{}, false, domainsync.ErrInvalid
	}
	tx, err := store.beginWorkerTx(ctx)
	if err != nil {
		return domainsync.Claim{}, false, err
	}
	defer tx.Rollback(ctx)

	var claim domainsync.Claim
	err = tx.QueryRow(ctx,
		`SELECT p.id::text, r.id::text, r.source_id, r.dataset_id, COALESCE(r.tenant_id::text, ''),
		        r.run_key, p.partition_key, p.attempts + 1, r.max_attempts,
	        COALESCE(c.cursor, '{}'::jsonb), clock_timestamp() + $1::interval
		 FROM sync_partition p
		 JOIN sync_run r ON r.id = p.run_id
		 LEFT JOIN sync_checkpoint c ON c.source_id = r.source_id AND c.dataset_id = r.dataset_id
		   AND c.tenant_id IS NOT DISTINCT FROM r.tenant_id AND c.partition_key = p.partition_key
		 WHERE r.status IN ('queued','running','retry_wait')
		   AND p.status IN ('queued','retry_wait','running') AND p.available_at <= clock_timestamp()
		   AND NOT EXISTS (
		       SELECT 1 FROM sync_partition_lease l
		       WHERE l.source_id = r.source_id AND l.dataset_id = r.dataset_id
		         AND l.tenant_id IS NOT DISTINCT FROM r.tenant_id AND l.partition_key = p.partition_key
		         AND l.lease_expires_at > clock_timestamp()
		   )
		   AND ($2::integer = 0 OR (SELECT count(*) FROM sync_partition_lease l
		       WHERE l.source_id = r.source_id AND l.lease_expires_at > clock_timestamp()) < $2)
		   AND ($3::integer = 0 OR r.tenant_id IS NULL OR (SELECT count(*) FROM sync_partition_lease l
		       WHERE l.tenant_id = r.tenant_id AND l.lease_expires_at > clock_timestamp()) < $3)
		 ORDER BY r.priority DESC, p.available_at, r.created_at, p.id
		 LIMIT 1 FOR UPDATE OF p SKIP LOCKED`,
		leaseDuration.String(), limits.MaxPerSource, limits.MaxPerTenant,
	).Scan(&claim.PartitionID, &claim.RunID, &claim.SourceID, &claim.DatasetID,
		&claim.TenantID, &claim.RunKey, &claim.PartitionKey, &claim.Attempt,
		&claim.MaxAttempts, &claim.Cursor, &claim.LeaseUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(ctx); err != nil {
			return domainsync.Claim{}, false, err
		}
		return domainsync.Claim{}, false, nil
	}
	if err != nil {
		return domainsync.Claim{}, false, err
	}
	claim.WorkerID = workerID
	leaseTag, err := tx.Exec(ctx,
		`INSERT INTO sync_partition_lease
		 (source_id, dataset_id, tenant_id, partition_key, partition_id, worker_id, heartbeat_at, lease_expires_at)
		 VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5::uuid, $6, clock_timestamp(), clock_timestamp() + $7::interval)
		 ON CONFLICT (source_id, dataset_id, tenant_id, partition_key) DO UPDATE
		 SET partition_id = EXCLUDED.partition_id, worker_id = EXCLUDED.worker_id,
		     heartbeat_at = clock_timestamp(), lease_expires_at = EXCLUDED.lease_expires_at
		 WHERE sync_partition_lease.lease_expires_at <= clock_timestamp()`,
		claim.SourceID, claim.DatasetID, claim.TenantID, claim.PartitionKey,
		claim.PartitionID, workerID, leaseDuration.String(),
	)
	if err != nil {
		return domainsync.Claim{}, false, err
	}
	if leaseTag.RowsAffected() == 0 {
		return domainsync.Claim{}, false, nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sync_partition SET status = 'running', attempts = attempts + 1,
		 started_at = COALESCE(started_at, clock_timestamp()), finished_at = NULL
		 WHERE id = $1::uuid`, claim.PartitionID); err != nil {
		return domainsync.Claim{}, false, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sync_run SET status = 'running', started_at = COALESCE(started_at, clock_timestamp()), finished_at = NULL
		 WHERE id = $1::uuid`, claim.RunID); err != nil {
		return domainsync.Claim{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsync.Claim{}, false, err
	}
	return claim, true, nil
}

func (store SyncStore) Heartbeat(ctx context.Context, claim domainsync.Claim, extension time.Duration) (time.Time, error) {
	if claim.Validate() != nil || extension < 5*time.Second || extension > 15*time.Minute {
		return time.Time{}, domainsync.ErrInvalid
	}
	tx, err := store.beginWorkerTx(ctx)
	if err != nil {
		return time.Time{}, err
	}
	defer tx.Rollback(ctx)
	var expires time.Time
	err = tx.QueryRow(ctx,
		`UPDATE sync_partition_lease SET heartbeat_at = clock_timestamp(),
		 lease_expires_at = clock_timestamp() + $7::interval
		 WHERE source_id = $1 AND dataset_id = $2 AND tenant_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid
		   AND partition_key = $4 AND partition_id = $5::uuid AND worker_id = $6
		   AND lease_expires_at > clock_timestamp()
		 RETURNING lease_expires_at`,
		claim.SourceID, claim.DatasetID, claim.TenantID, claim.PartitionKey,
		claim.PartitionID, claim.WorkerID, extension.String(),
	).Scan(&expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, domainsync.ErrLeaseLost
	}
	if err != nil {
		return time.Time{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return time.Time{}, err
	}
	return expires, nil
}

func (store SyncStore) Complete(ctx context.Context, claim domainsync.Claim, result domainsync.Result) (domainsync.Run, error) {
	return store.CompleteWithApply(ctx, claim, result, nil)
}

func (store SyncStore) CompleteWithApply(ctx context.Context, claim domainsync.Claim, result domainsync.Result, apply PartitionCommit) (domainsync.Run, error) {
	if claim.Validate() != nil || result.Validate() != nil {
		return domainsync.Run{}, domainsync.ErrInvalid
	}
	tx, err := store.beginWorkerTx(ctx)
	if err != nil {
		return domainsync.Run{}, err
	}
	defer tx.Rollback(ctx)
	if err := requireActiveLease(ctx, tx, claim); err != nil {
		return domainsync.Run{}, err
	}
	var runID string
	err = tx.QueryRow(ctx,
		`SELECT run_id::text FROM sync_partition
		 WHERE id = $1::uuid AND run_id = $2::uuid AND status = 'running' AND attempts = $3 FOR UPDATE`,
		claim.PartitionID, claim.RunID, claim.Attempt,
	).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsync.Run{}, domainsync.ErrLeaseLost
	}
	if err != nil {
		return domainsync.Run{}, err
	}
	if apply != nil {
		if err := apply(ctx, tx); err != nil {
			return domainsync.Run{}, err
		}
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO sync_checkpoint (source_id, dataset_id, tenant_id, partition_key, cursor, committed_run_id)
		 VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5::jsonb, $6::uuid)
		 ON CONFLICT (source_id, dataset_id, tenant_id, partition_key) DO UPDATE
		 SET cursor = EXCLUDED.cursor, committed_run_id = EXCLUDED.committed_run_id, committed_at = clock_timestamp()`,
		claim.SourceID, claim.DatasetID, claim.TenantID, claim.PartitionKey, result.NextCursor, claim.RunID,
	); err != nil {
		return domainsync.Run{}, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sync_partition SET status = 'succeeded', input_count = $2, accepted_count = $3,
		 rejected_count = $4, ignored_count = $5, duplicate_count = $6, published_count = $7,
		 last_error_code = NULL, last_http_status = NULL, finished_at = clock_timestamp()
		 WHERE id = $1::uuid`, claim.PartitionID,
		result.Counts.Input, result.Counts.Accepted, result.Counts.Rejected,
		result.Counts.Ignored, result.Counts.Duplicate, result.Counts.Published,
	); err != nil {
		return domainsync.Run{}, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sync_run SET input_count = input_count + $2, accepted_count = accepted_count + $3,
		 rejected_count = rejected_count + $4, ignored_count = ignored_count + $5,
		 duplicate_count = duplicate_count + $6, published_count = published_count + $7
		 WHERE id = $1::uuid`, claim.RunID,
		result.Counts.Input, result.Counts.Accepted, result.Counts.Rejected,
		result.Counts.Ignored, result.Counts.Duplicate, result.Counts.Published,
	); err != nil {
		return domainsync.Run{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sync_partition_lease WHERE partition_id = $1::uuid AND worker_id = $2`, claim.PartitionID, claim.WorkerID); err != nil {
		return domainsync.Run{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, claim.RunID); err != nil {
		return domainsync.Run{}, err
	}
	var remaining int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM sync_partition WHERE run_id = $1::uuid AND status <> 'succeeded'`, claim.RunID,
	).Scan(&remaining); err != nil {
		return domainsync.Run{}, err
	}
	if remaining == 0 {
		if _, err := tx.Exec(ctx,
			`UPDATE sync_run SET status = 'succeeded', finished_at = clock_timestamp(), last_error_code = NULL WHERE id = $1::uuid`, claim.RunID); err != nil {
			return domainsync.Run{}, err
		}
		if err := publishSnapshot(ctx, tx, claim.RunID); err != nil {
			return domainsync.Run{}, err
		}
	}
	run, err := scanSyncRun(tx.QueryRow(ctx, syncRunSelect+` WHERE r.id = $1::uuid`, claim.RunID))
	if err != nil {
		return domainsync.Run{}, err
	}
	if err := loadRunPartitions(ctx, tx, claim.RunID, &run); err != nil {
		return domainsync.Run{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsync.Run{}, err
	}
	return run, nil
}

func (store SyncStore) Fail(ctx context.Context, claim domainsync.Claim, attemptErr domainsync.AttemptError, now time.Time) (domainsync.FailureResult, error) {
	if claim.Validate() != nil || (attemptErr.HTTPStatus != 0 && (attemptErr.HTTPStatus < 100 || attemptErr.HTTPStatus > 599)) || attemptErr.RetryAfter < 0 {
		return domainsync.FailureResult{}, domainsync.ErrInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	code := attemptErr.Code
	if !syncErrorCodePattern.MatchString(code) {
		code = "adapter_error"
	}
	tx, err := store.beginWorkerTx(ctx)
	if err != nil {
		return domainsync.FailureResult{}, err
	}
	defer tx.Rollback(ctx)
	if err := requireActiveLease(ctx, tx, claim); err != nil {
		return domainsync.FailureResult{}, err
	}
	var attempts int
	err = tx.QueryRow(ctx,
		`SELECT attempts FROM sync_partition WHERE id = $1::uuid AND run_id = $2::uuid AND status = 'running' FOR UPDATE`,
		claim.PartitionID, claim.RunID,
	).Scan(&attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsync.FailureResult{}, domainsync.ErrLeaseLost
	}
	if err != nil {
		return domainsync.FailureResult{}, err
	}
	retry := attemptErr.Retryable() && attempts < claim.MaxAttempts
	status := domainsync.PartitionFailed
	runStatus := domainsync.RunFailed
	next := now
	if retry {
		status = domainsync.PartitionRetryWait
		runStatus = domainsync.RunRetryWait
		next = now.Add(domainsync.Backoff(claim.RunID, claim.PartitionKey, attempts, attemptErr.RetryAfter))
	} else if attemptErr.Retryable() && attempts >= claim.MaxAttempts {
		status = domainsync.PartitionDeadLetter
		runStatus = domainsync.RunDeadLetter
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sync_partition SET status = $2, available_at = $3,
		 last_http_status = NULLIF($4, 0), last_error_code = $5,
		 finished_at = CASE WHEN $2 IN ('failed','dead_letter') THEN clock_timestamp() ELSE NULL END
		 WHERE id = $1::uuid`, claim.PartitionID, status, next, attemptErr.HTTPStatus, code,
	); err != nil {
		return domainsync.FailureResult{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sync_partition_lease WHERE partition_id = $1::uuid AND worker_id = $2`, claim.PartitionID, claim.WorkerID); err != nil {
		return domainsync.FailureResult{}, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sync_run SET status = $2, finished_at = CASE WHEN $2 IN ('failed','dead_letter') THEN clock_timestamp() ELSE NULL END,
		 last_error_code = $3 WHERE id = $1::uuid`, claim.RunID, runStatus, code,
	); err != nil {
		return domainsync.FailureResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsync.FailureResult{}, err
	}
	return domainsync.FailureResult{Status: status, RunStatus: runStatus, Attempt: attempts, NextAttempt: next}, nil
}

func (store SyncStore) GetRun(ctx context.Context, runID string) (domainsync.Run, error) {
	tx, err := store.beginWorkerTx(ctx)
	if err != nil {
		return domainsync.Run{}, err
	}
	defer tx.Rollback(ctx)
	run, err := scanSyncRun(tx.QueryRow(ctx, syncRunSelect+` WHERE r.id = $1::uuid`, runID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsync.Run{}, domainsync.ErrNotFound
	}
	if err != nil {
		return domainsync.Run{}, err
	}
	if err := loadRunPartitions(ctx, tx, runID, &run); err != nil {
		return domainsync.Run{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domainsync.Run{}, err
	}
	return run, nil
}

func loadRunPartitions(ctx context.Context, tx pgx.Tx, runID string, run *domainsync.Run) error {
	run.Partitions = make([]domainsync.PartitionProgress, 0, run.PartitionCount)
	rows, err := tx.Query(ctx,
		`SELECT p.id::text, p.partition_key, p.status, p.attempts, r.max_attempts,
		        COALESCE(p.last_http_status, 0)::integer, COALESCE(p.last_error_code, ''),
		        p.available_at, p.started_at, p.finished_at
		 FROM sync_partition p JOIN sync_run r ON r.id = p.run_id
		 WHERE p.run_id = $1::uuid ORDER BY p.partition_key`, runID,
	)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var partition domainsync.PartitionProgress
		var status string
		var lastHTTPStatus int
		if err := rows.Scan(&partition.ID, &partition.Key, &status, &partition.Attempts, &partition.MaxAttempts,
			&lastHTTPStatus, &partition.LastErrorCode, &partition.AvailableAt, &partition.StartedAt, &partition.FinishedAt); err != nil {
			return err
		}
		partition.Status = domainsync.PartitionStatus(status)
		if lastHTTPStatus > 0 {
			status := lastHTTPStatus
			partition.LastHTTPStatus = &status
		}
		run.Partitions = append(run.Partitions, partition)
	}
	return rows.Err()
}

func (store SyncStore) GetCurrentSnapshotRunID(ctx context.Context, sourceID, datasetID, tenantID string) (string, error) {
	tx, err := store.beginWorkerTx(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var runID string
	err = tx.QueryRow(ctx,
		`SELECT run_id::text FROM sync_snapshot WHERE source_id = $1 AND dataset_id = $2
		 AND tenant_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid AND is_current`,
		sourceID, datasetID, tenantID,
	).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domainsync.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return runID, nil
}

func (store SyncStore) GetCheckpoint(ctx context.Context, sourceID, datasetID, tenantID, partitionKey string) (json.RawMessage, error) {
	tx, err := store.beginWorkerTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var cursor []byte
	err = tx.QueryRow(ctx,
		`SELECT cursor FROM sync_checkpoint WHERE source_id = $1 AND dataset_id = $2
		 AND tenant_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid AND partition_key = $4`,
		sourceID, datasetID, tenantID, partitionKey,
	).Scan(&cursor)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domainsync.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return json.RawMessage(cursor), nil
}

// ScheduleDue enqueues one idempotent run for each public dataset whose
// configured daily, weekly, or monthly cadence has opened. Private datasets
// require an authorized tenant-scoped scheduler and are intentionally omitted.
func (store SyncStore) ScheduleDue(ctx context.Context, now time.Time) (int, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := store.beginWorkerTx(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx,
		`SELECT d.source_id, d.id, d.cadence, d.source_timezone
		 FROM dataset d JOIN data_source s ON s.id = d.source_id
		 WHERE d.visibility = 'public' AND s.adapter_verified AND d.cadence IN ('daily','weekly','monthly')
		 ORDER BY d.source_id, d.id`)
	if err != nil {
		tx.Rollback(ctx)
		return 0, err
	}
	type schedule struct{ source, dataset, cadence, timezone string }
	var schedules []schedule
	for rows.Next() {
		var entry schedule
		if err := rows.Scan(&entry.source, &entry.dataset, &entry.cadence, &entry.timezone); err != nil {
			rows.Close()
			tx.Rollback(ctx)
			return 0, err
		}
		schedules = append(schedules, entry)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		tx.Rollback(ctx)
		return 0, err
	}
	rows.Close()
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	created := 0
	for _, entry := range schedules {
		location, err := time.LoadLocation(entry.timezone)
		if err != nil {
			continue
		}
		window := now.In(location)
		var runKey string
		switch entry.cadence {
		case "daily":
			runKey = "daily:" + window.Format("2006-01-02")
		case "weekly":
			year, week := window.ISOWeek()
			runKey = fmt.Sprintf("weekly:%04d-W%02d", year, week)
		case "monthly":
			runKey = "monthly:" + window.Format("2006-01")
		}
		_, inserted, err := store.EnqueueRun(ctx, domainsync.EnqueueRequest{
			SourceID: entry.source, DatasetID: entry.dataset, RunKey: runKey,
			Partitions: []string{"all"}, MaxAttempts: 3,
		})
		if err != nil {
			return created, fmt.Errorf("enqueue dataset schedule %s/%s: %w", entry.source, entry.dataset, err)
		}
		if inserted {
			created++
		}
	}
	return created, nil
}

func (store SyncStore) beginWorkerTx(ctx context.Context) (pgx.Tx, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		tx.Rollback(ctx)
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.platform_admin', 'true', true)`); err != nil {
		tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func requireActiveLease(ctx context.Context, tx pgx.Tx, claim domainsync.Claim) error {
	var present bool
	err := tx.QueryRow(ctx,
		`SELECT true FROM sync_partition_lease
		 WHERE source_id = $1 AND dataset_id = $2 AND tenant_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid
		   AND partition_key = $4 AND partition_id = $5::uuid AND worker_id = $6
		   AND lease_expires_at > clock_timestamp() FOR UPDATE`,
		claim.SourceID, claim.DatasetID, claim.TenantID, claim.PartitionKey, claim.PartitionID, claim.WorkerID,
	).Scan(&present)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsync.ErrLeaseLost
	}
	return err
}

func publishSnapshot(ctx context.Context, tx pgx.Tx, runID string) error {
	var sourceID, datasetID, tenantID string
	var createdAt time.Time
	var coverage []byte
	var counts domainsync.Counts
	err := tx.QueryRow(ctx,
		`SELECT source_id, dataset_id, COALESCE(tenant_id::text, ''), created_at, coverage,
		 input_count, accepted_count, rejected_count, ignored_count, duplicate_count, published_count
		 FROM sync_run WHERE id = $1::uuid AND status = 'succeeded'`, runID,
	).Scan(&sourceID, &datasetID, &tenantID, &createdAt, &coverage,
		&counts.Input, &counts.Accepted, &counts.Rejected, &counts.Ignored, &counts.Duplicate, &counts.Published)
	if err != nil {
		return err
	}
	lockKey := sourceID + ":" + datasetID + ":" + tenantID
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 1))`, lockKey); err != nil {
		return err
	}
	var latestCreatedAt time.Time
	err = tx.QueryRow(ctx,
		`SELECT r.created_at FROM sync_snapshot s JOIN sync_run r ON r.id = s.run_id
		 WHERE s.source_id = $1 AND s.dataset_id = $2 AND s.tenant_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid AND s.is_current
		 FOR UPDATE OF s`, sourceID, datasetID, tenantID,
	).Scan(&latestCreatedAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	makeCurrent := errors.Is(err, pgx.ErrNoRows) || !createdAt.Before(latestCreatedAt)
	if makeCurrent {
		if _, err := tx.Exec(ctx,
			`UPDATE sync_snapshot SET is_current = false WHERE source_id = $1 AND dataset_id = $2
			 AND tenant_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid AND is_current`, sourceID, datasetID, tenantID,
		); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO sync_snapshot
		 (source_id, dataset_id, tenant_id, run_id, is_current, coverage, input_count, accepted_count,
		  rejected_count, ignored_count, duplicate_count, published_count)
		 VALUES ($1, $2, NULLIF($3, '')::uuid, $4::uuid, $5, $6::jsonb, $7, $8, $9, $10, $11, $12)
		 ON CONFLICT (run_id) DO NOTHING`,
		sourceID, datasetID, tenantID, runID, makeCurrent, coverage,
		counts.Input, counts.Accepted, counts.Rejected, counts.Ignored, counts.Duplicate, counts.Published,
	)
	return err
}

const syncRunSelect = `SELECT r.id::text, r.source_id, r.dataset_id, COALESCE(r.tenant_id::text, ''), r.run_key,
	 r.status, r.priority, r.max_attempts, (SELECT count(*)::integer FROM sync_partition p WHERE p.run_id = r.id),
	 r.input_count, r.accepted_count, r.rejected_count, r.ignored_count, r.duplicate_count, r.published_count,
	 r.coverage, COALESCE(r.last_error_code, ''), r.created_at, r.started_at, r.finished_at FROM sync_run r`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSyncRun(row rowScanner) (domainsync.Run, error) {
	var run domainsync.Run
	var status string
	var coverage []byte
	err := row.Scan(&run.ID, &run.SourceID, &run.DatasetID, &run.TenantID, &run.RunKey,
		&status, &run.Priority, &run.MaxAttempts, &run.PartitionCount,
		&run.Counts.Input, &run.Counts.Accepted, &run.Counts.Rejected, &run.Counts.Ignored,
		&run.Counts.Duplicate, &run.Counts.Published, &coverage, &run.LastErrorCode,
		&run.CreatedAt, &run.StartedAt, &run.FinishedAt)
	run.Status = domainsync.RunStatus(status)
	run.Coverage = coverage
	return run, err
}
