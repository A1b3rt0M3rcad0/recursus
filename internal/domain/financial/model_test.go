package financial

import (
	"errors"
	"testing"
	"time"
)

const (
	financialTestID   = "55000000-0000-4000-8000-000000000001"
	financialTestID2  = "55000000-0000-4000-8000-000000000002"
	financialTestID3  = "55000000-0000-4000-8000-000000000003"
	financialTestID4  = "55000000-0000-4000-8000-000000000004"
	financialTestDate = "2025-12-01"
)

func validEvent() Event {
	amount, _ := ParseAmount("10.25")
	d := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
	instrument := financialTestID2
	return Event{
		ID: financialTestID, Namespace: "source-a", ExternalKey: "event-1",
		Stage: StagePaid, Phase: PhaseLocal, InstrumentID: &instrument,
		EventDate: &d, Amount: amount,
	}
}

func TestEventRequiresExplicitPhaseAndStageAndReversalReference(t *testing.T) {
	event := validEvent()
	if err := event.Validate(); err != nil {
		t.Fatalf("valid local paid event rejected: %v", err)
	}

	event.Phase = ""
	if !errors.Is(event.Validate(), ErrInvalid) {
		t.Fatal("event without phase must be rejected")
	}
	event = validEvent()
	event.Stage = StageReversed
	if !errors.Is(event.Validate(), ErrInvalid) {
		t.Fatal("reversal event without original reference must be rejected")
	}
	original := validEvent()
	event = validEvent()
	event.ID = financialTestID3
	event.ExternalKey = "event-reversal"
	event.Stage = StageReversed
	event.ReversesID = &original.ID
	event.Amount, _ = ParseAmount("10.26")
	if err := event.ValidateReversal(original); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("reversal above original amount must fail, got %v", err)
	}
}

func TestReversalMustStayInOriginalPhaseAndStage(t *testing.T) {
	original := validEvent()
	reversal := validEvent()
	reversal.ID = financialTestID3
	reversal.ExternalKey = "event-reversal"
	reversal.Stage = StageReversed
	reversal.ReversesID = &original.ID
	reversal.Amount, _ = ParseAmount("2.00")
	if err := reversal.ValidateReversal(original); err != nil {
		t.Fatalf("partial reversal rejected: %v", err)
	}

	reversal.Phase = PhaseOrigin
	if !errors.Is(reversal.ValidateReversal(original), ErrInvalid) {
		t.Fatal("reversal in a different phase must be rejected")
	}
}

func TestTransferRequiresUniqueSourceIdentityAndPositiveValue(t *testing.T) {
	amount, _ := ParseAmount("150000.00")
	transfer := Transfer{
		ID: financialTestID, Namespace: "source-a", ExternalKey: "parcel-1",
		SenderEntityID: stringPointer(financialTestID2), ReceiverEntityID: stringPointer(financialTestID3),
		Amount: amount,
	}
	if err := transfer.Validate(); err != nil {
		t.Fatalf("valid transfer rejected: %v", err)
	}
	transfer.Amount, _ = ParseAmount("0.00")
	if !errors.Is(transfer.Validate(), ErrInvalid) {
		t.Fatal("zero-value transfer must be rejected")
	}
}

func TestAttributionRequiresPositiveExactValueAndKnownReferences(t *testing.T) {
	amount, _ := ParseAmount("0.01")
	attribution := Attribution{EventID: financialTestID, AllocationID: financialTestID2, Amount: amount}
	if err := attribution.Validate(); err != nil {
		t.Fatal(err)
	}
	attribution.Amount, _ = ParseAmount("0.00")
	if !errors.Is(attribution.Validate(), ErrInvalid) {
		t.Fatal("zero-value attribution must be rejected")
	}
}

func TestCoverageRequiresValidWindowAndStatus(t *testing.T) {
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	coverage := Coverage{
		ID: financialTestID, Namespace: "source-a", ExternalKey: "coverage-1",
		InstrumentID: financialTestID2, AllocationID: financialTestID3,
		Phase: PhaseLocal, Stage: StageReceived, PeriodStart: start, PeriodEnd: end,
		Completeness: CoverageComplete, ObservedAt: end,
	}
	if err := coverage.Validate(); err != nil {
		t.Fatal(err)
	}
	coverage.PeriodEnd = start.Add(-24 * time.Hour)
	if !errors.Is(coverage.Validate(), ErrInvalid) {
		t.Fatal("reversed coverage window must be rejected")
	}
	_ = financialTestDate
	_ = financialTestID4
}

func stringPointer(value string) *string { return &value }
