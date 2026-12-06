package reconciliation

import (
	"encoding/json"
	"errors"
	"testing"
)

const (
	testTenantID   = "11111111-1111-4111-8111-111111111111"
	testRecordID   = "22222222-2222-4222-8222-222222222222"
	testEvidenceID = "33333333-3333-4333-8333-333333333333"
)

func TestCompareAmountsUsesExactMinorUnits(t *testing.T) {
	for _, test := range []struct {
		left, right string
		want        int
	}{
		{"100000000000000000.01", "100000000000000000.00", 1},
		{"0.10", "0.1", 0},
		{"0.09", "0.10", -1},
	} {
		got, err := CompareAmounts(test.left, test.right)
		if err != nil || got != test.want {
			t.Fatalf("CompareAmounts(%q, %q) = %d, %v; want %d, nil", test.left, test.right, got, err, test.want)
		}
	}
	if _, err := CompareAmounts("NaN", "1.00"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid amount comparison error = %v, want ErrInvalid", err)
	}
}

func TestCreateRequestRejectsInvalidTenantAndIdempotencyKey(t *testing.T) {
	request := CreateRequest{
		TenantID: testTenantID, AllocationID: testRecordID, ExternalSystem: "congres",
		ExternalEntityID: "project-1", ExternalSnapshotHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Rationale: "synthetic", Actor: "analyst",
		IdempotencyKey: "r022-create-reconciliation-01",
	}
	if err := request.Validate(); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	request.TenantID = "22222222-2222-4222-8222-2222222222220"
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("malformed tenant ID was accepted")
	}
	request.TenantID = testTenantID
	request.IdempotencyKey = "short"
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("short idempotency key was accepted")
	}
}

func TestRefreshSnapshotRequiresExpectedCurrentHash(t *testing.T) {
	request := RefreshExternalSnapshotRequest{
		TenantID: testTenantID, ReconciliationID: testRecordID, ExpectedVersion: 1,
		SnapshotHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Rationale:    "refresh from a current snapshot", Actor: "analyst", IdempotencyKey: "r022-refresh-snapshot-01",
	}
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("refresh without expected current snapshot hash was accepted")
	}
	request.ExpectedCurrentSnapshotHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := request.Validate(); err != nil {
		t.Fatalf("valid compare-and-swap refresh rejected: %v", err)
	}
}

func TestEvidenceRequiresVerifiableLocator(t *testing.T) {
	request := AddEvidenceRequest{
		TenantID: testTenantID, ReconciliationID: testRecordID, ExpectedVersion: 1,
		ExpectedCurrentSnapshotHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Rationale:                   "synthetic evidence", Actor: "analyst", IdempotencyKey: "r022-add-evidence-01",
	}
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("evidence without observation or locator was accepted")
	}
	request.ExternalLocator = json.RawMessage(`{"source":"synthetic"}`)
	request.ExpectedCurrentSnapshotHash = ""
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("evidence without expected current snapshot hash was accepted")
	}
	request.ExpectedCurrentSnapshotHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := request.Validate(); err != nil {
		t.Fatalf("object locator rejected: %v", err)
	}
	request.ExternalLocator = json.RawMessage("[\"not\",\"an\",\"object\"]")
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("array locator was accepted")
	}
}

func TestProposalRejectsDuplicateEvidenceAndInvalidDivergence(t *testing.T) {
	request := ProposeRequest{
		TenantID: testTenantID, ReconciliationID: testRecordID, ExpectedVersion: 2,
		Amount: "10.00", Rationale: "proposal", Actor: "analyst",
		IdempotencyKey: "r022-proposal-01", EvidenceIDs: []string{testEvidenceID, testEvidenceID},
	}
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("duplicate evidence was accepted")
	}
	request.EvidenceIDs = []string{testEvidenceID}
	request.Divergences = []Divergence{{Field: "amount with spaces", InternalValue: "10.00", ExternalValue: "11.00"}}
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("invalid divergence field was accepted")
	}
}

func TestExternalLinkAndResultRequireSafeAmountAndSnapshot(t *testing.T) {
	request := CreateExternalLinkRequest{
		TenantID: testTenantID, ReconciliationID: testRecordID, ExpectedVersion: 3,
		Amount: "0.00", ExpectedSnapshotHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Actor: "analyst", IdempotencyKey: "r022-link-create-01",
	}
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("zero-value external link was accepted")
	}
	request.Amount = "12.34"
	if err := request.Validate(); err != nil {
		t.Fatalf("valid external link rejected: %v", err)
	}
	result := RecordExternalResultRequest{
		TenantID: testTenantID, LinkID: testEvidenceID, ExpectedVersion: 1,
		Outcome: "applied", ReadbackAmount: "12.34", Rationale: "readback",
		Actor: "analyst", IdempotencyKey: "r022-result-readback-01",
	}
	if !errors.Is(result.Validate(), ErrInvalid) {
		t.Fatal("readback amount without a snapshot hash was accepted")
	}
	result.Outcome = "reversed"
	result.SnapshotHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	result.ExpectedCurrentSnapshotHash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if !errors.Is(result.Validate(), ErrInvalid) {
		t.Fatal("external reversal with a nonzero readback was accepted")
	}
	result.ReadbackAmount = "1.00"
	if !errors.Is(result.Validate(), ErrInvalid) {
		t.Fatal("external reversal with a nonzero readback was accepted")
	}
	result.ReadbackAmount = "0.00"
	if err := result.Validate(); err != nil {
		t.Fatalf("confirmed external reversal rejected: %v", err)
	}
	result.ExpectedCurrentSnapshotHash = ""
	if !errors.Is(result.Validate(), ErrInvalid) {
		t.Fatal("external result without expected current snapshot hash was accepted")
	}
}

func TestFailedExternalResultRequiresExplicitNoEffectConfirmation(t *testing.T) {
	request := RecordExternalResultRequest{
		TenantID: testTenantID, LinkID: testEvidenceID, ExpectedVersion: 1,
		Outcome: "failed", Rationale: "the consumer confirmed no external effect",
		Actor: "analyst", IdempotencyKey: "r024-failed-result-confirmation-01",
	}
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("failed external result without no-effect confirmation was accepted")
	}
	request.NoEffectConfirmed = true
	if err := request.Validate(); err != nil {
		t.Fatalf("confirmed no-effect failure rejected: %v", err)
	}
	request.Outcome, request.NoEffectConfirmed = "applied", true
	if !errors.Is(request.Validate(), ErrInvalid) {
		t.Fatal("no-effect confirmation was accepted for an applied result")
	}
}
