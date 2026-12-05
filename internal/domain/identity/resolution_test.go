package identity

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestCompareRecordsRequiresScopedOfficialIdentityForExactMatch(t *testing.T) {
	left := IdentityRecord{
		ID: "11111111-1111-4111-8111-111111111111", EntityType: "amendment",
		IdentityNamespace: "federal:amendment-code", ExternalKey: "02",
		Jurisdiction: "BR", BudgetYear: 2025,
	}
	right := left
	right.ID = "22222222-2222-4222-8222-222222222222"

	result, err := CompareRecords(left, right)
	if err != nil {
		t.Fatalf("CompareRecords returned error: %v", err)
	}
	if result.Kind != MatchExact || result.ReasonCode != "same_namespaced_identity" {
		t.Fatalf("CompareRecords = %#v, want exact namespaced identity", result)
	}

	right.Jurisdiction = "SC:42000"
	result, err = CompareRecords(left, right)
	if err != nil {
		t.Fatalf("CompareRecords returned error: %v", err)
	}
	if result.Kind != MatchDistinct || result.ReasonCode != "jurisdiction_mismatch" {
		t.Fatalf("same code across jurisdictions = %#v, want distinct", result)
	}

	right = left
	right.ID = "22222222-2222-4222-8222-222222222222"
	right.BudgetYear = 2026
	result, err = CompareRecords(left, right)
	if err != nil {
		t.Fatalf("CompareRecords returned error: %v", err)
	}
	if result.Kind != MatchDistinct || result.ReasonCode != "budget_year_mismatch" {
		t.Fatalf("same code across years = %#v, want distinct", result)
	}

	left = IdentityRecord{
		ID: "11111111-1111-4111-8111-111111111111", EntityType: "amendment",
		IdentityNamespace: "federal:amendment-code", ExternalKey: "02", Jurisdiction: "BR", BudgetYear: 2025,
	}
	right = left
	right.ID = "22222222-2222-4222-8222-222222222222"
	right.Jurisdiction = ""
	right.BudgetYear = 0
	for _, pair := range [][2]IdentityRecord{{left, right}, {right, left}} {
		result, err = CompareRecords(pair[0], pair[1])
		if err != nil || result.Kind != MatchCandidate || result.ReasonCode != "incomplete_amendment_scope" || result.MergeAllowed {
			t.Fatalf("incomplete amendment scope comparison = %#v, %v; want candidate independent of argument order", result, err)
		}
	}
}

func TestCompareRecordsUsesNamespaceAndNeverAutoMergesTextCandidates(t *testing.T) {
	left := IdentityRecord{
		ID: "11111111-1111-4111-8111-111111111111", EntityType: "amendment",
		IdentityNamespace: "cgu:amendment", ExternalKey: "02", Jurisdiction: "BR",
		BudgetYear: 2025, ObjectOriginal: "Construção de UBS no bairro Centro",
	}
	right := left
	right.ID = "22222222-2222-4222-8222-222222222222"
	right.IdentityNamespace = "tce:amendment"
	result, err := CompareRecords(left, right)
	if err != nil {
		t.Fatalf("CompareRecords returned error: %v", err)
	}
	if result.Kind != MatchCandidate || result.ReasonCode != "same_key_different_namespace" {
		t.Fatalf("different namespace = %#v, want candidate", result)
	}

	left.IdentityNamespace = ""
	left.ExternalKey = ""
	right.IdentityNamespace = ""
	right.ExternalKey = ""
	result, err = CompareRecords(left, right)
	if err != nil {
		t.Fatalf("CompareRecords returned error: %v", err)
	}
	if result.Kind != MatchCandidate || result.MergeAllowed || !contains(result.Signals, "normalized_object") {
		t.Fatalf("text-only match = %#v, want candidate requiring evidence", result)
	}
}

func TestCompareRecordsUsesCNPJAndRejectsDifferentEntityTypes(t *testing.T) {
	left := IdentityRecord{
		ID: "11111111-1111-4111-8111-111111111111", EntityType: "public_entity",
		IdentityNamespace: "cgu:entity", ExternalKey: "org-1", Jurisdiction: "BR",
		CNPJ: "12345678000195",
	}
	right := left
	right.ID = "22222222-2222-4222-8222-222222222222"
	right.IdentityNamespace = "tce:entity"
	right.ExternalKey = "org-9"
	result, err := CompareRecords(left, right)
	if err != nil {
		t.Fatalf("CompareRecords returned error: %v", err)
	}
	if result.Kind != MatchExact || result.ReasonCode != "same_cnpj" {
		t.Fatalf("same CNPJ = %#v, want exact", result)
	}

	left.CNPJ = "12345678901234"
	right.CNPJ = left.CNPJ
	result, err = CompareRecords(left, right)
	if err != nil || result.Kind != MatchDistinct || result.ReasonCode != "insufficient_identity_evidence" {
		t.Fatalf("same invalid CNPJ = %#v, %v; want no identity proof", result, err)
	}
	left.CNPJ = "00000000000000"
	right.CNPJ = left.CNPJ
	result, err = CompareRecords(left, right)
	if err != nil || result.Kind != MatchDistinct {
		t.Fatalf("repeated-digit CNPJ = %#v, %v; want no identity proof", result, err)
	}

	right.EntityType = "author"
	if _, err := CompareRecords(left, right); !errors.Is(err, ErrInvalidIdentityRecord) {
		t.Fatalf("different entity types error = %v, want invalid comparison", err)
	}
}

func TestSelectAssertionUsesOnlyAssertionsKnownAtAsOf(t *testing.T) {
	observed := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	assertions := []FieldAssertion{
		assertion("10000000-0000-4000-8000-000000000001", "11111111-1111-4111-8111-111111111111", "cgu", "record-1", `100`, observed, ""),
		assertion("10000000-0000-4000-8000-000000000002", "11111111-1111-4111-8111-111111111111", "cgu", "record-1", `120`, observed.Add(48*time.Hour), "10000000-0000-4000-8000-000000000001"),
		assertion("20000000-0000-4000-8000-000000000001", "22222222-2222-4222-8222-222222222222", "tce", "record-2", `90`, observed.Add(24*time.Hour), ""),
	}
	rules := []PrecedenceRule{
		{EntityType: "amendment", Field: "authorized_amount", SourceID: "cgu", Priority: 1, Version: 3, EffectiveFrom: observed.Add(-time.Hour), Rationale: "Primary source"},
		{EntityType: "amendment", Field: "authorized_amount", SourceID: "tce", Priority: 10, Version: 3, EffectiveFrom: observed.Add(-time.Hour), Rationale: "Secondary source"},
	}

	historical, _, err := SelectAssertion(assertions, rules, "amendment", assertions[0].EntityID,
		"authorized_amount", 3, observed.Add(36*time.Hour), "", "")
	if err != nil || historical.Assertion.ID != assertions[0].ID {
		t.Fatalf("historical selection = %#v, %v; want pre-retification CGU assertion", historical, err)
	}
	current, _, err := SelectAssertion(assertions, rules, "amendment", assertions[0].EntityID,
		"authorized_amount", 3, observed.Add(72*time.Hour), "", "")
	if err != nil || current.Assertion.ID != assertions[1].ID {
		t.Fatalf("current selection = %#v, %v; want retification", current, err)
	}
}

func TestIdentityResolutionRejectsUnsupportedRelationshipTypes(t *testing.T) {
	record := IdentityRecord{
		ID: "11111111-1111-4111-8111-111111111111", EntityType: "author_mandate",
		IdentityNamespace: "legislature", ExternalKey: "mandate-2025",
	}
	if err := record.Validate(); !errors.Is(err, ErrInvalidIdentityRecord) {
		t.Fatalf("unsupported identity type validation = %v, want ErrInvalidIdentityRecord", err)
	}
	candidate := Candidate{
		EntityType: "amendment", LeftEntityID: "22222222-2222-4222-8222-222222222222",
		RightEntityID: "11111111-1111-4111-8111-111111111111", ReasonCode: "similar_object_text",
		Signals: []string{"normalized_object"}, CreatedBy: "reviewer",
	}
	if err := candidate.Validate(); !errors.Is(err, ErrInvalidIdentityRecord) {
		t.Fatalf("noncanonical candidate pair validation = %v, want ErrInvalidIdentityRecord", err)
	}
}

func TestSelectAssertionPreservesRetificationAndReportsCrossSourceConflict(t *testing.T) {
	observed := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	assertions := []FieldAssertion{
		assertion("10000000-0000-4000-8000-000000000001", "11111111-1111-4111-8111-111111111111", "cgu", "record-1", `100`, observed, ""),
		assertion("10000000-0000-4000-8000-000000000002", "11111111-1111-4111-8111-111111111111", "cgu", "record-1", `120`, observed.Add(24*time.Hour), "10000000-0000-4000-8000-000000000001"),
		assertion("20000000-0000-4000-8000-000000000001", "22222222-2222-4222-8222-222222222222", "tce", "record-2", `100`, observed.Add(12*time.Hour), ""),
	}
	rules := []PrecedenceRule{
		{EntityType: "amendment", Field: "authorized_amount", SourceID: "cgu", Priority: 1, Version: 3, EffectiveFrom: observed.Add(-time.Hour), Rationale: "Primary budget authority"},
		{EntityType: "amendment", Field: "authorized_amount", SourceID: "tce", Priority: 10, Version: 3, EffectiveFrom: observed.Add(-time.Hour), Rationale: "Secondary declaration"},
	}
	selection, conflicts, err := SelectAssertion(assertions, rules, "amendment", "11111111-1111-4111-8111-111111111111", "authorized_amount", 3, observed.Add(48*time.Hour), "", "")
	if err != nil {
		t.Fatalf("SelectAssertion returned error: %v", err)
	}
	if selection.Assertion.ID != assertions[1].ID || selection.PolicyVersion != 3 || selection.ManualOverride {
		t.Fatalf("selection = %#v, want latest CGU retification under policy v3", selection)
	}
	if len(conflicts) != 1 || conflicts[0].LeftAssertionID == conflicts[0].RightAssertionID {
		t.Fatalf("conflicts = %#v, want one preserved cross-source conflict", conflicts)
	}
}

func TestSelectAssertionRequiresReasonForOverrideAndAvoidsNullAsValue(t *testing.T) {
	observed := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	assertions := []FieldAssertion{
		assertion("10000000-0000-4000-8000-000000000001", "11111111-1111-4111-8111-111111111111", "cgu", "record-1", `null`, observed, ""),
		assertion("20000000-0000-4000-8000-000000000001", "22222222-2222-4222-8222-222222222222", "tce", "record-2", `0`, observed, ""),
	}
	rules := []PrecedenceRule{
		{EntityType: "amendment", Field: "authorized_amount", SourceID: "cgu", Priority: 1, Version: 1, EffectiveFrom: observed.Add(-time.Hour), Rationale: "Primary source"},
		{EntityType: "amendment", Field: "authorized_amount", SourceID: "tce", Priority: 10, Version: 1, EffectiveFrom: observed.Add(-time.Hour), Rationale: "Secondary source"},
	}
	selection, _, err := SelectAssertion(assertions, rules, "amendment", "11111111-1111-4111-8111-111111111111", "authorized_amount", 1, observed, "", "")
	if err != nil {
		t.Fatalf("SelectAssertion returned error: %v", err)
	}
	if selection.Assertion.ID != assertions[1].ID {
		t.Fatalf("selected %s, want non-null TCE value %s", selection.Assertion.ID, assertions[1].ID)
	}

	if _, _, err := SelectAssertion(assertions, rules, "amendment", "11111111-1111-4111-8111-111111111111", "authorized_amount", 1, observed, assertions[1].ID, ""); !errors.Is(err, ErrSelectionReasonRequired) {
		t.Fatalf("empty override reason error = %v, want ErrSelectionReasonRequired", err)
	}
	if _, _, err := SelectAssertion(assertions, rules, "amendment", "11111111-1111-4111-8111-111111111111", "authorized_amount", 1, observed, assertions[0].ID, "Primary source published an explicit correction"); !errors.Is(err, ErrNoSelection) {
		t.Fatalf("manual null selection error = %v, want ErrNoSelection", err)
	}
	selection, _, err = SelectAssertion(assertions, rules, "amendment", "11111111-1111-4111-8111-111111111111", "authorized_amount", 1, observed, assertions[1].ID, "Human review confirmed the explicit zero")
	if err != nil {
		t.Fatalf("manual selection returned error: %v", err)
	}
	if !selection.ManualOverride || selection.Assertion.ID != assertions[1].ID {
		t.Fatalf("manual selection = %#v", selection)
	}
}

func TestSelectAssertionDoesNotSilentlyResolveEqualPriorityConflicts(t *testing.T) {
	observed := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	assertions := []FieldAssertion{
		assertion("10000000-0000-4000-8000-000000000001", "11111111-1111-4111-8111-111111111111", "cgu", "record-1", `100`, observed, ""),
		assertion("20000000-0000-4000-8000-000000000001", "22222222-2222-4222-8222-222222222222", "tce", "record-2", `200`, observed, ""),
	}
	rules := []PrecedenceRule{
		{EntityType: "amendment", Field: "authorized_amount", SourceID: "cgu", Priority: 1, Version: 7, EffectiveFrom: observed.Add(-time.Hour), Rationale: "Rule A"},
		{EntityType: "amendment", Field: "authorized_amount", SourceID: "tce", Priority: 1, Version: 7, EffectiveFrom: observed.Add(-time.Hour), Rationale: "Rule B"},
	}
	if _, conflicts, err := SelectAssertion(assertions, rules, "amendment", assertions[0].EntityID, "authorized_amount", 7, observed, "", ""); !errors.Is(err, ErrPrecedenceConflict) || len(conflicts) != 1 {
		t.Fatalf("selection error/conflicts = %v / %#v, want precedence conflict and retained evidence", err, conflicts)
	}
}

func assertion(id, entityID, sourceID, sourceRecordKey, value string, observedAt time.Time, supersedesID string) FieldAssertion {
	return FieldAssertion{
		ID: id, EntityType: "amendment", EntityID: entityID, Field: "authorized_amount",
		SourceID: sourceID, SourceRecordKey: sourceRecordKey,
		ObservationID: "30000000-0000-4000-8000-000000000001", SupersedesID: supersedesID,
		Value: json.RawMessage(value), ObservedAt: observedAt,
	}
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
