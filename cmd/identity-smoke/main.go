package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"time"

	application "github.com/A1b3rt0M3rcad0/recursus/internal/application/identity"
	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/identity"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	cguAmendmentID   = "93000000-0000-4000-8000-000000000101"
	tceAmendmentID   = "93000000-0000-4000-8000-000000000102"
	rsAmendmentID    = "93000000-0000-4000-8000-000000000103"
	textAmendmentA   = "93000000-0000-4000-8000-000000000104"
	textAmendmentB   = "93000000-0000-4000-8000-000000000105"
	cguObservation   = "92000000-0000-4000-8000-000000000101"
	tceObservation   = "92000000-0000-4000-8000-000000000102"
	tceRetification  = "92000000-0000-4000-8000-000000000103"
	tceSecondRecord  = "92000000-0000-4000-8000-000000000104"
	cguBackfill      = "92000000-0000-4000-8000-000000000105"
	thirdObservation = "92000000-0000-4000-8000-000000000106"
	thirdAmendmentID = "93000000-0000-4000-8000-000000000106"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "identity smoke failed:", err)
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
		return errors.New("connect to identity smoke database")
	}
	defer pool.Close()
	store := postgres.NewIdentityStore(pool)
	service := application.NewService(store)

	duplicate, candidate, err := service.Compare(ctx, "amendment", cguAmendmentID, tceAmendmentID, "r012-smoke")
	if err != nil || duplicate.Kind != domain.MatchCandidate || candidate == nil {
		return fmt.Errorf("CGU/TCE mirror was not proposed as a candidate: kind=%s err=%w", duplicate.Kind, err)
	}
	mirrorCandidate := candidate
	wrongJurisdiction, jurisdictionCandidate, err := service.Compare(ctx, "amendment", cguAmendmentID, rsAmendmentID, "r012-smoke")
	if err != nil || wrongJurisdiction.Kind != domain.MatchDistinct || jurisdictionCandidate != nil {
		return fmt.Errorf("same code in another jurisdiction must remain distinct: kind=%s err=%w", wrongJurisdiction.Kind, err)
	}
	textOnly, textCandidate, err := service.Compare(ctx, "amendment", textAmendmentA, textAmendmentB, "r012-smoke")
	if err != nil || textOnly.Kind != domain.MatchCandidate || textCandidate == nil {
		return fmt.Errorf("same object without an official ID must remain a candidate: kind=%s err=%w", textOnly.Kind, err)
	}
	rejection := domain.CandidateDecision{
		CandidateID: textCandidate.ID, Rationale: "Synthetic review preserves two distinct provisional records.",
		Actor: "r012-smoke", RequestID: "0123456789abcdef0123456789abcdef",
	}
	if err := service.RejectCandidate(ctx, rejection); err != nil {
		return fmt.Errorf("record candidate rejection: %w", err)
	}
	if err := service.RejectCandidate(ctx, rejection); err != nil {
		return fmt.Errorf("retry candidate rejection idempotently: %w", err)
	}

	beforeCount, beforeTotal, err := representativeTotal(ctx, pool)
	if err != nil || beforeCount != 2 || beforeTotal != "200.00" {
		return fmt.Errorf("mirrored total before resolution = %d / %s, want 2 representatives / 200.00: %w", beforeCount, beforeTotal, err)
	}
	if _, err := service.AddAlias(ctx, domain.Alias{
		EntityType: "amendment", EntityID: cguAmendmentID, IdentityNamespace: "R012-SMOKE-TCE", ExternalKey: "00042",
		Jurisdiction: "SC", BudgetYear: 2025, EvidenceObservationID: tceObservation,
		Rationale: "The TCE observation carries the same official amendment reference.", CreatedBy: "r012-smoke",
	}, "1123456789abcdef0123456789abcdef"); err != nil {
		return fmt.Errorf("record public identity alias: %w", err)
	}

	observed := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	cguAssertion, err := service.AddAssertion(ctx, domain.FieldAssertion{
		EntityType: "amendment", EntityID: cguAmendmentID, Field: "authorized_amount", SourceID: "R012-SMOKE-CGU",
		SourceRecordKey: "cgu-record", ObservationID: cguObservation, Value: json.RawMessage(`100.00`), ObservedAt: observed,
	})
	if err != nil {
		return fmt.Errorf("save CGU assertion: %w", err)
	}
	tceAssertion, err := service.AddAssertion(ctx, domain.FieldAssertion{
		EntityType: "amendment", EntityID: tceAmendmentID, Field: "authorized_amount", SourceID: "R012-SMOKE-TCE",
		SourceRecordKey: "tce-record", ObservationID: tceObservation, Value: json.RawMessage(`100.00`), ObservedAt: observed.Add(24 * time.Hour),
	})
	if err != nil {
		return fmt.Errorf("save initial TCE assertion: %w", err)
	}
	if _, err := service.AddAssertion(ctx, domain.FieldAssertion{
		EntityType: "amendment", EntityID: tceAmendmentID, Field: "authorized_amount", SourceID: "R012-SMOKE-TCE",
		SourceRecordKey: "tce-record", ObservationID: tceRetification, SupersedesID: tceAssertion.ID,
		Value: json.RawMessage(`120.00`), ObservedAt: observed.Add(48 * time.Hour),
	}); err != nil {
		return fmt.Errorf("save TCE retification: %w", err)
	}
	if _, err := service.AddAssertion(ctx, domain.FieldAssertion{
		EntityType: "amendment", EntityID: tceAmendmentID, Field: "authorized_amount", SourceID: "R012-SMOKE-TCE",
		SourceRecordKey: "tce-record-2", ObservationID: tceSecondRecord, Value: json.RawMessage(`130.00`),
		ObservedAt: observed.Add(72 * time.Hour),
	}); err != nil {
		return fmt.Errorf("save second current TCE record: %w", err)
	}
	if err := service.AddPrecedenceRule(ctx, domain.PrecedenceRule{
		EntityType: "amendment", Field: "authorized_amount", SourceID: "R012-SMOKE-CGU", Priority: 1,
		Version: 1, EffectiveFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), Rationale: "Primary budget authority in the fixture.",
	}, "r012-smoke"); err != nil {
		return fmt.Errorf("publish CGU precedence rule: %w", err)
	}
	if err := service.AddPrecedenceRule(ctx, domain.PrecedenceRule{
		EntityType: "amendment", Field: "authorized_amount", SourceID: "R012-SMOKE-TCE", Priority: 10,
		Version: 1, EffectiveFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), Rationale: "Secondary declaration in the fixture.",
	}, "r012-smoke"); err != nil {
		return fmt.Errorf("publish TCE precedence rule: %w", err)
	}

	mergeRequest := domain.MergeRequest{
		EntityType: "amendment", KeepEntityID: cguAmendmentID, MergeEntityID: tceAmendmentID,
		EvidenceObservationID: tceObservation, Rationale: "Verified shared official amendment reference.",
		Actor: "r012-smoke", RequestID: "2123456789abcdef0123456789abcdef",
	}
	merged, err := service.Merge(ctx, mergeRequest)
	if err != nil {
		return fmt.Errorf("merge verified CGU/TCE mirror: %w", err)
	}
	if merged.MemberCount != 2 || merged.RepresentativeEntityID != cguAmendmentID {
		return fmt.Errorf("merged group summary = %#v, want two members with CGU representative", merged)
	}
	mergedRetry, err := service.Merge(ctx, mergeRequest)
	if err != nil || mergedRetry.ID != merged.ID || mergedRetry.Version != merged.Version {
		return fmt.Errorf("merge retry was not idempotent: original=%#v retry=%#v err=%w", merged, mergedRetry, err)
	}
	differentMerge := mergeRequest
	differentMerge.MergeEntityID = textAmendmentA
	if _, err := service.Merge(ctx, differentMerge); !errors.Is(err, domain.ErrIdentityConflict) {
		return fmt.Errorf("reused merge key with different command = %v, want identity conflict", err)
	}
	afterCount, afterTotal, err := representativeTotal(ctx, pool)
	if err != nil || afterCount != 1 || afterTotal != "100.00" {
		return fmt.Errorf("mirrored total after resolution = %d / %s, want 1 representative / 100.00: %w", afterCount, afterTotal, err)
	}
	selection, conflicts, err := service.SelectAssertion(ctx, "amendment", cguAmendmentID, "authorized_amount", 1,
		time.Date(2025, 1, 5, 0, 0, 0, 0, time.UTC), "", "", "r012-smoke", "3123456789abcdef0123456789abcdef")
	if err != nil || selection.Assertion.ID != cguAssertion.ID || selection.ManualOverride || len(conflicts) != 3 {
		return fmt.Errorf("precedence selection/conflict readback mismatch: selected=%s manual=%t conflicts=%d err=%w",
			selection.Assertion.ID, selection.ManualOverride, len(conflicts), err)
	}
	selectionRetry, _, err := service.SelectAssertion(ctx, "amendment", cguAmendmentID, "authorized_amount", 1,
		time.Date(2025, 1, 5, 0, 0, 0, 0, time.UTC), "", "", "r012-smoke", "3123456789abcdef0123456789abcdef")
	if err != nil || selectionRetry.Assertion.ID != selection.Assertion.ID {
		return fmt.Errorf("selection retry was not idempotent: first=%s retry=%s err=%w", selection.Assertion.ID, selectionRetry.Assertion.ID, err)
	}
	if _, _, err := service.SelectAssertion(ctx, "amendment", cguAmendmentID, "authorized_amount", 1,
		time.Date(2025, 1, 5, 0, 0, 0, 0, time.UTC), "", "", "different-actor", "3123456789abcdef0123456789abcdef"); !errors.Is(err, domain.ErrIdentityConflict) {
		return fmt.Errorf("selection retry with another actor = %v, want identity conflict", err)
	}
	backfill, err := service.AddAssertion(ctx, domain.FieldAssertion{
		EntityType: "amendment", EntityID: cguAmendmentID, Field: "authorized_amount", SourceID: "R012-SMOKE-CGU",
		SourceRecordKey: "cgu-record", ObservationID: cguBackfill, SupersedesID: cguAssertion.ID,
		Value: json.RawMessage(`110.00`), ObservedAt: time.Date(2025, 1, 4, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		return fmt.Errorf("save backfilled CGU assertion: %w", err)
	}
	selectionReplay, replayConflicts, err := service.SelectAssertion(ctx, "amendment", cguAmendmentID, "authorized_amount", 1,
		time.Date(2025, 1, 5, 0, 0, 0, 0, time.UTC), "", "", "r012-smoke", "3123456789abcdef0123456789abcdef")
	if err != nil || selectionReplay.Assertion.ID != selection.Assertion.ID || !reflect.DeepEqual(replayConflicts, conflicts) {
		return fmt.Errorf("selection replay changed after a backfilled observation: selection=%s conflicts=%d err=%w",
			selectionReplay.Assertion.ID, len(replayConflicts), err)
	}
	if backfill.ID == selection.Assertion.ID {
		return errors.New("backfilled assertion reused the original assertion ID")
	}
	var currentConflicts, historicalConflicts, currentSelections int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_current_conflict WHERE identity_group_id=$1`, merged.ID).Scan(&currentConflicts); err != nil {
		return fmt.Errorf("read current conflict view: %w", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_assertion_conflict WHERE identity_group_id=$1`, merged.ID).Scan(&historicalConflicts); err != nil {
		return fmt.Errorf("read conflict history: %w", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_current_selection WHERE identity_group_id=$1 AND field='authorized_amount'`, merged.ID).Scan(&currentSelections); err != nil {
		return fmt.Errorf("read current selection view: %w", err)
	}
	if currentConflicts != 3 || historicalConflicts != 9 || currentSelections != 1 {
		return fmt.Errorf("merged evidence views = conflicts %d/%d and selections %d, want 3/9 and 1",
			currentConflicts, historicalConflicts, currentSelections)
	}
	var acceptedDecision, rejectedDecision string
	if err := pool.QueryRow(ctx, `SELECT decision FROM identity_candidate_decision WHERE candidate_id=$1 ORDER BY version DESC LIMIT 1`, mirrorCandidate.ID).Scan(&acceptedDecision); err != nil {
		return fmt.Errorf("read accepted candidate decision: %w", err)
	}
	if err := pool.QueryRow(ctx, `SELECT decision FROM identity_candidate_decision WHERE candidate_id=$1 ORDER BY version DESC LIMIT 1`, textCandidate.ID).Scan(&rejectedDecision); err != nil {
		return fmt.Errorf("read rejected candidate decision: %w", err)
	}
	if acceptedDecision != "accepted" || rejectedDecision != "rejected" {
		return fmt.Errorf("candidate decisions = %q / %q, want accepted / rejected", acceptedDecision, rejectedDecision)
	}

	splitRequest := domain.SplitRequest{
		EntityType: "amendment", EntityID: tceAmendmentID, EvidenceObservationID: tceObservation,
		Rationale: "Synthetic scope test restores separate source records.", Actor: "r012-smoke",
		RequestID: "4123456789abcdef0123456789abcdef",
	}
	splitGroup, err := service.Split(ctx, splitRequest)
	if err != nil {
		return fmt.Errorf("split mirrored entity: %w", err)
	}
	splitRetry, err := service.Split(ctx, splitRequest)
	if err != nil || splitRetry.ID != splitGroup.ID {
		return fmt.Errorf("split retry was not idempotent: original=%#v retry=%#v err=%w", splitGroup, splitRetry, err)
	}
	finalCount, finalTotal, err := representativeTotal(ctx, pool)
	if err != nil || finalCount != 2 || finalTotal != "200.00" {
		return fmt.Errorf("mirrored total after reversible split = %d / %s, want 2 / 200.00: %w", finalCount, finalTotal, err)
	}
	var splitCurrentConflicts, splitHistoricalConflicts int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_current_conflict WHERE identity_group_id=$1`, splitGroup.ID).Scan(&splitCurrentConflicts); err != nil {
		return fmt.Errorf("read split-group current conflicts: %w", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_assertion_conflict WHERE identity_group_id=$1`, splitGroup.ID).Scan(&splitHistoricalConflicts); err != nil {
		return fmt.Errorf("read split-group conflict history: %w", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_current_conflict WHERE identity_group_id=$1`, merged.ID).Scan(&currentConflicts); err != nil {
		return fmt.Errorf("read post-split current conflicts: %w", err)
	}
	if currentConflicts != 0 || splitCurrentConflicts != 1 || splitHistoricalConflicts != 3 {
		return fmt.Errorf("post-split conflicts = original current %d, new current/history %d/%d; want 0 and 1/3",
			currentConflicts, splitCurrentConflicts, splitHistoricalConflicts)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_assertion_conflict WHERE identity_group_id=$1`, merged.ID).Scan(&historicalConflicts); err != nil {
		return fmt.Errorf("read post-split conflict history: %w", err)
	}
	if historicalConflicts != 9 {
		return fmt.Errorf("post-split historical conflicts = %d, want 9", historicalConflicts)
	}

	if _, err := service.AddAlias(ctx, domain.Alias{
		EntityType: "amendment", EntityID: thirdAmendmentID, IdentityNamespace: "R012-SMOKE-CGU", ExternalKey: "00042",
		Jurisdiction: "SC", BudgetYear: 2025, EvidenceObservationID: cguObservation,
		Rationale: "The public CGU record confirms the third record uses the same reference.", CreatedBy: "r012-smoke",
	}, "5123456789abcdef0123456789abcdef"); err != nil {
		return fmt.Errorf("record third-record CGU alias: %w", err)
	}
	if _, err := service.AddAlias(ctx, domain.Alias{
		EntityType: "amendment", EntityID: tceAmendmentID, IdentityNamespace: "R012-SMOKE-THIRD", ExternalKey: "00042",
		Jurisdiction: "SC", BudgetYear: 2025, EvidenceObservationID: thirdObservation,
		Rationale: "The public third-source record confirms the TCE mirror reference.", CreatedBy: "r012-smoke",
	}, "6123456789abcdef0123456789abcdef"); err != nil {
		return fmt.Errorf("record TCE third-record alias: %w", err)
	}
	absorbOriginal := domain.MergeRequest{
		EntityType: "amendment", KeepEntityID: thirdAmendmentID, MergeEntityID: cguAmendmentID,
		EvidenceObservationID: cguObservation, Rationale: "Synthetic proof for retry after the original group is absorbed.",
		Actor: "r012-smoke", RequestID: "7123456789abcdef0123456789abcdef",
	}
	absorbed, err := service.Merge(ctx, absorbOriginal)
	if err != nil || absorbed.MemberCount != 2 {
		return fmt.Errorf("absorb original target group: group=%#v err=%w", absorbed, err)
	}
	absorbSplit := domain.MergeRequest{
		EntityType: "amendment", KeepEntityID: thirdAmendmentID, MergeEntityID: tceAmendmentID,
		EvidenceObservationID: tceObservation, Rationale: "Synthetic proof for retry after the split group is absorbed.",
		Actor: "r012-smoke", RequestID: "8123456789abcdef0123456789abcdef",
	}
	if _, err := service.Merge(ctx, absorbSplit); err != nil {
		return fmt.Errorf("absorb split target group: %w", err)
	}
	mergeReplay, err := service.Merge(ctx, mergeRequest)
	if err != nil || mergeReplay.ID != merged.ID || mergeReplay.Version != merged.Version || mergeReplay.MemberCount != merged.MemberCount {
		return fmt.Errorf("merge replay changed after target group absorption: original=%#v retry=%#v err=%w", merged, mergeReplay, err)
	}
	splitReplayAfterAbsorption, err := service.Split(ctx, splitRequest)
	if err != nil || splitReplayAfterAbsorption.ID != splitGroup.ID || splitReplayAfterAbsorption.Version != splitGroup.Version {
		return fmt.Errorf("split replay changed after target group absorption: original=%#v retry=%#v err=%w",
			splitGroup, splitReplayAfterAbsorption, err)
	}
	fmt.Println("PASS: R-012 identity smoke; CGU/TCE mirror 200.00 → 100.00, retification and same-source conflicts preserved, jurisdiction and text-only candidates stay separate, split restores 200.00")
	return nil
}

func representativeTotal(ctx context.Context, pool *pgxpool.Pool) (int, string, error) {
	var count int
	var total string
	err := pool.QueryRow(ctx, `SELECT count(*)::integer,COALESCE(sum(amendment.authorized_amount),0)::text
		FROM amendment
		JOIN identity_group_member member ON member.entity_type='amendment' AND member.entity_id=amendment.id
		WHERE member.is_representative AND amendment.id IN ($1,$2)`, cguAmendmentID, tceAmendmentID).Scan(&count, &total)
	return count, total, err
}
