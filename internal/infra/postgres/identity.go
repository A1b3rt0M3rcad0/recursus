package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type IdentityStore struct{ pool *pgxpool.Pool }

func NewIdentityStore(pool *pgxpool.Pool) IdentityStore { return IdentityStore{pool: pool} }

func (store IdentityStore) IdentityRecord(ctx context.Context, entityType, entityID string) (domain.IdentityRecord, error) {
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return domain.IdentityRecord{}, err
	}
	defer tx.Rollback(ctx)
	record, err := loadIdentityRecordTx(ctx, tx, entityType, entityID)
	if err != nil {
		return domain.IdentityRecord{}, mapIdentityError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.IdentityRecord{}, mapIdentityError(err)
	}
	return record, nil
}

func (store IdentityStore) SaveCandidate(ctx context.Context, candidate domain.Candidate) (domain.Candidate, error) {
	if err := candidate.Validate(); err != nil {
		return domain.Candidate{}, err
	}
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return domain.Candidate{}, err
	}
	defer tx.Rollback(ctx)
	var leftGroup, rightGroup string
	if err := tx.QueryRow(ctx, `SELECT identity_group_id::text FROM identity_group_member
		WHERE entity_type=$1 AND entity_id=$2`, candidate.EntityType, candidate.LeftEntityID).Scan(&leftGroup); err != nil {
		return domain.Candidate{}, mapIdentityError(err)
	}
	if err := tx.QueryRow(ctx, `SELECT identity_group_id::text FROM identity_group_member
		WHERE entity_type=$1 AND entity_id=$2`, candidate.EntityType, candidate.RightEntityID).Scan(&rightGroup); err != nil {
		return domain.Candidate{}, mapIdentityError(err)
	}
	lockIDs := []string{leftGroup, rightGroup}
	sort.Strings(lockIDs)
	for _, groupID := range lockIDs {
		if err := lockIdentityGroupRow(ctx, tx, groupID); err != nil {
			return domain.Candidate{}, err
		}
	}
	var currentLeft, currentRight string
	if err := tx.QueryRow(ctx, `SELECT identity_group_id::text FROM identity_group_member
		WHERE entity_type=$1 AND entity_id=$2`, candidate.EntityType, candidate.LeftEntityID).Scan(&currentLeft); err != nil {
		return domain.Candidate{}, mapIdentityError(err)
	}
	if err := tx.QueryRow(ctx, `SELECT identity_group_id::text FROM identity_group_member
		WHERE entity_type=$1 AND entity_id=$2`, candidate.EntityType, candidate.RightEntityID).Scan(&currentRight); err != nil {
		return domain.Candidate{}, mapIdentityError(err)
	}
	if currentLeft != leftGroup || currentRight != rightGroup {
		return domain.Candidate{}, domain.ErrIdentityConflict
	}
	if leftGroup == rightGroup {
		return domain.Candidate{}, domain.ErrIdentityAlreadyResolved
	}
	signals, err := json.Marshal(candidate.Signals)
	if err != nil {
		return domain.Candidate{}, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO identity_candidate
		(entity_type,left_entity_id,right_entity_id,reason_code,signals,created_by)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6)
		ON CONFLICT (entity_type,left_entity_id,right_entity_id) DO NOTHING
		RETURNING id::text`, candidate.EntityType, candidate.LeftEntityID, candidate.RightEntityID,
		candidate.ReasonCode, signals, candidate.CreatedBy).Scan(&candidate.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id::text,reason_code,signals,created_by FROM identity_candidate
			WHERE entity_type=$1 AND left_entity_id=$2 AND right_entity_id=$3`, candidate.EntityType,
			candidate.LeftEntityID, candidate.RightEntityID).Scan(&candidate.ID, &candidate.ReasonCode, &signals, &candidate.CreatedBy)
		if err != nil {
			return domain.Candidate{}, mapIdentityError(err)
		}
		if err := json.Unmarshal(signals, &candidate.Signals); err != nil {
			return domain.Candidate{}, err
		}
	}
	if err != nil {
		return domain.Candidate{}, mapIdentityError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Candidate{}, mapIdentityError(err)
	}
	return candidate, nil
}

func (store IdentityStore) SaveCandidateDecision(ctx context.Context, decision domain.CandidateDecision) error {
	if err := decision.Validate(); err != nil {
		return err
	}
	if decision.Decision != "rejected" {
		return domain.ErrInvalidIdentityRecord
	}
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var existingCandidateID, existingDecision, existingRationale, existingActor string
	err = tx.QueryRow(ctx, `SELECT candidate_id::text,decision,rationale,decided_by
		FROM identity_candidate_decision WHERE request_id=$1`, decision.RequestID).Scan(
		&existingCandidateID, &existingDecision, &existingRationale, &existingActor)
	if err == nil {
		if existingCandidateID != decision.CandidateID || existingDecision != decision.Decision ||
			existingRationale != decision.Rationale || existingActor != decision.Actor {
			return domain.ErrIdentityConflict
		}
		return mapIdentityError(tx.Commit(ctx))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return mapIdentityError(err)
	}
	var candidateID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM identity_candidate WHERE id=$1`, decision.CandidateID).Scan(&candidateID)
	if err != nil {
		return mapIdentityError(err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "identity-candidate:"+candidateID); err != nil {
		return err
	}
	var requestCandidateID, requestDecision, requestRationale, requestActor string
	err = tx.QueryRow(ctx, `SELECT candidate_id::text,decision,rationale,decided_by
		FROM identity_candidate_decision WHERE request_id=$1`, decision.RequestID).Scan(
		&requestCandidateID, &requestDecision, &requestRationale, &requestActor)
	if err == nil {
		if requestCandidateID != decision.CandidateID || requestDecision != decision.Decision ||
			requestRationale != decision.Rationale || requestActor != decision.Actor {
			return domain.ErrIdentityConflict
		}
		return mapIdentityError(tx.Commit(ctx))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return mapIdentityError(err)
	}
	var version int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM identity_candidate_decision WHERE candidate_id=$1`, candidateID).Scan(&version); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO identity_candidate_decision
		(candidate_id,version,decision,rationale,decided_by,request_id) VALUES ($1,$2,'rejected',$3,$4,$5)`,
		candidateID, version, decision.Rationale, decision.Actor, decision.RequestID)
	if err != nil {
		return mapIdentityError(err)
	}
	return mapIdentityError(tx.Commit(ctx))
}

func (store IdentityStore) SaveAlias(ctx context.Context, alias domain.Alias, requestID string) (domain.Alias, error) {
	if err := alias.Validate(); err != nil || !validIdentityRequestID(requestID) {
		return domain.Alias{}, domain.ErrInvalidIdentityRecord
	}
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return domain.Alias{}, err
	}
	defer tx.Rollback(ctx)
	targetGroup, _, err := lockIdentityGroupForEntity(ctx, tx, alias.EntityType, alias.EntityID)
	if err != nil {
		return domain.Alias{}, err
	}
	var existingID, existingEntityID string
	err = tx.QueryRow(ctx, `SELECT id::text,entity_id::text FROM identity_alias
		WHERE entity_type=$1 AND identity_namespace=$2 AND external_key=$3
		AND jurisdiction IS NOT DISTINCT FROM NULLIF($4,'')
		AND budget_year IS NOT DISTINCT FROM NULLIF($5,0)`, alias.EntityType, alias.IdentityNamespace,
		alias.ExternalKey, alias.Jurisdiction, alias.BudgetYear).Scan(&existingID, &existingEntityID)
	if err == nil {
		var existingGroup string
		if err := tx.QueryRow(ctx, `SELECT identity_group_id::text FROM identity_group_member
			WHERE entity_type=$1 AND entity_id=$2`, alias.EntityType, existingEntityID).Scan(&existingGroup); err != nil {
			return domain.Alias{}, mapIdentityError(err)
		}
		if existingGroup != targetGroup {
			return domain.Alias{}, domain.ErrIdentityConflict
		}
		var persistedNamespace, persistedKey, persistedEvidence, persistedRationale, persistedCreator, persistedJurisdiction string
		var persistedYear int
		if err := tx.QueryRow(ctx, `SELECT identity_namespace,external_key,COALESCE(jurisdiction,''),COALESCE(budget_year,0),
			evidence_observation_id::text,rationale,created_by FROM identity_alias WHERE id=$1`, existingID).Scan(
			&persistedNamespace, &persistedKey, &persistedJurisdiction, &persistedYear,
			&persistedEvidence, &persistedRationale, &persistedCreator); err != nil {
			return domain.Alias{}, mapIdentityError(err)
		}
		alias.ID = existingID
		alias.EntityID = existingEntityID
		alias.IdentityNamespace = persistedNamespace
		alias.ExternalKey = persistedKey
		alias.EvidenceObservationID = persistedEvidence
		alias.Rationale = persistedRationale
		alias.CreatedBy = persistedCreator
		alias.Jurisdiction = persistedJurisdiction
		alias.BudgetYear = persistedYear
		if err := tx.Commit(ctx); err != nil {
			return domain.Alias{}, mapIdentityError(err)
		}
		return alias, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.Alias{}, mapIdentityError(err)
	}
	if !aliasEvidenceMatches(ctx, tx, alias.EntityType, alias.EvidenceObservationID, alias.IdentityNamespace, alias.ExternalKey, alias.Jurisdiction, alias.BudgetYear) {
		return domain.Alias{}, domain.ErrIdentityInsufficientProof
	}
	err = tx.QueryRow(ctx, `INSERT INTO identity_alias
		(entity_type,entity_id,identity_namespace,external_key,jurisdiction,budget_year,evidence_observation_id,rationale,created_by)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,0),$7,$8,$9) RETURNING id::text`,
		alias.EntityType, alias.EntityID, alias.IdentityNamespace, alias.ExternalKey, alias.Jurisdiction,
		alias.BudgetYear, alias.EvidenceObservationID, alias.Rationale, alias.CreatedBy).Scan(&alias.ID)
	if err != nil {
		return domain.Alias{}, mapIdentityError(err)
	}
	details, _ := json.Marshal(map[string]any{
		"alias_id": alias.ID, "identity_namespace": alias.IdentityNamespace, "external_key": alias.ExternalKey,
		"jurisdiction": alias.Jurisdiction, "budget_year": alias.BudgetYear,
	})
	if err := insertIdentityEvent(ctx, tx, requestID, "alias_add", alias.EntityType, alias.EntityID, "",
		targetGroup, alias.EvidenceObservationID, alias.Rationale, alias.CreatedBy, details); err != nil {
		return domain.Alias{}, mapIdentityError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Alias{}, mapIdentityError(err)
	}
	return alias, nil
}

func (store IdentityStore) SaveAssertion(ctx context.Context, assertion domain.FieldAssertion) (domain.FieldAssertion, error) {
	if err := assertion.Validate(); err != nil {
		return domain.FieldAssertion{}, err
	}
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return domain.FieldAssertion{}, err
	}
	defer tx.Rollback(ctx)
	groupID, _, err := lockIdentityGroupForEntity(ctx, tx, assertion.EntityType, assertion.EntityID)
	if err != nil {
		return domain.FieldAssertion{}, err
	}
	if err := lockIdentityAssertionFields(ctx, tx, groupID); err != nil {
		return domain.FieldAssertion{}, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO assertion
		(id,entity_type,entity_id,field,source_id,source_record_key,observation_id,supersedes_id,value,observed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid,$9::jsonb,$10) RETURNING created_at`,
		assertion.ID, assertion.EntityType, assertion.EntityID, assertion.Field, assertion.SourceID,
		assertion.SourceRecordKey, assertion.ObservationID, assertion.SupersedesID, assertion.Value, assertion.ObservedAt).Scan(new(time.Time))
	if err != nil {
		return domain.FieldAssertion{}, mapIdentityError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.FieldAssertion{}, mapIdentityError(err)
	}
	return assertion, nil
}

func (store IdentityStore) SavePrecedenceRule(ctx context.Context, rule domain.PrecedenceRule, actor string) error {
	if err := rule.Validate(); err != nil || actor == "" {
		return domain.ErrInvalidPrecedenceRule
	}
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := lockIdentityPolicy(ctx, tx, rule.EntityType, rule.Field, rule.Version); err != nil {
		return err
	}
	var policyUsed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM assertion_selection
		WHERE entity_type=$1 AND field=$2 AND policy_version=$3)`, rule.EntityType, rule.Field, rule.Version).Scan(&policyUsed); err != nil {
		return mapIdentityError(err)
	}
	if policyUsed {
		return domain.ErrIdentityConflict
	}
	var latestVersion int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(policy_version),0) FROM identity_precedence_policy
		WHERE entity_type=$1 AND field=$2`, rule.EntityType, rule.Field).Scan(&latestVersion); err != nil {
		return mapIdentityError(err)
	}
	if rule.Version < latestVersion {
		return domain.ErrIdentityConflict
	}
	var overlaps bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identity_precedence_policy
		WHERE entity_type=$1 AND field=$2 AND policy_version=$3 AND source_id=$4
		AND tstzrange(effective_from,effective_until,'[)') && tstzrange($5::timestamptz,$6::timestamptz,'[)'))`,
		rule.EntityType, rule.Field, rule.Version, rule.SourceID, rule.EffectiveFrom, rule.EffectiveUntil).Scan(&overlaps); err != nil {
		return mapIdentityError(err)
	}
	if overlaps {
		return domain.ErrIdentityConflict
	}
	_, err = tx.Exec(ctx, `INSERT INTO identity_precedence_policy
		(entity_type,field,policy_version,source_id,priority,effective_from,effective_until,rationale,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, rule.EntityType, rule.Field, rule.Version, rule.SourceID,
		rule.Priority, rule.EffectiveFrom, rule.EffectiveUntil, rule.Rationale, actor)
	if err != nil {
		return mapIdentityError(err)
	}
	return mapIdentityError(tx.Commit(ctx))
}

func (store IdentityStore) AssertionsForGroup(ctx context.Context, entityType, entityID, field string) ([]domain.FieldAssertion, error) {
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var groupID string
	if err := tx.QueryRow(ctx, `SELECT member.identity_group_id::text FROM identity_group_member member
		JOIN identity_group identity_group ON identity_group.id=member.identity_group_id AND identity_group.status='active'
		WHERE member.entity_type=$1 AND member.entity_id=$2`, entityType, entityID).Scan(&groupID); err != nil {
		return nil, mapIdentityError(err)
	}
	rows, err := tx.Query(ctx, `SELECT assertion.id::text,assertion.entity_type,assertion.entity_id::text,assertion.field,
		assertion.source_id,assertion.source_record_key,assertion.observation_id::text,COALESCE(assertion.supersedes_id::text,''),
		assertion.value,assertion.observed_at
		FROM assertion
		JOIN identity_group_member member ON member.entity_type=assertion.entity_type AND member.entity_id=assertion.entity_id
		WHERE member.identity_group_id=$1 AND assertion.field=$2
		ORDER BY assertion.source_id,assertion.source_record_key,assertion.observed_at,assertion.id`, groupID, field)
	if err != nil {
		return nil, mapIdentityError(err)
	}
	defer rows.Close()
	assertions := make([]domain.FieldAssertion, 0)
	for rows.Next() {
		var assertion domain.FieldAssertion
		var value []byte
		if err := rows.Scan(&assertion.ID, &assertion.EntityType, &assertion.EntityID, &assertion.Field,
			&assertion.SourceID, &assertion.SourceRecordKey, &assertion.ObservationID, &assertion.SupersedesID,
			&value, &assertion.ObservedAt); err != nil {
			return nil, err
		}
		assertion.Value = append(assertion.Value[:0], value...)
		assertions = append(assertions, assertion)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapIdentityError(err)
	}
	return assertions, nil
}

func (store IdentityStore) PrecedenceRules(ctx context.Context, entityType, field string, version int64) ([]domain.PrecedenceRule, error) {
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT entity_type,field,source_id,priority,policy_version,effective_from,effective_until,rationale
		FROM identity_precedence_policy WHERE entity_type=$1 AND field=$2 AND policy_version=$3
		ORDER BY priority,source_id,effective_from`, entityType, field, version)
	if err != nil {
		return nil, mapIdentityError(err)
	}
	defer rows.Close()
	rules := make([]domain.PrecedenceRule, 0)
	for rows.Next() {
		var rule domain.PrecedenceRule
		if err := rows.Scan(&rule.EntityType, &rule.Field, &rule.SourceID, &rule.Priority, &rule.Version,
			&rule.EffectiveFrom, &rule.EffectiveUntil, &rule.Rationale); err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapIdentityError(err)
	}
	return rules, nil
}

func identityAssertionsForGroupTx(ctx context.Context, tx pgx.Tx, groupID, field string) ([]domain.FieldAssertion, error) {
	rows, err := tx.Query(ctx, `SELECT assertion.id::text,assertion.entity_type,assertion.entity_id::text,assertion.field,
		assertion.source_id,assertion.source_record_key,assertion.observation_id::text,COALESCE(assertion.supersedes_id::text,''),
		assertion.value,assertion.observed_at
		FROM assertion
		JOIN identity_group_member member ON member.entity_type=assertion.entity_type AND member.entity_id=assertion.entity_id
		WHERE member.identity_group_id=$1 AND assertion.field=$2
		ORDER BY assertion.source_id,assertion.source_record_key,assertion.observed_at,assertion.id`, groupID, field)
	if err != nil {
		return nil, mapIdentityError(err)
	}
	defer rows.Close()
	assertions := make([]domain.FieldAssertion, 0)
	for rows.Next() {
		var assertion domain.FieldAssertion
		var value []byte
		if err := rows.Scan(&assertion.ID, &assertion.EntityType, &assertion.EntityID, &assertion.Field,
			&assertion.SourceID, &assertion.SourceRecordKey, &assertion.ObservationID, &assertion.SupersedesID,
			&value, &assertion.ObservedAt); err != nil {
			return nil, err
		}
		assertion.Value = append(assertion.Value[:0], value...)
		assertions = append(assertions, assertion)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return assertions, nil
}

func identityPrecedenceRulesTx(ctx context.Context, tx pgx.Tx, entityType, field string, version int64) ([]domain.PrecedenceRule, error) {
	rows, err := tx.Query(ctx, `SELECT entity_type,field,source_id,priority,policy_version,effective_from,effective_until,rationale
		FROM identity_precedence_policy WHERE entity_type=$1 AND field=$2 AND policy_version=$3
		ORDER BY priority,source_id,effective_from`, entityType, field, version)
	if err != nil {
		return nil, mapIdentityError(err)
	}
	defer rows.Close()
	rules := make([]domain.PrecedenceRule, 0)
	for rows.Next() {
		var rule domain.PrecedenceRule
		if err := rows.Scan(&rule.EntityType, &rule.Field, &rule.SourceID, &rule.Priority, &rule.Version,
			&rule.EffectiveFrom, &rule.EffectiveUntil, &rule.Rationale); err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rules, nil
}

func (store IdentityStore) SelectionForRequest(ctx context.Context, requestID string) (domain.AssertionSelection,
	[]domain.AssertionConflict, string, bool, error) {
	if !validIdentityRequestID(requestID) {
		return domain.AssertionSelection{}, nil, "", false, domain.ErrInvalidAssertion
	}
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return domain.AssertionSelection{}, nil, "", false, err
	}
	defer tx.Rollback(ctx)
	selection, conflicts, actor, found, err := identitySelectionForRequest(ctx, tx, requestID)
	if err != nil {
		return domain.AssertionSelection{}, nil, "", false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AssertionSelection{}, nil, "", false, mapIdentityError(err)
	}
	return selection, conflicts, actor, found, nil
}

func (store IdentityStore) SaveSelection(ctx context.Context, selection domain.AssertionSelection, actor, requestID string) (domain.AssertionSelection, []domain.AssertionConflict, error) {
	if actor == "" || !validIdentityRequestID(requestID) {
		return domain.AssertionSelection{}, nil, domain.ErrInvalidAssertion
	}
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	defer tx.Rollback(ctx)
	stored, storedConflicts, storedActor, existing, err := identitySelectionForRequest(ctx, tx, requestID)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	if existing {
		if !sameIdentitySelectionRequest(stored, storedActor, selection, actor) {
			return domain.AssertionSelection{}, nil, domain.ErrIdentityConflict
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.AssertionSelection{}, nil, mapIdentityError(err)
		}
		return stored, storedConflicts, nil
	}
	if err := lockIdentityPolicy(ctx, tx, selection.EntityType, selection.Field, selection.PolicyVersion); err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	if _, _, err := lockIdentityGroupForEntity(ctx, tx, selection.EntityType, selection.EntityID); err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	groupID, _, err := identityGroupIDForEntity(ctx, tx, selection.EntityType, selection.EntityID)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	if err := lockIdentityAssertionFields(ctx, tx, groupID); err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	stored, storedConflicts, storedActor, existing, err = identitySelectionForRequest(ctx, tx, requestID)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	if existing {
		if !sameIdentitySelectionRequest(stored, storedActor, selection, actor) {
			return domain.AssertionSelection{}, nil, domain.ErrIdentityConflict
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.AssertionSelection{}, nil, mapIdentityError(err)
		}
		return stored, storedConflicts, nil
	}
	assertions, err := identityAssertionsForGroupTx(ctx, tx, groupID, selection.Field)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	rules, err := identityPrecedenceRulesTx(ctx, tx, selection.EntityType, selection.Field, selection.PolicyVersion)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	explicitAssertionID := ""
	if selection.ManualOverride {
		explicitAssertionID = selection.Assertion.ID
	}
	verifiedSelection, verifiedConflicts, err := domain.SelectAssertion(assertions, rules, selection.EntityType, selection.EntityID,
		selection.Field, selection.PolicyVersion, selection.AsOf, explicitAssertionID, selection.Reason)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	if !sameIdentitySelectionRequest(verifiedSelection, actor, selection, actor) ||
		(verifiedSelection.ManualOverride && !stringsEqualUUID(verifiedSelection.Assertion.ID, selection.Assertion.ID)) {
		return domain.AssertionSelection{}, nil, domain.ErrIdentityConflict
	}
	verifiedSelection.PolicyVersion = selection.PolicyVersion
	verifiedSelection.EntityID = selection.EntityID
	verifiedSelection.AsOf = selection.AsOf.UTC()
	conflictData, err := json.Marshal(verifiedConflicts)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	var version int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM assertion_selection
		WHERE entity_type=$1 AND entity_id=$2 AND field=$3`, selection.EntityType, selection.EntityID, selection.Field).Scan(&version); err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO assertion_selection
		(request_id,entity_type,entity_id,field,version,assertion_id,policy_version,as_of,manual_override,rationale,conflicts,selected_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12)`, requestID, verifiedSelection.EntityType, verifiedSelection.EntityID,
		verifiedSelection.Field, version, verifiedSelection.Assertion.ID, verifiedSelection.PolicyVersion, verifiedSelection.AsOf,
		verifiedSelection.ManualOverride, verifiedSelection.Reason, conflictData, actor)
	if err != nil {
		return domain.AssertionSelection{}, nil, mapIdentityError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AssertionSelection{}, nil, mapIdentityError(err)
	}
	return verifiedSelection, verifiedConflicts, nil
}

func (store IdentityStore) MergeIdentity(ctx context.Context, request domain.MergeRequest) (domain.Group, error) {
	if err := request.Validate(); err != nil {
		return domain.Group{}, err
	}
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return domain.Group{}, err
	}
	defer tx.Rollback(ctx)
	if group, found, err := identityEventResult(ctx, tx, request.RequestID, "merge", request.EntityType,
		request.KeepEntityID, request.Rationale, request.EvidenceObservationID, request.Actor,
		"merge_entity_id", request.MergeEntityID); err != nil {
		return domain.Group{}, err
	} else if found {
		if err := tx.Commit(ctx); err != nil {
			return domain.Group{}, mapIdentityError(err)
		}
		return group, nil
	}
	if !publicObservationExists(ctx, tx, request.EvidenceObservationID) {
		return domain.Group{}, domain.ErrEvidenceUnavailable
	}
	keepGroup, _, err := identityGroupIDForEntity(ctx, tx, request.EntityType, request.KeepEntityID)
	if err != nil {
		return domain.Group{}, err
	}
	mergeGroup, _, err := identityGroupIDForEntity(ctx, tx, request.EntityType, request.MergeEntityID)
	if err != nil {
		return domain.Group{}, err
	}
	lockIDs := []string{keepGroup, mergeGroup}
	sort.Strings(lockIDs)
	for _, groupID := range lockIDs {
		if err := lockIdentityGroupRow(ctx, tx, groupID); err != nil {
			return domain.Group{}, err
		}
	}
	if group, found, err := identityEventResult(ctx, tx, request.RequestID, "merge", request.EntityType,
		request.KeepEntityID, request.Rationale, request.EvidenceObservationID, request.Actor,
		"merge_entity_id", request.MergeEntityID); err != nil {
		return domain.Group{}, err
	} else if found {
		if err := tx.Commit(ctx); err != nil {
			return domain.Group{}, mapIdentityError(err)
		}
		return group, nil
	}
	currentKeep, _, err := identityGroupIDForEntity(ctx, tx, request.EntityType, request.KeepEntityID)
	if err != nil {
		return domain.Group{}, err
	}
	currentMerge, _, err := identityGroupIDForEntity(ctx, tx, request.EntityType, request.MergeEntityID)
	if err != nil {
		return domain.Group{}, err
	}
	if currentKeep != keepGroup || currentMerge != mergeGroup {
		return domain.Group{}, domain.ErrIdentityConflict
	}
	if keepGroup == mergeGroup {
		return domain.Group{}, domain.ErrIdentityAlreadyResolved
	}
	keepInfo, err := getIdentityGroup(ctx, tx, keepGroup)
	if err != nil {
		return domain.Group{}, err
	}
	mergeInfo, err := getIdentityGroup(ctx, tx, mergeGroup)
	if err != nil {
		return domain.Group{}, err
	}
	if keepInfo.status != "active" || mergeInfo.status != "active" {
		return domain.Group{}, domain.ErrIdentityConflict
	}
	keepRecord, err := loadIdentityRecordTx(ctx, tx, request.EntityType, request.KeepEntityID)
	if err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	mergeRecord, err := loadIdentityRecordTx(ctx, tx, request.EntityType, request.MergeEntityID)
	if err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	match, err := domain.CompareRecords(keepRecord, mergeRecord)
	if err != nil {
		return domain.Group{}, err
	}
	if !publicObservationMatchesIdentity(ctx, tx, request.EntityType, request.EvidenceObservationID, keepRecord.IdentityNamespace,
		keepRecord.ExternalKey, keepRecord.Jurisdiction, keepRecord.BudgetYear) &&
		!publicObservationMatchesIdentity(ctx, tx, request.EntityType, request.EvidenceObservationID, mergeRecord.IdentityNamespace,
			mergeRecord.ExternalKey, mergeRecord.Jurisdiction, mergeRecord.BudgetYear) {
		return domain.Group{}, domain.ErrEvidenceUnavailable
	}
	if match.Kind == domain.MatchDistinct {
		return domain.Group{}, domain.ErrIdentityScopeMismatch
	}
	if match.Kind == domain.MatchCandidate && !identityAliasProvesEntity(ctx, tx, request.EntityType,
		request.KeepEntityID, request.MergeEntityID, keepRecord, mergeRecord) {
		return domain.Group{}, domain.ErrIdentityInsufficientProof
	}
	if err := recordAcceptedCandidateDecision(ctx, tx, request); err != nil {
		return domain.Group{}, err
	}
	if err := lockIdentityAssertionFields(ctx, tx, keepGroup, mergeGroup); err != nil {
		return domain.Group{}, err
	}
	memberIDs, err := identityGroupMemberIDs(ctx, tx, mergeGroup)
	if err != nil {
		return domain.Group{}, err
	}
	before, err := json.Marshal(map[string]any{
		"source_group_id": mergeGroup, "target_group_id": keepGroup,
		"source_representative_before": mergeInfo.representative,
		"target_representative_before": keepInfo.representative,
		"moved_entity_ids":             memberIDs, "representative_after": request.KeepEntityID,
		"keep_entity_id": request.KeepEntityID, "merge_entity_id": request.MergeEntityID,
		"match_kind": match.Kind, "match_reason": match.ReasonCode,
	})
	if err != nil {
		return domain.Group{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE identity_group_member SET is_representative=false WHERE identity_group_id=$1`, keepGroup); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE identity_group_member SET identity_group_id=$1,is_representative=(entity_id=$2)
		WHERE identity_group_id=$3`, keepGroup, request.KeepEntityID, mergeGroup); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE identity_group_member SET is_representative=(entity_id=$2)
		WHERE identity_group_id=$1`, keepGroup, request.KeepEntityID); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE identity_group SET representative_entity_id=$2,version=version+1,updated_at=now()
		WHERE id=$1`, keepGroup, request.KeepEntityID); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE identity_group SET status='merged',merged_into_group_id=$2,version=version+1,updated_at=now()
		WHERE id=$1`, mergeGroup, keepGroup); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	if err := captureIdentityConflicts(ctx, tx, keepGroup); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	result, err := readIdentityGroupSummary(ctx, tx, keepGroup)
	if err != nil {
		return domain.Group{}, err
	}
	before, err = identityEventDetailsWithResult(before, result)
	if err != nil {
		return domain.Group{}, err
	}
	if err := insertIdentityEvent(ctx, tx, request.RequestID, "merge", request.EntityType, request.KeepEntityID,
		mergeGroup, keepGroup, request.EvidenceObservationID, request.Rationale, request.Actor, before); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	return result, nil
}

func (store IdentityStore) SplitIdentity(ctx context.Context, request domain.SplitRequest) (domain.Group, error) {
	if err := request.Validate(); err != nil {
		return domain.Group{}, err
	}
	tx, err := store.beginIdentityTx(ctx)
	if err != nil {
		return domain.Group{}, err
	}
	defer tx.Rollback(ctx)
	if group, found, err := identityEventResult(ctx, tx, request.RequestID, "split", request.EntityType,
		request.EntityID, request.Rationale, request.EvidenceObservationID, request.Actor,
		"new_representative_entity_id", request.NewRepresentativeEntityID); err != nil {
		return domain.Group{}, err
	} else if found {
		if err := tx.Commit(ctx); err != nil {
			return domain.Group{}, mapIdentityError(err)
		}
		return group, nil
	}
	if !publicObservationExists(ctx, tx, request.EvidenceObservationID) {
		return domain.Group{}, domain.ErrEvidenceUnavailable
	}
	groupID, _, err := identityGroupIDForEntity(ctx, tx, request.EntityType, request.EntityID)
	if err != nil {
		return domain.Group{}, err
	}
	if _, _, err := lockIdentityGroupForEntity(ctx, tx, request.EntityType, request.EntityID); err != nil {
		return domain.Group{}, err
	}
	if group, found, err := identityEventResult(ctx, tx, request.RequestID, "split", request.EntityType,
		request.EntityID, request.Rationale, request.EvidenceObservationID, request.Actor,
		"new_representative_entity_id", request.NewRepresentativeEntityID); err != nil {
		return domain.Group{}, err
	} else if found {
		if err := tx.Commit(ctx); err != nil {
			return domain.Group{}, mapIdentityError(err)
		}
		return group, nil
	}
	currentGroupID, _, err := identityGroupIDForEntity(ctx, tx, request.EntityType, request.EntityID)
	if err != nil || currentGroupID != groupID {
		return domain.Group{}, domain.ErrIdentityConflict
	}
	info, err := getIdentityGroup(ctx, tx, groupID)
	if err != nil {
		return domain.Group{}, err
	}
	if info.status != "active" || info.memberCount < 2 {
		return domain.Group{}, domain.ErrIdentitySplitInvalid
	}
	record, err := loadIdentityRecordTx(ctx, tx, request.EntityType, request.EntityID)
	if err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	if !publicObservationMatchesIdentity(ctx, tx, request.EntityType, request.EvidenceObservationID, record.IdentityNamespace,
		record.ExternalKey, record.Jurisdiction, record.BudgetYear) {
		return domain.Group{}, domain.ErrEvidenceUnavailable
	}
	isRepresentative := request.EntityID == info.representative
	newRepresentative := request.NewRepresentativeEntityID
	if isRepresentative {
		if newRepresentative == "" || !identityGroupHasMember(ctx, tx, groupID, request.EntityType, newRepresentative) {
			return domain.Group{}, domain.ErrIdentitySplitInvalid
		}
	} else if newRepresentative != "" {
		return domain.Group{}, domain.ErrIdentitySplitInvalid
	}
	if err := lockIdentityAssertionFields(ctx, tx, groupID); err != nil {
		return domain.Group{}, err
	}
	var newGroupID string
	if err := tx.QueryRow(ctx, `INSERT INTO identity_group (entity_type,representative_entity_id)
		VALUES ($1,$2) RETURNING id::text`, request.EntityType, request.EntityID).Scan(&newGroupID); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	if isRepresentative {
		if _, err := tx.Exec(ctx, `UPDATE identity_group_member SET is_representative=(entity_id=$2)
			WHERE identity_group_id=$1`, groupID, newRepresentative); err != nil {
			return domain.Group{}, mapIdentityError(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE identity_group SET representative_entity_id=$2,version=version+1,updated_at=now()
			WHERE id=$1`, groupID, newRepresentative); err != nil {
			return domain.Group{}, mapIdentityError(err)
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE identity_group SET version=version+1,updated_at=now() WHERE id=$1`, groupID); err != nil {
			return domain.Group{}, mapIdentityError(err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE identity_group_member SET identity_group_id=$1,is_representative=true
		WHERE entity_type=$2 AND entity_id=$3`, newGroupID, request.EntityType, request.EntityID); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	if err := captureIdentityConflicts(ctx, tx, newGroupID); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	details, err := json.Marshal(map[string]any{
		"source_group_id": groupID, "target_group_id": newGroupID,
		"representative_before":        info.representative,
		"representative_after":         newRepresentative,
		"split_entity_id":              request.EntityID,
		"new_representative_entity_id": newRepresentative,
	})
	if err != nil {
		return domain.Group{}, err
	}
	result, err := readIdentityGroupSummary(ctx, tx, newGroupID)
	if err != nil {
		return domain.Group{}, err
	}
	details, err = identityEventDetailsWithResult(details, result)
	if err != nil {
		return domain.Group{}, err
	}
	if err := insertIdentityEvent(ctx, tx, request.RequestID, "split", request.EntityType, request.EntityID,
		groupID, newGroupID, request.EvidenceObservationID, request.Rationale, request.Actor, details); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	return result, nil
}

type identityGroupInfo struct {
	status         string
	representative string
	version        int64
	memberCount    int
}

func (store IdentityStore) beginIdentityTx(ctx context.Context) (pgx.Tx, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SET LOCAL ROLE recursos_app`); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func loadIdentityRecordTx(ctx context.Context, tx pgx.Tx, entityType, entityID string) (domain.IdentityRecord, error) {
	var query string
	switch entityType {
	case "public_entity":
		query = `SELECT id::text,'public_entity',identity_namespace,external_key,COALESCE(jurisdiction,''),0,COALESCE(cnpj,''),name FROM public_entity WHERE id=$1`
	case "author":
		query = `SELECT id::text,'author',identity_namespace,external_key,COALESCE(jurisdiction,''),0,'',name FROM author WHERE id=$1`
	case "amendment":
		query = `SELECT id::text,'amendment',code_namespace,COALESCE(official_code,provisional_key),origin_jurisdiction,budget_year,'',COALESCE(object_original,'') FROM amendment WHERE id=$1`
	case "allocation":
		query = `SELECT allocation.id::text,'allocation',allocation.identity_namespace,allocation.external_key,
			amendment.origin_jurisdiction,amendment.budget_year,'',COALESCE(allocation.object_original,'')
			FROM allocation JOIN amendment ON amendment.id=allocation.amendment_id WHERE allocation.id=$1`
	case "instrument":
		query = `SELECT instrument.id::text,'instrument',instrument.namespace,instrument.code,
			COALESCE(public_entity.jurisdiction,''),COALESCE(EXTRACT(YEAR FROM instrument.valid_from)::integer,0),'',COALESCE(instrument.object_original,'')
			FROM instrument LEFT JOIN public_entity ON public_entity.id=instrument.grantor_entity_id WHERE instrument.id=$1`
	case "financial_event":
		query = `SELECT id::text,'financial_event',namespace,external_key,'',COALESCE(EXTRACT(YEAR FROM event_date)::integer,0),'','' FROM financial_event WHERE id=$1`
	default:
		return domain.IdentityRecord{}, domain.ErrIdentityNotFound
	}
	var record domain.IdentityRecord
	if err := tx.QueryRow(ctx, query, entityID).Scan(&record.ID, &record.EntityType, &record.IdentityNamespace,
		&record.ExternalKey, &record.Jurisdiction, &record.BudgetYear, &record.CNPJ, &record.ObjectOriginal); err != nil {
		return domain.IdentityRecord{}, err
	}
	return record, nil
}

func lockIdentityGroupForEntity(ctx context.Context, tx pgx.Tx, entityType, entityID string) (string, identityGroupInfo, error) {
	groupID, _, err := identityGroupIDForEntity(ctx, tx, entityType, entityID)
	if err != nil {
		return "", identityGroupInfo{}, err
	}
	info, err := getIdentityGroupForUpdate(ctx, tx, groupID)
	if err != nil {
		return "", identityGroupInfo{}, err
	}
	current, _, err := identityGroupIDForEntity(ctx, tx, entityType, entityID)
	if err != nil || current != groupID {
		return "", identityGroupInfo{}, domain.ErrIdentityConflict
	}
	if info.status != "active" {
		return "", identityGroupInfo{}, domain.ErrIdentityConflict
	}
	return groupID, info, nil
}

func lockIdentityGroupRow(ctx context.Context, tx pgx.Tx, groupID string) error {
	var lockedID string
	err := tx.QueryRow(ctx, `SELECT id::text FROM identity_group WHERE id=$1 FOR UPDATE`, groupID).Scan(&lockedID)
	return mapIdentityError(err)
}

func identityGroupIDForEntity(ctx context.Context, tx pgx.Tx, entityType, entityID string) (string, bool, error) {
	var groupID string
	var representative bool
	if err := tx.QueryRow(ctx, `SELECT identity_group_id::text,is_representative FROM identity_group_member
		WHERE entity_type=$1 AND entity_id=$2`, entityType, entityID).Scan(&groupID, &representative); err != nil {
		return "", false, mapIdentityError(err)
	}
	return groupID, representative, nil
}

func getIdentityGroup(ctx context.Context, tx pgx.Tx, groupID string) (identityGroupInfo, error) {
	return readIdentityGroupInfo(ctx, tx, groupID, false)
}

func getIdentityGroupForUpdate(ctx context.Context, tx pgx.Tx, groupID string) (identityGroupInfo, error) {
	return readIdentityGroupInfo(ctx, tx, groupID, true)
}

func readIdentityGroupInfo(ctx context.Context, tx pgx.Tx, groupID string, lock bool) (identityGroupInfo, error) {
	query := `SELECT status,representative_entity_id::text,version,
		(SELECT count(*)::integer FROM identity_group_member WHERE identity_group_id=identity_group.id)
		FROM identity_group WHERE id=$1`
	if lock {
		query = `SELECT status,representative_entity_id::text,version,
			(SELECT count(*)::integer FROM identity_group_member WHERE identity_group_id=identity_group.id)
			FROM identity_group WHERE id=$1 FOR UPDATE`
	}
	var info identityGroupInfo
	if err := tx.QueryRow(ctx, query, groupID).Scan(&info.status, &info.representative, &info.version, &info.memberCount); err != nil {
		return identityGroupInfo{}, mapIdentityError(err)
	}
	return info, nil
}

func readIdentityGroupSummary(ctx context.Context, tx pgx.Tx, groupID string) (domain.Group, error) {
	var group domain.Group
	err := tx.QueryRow(ctx, `SELECT id::text,entity_type,representative_entity_id::text,version,
		(SELECT count(*)::integer FROM identity_group_member WHERE identity_group_id=identity_group.id)
		FROM identity_group WHERE id=$1 AND status='active'`, groupID).Scan(&group.ID, &group.EntityType,
		&group.RepresentativeEntityID, &group.Version, &group.MemberCount)
	if err != nil {
		return domain.Group{}, mapIdentityError(err)
	}
	return group, nil
}

func identityGroupMemberIDs(ctx context.Context, tx pgx.Tx, groupID string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT entity_id::text FROM identity_group_member WHERE identity_group_id=$1 ORDER BY entity_id`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func recordAcceptedCandidateDecision(ctx context.Context, tx pgx.Tx, request domain.MergeRequest) error {
	left, right := request.KeepEntityID, request.MergeEntityID
	if right < left {
		left, right = right, left
	}
	var candidateID string
	err := tx.QueryRow(ctx, `SELECT id::text FROM identity_candidate
		WHERE entity_type=$1 AND left_entity_id=$2 AND right_entity_id=$3`,
		request.EntityType, left, right).Scan(&candidateID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return mapIdentityError(err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "identity-candidate:"+candidateID); err != nil {
		return err
	}
	var requestCandidateID, requestDecision, requestRationale, requestActor string
	err = tx.QueryRow(ctx, `SELECT candidate_id::text,decision,rationale,decided_by
		FROM identity_candidate_decision WHERE request_id=$1`, request.RequestID).Scan(
		&requestCandidateID, &requestDecision, &requestRationale, &requestActor)
	if err == nil {
		if requestCandidateID != candidateID || requestDecision != "accepted" ||
			requestRationale != request.Rationale || requestActor != request.Actor {
			return domain.ErrIdentityConflict
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return mapIdentityError(err)
	}
	var version int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM identity_candidate_decision WHERE candidate_id=$1`, candidateID).Scan(&version); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO identity_candidate_decision
		(candidate_id,version,decision,rationale,decided_by,request_id) VALUES ($1,$2,'accepted',$3,$4,$5)`,
		candidateID, version, request.Rationale, request.Actor, request.RequestID)
	return mapIdentityError(err)
}

func identityGroupHasMember(ctx context.Context, tx pgx.Tx, groupID, entityType, entityID string) bool {
	var exists bool
	_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identity_group_member WHERE identity_group_id=$1 AND entity_type=$2 AND entity_id=$3)`,
		groupID, entityType, entityID).Scan(&exists)
	return exists
}

func publicObservationExists(ctx context.Context, tx pgx.Tx, observationID string) bool {
	var exists bool
	_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM observation WHERE id=$1 AND visibility='public' AND tenant_id IS NULL)`, observationID).Scan(&exists)
	return exists
}

func aliasEvidenceMatches(ctx context.Context, tx pgx.Tx, entityType, observationID, namespace, externalKey, jurisdiction string, budgetYear int) bool {
	return publicObservationMatchesIdentity(ctx, tx, entityType, observationID, namespace, externalKey, jurisdiction, budgetYear)
}

func publicObservationMatchesIdentity(ctx context.Context, tx pgx.Tx, entityType, observationID, namespace, externalKey, jurisdiction string, budgetYear int) bool {
	var fieldsBytes []byte
	var observationType string
	if err := tx.QueryRow(ctx, `SELECT entity_type,fields FROM observation WHERE id=$1 AND visibility='public' AND tenant_id IS NULL`, observationID).Scan(&observationType, &fieldsBytes); err != nil {
		return false
	}
	if observationType != entityType && observationType != "administrative_observation" {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(fieldsBytes, &fields) != nil {
		return false
	}
	var observedNamespace, observedKey, observedJurisdiction string
	var observedYear int
	if !decodeIdentityField(fields, &observedNamespace, "identity_namespace", "code_namespace", "namespace") ||
		!decodeIdentityField(fields, &observedKey, "identity_external_key", "official_code", "provisional_key", "external_key", "code") {
		return false
	}
	if raw, exists := fields["jurisdiction"]; exists && json.Unmarshal(raw, &observedJurisdiction) != nil {
		return false
	}
	if raw, exists := fields["budget_year"]; exists && json.Unmarshal(raw, &observedYear) != nil {
		return false
	}
	return observedNamespace == namespace && observedKey == externalKey &&
		observedJurisdiction == jurisdiction && observedYear == budgetYear
}

func decodeIdentityField(fields map[string]json.RawMessage, destination *string, names ...string) bool {
	for _, name := range names {
		if raw, exists := fields[name]; exists {
			return json.Unmarshal(raw, destination) == nil
		}
	}
	return false
}

func identityAliasProvesEntity(ctx context.Context, tx pgx.Tx, entityType, keepID, mergeID string,
	keepRecord, mergeRecord domain.IdentityRecord) bool {
	checks := []struct {
		aliasEntity string
		record      domain.IdentityRecord
	}{
		{keepID, mergeRecord}, {mergeID, keepRecord},
	}
	for _, check := range checks {
		if check.record.IdentityNamespace == "" || check.record.ExternalKey == "" {
			continue
		}
		var exists bool
		if tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identity_alias
			WHERE entity_type=$1 AND entity_id=$2 AND identity_namespace=$3 AND external_key=$4
			AND jurisdiction IS NOT DISTINCT FROM NULLIF($5,'')
			AND budget_year IS NOT DISTINCT FROM NULLIF($6,0))`, entityType, check.aliasEntity,
			check.record.IdentityNamespace, check.record.ExternalKey, check.record.Jurisdiction, check.record.BudgetYear).Scan(&exists) == nil && exists {
			return true
		}
	}
	return false
}

func lockIdentityAssertionFields(ctx context.Context, tx pgx.Tx, groupIDs ...string) error {
	groupIDs = append([]string(nil), groupIDs...)
	sort.Strings(groupIDs)
	for _, groupID := range groupIDs {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "identity-group:"+groupID); err != nil {
			return err
		}
	}
	return nil
}

func lockIdentityPolicy(ctx context.Context, tx pgx.Tx, entityType, field string, version int64) error {
	key := fmt.Sprintf("identity-policy:%s:%s:%d", entityType, field, version)
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, key)
	return err
}

func captureIdentityConflicts(ctx context.Context, tx pgx.Tx, groupID string) error {
	_, err := tx.Exec(ctx, `INSERT INTO identity_assertion_conflict
		(identity_group_id,field,left_assertion_id,right_assertion_id)
		SELECT $1,left_assertion.field,left_assertion.id,right_assertion.id
		FROM assertion left_assertion
		JOIN identity_group_member left_member ON left_member.entity_type=left_assertion.entity_type AND left_member.entity_id=left_assertion.entity_id
		JOIN assertion right_assertion ON right_assertion.entity_type=left_assertion.entity_type AND right_assertion.field=left_assertion.field
		JOIN identity_group_member right_member ON right_member.entity_type=right_assertion.entity_type AND right_member.entity_id=right_assertion.entity_id
		WHERE left_member.identity_group_id=$1 AND right_member.identity_group_id=$1
		AND left_assertion.id < right_assertion.id
		AND left_assertion.value <> 'null'::jsonb AND right_assertion.value <> 'null'::jsonb
		AND left_assertion.value IS DISTINCT FROM right_assertion.value
		ON CONFLICT DO NOTHING`, groupID)
	return err
}

func insertIdentityEvent(ctx context.Context, tx pgx.Tx, requestID, action, entityType, entityID, sourceGroupID,
	targetGroupID, evidenceObservationID, rationale, actor string, details []byte) error {
	_, err := tx.Exec(ctx, `INSERT INTO identity_resolution_event
		(request_id,action,entity_type,entity_id,source_group_id,target_group_id,evidence_observation_id,rationale,actor,details)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,$7,$8,$9,$10::jsonb)`,
		requestID, action, entityType, entityID, sourceGroupID, targetGroupID, evidenceObservationID, rationale, actor, details)
	return err
}

func identityEventResult(ctx context.Context, tx pgx.Tx, requestID, action, entityType, entityID, rationale, evidenceID,
	actor, detailKey, detailValue string) (domain.Group, bool, error) {
	var storedType, storedEntity, storedRationale, storedEvidence, storedActor, storedDetail, groupID string
	var details []byte
	err := tx.QueryRow(ctx, `SELECT entity_type,COALESCE(entity_id::text,''),rationale,evidence_observation_id::text,
		actor,COALESCE(details ->> $3,''),target_group_id::text,details
		FROM identity_resolution_event WHERE request_id=$1 AND action=$2`, requestID, action, detailKey).Scan(
		&storedType, &storedEntity, &storedRationale, &storedEvidence, &storedActor, &storedDetail, &groupID, &details)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Group{}, false, nil
	}
	if err != nil {
		return domain.Group{}, false, mapIdentityError(err)
	}
	if storedType != entityType || storedEntity != entityID || storedRationale != rationale || storedEvidence != evidenceID ||
		storedActor != actor || storedDetail != detailValue {
		return domain.Group{}, false, domain.ErrIdentityConflict
	}
	var snapshot struct {
		Result *domain.Group `json:"result"`
	}
	if err := json.Unmarshal(details, &snapshot); err != nil {
		return domain.Group{}, false, mapIdentityError(err)
	}
	if snapshot.Result != nil {
		if snapshot.Result.ID == "" || snapshot.Result.EntityType != entityType {
			return domain.Group{}, false, domain.ErrIdentityConflict
		}
		return *snapshot.Result, true, nil
	}
	group, err := readIdentityGroupSummary(ctx, tx, groupID)
	return group, true, err
}

func identityEventDetailsWithResult(details []byte, result domain.Group) ([]byte, error) {
	var values map[string]any
	if err := json.Unmarshal(details, &values); err != nil {
		return nil, err
	}
	if values == nil {
		values = make(map[string]any)
	}
	values["result"] = result
	return json.Marshal(values)
}

func identitySelectionForRequest(ctx context.Context, tx pgx.Tx, requestID string) (domain.AssertionSelection,
	[]domain.AssertionConflict, string, bool, error) {
	var selection domain.AssertionSelection
	var conflictsJSON []byte
	var actor string
	var value []byte
	var supersedesID string
	err := tx.QueryRow(ctx, `SELECT s.entity_type,s.entity_id::text,s.field,s.as_of,s.policy_version,
		s.manual_override,s.rationale,s.selected_by,s.conflicts,
		a.id::text,a.entity_type,a.entity_id::text,a.field,a.source_id,a.source_record_key,
		a.observation_id::text,COALESCE(a.supersedes_id::text,''),a.value,a.observed_at
		FROM assertion_selection s JOIN assertion a ON a.id=s.assertion_id WHERE s.request_id=$1`, requestID).Scan(
		&selection.EntityType, &selection.EntityID, &selection.Field, &selection.AsOf, &selection.PolicyVersion,
		&selection.ManualOverride, &selection.Reason, &actor, &conflictsJSON,
		&selection.Assertion.ID, &selection.Assertion.EntityType, &selection.Assertion.EntityID, &selection.Assertion.Field,
		&selection.Assertion.SourceID, &selection.Assertion.SourceRecordKey, &selection.Assertion.ObservationID,
		&supersedesID, &value, &selection.Assertion.ObservedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AssertionSelection{}, nil, "", false, nil
	}
	if err != nil {
		return domain.AssertionSelection{}, nil, "", false, mapIdentityError(err)
	}
	selection.Assertion.SupersedesID = supersedesID
	selection.Assertion.Value = append(selection.Assertion.Value[:0], value...)
	selection.AsOf = selection.AsOf.UTC()
	var conflicts []domain.AssertionConflict
	if err := json.Unmarshal(conflictsJSON, &conflicts); err != nil {
		return domain.AssertionSelection{}, nil, "", false, mapIdentityError(err)
	}
	if conflicts == nil {
		conflicts = []domain.AssertionConflict{}
	}
	return selection, conflicts, actor, true, nil
}

func sameIdentitySelectionRequest(stored domain.AssertionSelection, storedActor string,
	requested domain.AssertionSelection, actor string) bool {
	if storedActor != actor || stored.EntityType != requested.EntityType ||
		!stringsEqualUUID(stored.EntityID, requested.EntityID) || stored.Field != requested.Field ||
		stored.PolicyVersion != requested.PolicyVersion || !stored.AsOf.Equal(requested.AsOf) ||
		stored.ManualOverride != requested.ManualOverride {
		return false
	}
	if stored.ManualOverride {
		return stringsEqualUUID(stored.Assertion.ID, requested.Assertion.ID) &&
			stored.Reason == requested.Reason
	}
	return true
}

func stringsEqualUUID(left, right string) bool {
	return len(left) == len(right) && strings.EqualFold(left, right)
}

func mapIdentityError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrIdentityNotFound
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case "23503":
		return domain.ErrIdentityNotFound
	case "23505":
		return domain.ErrIdentityConflict
	case "23514", "22P02":
		return domain.ErrInvalidIdentityRecord
	case "55000":
		return domain.ErrIdentityConflict
	default:
		return fmt.Errorf("identity operation failed: %s", pgErr.Code)
	}
}

func validIdentityRequestID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, character := range value {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}
