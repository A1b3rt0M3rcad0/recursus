package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/reconciliation"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ReconciliationStore struct{ pool *pgxpool.Pool }

func NewReconciliationStore(pool *pgxpool.Pool) ReconciliationStore {
	return ReconciliationStore{pool: pool}
}

type lockedReconciliation struct {
	state           domain.State
	version         int64
	evidenceVersion int64
	currentProposal int64
	approvedBy      string
	approvedVersion int64
}

func (store ReconciliationStore) Create(ctx context.Context, access authorization.TenantAccess, request domain.CreateRequest) (domain.CommandResult, error) {
	tx, requestHash, replay, err := store.beginCommand(ctx, access, request.TenantID, request.IdempotencyKey, "reconciliation.create", request)
	if err != nil || replay != nil {
		return commandResultOrError(replay, err)
	}
	defer tx.Rollback(ctx)
	var externalReferenceID, storedSnapshotHash string
	err = tx.QueryRow(ctx, `INSERT INTO external_reference(tenant_id,system,entity_type,external_id,snapshot_hash,created_by)
		VALUES ($1,$2,'project',$3,$4,$5)
		ON CONFLICT (tenant_id,system,entity_type,external_id) DO NOTHING RETURNING id::text,snapshot_hash`,
		request.TenantID, request.ExternalSystem, request.ExternalEntityID, request.ExternalSnapshotHash, request.Actor).
		Scan(&externalReferenceID, &storedSnapshotHash)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id::text,snapshot_hash FROM external_reference
			WHERE tenant_id=$1 AND system=$2 AND entity_type='project' AND external_id=$3 FOR UPDATE`,
			request.TenantID, request.ExternalSystem, request.ExternalEntityID).Scan(&externalReferenceID, &storedSnapshotHash)
	}
	if err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if storedSnapshotHash != request.ExternalSnapshotHash {
		return domain.CommandResult{}, domain.ErrStale
	}
	var result domain.CommandResult
	err = tx.QueryRow(ctx, `INSERT INTO reconciliation(tenant_id,allocation_id,external_reference_id,state,rationale,created_by)
		VALUES ($1,$2,$3,'candidate',$4,$5) RETURNING id::text,version,state`,
		request.TenantID, request.AllocationID, externalReferenceID, request.Rationale, request.Actor).
		Scan(&result.ID, &result.Version, &result.State)
	if err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if err := appendReconciliationEventTx(ctx, tx, request.TenantID, result.ID, result.Version,
		"created", request.Actor, map[string]string{"allocation_id": request.AllocationID}); err != nil {
		return domain.CommandResult{}, err
	}
	if err := store.finishCommand(ctx, tx, request.TenantID, request.IdempotencyKey, "reconciliation.create", requestHash, result); err != nil {
		return domain.CommandResult{}, err
	}
	return result, nil
}

func (store ReconciliationStore) RefreshExternalSnapshot(ctx context.Context, access authorization.TenantAccess, request domain.RefreshExternalSnapshotRequest) (domain.CommandResult, error) {
	tx, requestHash, replay, err := store.beginCommand(ctx, access, request.TenantID, request.IdempotencyKey, "reconciliation.snapshot.refresh", request)
	if err != nil || replay != nil {
		return commandResultOrError(replay, err)
	}
	defer tx.Rollback(ctx)
	externalReferenceID, oldSnapshotHash, err := lockExternalReferenceForReconciliation(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	if oldSnapshotHash != request.ExpectedCurrentSnapshotHash {
		return domain.CommandResult{}, domain.ErrStale
	}
	current, err := loadReconciliationForUpdate(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	if current.version != request.ExpectedVersion {
		return domain.CommandResult{}, domain.ErrStale
	}
	if current.state != domain.StateCandidate && current.state != domain.StateInvestigating &&
		current.state != domain.StateProposed && current.state != domain.StateApproved {
		return domain.CommandResult{}, domain.ErrConflict
	}
	pending, err := hasPendingExternalLinkForReference(ctx, tx, request.TenantID, externalReferenceID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	if pending {
		return domain.CommandResult{}, domain.ErrConflict
	}
	if oldSnapshotHash == request.SnapshotHash {
		return domain.CommandResult{}, domain.ErrConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE external_reference SET snapshot_hash=$3,version=version+1,updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, request.TenantID, externalReferenceID, request.SnapshotHash); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	invalidatedApproval := current.approvedBy != ""
	// Evidence and proposals are tied to the old snapshot. Keep their immutable
	// history, but require fresh evidence and a new proposal before approval.
	newState := domain.StateInvestigating
	newVersion := current.version + 1
	if _, err := tx.Exec(ctx, `UPDATE reconciliation SET state=$3,version=$4,current_proposal_version=NULL,
		approved_by=NULL,approved_version=NULL,updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, request.TenantID, request.ReconciliationID, string(newState), newVersion); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if err := invalidateRelatedProposalsAndApprovals(ctx, tx, request.TenantID, externalReferenceID, request.SnapshotHash, request.ReconciliationID, request.Actor); err != nil {
		return domain.CommandResult{}, err
	}
	if err := appendReconciliationEventTx(ctx, tx, request.TenantID, request.ReconciliationID, newVersion,
		"external_snapshot.refreshed", request.Actor, map[string]any{
			"previous_snapshot_hash": oldSnapshotHash, "snapshot_hash": request.SnapshotHash,
			"approval_invalidated": invalidatedApproval, "proposal_invalidated": current.currentProposal > 0,
			"rationale": request.Rationale,
		}); err != nil {
		return domain.CommandResult{}, err
	}
	result := domain.CommandResult{ID: request.ReconciliationID, Version: newVersion, State: string(newState)}
	if err := store.finishCommand(ctx, tx, request.TenantID, request.IdempotencyKey, "reconciliation.snapshot.refresh", requestHash, result); err != nil {
		return domain.CommandResult{}, err
	}
	return result, nil
}

func (store ReconciliationStore) AddEvidence(ctx context.Context, access authorization.TenantAccess, request domain.AddEvidenceRequest) (domain.CommandResult, error) {
	tx, requestHash, replay, err := store.beginCommand(ctx, access, request.TenantID, request.IdempotencyKey, "reconciliation.evidence.add", request)
	if err != nil || replay != nil {
		return commandResultOrError(replay, err)
	}
	defer tx.Rollback(ctx)
	_, snapshotHash, err := lockExternalReferenceForReconciliation(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	if snapshotHash != request.ExpectedCurrentSnapshotHash {
		return domain.CommandResult{}, domain.ErrStale
	}
	current, err := loadReconciliationForUpdate(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	if current.version != request.ExpectedVersion {
		return domain.CommandResult{}, domain.ErrStale
	}
	if current.state == domain.StateApplied || current.state == domain.StateVerified ||
		current.state == domain.StateFailed || current.state == domain.StateStale {
		return domain.CommandResult{}, domain.ErrConflict
	}
	pending, err := hasPendingExternalLink(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	if pending {
		return domain.CommandResult{}, domain.ErrConflict
	}
	if request.ObservationID != "" {
		var found bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM observation WHERE id=$1 AND (tenant_id IS NULL OR tenant_id=$2))`,
			request.ObservationID, request.TenantID).Scan(&found); err != nil {
			return domain.CommandResult{}, mapReconciliationError(err)
		}
		if !found {
			return domain.CommandResult{}, domain.ErrEvidenceNotFound
		}
	}
	var locator any
	if len(request.ExternalLocator) > 0 {
		locator = []byte(request.ExternalLocator)
	}
	var evidenceID string
	if err := tx.QueryRow(ctx, `INSERT INTO reconciliation_evidence
		(tenant_id,reconciliation_id,observation_id,external_locator,snapshot_hash,rationale,created_by)
		VALUES ($1,$2,NULLIF($3,'')::uuid,$4::jsonb,$5,$6,$7) RETURNING id::text`,
		request.TenantID, request.ReconciliationID, request.ObservationID, locator, snapshotHash,
		request.Rationale, request.Actor).Scan(&evidenceID); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	newVersion := current.version + 1
	if _, err := tx.Exec(ctx, `UPDATE reconciliation
		SET state='investigating',version=$3,evidence_version=evidence_version+1,
		    current_proposal_version=NULL,approved_by=NULL,approved_version=NULL,updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, request.TenantID, request.ReconciliationID, newVersion); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if current.approvedBy != "" {
		if err := appendReconciliationEventTx(ctx, tx, request.TenantID, request.ReconciliationID, newVersion,
			"approval.invalidated", request.Actor, map[string]string{"reason": "new_evidence"}); err != nil {
			return domain.CommandResult{}, err
		}
	}
	if err := appendReconciliationEventTx(ctx, tx, request.TenantID, request.ReconciliationID, newVersion,
		"evidence.added", request.Actor, map[string]string{"evidence_id": evidenceID}); err != nil {
		return domain.CommandResult{}, err
	}
	result := domain.CommandResult{ID: request.ReconciliationID, Version: newVersion, State: string(domain.StateInvestigating)}
	if err := store.finishCommand(ctx, tx, request.TenantID, request.IdempotencyKey, "reconciliation.evidence.add", requestHash, result); err != nil {
		return domain.CommandResult{}, err
	}
	return result, nil
}

func (store ReconciliationStore) Propose(ctx context.Context, access authorization.TenantAccess, request domain.ProposeRequest) (domain.CommandResult, error) {
	tx, requestHash, replay, err := store.beginCommand(ctx, access, request.TenantID, request.IdempotencyKey, "reconciliation.propose", request)
	if err != nil || replay != nil {
		return commandResultOrError(replay, err)
	}
	defer tx.Rollback(ctx)
	_, snapshotHash, err := lockExternalReferenceForReconciliation(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	current, err := loadReconciliationForUpdate(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	if current.version != request.ExpectedVersion {
		return domain.CommandResult{}, domain.ErrStale
	}
	if current.state != domain.StateCandidate && current.state != domain.StateInvestigating && current.state != domain.StateRejected {
		return domain.CommandResult{}, domain.ErrConflict
	}
	if current.evidenceVersion == 0 {
		return domain.CommandResult{}, domain.ErrEvidenceNotFound
	}
	var matchingEvidence, currentSnapshotEvidence int
	if err := tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE snapshot_hash=$4) FROM reconciliation_evidence
		WHERE tenant_id=$1 AND reconciliation_id=$2 AND id::text=ANY($3::text[])`,
		request.TenantID, request.ReconciliationID, request.EvidenceIDs, snapshotHash).Scan(&matchingEvidence, &currentSnapshotEvidence); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if matchingEvidence != len(request.EvidenceIDs) {
		return domain.CommandResult{}, domain.ErrEvidenceNotFound
	}
	if currentSnapshotEvidence != len(request.EvidenceIDs) {
		return domain.CommandResult{}, domain.ErrStale
	}
	var proposalVersion int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(version),0)+1 FROM reconciliation_proposal
		WHERE tenant_id=$1 AND reconciliation_id=$2`, request.TenantID, request.ReconciliationID).Scan(&proposalVersion); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	proposalDivergences := request.Divergences
	if proposalDivergences == nil {
		proposalDivergences = []domain.Divergence{}
	}
	divergences, err := json.Marshal(proposalDivergences)
	if err != nil {
		return domain.CommandResult{}, domain.ErrInvalid
	}
	evidenceIDs := strings.Join(request.EvidenceIDs, ",")
	if _, err := tx.Exec(ctx, `INSERT INTO reconciliation_proposal
		(tenant_id,reconciliation_id,version,evidence_version,snapshot_hash,amount,rationale,evidence_ids,divergences,proposed_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::numeric,$7,string_to_array($8,',')::uuid[],$9::jsonb,$10)`,
		request.TenantID, request.ReconciliationID, proposalVersion, current.evidenceVersion,
		snapshotHash, request.Amount, request.Rationale, evidenceIDs, divergences, request.Actor); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	for _, divergence := range request.Divergences {
		if _, err := tx.Exec(ctx, `INSERT INTO reconciliation_divergence
			(tenant_id,reconciliation_id,proposal_version,field,internal_value,external_value)
			VALUES ($1,$2,$3,$4,$5,$6)`, request.TenantID, request.ReconciliationID, proposalVersion,
			divergence.Field, divergence.InternalValue, divergence.ExternalValue); err != nil {
			return domain.CommandResult{}, mapReconciliationError(err)
		}
	}
	newVersion := current.version + 1
	if _, err := tx.Exec(ctx, `UPDATE reconciliation SET state='proposed',version=$3,
		current_proposal_version=$4,approved_by=NULL,approved_version=NULL,updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, request.TenantID, request.ReconciliationID, newVersion, proposalVersion); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if err := appendReconciliationEventTx(ctx, tx, request.TenantID, request.ReconciliationID, newVersion,
		"proposed", request.Actor, map[string]any{"proposal_version": proposalVersion, "evidence_ids": request.EvidenceIDs}); err != nil {
		return domain.CommandResult{}, err
	}
	result := domain.CommandResult{ID: request.ReconciliationID, Version: newVersion, State: string(domain.StateProposed)}
	if err := store.finishCommand(ctx, tx, request.TenantID, request.IdempotencyKey, "reconciliation.propose", requestHash, result); err != nil {
		return domain.CommandResult{}, err
	}
	return result, nil
}

func (store ReconciliationStore) Decide(ctx context.Context, access authorization.TenantAccess, request domain.DecideRequest) (domain.CommandResult, error) {
	tx, requestHash, replay, err := store.beginCommand(ctx, access, request.TenantID, request.IdempotencyKey, "reconciliation.decide", request)
	if err != nil || replay != nil {
		return commandResultOrError(replay, err)
	}
	defer tx.Rollback(ctx)
	_, currentSnapshotHash, err := lockExternalReferenceForReconciliation(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	current, err := loadReconciliationForUpdate(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	if current.version != request.ExpectedVersion {
		return domain.CommandResult{}, domain.ErrStale
	}
	if current.state != domain.StateProposed || current.currentProposal == 0 {
		return domain.CommandResult{}, domain.ErrConflict
	}
	var proposalEvidenceVersion int64
	var proposalAmount, proposedBy, proposalSnapshotHash string
	if err := tx.QueryRow(ctx, `SELECT evidence_version,COALESCE(amount::text,''),proposed_by,snapshot_hash FROM reconciliation_proposal
		WHERE tenant_id=$1 AND reconciliation_id=$2 AND version=$3`,
		request.TenantID, request.ReconciliationID, current.currentProposal).Scan(&proposalEvidenceVersion, &proposalAmount, &proposedBy, &proposalSnapshotHash); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if proposalEvidenceVersion != current.evidenceVersion || proposalSnapshotHash != currentSnapshotHash {
		return domain.CommandResult{}, domain.ErrStale
	}
	if request.Decision == "approve" && request.Actor == proposedBy {
		return domain.CommandResult{}, domain.ErrConflict
	}
	newVersion := current.version + 1
	nextState := domain.StateRejected
	var approvedBy any
	var approvedVersion any
	if request.Decision == "approve" {
		nextState = domain.StateApproved
		approvedBy = request.Actor
		approvedVersion = newVersion
	}
	if _, err := tx.Exec(ctx, `INSERT INTO reconciliation_decision
		(tenant_id,reconciliation_id,version,decision,snapshot_hash,rationale,actor,actor_type,idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'user',$8)`,
		request.TenantID, request.ReconciliationID, newVersion, request.Decision, proposalSnapshotHash,
		request.Rationale, request.Actor, request.IdempotencyKey); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE reconciliation SET state=$3,version=$4,approved_by=$5,
		approved_version=$6,updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		request.TenantID, request.ReconciliationID, string(nextState), newVersion, approvedBy, approvedVersion); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if err := appendReconciliationEventTx(ctx, tx, request.TenantID, request.ReconciliationID, newVersion,
		"decision."+request.Decision, request.Actor, map[string]any{
			"rationale": request.Rationale, "proposal_amount": proposalAmount, "snapshot_hash": proposalSnapshotHash,
		}); err != nil {
		return domain.CommandResult{}, err
	}
	result := domain.CommandResult{ID: request.ReconciliationID, Version: newVersion, State: string(nextState)}
	if err := store.finishCommand(ctx, tx, request.TenantID, request.IdempotencyKey, "reconciliation.decide", requestHash, result); err != nil {
		return domain.CommandResult{}, err
	}
	return result, nil
}

func (store ReconciliationStore) CreateExternalLink(ctx context.Context, access authorization.TenantAccess, request domain.CreateExternalLinkRequest) (domain.CommandResult, error) {
	tx, requestHash, replay, err := store.beginCommand(ctx, access, request.TenantID, request.IdempotencyKey, "external_link.create", request)
	if err != nil || replay != nil {
		return commandResultOrError(replay, err)
	}
	defer tx.Rollback(ctx)
	externalReferenceID, storedSnapshotHash, err := lockExternalReferenceForReconciliation(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	current, err := loadReconciliationForUpdate(ctx, tx, request.TenantID, request.ReconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	if current.version != request.ExpectedVersion {
		return domain.CommandResult{}, domain.ErrStale
	}
	if current.state != domain.StateApproved || current.approvedBy == "" || current.approvedVersion != current.version || current.currentProposal == 0 {
		return domain.CommandResult{}, domain.ErrConflict
	}
	var proposalAmount, proposalSnapshotHash, allocationID string
	err = tx.QueryRow(ctx, `SELECT COALESCE(p.amount::text,''),p.snapshot_hash,r.allocation_id::text
		FROM reconciliation r JOIN reconciliation_proposal p
		  ON p.tenant_id=r.tenant_id AND p.reconciliation_id=r.id AND p.version=r.current_proposal_version
		WHERE r.tenant_id=$1 AND r.id=$2`, request.TenantID, request.ReconciliationID).
		Scan(&proposalAmount, &proposalSnapshotHash, &allocationID)
	if err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if proposalAmount == "" {
		return domain.CommandResult{}, domain.ErrConflict
	}
	if storedSnapshotHash == "" || proposalSnapshotHash != storedSnapshotHash || request.ExpectedSnapshotHash != proposalSnapshotHash {
		return domain.CommandResult{}, domain.ErrStale
	}
	var lockedAllocationID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM allocation WHERE id=$1 FOR UPDATE`, allocationID).Scan(&lockedAllocationID); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if comparison, err := domain.CompareAmounts(request.Amount, proposalAmount); err != nil || comparison != 0 {
		return domain.CommandResult{}, domain.ErrConflict
	}
	var result domain.CommandResult
	err = tx.QueryRow(ctx, `INSERT INTO funding_project_link
		(tenant_id,allocation_id,external_reference_id,reconciliation_id,amount,state,expected_snapshot_hash)
		VALUES ($1,$2,$3,$4,$5::numeric,'pending_external',$6)
		RETURNING id::text,version,state`,
		request.TenantID, allocationID, externalReferenceID, request.ReconciliationID, request.Amount, request.ExpectedSnapshotHash).
		Scan(&result.ID, &result.Version, &result.State)
	if err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO external_link_event
		(tenant_id,external_link_id,version,outcome,rationale,actor,snapshot_hash)
		VALUES ($1,$2,$3,'pending_external','approved association recorded',$4,$5)`,
		request.TenantID, result.ID, result.Version, request.Actor, request.ExpectedSnapshotHash); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	newVersion := current.version + 1
	if _, err := tx.Exec(ctx, `UPDATE reconciliation SET version=$3,updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, request.TenantID, request.ReconciliationID, newVersion); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if err := appendReconciliationEventTx(ctx, tx, request.TenantID, request.ReconciliationID, newVersion,
		"external_link.pending", request.Actor, map[string]string{"external_link_id": result.ID}); err != nil {
		return domain.CommandResult{}, err
	}
	if err := store.finishCommand(ctx, tx, request.TenantID, request.IdempotencyKey, "external_link.create", requestHash, result); err != nil {
		return domain.CommandResult{}, err
	}
	return result, nil
}

func (store ReconciliationStore) RecordExternalResult(ctx context.Context, access authorization.TenantAccess, request domain.RecordExternalResultRequest) (domain.CommandResult, error) {
	tx, requestHash, replay, err := store.beginCommand(ctx, access, request.TenantID, request.IdempotencyKey, "external_link.result", request)
	if err != nil || replay != nil {
		return commandResultOrError(replay, err)
	}
	defer tx.Rollback(ctx)
	var reconciliationID, externalReferenceID string
	if err := tx.QueryRow(ctx, `SELECT reconciliation_id::text,external_reference_id::text FROM funding_project_link
		WHERE tenant_id=$1 AND id=$2`, request.TenantID, request.LinkID).Scan(&reconciliationID, &externalReferenceID); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	var currentSnapshotHash string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(snapshot_hash,'') FROM external_reference
		WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, request.TenantID, externalReferenceID).Scan(&currentSnapshotHash); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if request.ExpectedCurrentSnapshotHash != "" && request.ExpectedCurrentSnapshotHash != currentSnapshotHash {
		return domain.CommandResult{}, domain.ErrStale
	}
	locked, err := loadReconciliationForUpdate(ctx, tx, request.TenantID, reconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	var currentState domain.LinkState
	var currentVersion int64
	var expectedAmount string
	err = tx.QueryRow(ctx, `SELECT state,version,amount::text
		FROM funding_project_link WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, request.TenantID, request.LinkID).
		Scan(&currentState, &currentVersion, &expectedAmount)
	if err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if currentVersion != request.ExpectedVersion {
		return domain.CommandResult{}, domain.ErrStale
	}
	if request.Outcome == "reversed" {
		if currentState != domain.LinkExternalAppliedPendingRecord && currentState != domain.LinkVerified {
			return domain.CommandResult{}, domain.ErrConflict
		}
	} else if request.Outcome == "failed" {
		if currentState != domain.LinkPendingExternal {
			return domain.CommandResult{}, domain.ErrConflict
		}
	} else if currentState != domain.LinkPendingExternal && currentState != domain.LinkExternalAppliedPendingRecord {
		return domain.CommandResult{}, domain.ErrConflict
	}
	if request.Outcome == "reversed" {
		if request.SnapshotHash == currentSnapshotHash {
			return domain.CommandResult{}, domain.ErrConflict
		}
	}
	if request.Outcome == "reversed" || (request.SnapshotHash != "" && request.SnapshotHash != currentSnapshotHash) {
		pendingElsewhere, err := hasOtherPendingExternalLinkForReference(ctx, tx, request.TenantID, externalReferenceID, request.LinkID)
		if err != nil {
			return domain.CommandResult{}, err
		}
		if pendingElsewhere {
			return domain.CommandResult{}, domain.ErrConflict
		}
	}
	nextState := domain.LinkExternalAppliedPendingRecord
	eventOutcome := "applied"
	reconciliationState := domain.StateApplied
	if request.Outcome == "failed" {
		nextState = domain.LinkFailed
		eventOutcome = "failed"
		reconciliationState = domain.StateFailed
	} else if request.Outcome == "reversed" {
		nextState = domain.LinkRevoked
		eventOutcome = "reversed"
		reconciliationState = domain.StateStale
	} else if request.ReadbackAmount != "" && request.SnapshotHash != "" {
		comparison, compareErr := domain.CompareAmounts(request.ReadbackAmount, expectedAmount)
		if compareErr != nil {
			return domain.CommandResult{}, compareErr
		}
		if comparison == 0 {
			nextState = domain.LinkVerified
			eventOutcome = "verified"
			reconciliationState = domain.StateVerified
		} else {
			eventOutcome = "readback_mismatch"
		}
	}
	newLinkVersion := currentVersion + 1
	var result domain.CommandResult
	err = tx.QueryRow(ctx, `UPDATE funding_project_link SET state=$3,version=$4,
		readback_snapshot_hash=NULLIF($5,'')::text,readback_amount=NULLIF($6,'')::numeric,updated_at=now()
		WHERE tenant_id=$1 AND id=$2 RETURNING id::text,version,state`,
		request.TenantID, request.LinkID, string(nextState), newLinkVersion, request.SnapshotHash, request.ReadbackAmount).
		Scan(&result.ID, &result.Version, &result.State)
	if err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if request.SnapshotHash != "" && request.SnapshotHash != currentSnapshotHash {
		if _, err := tx.Exec(ctx, `UPDATE external_reference SET snapshot_hash=$3,version=version+1,updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, request.TenantID, externalReferenceID, request.SnapshotHash); err != nil {
			return domain.CommandResult{}, mapReconciliationError(err)
		}
		if err := invalidateRelatedProposalsAndApprovals(ctx, tx, request.TenantID, externalReferenceID,
			request.SnapshotHash, reconciliationID, request.Actor); err != nil {
			return domain.CommandResult{}, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO external_link_event
		(tenant_id,external_link_id,version,outcome,rationale,actor,snapshot_hash,readback_amount)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')::text,NULLIF($8,'')::numeric)`,
		request.TenantID, request.LinkID, newLinkVersion, eventOutcome, request.Rationale, request.Actor,
		request.SnapshotHash, request.ReadbackAmount); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	newReconciliationVersion := locked.version + 1
	if _, err := tx.Exec(ctx, `UPDATE reconciliation SET state=$3,version=$4,updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, request.TenantID, reconciliationID, string(reconciliationState), newReconciliationVersion); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if eventOutcome == "readback_mismatch" && locked.currentProposal > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO reconciliation_divergence
			(tenant_id,reconciliation_id,proposal_version,field,internal_value,external_value)
			VALUES ($1,$2,$3,'amount',$4,$5)`, request.TenantID, reconciliationID,
			locked.currentProposal, expectedAmount, request.ReadbackAmount); err != nil {
			return domain.CommandResult{}, mapReconciliationError(err)
		}
	}
	if err := appendReconciliationEventTx(ctx, tx, request.TenantID, reconciliationID, newReconciliationVersion,
		"external_link."+eventOutcome, request.Actor, map[string]any{
			"external_link_id": request.LinkID, "link_state": string(nextState),
			"snapshot_hash": request.SnapshotHash, "readback_amount": request.ReadbackAmount,
			"no_effect_confirmed": request.NoEffectConfirmed,
		}); err != nil {
		return domain.CommandResult{}, err
	}
	if err := store.finishCommand(ctx, tx, request.TenantID, request.IdempotencyKey, "external_link.result", requestHash, result); err != nil {
		return domain.CommandResult{}, err
	}
	return result, nil
}

func (store ReconciliationStore) RevokeExternalLink(ctx context.Context, access authorization.TenantAccess, request domain.RevokeExternalLinkRequest) (domain.CommandResult, error) {
	tx, requestHash, replay, err := store.beginCommand(ctx, access, request.TenantID, request.IdempotencyKey, "external_link.revoke", request)
	if err != nil || replay != nil {
		return commandResultOrError(replay, err)
	}
	defer tx.Rollback(ctx)
	var reconciliationID string
	if err := tx.QueryRow(ctx, `SELECT reconciliation_id::text FROM funding_project_link
		WHERE tenant_id=$1 AND id=$2`, request.TenantID, request.LinkID).Scan(&reconciliationID); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	locked, err := loadReconciliationForUpdate(ctx, tx, request.TenantID, reconciliationID)
	if err != nil {
		return domain.CommandResult{}, err
	}
	var currentState domain.LinkState
	var currentVersion int64
	if err := tx.QueryRow(ctx, `SELECT state,version FROM funding_project_link
		WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, request.TenantID, request.LinkID).
		Scan(&currentState, &currentVersion); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if currentVersion != request.ExpectedVersion {
		return domain.CommandResult{}, domain.ErrStale
	}
	if currentState != domain.LinkFailed {
		return domain.CommandResult{}, domain.ErrConflict
	}
	newLinkVersion := currentVersion + 1
	var result domain.CommandResult
	if err := tx.QueryRow(ctx, `UPDATE funding_project_link SET state='revoked',version=$3,updated_at=now()
		WHERE tenant_id=$1 AND id=$2 RETURNING id::text,version,state`,
		request.TenantID, request.LinkID, newLinkVersion).Scan(&result.ID, &result.Version, &result.State); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO external_link_event
		(tenant_id,external_link_id,version,outcome,rationale,actor)
		VALUES ($1,$2,$3,'revoked',$4,$5)`, request.TenantID, request.LinkID, newLinkVersion,
		request.Rationale, request.Actor); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	newReconciliationVersion := locked.version + 1
	if _, err := tx.Exec(ctx, `UPDATE reconciliation SET state='stale',version=$3,updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, request.TenantID, reconciliationID, newReconciliationVersion); err != nil {
		return domain.CommandResult{}, mapReconciliationError(err)
	}
	if err := appendReconciliationEventTx(ctx, tx, request.TenantID, reconciliationID, newReconciliationVersion,
		"external_link.revoked", request.Actor, map[string]any{
			"external_link_id": request.LinkID, "external_side_effect_rolled_back": false, "rationale": request.Rationale,
		}); err != nil {
		return domain.CommandResult{}, err
	}
	if err := store.finishCommand(ctx, tx, request.TenantID, request.IdempotencyKey, "external_link.revoke", requestHash, result); err != nil {
		return domain.CommandResult{}, err
	}
	return result, nil
}

func (store ReconciliationStore) Get(ctx context.Context, access authorization.TenantAccess, tenantID, id string) (domain.Reconciliation, error) {
	tx, err := store.beginTenantAccessTx(ctx, access)
	if err != nil {
		return domain.Reconciliation{}, err
	}
	defer tx.Rollback(ctx)
	var record domain.Reconciliation
	var currentProposal int64
	err = tx.QueryRow(ctx, `SELECT r.id::text,r.tenant_id::text,r.allocation_id::text,r.external_reference_id::text,
		x.system,x.external_id,COALESCE(x.snapshot_hash,''),r.state,r.version,r.evidence_version,r.rationale,r.created_by,
		COALESCE(r.approved_by,''),COALESCE(r.approved_version,0),COALESCE(r.current_proposal_version,0),
		r.created_at,r.updated_at
		FROM reconciliation r JOIN external_reference x
		  ON x.tenant_id=r.tenant_id AND x.id=r.external_reference_id
		WHERE r.tenant_id=$1 AND r.id=$2`, tenantID, id).Scan(
		&record.ID, &record.TenantID, &record.AllocationID, &record.ExternalReferenceID,
		&record.ExternalSystem, &record.ExternalEntityID, &record.ExternalSnapshotHash, &record.State, &record.Version,
		&record.EvidenceVersion, &record.Rationale, &record.CreatedBy, &record.ApprovedBy,
		&record.ApprovedVersion, &currentProposal, &record.CreatedAt, &record.UpdatedAt,
	)
	if err != nil {
		return domain.Reconciliation{}, mapReconciliationError(err)
	}
	record.Evidence = make([]domain.Evidence, 0)
	rows, err := tx.Query(ctx, `SELECT id::text,COALESCE(observation_id::text,''),snapshot_hash,COALESCE(external_locator::text,'null'),
		rationale,created_by,created_at FROM reconciliation_evidence
		WHERE tenant_id=$1 AND reconciliation_id=$2 ORDER BY created_at,id`, tenantID, id)
	if err != nil {
		return domain.Reconciliation{}, mapReconciliationError(err)
	}
	for rows.Next() {
		var item domain.Evidence
		var locator string
		if err := rows.Scan(&item.ID, &item.ObservationID, &item.SnapshotHash, &locator, &item.Rationale, &item.CreatedBy, &item.CreatedAt); err != nil {
			rows.Close()
			return domain.Reconciliation{}, err
		}
		if locator != "null" {
			item.ExternalLocator = json.RawMessage(locator)
		}
		record.Evidence = append(record.Evidence, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return domain.Reconciliation{}, err
	}
	if currentProposal > 0 {
		var proposal domain.Proposal
		var evidenceIDs, divergences string
		err := tx.QueryRow(ctx, `SELECT version,evidence_version,snapshot_hash,COALESCE(amount::text,''),rationale,
			array_to_json(evidence_ids)::text,divergences::text,proposed_by,created_at
			FROM reconciliation_proposal WHERE tenant_id=$1 AND reconciliation_id=$2 AND version=$3`,
			tenantID, id, currentProposal).Scan(
			&proposal.Version, &proposal.EvidenceVersion, &proposal.SnapshotHash, &proposal.Amount, &proposal.Rationale,
			&evidenceIDs, &divergences, &proposal.ProposedBy, &proposal.CreatedAt,
		)
		if err != nil {
			return domain.Reconciliation{}, mapReconciliationError(err)
		}
		if err := json.Unmarshal([]byte(evidenceIDs), &proposal.EvidenceIDs); err != nil {
			return domain.Reconciliation{}, err
		}
		if err := json.Unmarshal([]byte(divergences), &proposal.Divergences); err != nil {
			return domain.Reconciliation{}, err
		}
		record.Proposal = &proposal
		record.Divergences = append(record.Divergences, proposal.Divergences...)
	}
	record.Decisions = make([]domain.Decision, 0)
	rows, err = tx.Query(ctx, `SELECT version,decision,snapshot_hash,rationale,actor,created_at FROM reconciliation_decision
		WHERE tenant_id=$1 AND reconciliation_id=$2 ORDER BY version`, tenantID, id)
	if err != nil {
		return domain.Reconciliation{}, mapReconciliationError(err)
	}
	for rows.Next() {
		var item domain.Decision
		if err := rows.Scan(&item.Version, &item.Decision, &item.SnapshotHash, &item.Rationale, &item.Actor, &item.CreatedAt); err != nil {
			rows.Close()
			return domain.Reconciliation{}, err
		}
		record.Decisions = append(record.Decisions, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return domain.Reconciliation{}, err
	}
	record.History = make([]domain.Event, 0)
	rows, err = tx.Query(ctx, `SELECT version,event_type,actor,details::text,created_at FROM reconciliation_event
		WHERE tenant_id=$1 AND reconciliation_id=$2 ORDER BY id`, tenantID, id)
	if err != nil {
		return domain.Reconciliation{}, mapReconciliationError(err)
	}
	for rows.Next() {
		var item domain.Event
		var details string
		if err := rows.Scan(&item.Version, &item.Type, &item.Actor, &details, &item.CreatedAt); err != nil {
			rows.Close()
			return domain.Reconciliation{}, err
		}
		item.Details = json.RawMessage(details)
		record.History = append(record.History, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return domain.Reconciliation{}, err
	}
	link, err := loadExternalLinkTx(ctx, tx, tenantID, id)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return domain.Reconciliation{}, err
	}
	if err == nil {
		record.ExternalLink = &link
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Reconciliation{}, mapReconciliationError(err)
	}
	return record, nil
}

func (store ReconciliationStore) GetExternalLink(ctx context.Context, access authorization.TenantAccess, tenantID, linkID string) (domain.ExternalLink, error) {
	tx, err := store.beginTenantAccessTx(ctx, access)
	if err != nil {
		return domain.ExternalLink{}, err
	}
	defer tx.Rollback(ctx)
	var reconciliationID string
	if err := tx.QueryRow(ctx, `SELECT reconciliation_id::text FROM funding_project_link
		WHERE tenant_id=$1 AND id=$2`, tenantID, linkID).Scan(&reconciliationID); err != nil {
		return domain.ExternalLink{}, mapReconciliationError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.ExternalLink{}, mapReconciliationError(err)
	}
	record, err := store.Get(ctx, access, tenantID, reconciliationID)
	if err != nil {
		return domain.ExternalLink{}, err
	}
	if record.ExternalLink == nil || record.ExternalLink.ID != linkID {
		return domain.ExternalLink{}, domain.ErrNotFound
	}
	return *record.ExternalLink, nil
}

func (store ReconciliationStore) beginTenantAccessTx(ctx context.Context, access authorization.TenantAccess) (pgx.Tx, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if err := setTenantAccess(ctx, tx, access); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func loadExternalLinkTx(ctx context.Context, tx pgx.Tx, tenantID, reconciliationID string) (domain.ExternalLink, error) {
	var link domain.ExternalLink
	err := tx.QueryRow(ctx, `SELECT id::text,tenant_id::text,reconciliation_id::text,allocation_id::text,
		external_reference_id::text,amount::text,state,version,expected_snapshot_hash,
		COALESCE(readback_snapshot_hash,''),COALESCE(readback_amount::text,''),created_at,updated_at
		FROM funding_project_link WHERE tenant_id=$1 AND reconciliation_id=$2`, tenantID, reconciliationID).Scan(
		&link.ID, &link.TenantID, &link.ReconciliationID, &link.AllocationID, &link.ExternalReferenceID,
		&link.Amount, &link.State, &link.Version, &link.ExpectedSnapshotHash, &link.ReadbackSnapshotHash,
		&link.ReadbackAmount, &link.CreatedAt, &link.UpdatedAt,
	)
	if err != nil {
		return domain.ExternalLink{}, mapReconciliationError(err)
	}
	link.Events = make([]domain.LinkEvent, 0)
	rows, err := tx.Query(ctx, `SELECT version,outcome,rationale,actor,COALESCE(snapshot_hash,''),
		COALESCE(readback_amount::text,''),created_at FROM external_link_event
		WHERE tenant_id=$1 AND external_link_id=$2 ORDER BY version`, tenantID, link.ID)
	if err != nil {
		return domain.ExternalLink{}, mapReconciliationError(err)
	}
	for rows.Next() {
		var item domain.LinkEvent
		if err := rows.Scan(&item.Version, &item.Outcome, &item.Rationale, &item.Actor,
			&item.SnapshotHash, &item.ReadbackAmount, &item.CreatedAt); err != nil {
			rows.Close()
			return domain.ExternalLink{}, err
		}
		link.Events = append(link.Events, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return domain.ExternalLink{}, err
	}
	return link, nil
}

func (store ReconciliationStore) beginCommand(ctx context.Context, access authorization.TenantAccess, tenantID, key, command string, request any) (pgx.Tx, string, *domain.CommandResult, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, "", nil, domain.ErrInvalid
	}
	sum := sha256.Sum256(payload)
	requestHash := hex.EncodeToString(sum[:])
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return nil, "", nil, err
	}
	if err := setTenantAccess(ctx, tx, access); err != nil {
		_ = tx.Rollback(ctx)
		return nil, "", nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, tenantID+":"+key); err != nil {
		_ = tx.Rollback(ctx)
		return nil, "", nil, err
	}
	var storedCommand, storedHash string
	var storedResult []byte
	err = tx.QueryRow(ctx, `SELECT command,request_hash,result FROM reconciliation_idempotency
		WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID, key).Scan(&storedCommand, &storedHash, &storedResult)
	if err == nil {
		if storedCommand != command || storedHash != requestHash {
			_ = tx.Rollback(ctx)
			return nil, "", nil, domain.ErrIdempotencyConflict
		}
		var result domain.CommandResult
		if err := json.Unmarshal(storedResult, &result); err != nil {
			_ = tx.Rollback(ctx)
			return nil, "", nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, "", nil, err
		}
		return nil, "", &result, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		return nil, "", nil, mapReconciliationError(err)
	}
	return tx, requestHash, nil, nil
}

func (store ReconciliationStore) finishCommand(ctx context.Context, tx pgx.Tx, tenantID, key, command, requestHash string, result domain.CommandResult) error {
	payload, err := json.Marshal(result)
	if err != nil {
		return domain.ErrInvalid
	}
	if _, err := tx.Exec(ctx, `INSERT INTO reconciliation_idempotency(tenant_id,idempotency_key,command,request_hash,result)
		VALUES ($1,$2,$3,$4,$5::jsonb)`, tenantID, key, command, requestHash, payload); err != nil {
		return mapReconciliationError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return mapReconciliationError(err)
	}
	return nil
}

func commandResultOrError(result *domain.CommandResult, err error) (domain.CommandResult, error) {
	if err != nil {
		return domain.CommandResult{}, err
	}
	if result == nil {
		return domain.CommandResult{}, domain.ErrInvalid
	}
	return *result, nil
}

func loadReconciliationForUpdate(ctx context.Context, tx pgx.Tx, tenantID, id string) (lockedReconciliation, error) {
	var current lockedReconciliation
	err := tx.QueryRow(ctx, `SELECT state,version,evidence_version,COALESCE(current_proposal_version,0),
		COALESCE(approved_by,''),COALESCE(approved_version,0)
		FROM reconciliation WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id).
		Scan(&current.state, &current.version, &current.evidenceVersion, &current.currentProposal, &current.approvedBy, &current.approvedVersion)
	if err != nil {
		return lockedReconciliation{}, mapReconciliationError(err)
	}
	return current, nil
}

func lockExternalReferenceForReconciliation(ctx context.Context, tx pgx.Tx, tenantID, reconciliationID string) (string, string, error) {
	var externalReferenceID, snapshotHash string
	err := tx.QueryRow(ctx, `SELECT id::text,COALESCE(snapshot_hash,'') FROM external_reference
		WHERE tenant_id=$1 AND id=(SELECT external_reference_id FROM reconciliation WHERE tenant_id=$1 AND id=$2)
		FOR UPDATE`, tenantID, reconciliationID).Scan(&externalReferenceID, &snapshotHash)
	if err != nil {
		return "", "", mapReconciliationError(err)
	}
	if snapshotHash == "" {
		return "", "", domain.ErrStale
	}
	return externalReferenceID, snapshotHash, nil
}

func hasPendingExternalLink(ctx context.Context, tx pgx.Tx, tenantID, reconciliationID string) (bool, error) {
	var pending bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM funding_project_link
		WHERE tenant_id=$1 AND reconciliation_id=$2 AND state IN ('pending_external','external_applied_pending_record'))`,
		tenantID, reconciliationID).Scan(&pending)
	return pending, mapReconciliationError(err)
}

func hasPendingExternalLinkForReference(ctx context.Context, tx pgx.Tx, tenantID, externalReferenceID string) (bool, error) {
	var pending bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM funding_project_link
		WHERE tenant_id=$1 AND external_reference_id=$2 AND state IN ('pending_external','external_applied_pending_record'))`,
		tenantID, externalReferenceID).Scan(&pending)
	return pending, mapReconciliationError(err)
}

func hasOtherPendingExternalLinkForReference(ctx context.Context, tx pgx.Tx, tenantID, externalReferenceID, linkID string) (bool, error) {
	var pending bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM funding_project_link
		WHERE tenant_id=$1 AND external_reference_id=$2 AND id::text<>$3
		  AND state IN ('pending_external','external_applied_pending_record'))`,
		tenantID, externalReferenceID, linkID).Scan(&pending)
	return pending, mapReconciliationError(err)
}

func invalidateRelatedProposalsAndApprovals(ctx context.Context, tx pgx.Tx, tenantID, externalReferenceID, newSnapshotHash, exceptReconciliationID, actor string) error {
	rows, err := tx.Query(ctx, `SELECT id::text,version,state,COALESCE(current_proposal_version,0) FROM reconciliation
		WHERE tenant_id=$1 AND external_reference_id=$2 AND id::text<>$3
		  AND (state='approved' OR (state='proposed' AND current_proposal_version IS NOT NULL))
		ORDER BY id FOR UPDATE`, tenantID, externalReferenceID, exceptReconciliationID)
	if err != nil {
		return mapReconciliationError(err)
	}
	type invalidation struct {
		id              string
		version         int64
		state           domain.State
		proposalVersion int64
	}
	items := make([]invalidation, 0)
	for rows.Next() {
		var item invalidation
		if err := rows.Scan(&item.id, &item.version, &item.state, &item.proposalVersion); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range items {
		newVersion := item.version + 1
		if _, err := tx.Exec(ctx, `UPDATE reconciliation SET state='investigating',version=$3,
			current_proposal_version=NULL,
			approved_by=NULL,approved_version=NULL,updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, item.id, newVersion); err != nil {
			return mapReconciliationError(err)
		}
		eventType := "proposal.invalidated"
		if item.state == domain.StateApproved {
			eventType = "approval.invalidated"
		}
		if err := appendReconciliationEventTx(ctx, tx, tenantID, item.id, newVersion,
			eventType, actor, map[string]any{
				"reason": "shared_external_snapshot_changed", "snapshot_hash": newSnapshotHash,
				"proposal_invalidated": item.proposalVersion > 0, "approval_invalidated": item.state == domain.StateApproved,
			}); err != nil {
			return err
		}
	}
	return nil
}

func appendReconciliationEventTx(ctx context.Context, tx pgx.Tx, tenantID, reconciliationID string, version int64, eventType, actor string, details any) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return domain.ErrInvalid
	}
	_, err = tx.Exec(ctx, `INSERT INTO reconciliation_event
		(tenant_id,reconciliation_id,version,event_type,actor,details) VALUES ($1,$2,$3,$4,$5,$6::jsonb)`,
		tenantID, reconciliationID, version, eventType, actor, payload)
	return mapReconciliationError(err)
}

func mapReconciliationError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) {
		switch postgresError.Code {
		case "23505":
			if strings.HasPrefix(postgresError.ConstraintName, "external_reference_") {
				return domain.ErrExternalReferenceExists
			}
			return domain.ErrConflict
		case "23503":
			return domain.ErrNotFound
		case "23514":
			if postgresError.ConstraintName == "funding_project_link_ceiling" || postgresError.ConstraintName == "allocation_link_ceiling" {
				return domain.ErrCeilingExceeded
			}
			if postgresError.ConstraintName == "funding_project_link_ceiling_unknown" {
				return domain.ErrCeilingUnavailable
			}
			return domain.ErrConflict
		case "55000", "40001", "40P01":
			return domain.ErrConflict
		case "22P02", "23502":
			return domain.ErrInvalid
		}
	}
	return fmt.Errorf("reconciliation persistence: %w", err)
}
