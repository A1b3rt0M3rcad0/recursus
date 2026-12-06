package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	application "github.com/A1b3rt0M3rcad0/recursus/internal/application/reconciliation"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/reconciliation"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	tenantA    = "f0221000-0000-4000-8000-000000000001"
	tenantB    = "f0221000-0000-4000-8000-000000000002"
	amendment  = "f0221000-0000-4000-8000-000000000010"
	allocation = "f0221000-0000-4000-8000-000000000020"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "reconciliation smoke failed:", err)
		os.Exit(1)
	}
}

func run() error {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return errors.New("connect to reconciliation smoke database")
	}
	defer pool.Close()
	service := application.NewService(postgres.NewReconciliationStore(pool))
	analystA, approverA := analyst(tenantA, "r022-analyst-a"), approver(tenantA, "r022-approver-a")
	analystB, approverB := analyst(tenantB, "r022-analyst-b"), approver(tenantB, "r022-approver-b")

	initialHash := hash("initial external project snapshot")
	createRequest := domain.CreateRequest{
		AllocationID: allocation, ExternalSystem: "congres", ExternalEntityID: "project-main",
		ExternalSnapshotHash: initialHash, Rationale: "Synthetic cross-system candidate",
	}
	record, err := service.Create(ctx, analystA, tenantA, "r022-create-main-0001", createRequest)
	if err != nil {
		return fmt.Errorf("create reconciliation: %w", err)
	}
	replayed, err := service.Create(ctx, analystA, tenantA, "r022-create-main-0001", createRequest)
	if err != nil || replayed.ID != record.ID {
		return fmt.Errorf("idempotent create replay mismatch: id=%s err=%w", replayed.ID, err)
	}
	conflictingCreate := createRequest
	conflictingCreate.ExternalEntityID = "different-project"
	if _, err := service.Create(ctx, analystA, tenantA, "r022-create-main-0001", conflictingCreate); !errors.Is(err, domain.ErrIdempotencyConflict) {
		return fmt.Errorf("reused idempotency key error = %v, want ErrIdempotencyConflict", err)
	}
	if _, err := service.AddEvidence(ctx, analystA, tenantA, "r022-evidence-stale-001", domain.AddEvidenceRequest{
		ReconciliationID: record.ID, ExpectedVersion: 99, ExpectedCurrentSnapshotHash: initialHash,
		ExternalLocator: []byte(`{"source":"synthetic"}`),
		Rationale:       "stale version probe",
	}); !errors.Is(err, domain.ErrStale) {
		return fmt.Errorf("stale evidence error = %v, want ErrStale", err)
	}
	if _, err := service.AddEvidence(ctx, analystA, tenantA, "r022-evidence-main-001", domain.AddEvidenceRequest{
		ReconciliationID: record.ID, ExpectedVersion: 1, ExpectedCurrentSnapshotHash: initialHash,
		ExternalLocator: []byte(`{"source":"synthetic","record":"project-main"}`),
		Rationale:       "Synthetic external project details",
	}); err != nil {
		return fmt.Errorf("add evidence: %w", err)
	}
	readback, err := service.Get(ctx, analystA, tenantA, record.ID)
	if err != nil || len(readback.Evidence) != 1 {
		return fmt.Errorf("read evidence: count=%d err=%w", len(readback.Evidence), err)
	}
	proposal, err := service.Propose(ctx, analystA, tenantA, "r022-proposal-main-01", domain.ProposeRequest{
		ReconciliationID: record.ID, ExpectedVersion: 2, Amount: "60.00", Rationale: "Synthetic supported amount",
		EvidenceIDs: []string{readback.Evidence[0].ID},
	})
	if err != nil {
		return fmt.Errorf("propose reconciliation: %w", err)
	}
	approved, err := service.Decide(ctx, approverA, tenantA, "r022-approval-main-01", domain.DecideRequest{
		ReconciliationID: record.ID, ExpectedVersion: proposal.Version, Decision: "approve",
		Rationale: "Independent human review of the synthetic evidence",
	})
	if err != nil || approved.State != string(domain.StateApproved) {
		return fmt.Errorf("human approval = %+v, err=%w", approved, err)
	}
	siblingRecord, siblingApproval, err := createApprovedLinkForReference(ctx, service, analystA, approverA,
		tenantA, "shared-sibling", allocation, "project-main", initialHash, "20.00")
	if err != nil {
		return fmt.Errorf("prepare sibling approval on shared external reference: %w", err)
	}

	refreshedHash := hash("updated external project snapshot")
	if _, err := service.CreateExternalLink(ctx, analystA, tenantA, "r022-link-stale-0001", domain.CreateExternalLinkRequest{
		ReconciliationID: record.ID, ExpectedVersion: approved.Version, Amount: "60.00", ExpectedSnapshotHash: refreshedHash,
	}); !errors.Is(err, domain.ErrStale) {
		return fmt.Errorf("stale snapshot link error = %v, want ErrStale", err)
	}
	refreshed, err := service.RefreshExternalSnapshot(ctx, analystA, tenantA, "r022-refresh-main-01", domain.RefreshExternalSnapshotRequest{
		ReconciliationID: record.ID, ExpectedVersion: approved.Version,
		ExpectedCurrentSnapshotHash: initialHash, SnapshotHash: refreshedHash,
		Rationale: "Synthetic pre-apply revalidation",
	})
	if err != nil || refreshed.State != string(domain.StateInvestigating) {
		return fmt.Errorf("refresh snapshot did not invalidate approval: %+v, err=%w", refreshed, err)
	}
	siblingAfterRefresh, err := service.Get(ctx, analystA, tenantA, siblingRecord.ID)
	if err != nil || siblingAfterRefresh.State != domain.StateInvestigating || siblingAfterRefresh.ApprovedBy != "" || siblingAfterRefresh.Proposal != nil {
		return fmt.Errorf("shared snapshot did not invalidate sibling approval: %+v err=%w", siblingAfterRefresh, err)
	}
	if _, err := service.RefreshExternalSnapshot(ctx, analystA, tenantA, "r022-refresh-sibling-stale-01", domain.RefreshExternalSnapshotRequest{
		ReconciliationID: siblingRecord.ID, ExpectedVersion: siblingAfterRefresh.Version,
		ExpectedCurrentSnapshotHash: initialHash, SnapshotHash: hash("stale sibling snapshot"),
		Rationale: "A stale sibling observation must not overwrite a newer shared snapshot",
	}); !errors.Is(err, domain.ErrStale) {
		return fmt.Errorf("stale sibling snapshot refresh error = %v, want ErrStale", err)
	}
	if _, err := service.AddEvidence(ctx, analystA, tenantA, "r022-evidence-sibling-stale-01", domain.AddEvidenceRequest{
		ReconciliationID: siblingRecord.ID, ExpectedVersion: siblingAfterRefresh.Version,
		ExpectedCurrentSnapshotHash: initialHash, ExternalLocator: []byte(`{"source":"synthetic","record":"project-main","snapshot":"old"}`),
		Rationale: "Evidence collected before a shared snapshot advance must be rejected",
	}); !errors.Is(err, domain.ErrStale) {
		return fmt.Errorf("stale sibling evidence error = %v, want ErrStale", err)
	}
	if _, err := service.CreateExternalLink(ctx, analystA, tenantA, "r022-link-sibling-stale-01", domain.CreateExternalLinkRequest{
		ReconciliationID: siblingRecord.ID, ExpectedVersion: siblingApproval.Version,
		Amount: "20.00", ExpectedSnapshotHash: refreshedHash,
	}); !errors.Is(err, domain.ErrStale) {
		return fmt.Errorf("stale sibling approval error = %v, want ErrStale", err)
	}
	if _, err := service.CreateExternalLink(ctx, analystA, tenantA, "r022-link-sibling-invalid-01", domain.CreateExternalLinkRequest{
		ReconciliationID: siblingRecord.ID, ExpectedVersion: siblingAfterRefresh.Version,
		Amount: "20.00", ExpectedSnapshotHash: refreshedHash,
	}); !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("invalidated sibling approval error = %v, want ErrConflict", err)
	}
	current, err := service.Get(ctx, analystA, tenantA, record.ID)
	if err != nil || current.ApprovedBy != "" {
		return fmt.Errorf("approval remained after snapshot change: approved_by=%q err=%w", current.ApprovedBy, err)
	}
	if _, err := service.AddEvidence(ctx, analystA, tenantA, "r022-evidence-main-002", domain.AddEvidenceRequest{
		ReconciliationID: record.ID, ExpectedVersion: refreshed.Version, ExpectedCurrentSnapshotHash: refreshedHash,
		ExternalLocator: []byte(`{"source":"synthetic","record":"project-main","snapshot":"updated"}`),
		Rationale:       "Synthetic evidence captured against refreshed snapshot",
	}); err != nil {
		return fmt.Errorf("add evidence against refreshed snapshot: %w", err)
	}
	current, err = service.Get(ctx, analystA, tenantA, record.ID)
	if err != nil || len(current.Evidence) != 2 {
		return fmt.Errorf("read refreshed evidence: count=%d err=%w", len(current.Evidence), err)
	}
	proposal, err = service.Propose(ctx, analystA, tenantA, "r022-proposal-main-02", domain.ProposeRequest{
		ReconciliationID: record.ID, ExpectedVersion: current.Version, Amount: "60.00", Rationale: "Revalidated amount",
		EvidenceIDs: []string{current.Evidence[1].ID},
	})
	if err != nil {
		return fmt.Errorf("re-propose refreshed evidence: %w", err)
	}
	approved, err = service.Decide(ctx, approverA, tenantA, "r022-approval-main-02", domain.DecideRequest{
		ReconciliationID: record.ID, ExpectedVersion: proposal.Version, Decision: "approve",
		Rationale: "Independent re-approval after snapshot revalidation",
	})
	if err != nil {
		return fmt.Errorf("re-approve refreshed proposal: %w", err)
	}
	siblingFreshRecord, siblingFreshApproval, err := createApprovedLinkForReference(ctx, service, analystA, approverA,
		tenantA, "shared-sibling-fresh", allocation, "project-main", refreshedHash, "20.00")
	if err != nil {
		return fmt.Errorf("prepare verified sibling link on refreshed snapshot: %w", err)
	}
	siblingLink, err := service.CreateExternalLink(ctx, analystA, tenantA, "r022-link-sibling-fresh-01", domain.CreateExternalLinkRequest{
		ReconciliationID: siblingFreshRecord.ID, ExpectedVersion: siblingFreshApproval.Version,
		Amount: "20.00", ExpectedSnapshotHash: refreshedHash,
	})
	if err != nil {
		return fmt.Errorf("create verified sibling link: %w", err)
	}
	siblingVerified, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-sibling-ver-01", domain.RecordExternalResultRequest{
		LinkID: siblingLink.ID, ExpectedVersion: siblingLink.Version, Outcome: "applied",
		ExpectedCurrentSnapshotHash: refreshedHash, SnapshotHash: refreshedHash,
		ReadbackAmount: "20.00", Rationale: "Synthetic sibling readback matches the approved amount",
	})
	if err != nil || siblingVerified.State != string(domain.LinkVerified) {
		return fmt.Errorf("verify sibling link: result=%+v err=%w", siblingVerified, err)
	}
	if _, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-sibling-rev-stale-01", domain.RecordExternalResultRequest{
		LinkID: siblingLink.ID, ExpectedVersion: siblingVerified.Version, Outcome: "reversed",
		ExpectedCurrentSnapshotHash: refreshedHash, SnapshotHash: refreshedHash, ReadbackAmount: "0.00",
		Rationale: "A reversal must advance the shared external snapshot",
	}); !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("sibling reversal with unchanged snapshot error = %v, want ErrConflict", err)
	}
	linkRequest := domain.CreateExternalLinkRequest{
		ReconciliationID: record.ID, ExpectedVersion: approved.Version, Amount: "60.00", ExpectedSnapshotHash: refreshedHash,
	}
	link, err := service.CreateExternalLink(ctx, analystA, tenantA, "r022-link-main-0001", linkRequest)
	if err != nil {
		return fmt.Errorf("create approved external link: %w", err)
	}
	pendingRecord, err := service.Get(ctx, analystA, tenantA, record.ID)
	if err != nil {
		return fmt.Errorf("read pending external link reconciliation: %w", err)
	}
	if _, err := service.RefreshExternalSnapshot(ctx, analystA, tenantA, "r022-refresh-pending-01", domain.RefreshExternalSnapshotRequest{
		ReconciliationID: record.ID, ExpectedVersion: pendingRecord.Version,
		ExpectedCurrentSnapshotHash: refreshedHash, SnapshotHash: hash("forbidden pending refresh"),
		Rationale: "Must not invalidate a pending external action",
	}); !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("refresh with pending link error = %v, want ErrConflict", err)
	}
	if _, err := service.AddEvidence(ctx, analystA, tenantA, "r022-evidence-pending-01", domain.AddEvidenceRequest{
		ReconciliationID: record.ID, ExpectedVersion: pendingRecord.Version,
		ExpectedCurrentSnapshotHash: refreshedHash, ExternalLocator: []byte(`{"source":"synthetic"}`),
		Rationale: "Must not invalidate a pending external action",
	}); !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("add evidence with pending link error = %v, want ErrConflict", err)
	}
	if _, err := service.RevokeExternalLink(ctx, analystA, tenantA, "r022-revoke-pending-01", domain.RevokeExternalLinkRequest{
		LinkID: link.ID, ExpectedVersion: link.Version, Rationale: "Pending external action may already be in flight",
	}); !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("revoke pending link error = %v, want ErrConflict", err)
	}
	if _, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-sibling-rev-pend-01", domain.RecordExternalResultRequest{
		LinkID: siblingLink.ID, ExpectedVersion: siblingVerified.Version, Outcome: "reversed",
		ExpectedCurrentSnapshotHash: refreshedHash, SnapshotHash: hash("concurrent sibling reversal"), ReadbackAmount: "0.00",
		Rationale: "Must not change a shared snapshot while another link is pending",
	}); !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("sibling reversal with pending link error = %v, want ErrConflict", err)
	}
	if _, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-sibling-rev-current-pend-01", domain.RecordExternalResultRequest{
		LinkID: siblingLink.ID, ExpectedVersion: siblingVerified.Version, Outcome: "reversed",
		ExpectedCurrentSnapshotHash: refreshedHash, SnapshotHash: refreshedHash, ReadbackAmount: "0.00",
		Rationale: "Must not release a sibling reservation using the current snapshot",
	}); !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("sibling reversal with current snapshot and pending link error = %v, want ErrConflict", err)
	}
	linkReplay, err := service.CreateExternalLink(ctx, analystA, tenantA, "r022-link-main-0001", linkRequest)
	if err != nil || linkReplay.ID != link.ID {
		return fmt.Errorf("idempotent link replay mismatch: id=%s err=%w", linkReplay.ID, err)
	}
	partial, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-partial-01", domain.RecordExternalResultRequest{
		LinkID: link.ID, ExpectedVersion: link.Version, Outcome: "applied", Rationale: "Synthetic external write confirmed; readback pending",
	})
	if err != nil || partial.State != string(domain.LinkExternalAppliedPendingRecord) {
		return fmt.Errorf("partial result = %+v, err=%w", partial, err)
	}
	if _, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-failed-after-applied-01", domain.RecordExternalResultRequest{
		LinkID: link.ID, ExpectedVersion: partial.Version, Outcome: "failed",
		NoEffectConfirmed: true,
		Rationale:         "A confirmed external side effect cannot be downgraded to failure",
	}); !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("failed result after confirmed apply error = %v, want ErrConflict", err)
	}
	if _, err := service.RevokeExternalLink(ctx, analystA, tenantA, "r022-revoke-applied-pending-01", domain.RevokeExternalLinkRequest{
		LinkID: link.ID, ExpectedVersion: partial.Version, Rationale: "Applied external action requires reversal readback",
	}); !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("local revoke after confirmed apply error = %v, want ErrConflict", err)
	}
	_, err = pool.Exec(ctx, `UPDATE allocation SET allocated_amount=50,version=version+1,updated_at=now() WHERE id=$1`, allocation)
	var ceilingError *pgconn.PgError
	if !errors.As(err, &ceilingError) || ceilingError.ConstraintName != "allocation_link_ceiling" {
		return fmt.Errorf("lower allocation below active reservation error = %v, want allocation_link_ceiling", err)
	}
	verified, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-readback-01", domain.RecordExternalResultRequest{
		LinkID: link.ID, ExpectedVersion: partial.Version, Outcome: "applied",
		ExpectedCurrentSnapshotHash: refreshedHash, SnapshotHash: hash("applied snapshot"),
		ReadbackAmount: "60.00", Rationale: "Synthetic readback matches approved amount",
	})
	if err != nil || verified.State != string(domain.LinkVerified) {
		return fmt.Errorf("matching readback = %+v, err=%w", verified, err)
	}
	if _, err := service.RevokeExternalLink(ctx, analystA, tenantA, "r022-revoke-verified-01", domain.RevokeExternalLinkRequest{
		LinkID: link.ID, ExpectedVersion: verified.Version, Rationale: "A verified external effect requires confirmed compensation",
	}); !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("local revoke of applied link error = %v, want ErrConflict", err)
	}
	reversed, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-reversed-01", domain.RecordExternalResultRequest{
		LinkID: link.ID, ExpectedVersion: verified.Version, Outcome: "reversed",
		ExpectedCurrentSnapshotHash: hash("applied snapshot"), SnapshotHash: hash("reversed snapshot"),
		ReadbackAmount: "0.00", Rationale: "Synthetic external compensation confirmed by readback",
	})
	if err != nil || reversed.State != string(domain.LinkRevoked) {
		return fmt.Errorf("confirmed external reversal = %+v, err=%w", reversed, err)
	}
	if _, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-sibling-rev-stale-after-snapshot-01", domain.RecordExternalResultRequest{
		LinkID: siblingLink.ID, ExpectedVersion: siblingVerified.Version, Outcome: "reversed",
		ExpectedCurrentSnapshotHash: refreshedHash, SnapshotHash: hash("stale sibling result"), ReadbackAmount: "0.00",
		Rationale: "A stale sibling readback must not overwrite the current shared snapshot or release its reservation",
	}); !errors.Is(err, domain.ErrStale) {
		return fmt.Errorf("sibling reversal with stale expected snapshot error = %v, want ErrStale", err)
	}
	staleSiblingLink, err := service.GetExternalLink(ctx, analystA, tenantA, siblingLink.ID)
	if err != nil || staleSiblingLink.State != domain.LinkVerified || staleSiblingLink.ReadbackAmount != "20.00" {
		return fmt.Errorf("stale sibling result changed verified link: %+v err=%w", staleSiblingLink, err)
	}
	_, err = pool.Exec(ctx, `UPDATE allocation SET allocated_amount=10,version=version+1,updated_at=now() WHERE id=$1`, allocation)
	if !errors.As(err, &ceilingError) || ceilingError.ConstraintName != "allocation_link_ceiling" {
		return fmt.Errorf("stale sibling result did not preserve its reservation: reduction error=%v, want allocation_link_ceiling", err)
	}
	siblingReversed, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-sibling-rev-01", domain.RecordExternalResultRequest{
		LinkID: siblingLink.ID, ExpectedVersion: siblingVerified.Version, Outcome: "reversed",
		ExpectedCurrentSnapshotHash: hash("reversed snapshot"), SnapshotHash: hash("sibling reversal confirmed"), ReadbackAmount: "0.00",
		Rationale: "Synthetic sibling compensation confirmed after the other link completed",
	})
	if err != nil || siblingReversed.State != string(domain.LinkRevoked) {
		return fmt.Errorf("confirmed sibling reversal = %+v, err=%w", siblingReversed, err)
	}
	reversedReplay, err := service.RecordExternalResult(ctx, analystA, tenantA, "r022-result-reversed-01", domain.RecordExternalResultRequest{
		LinkID: link.ID, ExpectedVersion: verified.Version, Outcome: "reversed", SnapshotHash: hash("reversed snapshot"),
		ExpectedCurrentSnapshotHash: hash("applied snapshot"),
		ReadbackAmount:              "0.00", Rationale: "Synthetic external compensation confirmed by readback",
	})
	if err != nil || reversedReplay.ID != reversed.ID {
		return fmt.Errorf("idempotent reversal replay mismatch: %+v err=%w", reversedReplay, err)
	}
	if _, err := service.Get(ctx, analystB, tenantB, record.ID); !errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("cross-tenant read error = %v, want not found", err)
	}
	linkReadback, err := service.GetExternalLink(ctx, analystA, tenantA, link.ID)
	if err != nil || linkReadback.State != domain.LinkRevoked || linkReadback.ReadbackAmount != "0.00" {
		return fmt.Errorf("external link reversal readback = %+v, err=%w", linkReadback, err)
	}

	failureRecord, failureApproval, err := createApprovedLink(ctx, service, analystB, approverB, tenantB, "failure", allocation, "40.00")
	if err != nil {
		return fmt.Errorf("prepare partial-failure probe: %w", err)
	}
	failureLink, err := service.CreateExternalLink(ctx, analystB, tenantB, "r022-link-failure-01", domain.CreateExternalLinkRequest{
		ReconciliationID: failureRecord.ID, ExpectedVersion: failureApproval.Version,
		Amount: "40.00", ExpectedSnapshotHash: hash("failure initial"),
	})
	if err != nil {
		return fmt.Errorf("create partial-failure link: %w", err)
	}
	if _, err := service.RecordExternalResult(ctx, analystB, tenantB, "r024-result-failed-stale-hash-01", domain.RecordExternalResultRequest{
		LinkID: failureLink.ID, ExpectedVersion: failureLink.Version, Outcome: "failed",
		ExpectedCurrentSnapshotHash: hash("stale failure initial"), NoEffectConfirmed: true,
		Rationale: "A failure result without a new snapshot must still match the observed current hash",
	}); !errors.Is(err, domain.ErrStale) {
		return fmt.Errorf("failed result with stale current hash error = %v, want ErrStale", err)
	}
	failed, err := service.RecordExternalResult(ctx, analystB, tenantB, "r022-result-failed-01", domain.RecordExternalResultRequest{
		LinkID: failureLink.ID, ExpectedVersion: failureLink.Version, Outcome: "failed",
		ExpectedCurrentSnapshotHash: hash("failure initial"), NoEffectConfirmed: true,
		Rationale: "Synthetic external write failure before effect was applied",
	})
	if err != nil || failed.State != string(domain.LinkFailed) {
		return fmt.Errorf("external failure result = %+v, err=%w", failed, err)
	}
	revokedFailed, err := service.RevokeExternalLink(ctx, analystB, tenantB, "r022-revoke-failed-01", domain.RevokeExternalLinkRequest{
		LinkID: failureLink.ID, ExpectedVersion: failed.Version, Rationale: "Close failed synthetic attempt",
	})
	if err != nil || revokedFailed.State != string(domain.LinkRevoked) {
		return fmt.Errorf("revoke failed link = %+v, err=%w", revokedFailed, err)
	}
	if _, err := service.Get(ctx, analystB, tenantB, failureRecord.ID); err != nil {
		return fmt.Errorf("read failed reconciliation: %w", err)
	}

	concurrentA, concurrentB := "concurrent-a", "concurrent-b"
	recordA, _, err := createApprovedLink(ctx, service, analystA, approverA, tenantA, concurrentA, allocation, "60.00")
	if err != nil {
		return fmt.Errorf("prepare first concurrent allocation: %w", err)
	}
	recordB, _, err := createApprovedLink(ctx, service, analystB, approverB, tenantB, concurrentB, allocation, "60.00")
	if err != nil {
		return fmt.Errorf("prepare second concurrent allocation: %w", err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var group sync.WaitGroup
	for _, item := range []struct {
		principal authorization.Principal
		tenant    string
		name      string
		record    domain.Reconciliation
	}{
		{analystA, tenantA, concurrentA, recordA}, {analystB, tenantB, concurrentB, recordB},
	} {
		group.Add(1)
		go func(item struct {
			principal authorization.Principal
			tenant    string
			name      string
			record    domain.Reconciliation
		}) {
			defer group.Done()
			<-start
			_, err := service.CreateExternalLink(ctx, item.principal, item.tenant, "r022-link-"+item.name+"-0001", domain.CreateExternalLinkRequest{
				ReconciliationID: item.record.ID, ExpectedVersion: item.record.Version,
				Amount: "60.00", ExpectedSnapshotHash: hash(item.name + " initial"),
			})
			results <- err
		}(item)
	}
	close(start)
	group.Wait()
	close(results)
	successes, ceilingFailures := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, domain.ErrCeilingExceeded) {
			ceilingFailures++
		} else {
			return fmt.Errorf("concurrent link command error: %w", err)
		}
	}
	if successes != 1 || ceilingFailures != 1 {
		return fmt.Errorf("concurrent allocation results: %d success, %d ceiling rejection; want one each", successes, ceilingFailures)
	}

	fmt.Println("PASS: reconciliation proposal, shared-snapshot refresh/result/evidence CAS, stale sibling evidence rejection, approval invalidation, pending-link protection, fresh reversal snapshots, stale-result reservation protection, sibling reversal race rejection, post-apply failure rejection, allocation ceiling reduction guard, idempotency, readback, reversal, tenant isolation and concurrent allocation ceiling")
	return nil
}

func createApprovedLink(ctx context.Context, service application.Service, proposer, reviewer authorization.Principal, tenantID, suffix, allocationID, amount string) (domain.Reconciliation, domain.CommandResult, error) {
	return createApprovedLinkForReference(ctx, service, proposer, reviewer, tenantID, suffix, allocationID,
		"project-"+suffix, hash(suffix+" initial"), amount)
}

func createApprovedLinkForReference(ctx context.Context, service application.Service, proposer, reviewer authorization.Principal,
	tenantID, suffix, allocationID, externalEntityID, snapshotHash, amount string) (domain.Reconciliation, domain.CommandResult, error) {
	create, err := service.Create(ctx, proposer, tenantID, "r022-create-"+suffix+"-0001", domain.CreateRequest{
		AllocationID: allocationID, ExternalSystem: "congres", ExternalEntityID: externalEntityID,
		ExternalSnapshotHash: snapshotHash, Rationale: "Synthetic candidate for " + suffix,
	})
	if err != nil {
		return domain.Reconciliation{}, domain.CommandResult{}, err
	}
	if _, err := service.AddEvidence(ctx, proposer, tenantID, "r022-evidence-"+suffix+"-001", domain.AddEvidenceRequest{
		ReconciliationID: create.ID, ExpectedVersion: create.Version, ExpectedCurrentSnapshotHash: snapshotHash,
		ExternalLocator: []byte(`{"source":"synthetic","case":"` + suffix + `"}`),
		Rationale:       "Synthetic evidence for " + suffix,
	}); err != nil {
		return domain.Reconciliation{}, domain.CommandResult{}, err
	}
	record, err := service.Get(ctx, proposer, tenantID, create.ID)
	if err != nil {
		return domain.Reconciliation{}, domain.CommandResult{}, err
	}
	proposal, err := service.Propose(ctx, proposer, tenantID, "r022-proposal-"+suffix+"-01", domain.ProposeRequest{
		ReconciliationID: create.ID, ExpectedVersion: record.Version, Amount: amount,
		Rationale: "Synthetic supported amount for " + suffix, EvidenceIDs: []string{record.Evidence[0].ID},
	})
	if err != nil {
		return domain.Reconciliation{}, domain.CommandResult{}, err
	}
	approved, err := service.Decide(ctx, reviewer, tenantID, "r022-approval-"+suffix+"-01", domain.DecideRequest{
		ReconciliationID: create.ID, ExpectedVersion: proposal.Version, Decision: "approve",
		Rationale: "Independent synthetic human approval for " + suffix,
	})
	if err != nil {
		return domain.Reconciliation{}, domain.CommandResult{}, err
	}
	record, err = service.Get(ctx, proposer, tenantID, create.ID)
	return record, approved, err
}

func analyst(tenantID, subject string) authorization.Principal {
	return authorization.Principal{
		Subject: subject, ActorType: authorization.ActorUser, TenantIDs: []string{tenantID},
		Roles:  []authorization.Role{authorization.RoleAnalyst},
		Scopes: []string{authorization.ScopeReconciliationPropose, authorization.ScopeReconciliationApply, authorization.ScopeReconciliationRead},
	}
}

func approver(tenantID, subject string) authorization.Principal {
	return authorization.Principal{
		Subject: subject, ActorType: authorization.ActorUser, TenantIDs: []string{tenantID},
		Roles:  []authorization.Role{authorization.RoleApprover},
		Scopes: []string{authorization.ScopeReconciliationApprove, authorization.ScopeReconciliationRead},
	}
}

func hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
