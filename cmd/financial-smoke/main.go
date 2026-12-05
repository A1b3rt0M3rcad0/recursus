package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/financial"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	instrumentID   = "58000000-0000-4000-8000-000000000010"
	allocationID   = "58000000-0000-4000-8000-000000000020"
	capAllocation  = "58000000-0000-4000-8000-000000000021"
	zeroAllocation = "58000000-0000-4000-8000-000000000022"
	grantorID      = "58000000-0000-4000-8000-000000000001"
	recipientID    = "58000000-0000-4000-8000-000000000002"
)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return err
	}
	store := postgres.NewFinancialStore(pool)
	date := func(month, day int) *time.Time {
		value := time.Date(2025, time.Month(month), day, 0, 0, 0, 0, time.UTC)
		return &value
	}
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	amount := func(value string) financial.Amount {
		parsed, parseErr := financial.ParseAmount(value)
		if parseErr != nil {
			panic(parseErr)
		}
		return parsed
	}
	optional := func(value string) *string { return &value }

	transfer := financial.Transfer{
		ID: "58000000-0000-4000-8000-000000000050", Namespace: "R010-smoke", ExternalKey: "transfer-1",
		InstrumentID: optional(instrumentID), SenderEntityID: optional(grantorID), ReceiverEntityID: optional(recipientID),
		TransferDate: date(12, 1), Amount: amount("150000.00"),
	}
	if err := store.SaveTransfer(ctx, transfer); err != nil {
		return fmt.Errorf("save transfer: %w", err)
	}
	reversalTransfer := transfer
	reversalTransfer.ID = "58000000-0000-4000-8000-000000000051"
	reversalTransfer.ExternalKey = "transfer-1-reversal"
	reversalTransfer.SenderEntityID, reversalTransfer.ReceiverEntityID = transfer.ReceiverEntityID, transfer.SenderEntityID
	reversalTransfer.TransferDate = date(12, 2)
	reversalTransfer.Amount = amount("1000.00")
	reversalTransfer.ReversesID = optional(transfer.ID)
	if err := reversalTransfer.ValidateReversal(transfer); err != nil {
		return fmt.Errorf("validate transfer reversal: %w", err)
	}
	if err := store.SaveTransfer(ctx, reversalTransfer); err != nil {
		return fmt.Errorf("save transfer reversal: %w", err)
	}

	originPaid := financial.Event{
		ID: "58000000-0000-4000-8000-000000000060", Namespace: "R010-smoke", ExternalKey: "origin-payment",
		Stage: financial.StagePaid, Phase: financial.PhaseOrigin, TransferID: optional(transfer.ID),
		EntityID: optional(grantorID), InstrumentID: optional(instrumentID), EventDate: date(12, 1), Amount: amount("150000.00"),
	}
	localReceived := financial.Event{
		ID: "58000000-0000-4000-8000-000000000061", Namespace: "R010-smoke", ExternalKey: "local-receipt",
		Stage: financial.StageReceived, Phase: financial.PhaseLocal, TransferID: optional(transfer.ID),
		EntityID: optional(recipientID), InstrumentID: optional(instrumentID), EventDate: date(12, 2), Amount: amount("150000.00"),
	}
	localPaid := financial.Event{
		ID: "58000000-0000-4000-8000-000000000062", Namespace: "R010-smoke", ExternalKey: "local-expense",
		Stage: financial.StagePaid, Phase: financial.PhaseLocal, EntityID: optional(recipientID),
		InstrumentID: optional(instrumentID), EventDate: date(12, 15), Amount: amount("15000.00"),
	}
	localPaidReversal := financial.Event{
		ID: "58000000-0000-4000-8000-000000000063", Namespace: "R010-smoke", ExternalKey: "local-expense-reversal",
		Stage: financial.StageReversed, Phase: financial.PhaseLocal, EntityID: optional(recipientID),
		InstrumentID: optional(instrumentID), EventDate: date(12, 16), Amount: amount("5000.00"), ReversesID: optional(localPaid.ID),
	}
	localCommitted := financial.Event{
		ID: "58000000-0000-4000-8000-000000000064", Namespace: "R010-smoke", ExternalKey: "local-commitment",
		Stage: financial.StageCommitted, Phase: financial.PhaseLocal, EntityID: optional(recipientID),
		InstrumentID: optional(instrumentID), EventDate: date(12, 15), Amount: amount("70000.00"),
	}
	for _, event := range []financial.Event{originPaid, localReceived, localPaid, localCommitted} {
		if err := store.SaveEvent(ctx, event); err != nil {
			return fmt.Errorf("save event %s: %w", event.ExternalKey, err)
		}
	}
	if err := localPaidReversal.ValidateReversal(localPaid); err != nil {
		return fmt.Errorf("validate event reversal: %w", err)
	}
	attributions := []financial.Attribution{
		{EventID: originPaid.ID, AllocationID: allocationID, Amount: originPaid.Amount},
		{EventID: localReceived.ID, AllocationID: allocationID, Amount: localReceived.Amount},
		{EventID: localPaid.ID, AllocationID: allocationID, Amount: localPaid.Amount},
		{EventID: localCommitted.ID, AllocationID: allocationID, Amount: localCommitted.Amount},
	}
	if err := store.SaveAttributions(ctx, attributions); err != nil {
		return fmt.Errorf("save event attributions: %w", err)
	}
	if err := store.SaveReversal(ctx, localPaidReversal, localPaid, []financial.Attribution{
		{EventID: localPaidReversal.ID, AllocationID: allocationID, Amount: localPaidReversal.Amount},
	}); err != nil {
		return fmt.Errorf("save reversal and matching attribution: %w", err)
	}
	for i, stage := range []financial.Stage{financial.StageReceived, financial.StagePaid} {
		coverage := financial.Coverage{
			ID:        fmt.Sprintf("58000000-0000-4000-8000-0000000000%02d", 70+i),
			Namespace: "R010-smoke-coverage", ExternalKey: string(stage) + "-coverage-2025",
			InstrumentID: instrumentID, AllocationID: allocationID, Phase: financial.PhaseLocal,
			Stage: stage, PeriodStart: start, PeriodEnd: end, Completeness: financial.CoverageComplete, ObservedAt: end,
		}
		if err := store.SaveCoverage(ctx, coverage); err != nil {
			return fmt.Errorf("save %s coverage: %w", stage, err)
		}
	}

	balance, err := store.Balance(ctx, instrumentID, allocationID, start, end)
	if err != nil {
		return fmt.Errorf("query complete balance: %w", err)
	}
	if balance.Amount == nil || balance.Amount.String() != "140000.00" {
		return fmt.Errorf("complete local balance = %v, want 140000.00", balance.Amount)
	}

	duplicate := originPaid
	duplicate.ID = "58000000-0000-4000-8000-000000000065"
	if err := store.SaveEvent(ctx, duplicate); !errors.Is(err, financial.ErrConflict) {
		return fmt.Errorf("duplicate event identity error = %v, want conflict", err)
	}

	if err := runAllocationCeilingCheck(ctx, store, amount, date, optional); err != nil {
		return err
	}
	if err := runEventCeilingCheck(ctx, store, amount, date, optional); err != nil {
		return err
	}
	if err := runCoverageChecks(ctx, store, start, end); err != nil {
		return err
	}
	if err := runUnidentifiedInstrumentBalanceCheck(ctx, store, amount); err != nil {
		return err
	}

	unattributed := financial.Event{
		ID: "58000000-0000-4000-8000-000000000080", Namespace: "R010-smoke", ExternalKey: "unattributed-local-expense",
		Stage: financial.StagePaid, Phase: financial.PhaseLocal, InstrumentID: optional(instrumentID),
		EventDate: date(12, 20), Amount: amount("250.00"),
	}
	if err := store.SaveEvent(ctx, unattributed); err != nil {
		return fmt.Errorf("save unattributed event: %w", err)
	}
	unknown, err := store.Balance(ctx, instrumentID, allocationID, start, end)
	if err != nil {
		return fmt.Errorf("query balance with unattributed event: %w", err)
	}
	if unknown.Amount != nil || unknown.Completeness != financial.CoverageUnknown {
		return fmt.Errorf("unattributed event must make allocation balance unknown, got %+v", unknown)
	}

	fmt.Println("PASS: exact money, transfer reversal, origin/local separation, event reversal, duplicate rejection, concurrent ceiling, stage isolation, coverage-gated balance 140000.00, zero versus unknown, unattributed event, and missing instrument attribution")
	return nil
}

func runUnidentifiedInstrumentBalanceCheck(ctx context.Context, store postgres.FinancialStore, amount func(string) financial.Amount) error {
	start := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, time.January, 31, 0, 0, 0, 0, time.UTC)
	eventDate := time.Date(2026, time.January, 15, 0, 0, 0, 0, time.UTC)
	event := financial.Event{
		ID: "58000000-0000-4000-8000-000000000084", Namespace: "R010-smoke", ExternalKey: "unidentified-instrument-local-payment",
		Stage: financial.StagePaid, Phase: financial.PhaseLocal, EventDate: &eventDate, Amount: amount("25.00"),
	}
	if err := store.SaveEvent(ctx, event); err != nil {
		return fmt.Errorf("save event without instrument: %w", err)
	}
	if err := store.SaveAttribution(ctx, financial.Attribution{EventID: event.ID, AllocationID: capAllocation, Amount: event.Amount}); err != nil {
		return fmt.Errorf("attribute event without instrument: %w", err)
	}
	for i, stage := range []financial.Stage{financial.StageReceived, financial.StagePaid} {
		coverage := financial.Coverage{
			ID:        fmt.Sprintf("58000000-0000-4000-8000-0000000000%02d", 90+i),
			Namespace: "R010-smoke-coverage-2026", ExternalKey: string(stage) + "-cap-allocation-2026",
			InstrumentID: instrumentID, AllocationID: capAllocation, Phase: financial.PhaseLocal,
			Stage: stage, PeriodStart: start, PeriodEnd: end, Completeness: financial.CoverageComplete, ObservedAt: end,
		}
		if err := store.SaveCoverage(ctx, coverage); err != nil {
			return fmt.Errorf("save 2026 %s coverage for unidentified instrument check: %w", stage, err)
		}
	}

	balance, err := store.Balance(ctx, instrumentID, capAllocation, start, end)
	if err != nil {
		return fmt.Errorf("query balance with event missing instrument attribution: %w", err)
	}
	if balance.Amount != nil || balance.Completeness != financial.CoverageUnknown {
		return fmt.Errorf("event missing instrument attribution must make the scoped balance unknown, got %+v", balance)
	}
	return nil
}

func runAllocationCeilingCheck(ctx context.Context, store postgres.FinancialStore, amount func(string) financial.Amount, date func(int, int) *time.Time, optional func(string) *string) error {
	events := []financial.Event{
		{ID: "58000000-0000-4000-8000-000000000081", Namespace: "R010-smoke", ExternalKey: "concurrent-paid-a", Stage: financial.StagePaid, Phase: financial.PhaseLocal, InstrumentID: optional(instrumentID), EventDate: date(12, 3), Amount: amount("60.00")},
		{ID: "58000000-0000-4000-8000-000000000082", Namespace: "R010-smoke", ExternalKey: "concurrent-paid-b", Stage: financial.StagePaid, Phase: financial.PhaseLocal, InstrumentID: optional(instrumentID), EventDate: date(12, 4), Amount: amount("60.00")},
	}
	for _, event := range events {
		if err := store.SaveEvent(ctx, event); err != nil {
			return fmt.Errorf("save concurrent ceiling event: %w", err)
		}
	}
	start := make(chan struct{})
	results := make(chan error, len(events))
	var group sync.WaitGroup
	for _, event := range events {
		group.Add(1)
		go func(event financial.Event) {
			defer group.Done()
			<-start
			results <- store.SaveAttribution(ctx, financial.Attribution{EventID: event.ID, AllocationID: capAllocation, Amount: event.Amount})
		}(event)
	}
	close(start)
	group.Wait()
	close(results)
	accepted, rejected := 0, 0
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, financial.ErrLimitExceeded):
			rejected++
		default:
			return fmt.Errorf("concurrent attribution returned unexpected error: %w", err)
		}
	}
	if accepted != 1 || rejected != 1 {
		return fmt.Errorf("concurrent allocation ceiling accepted %d and rejected %d; want one of each", accepted, rejected)
	}
	return nil
}

func runEventCeilingCheck(ctx context.Context, store postgres.FinancialStore, amount func(string) financial.Amount, date func(int, int) *time.Time, optional func(string) *string) error {
	event := financial.Event{
		ID: "58000000-0000-4000-8000-000000000083", Namespace: "R010-smoke", ExternalKey: "event-attribution-cap",
		Stage: financial.StageCommitted, Phase: financial.PhaseLocal, InstrumentID: optional(instrumentID),
		EventDate: date(12, 5), Amount: amount("100.00"),
	}
	if err := store.SaveEvent(ctx, event); err != nil {
		return fmt.Errorf("save event ceiling event: %w", err)
	}
	if err := store.SaveAttribution(ctx, financial.Attribution{EventID: event.ID, AllocationID: capAllocation, Amount: amount("60.00")}); err != nil {
		return fmt.Errorf("save first event ceiling attribution: %w", err)
	}
	if err := store.SaveAttribution(ctx, financial.Attribution{EventID: event.ID, AllocationID: zeroAllocation, Amount: amount("50.00")}); !errors.Is(err, financial.ErrLimitExceeded) {
		return fmt.Errorf("event attribution above 100.00 error = %v, want limit exceeded", err)
	}
	return nil
}

func runCoverageChecks(ctx context.Context, store postgres.FinancialStore, start, end time.Time) error {
	missing, err := store.Balance(ctx, instrumentID, capAllocation, start, end)
	if err != nil {
		return err
	}
	if missing.Amount != nil || missing.Completeness != financial.CoverageUnknown {
		return fmt.Errorf("missing coverage must yield unknown rather than zero, got %+v", missing)
	}
	zeroStart := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	zeroEnd := time.Date(2024, time.December, 31, 0, 0, 0, 0, time.UTC)
	for i, stage := range []financial.Stage{financial.StageReceived, financial.StagePaid} {
		coverage := financial.Coverage{
			ID:        fmt.Sprintf("58000000-0000-4000-8000-0000000000%02d", 72+i),
			Namespace: "R010-smoke-zero-coverage", ExternalKey: string(stage) + "-zero-2024",
			InstrumentID: instrumentID, AllocationID: zeroAllocation, Phase: financial.PhaseLocal,
			Stage: stage, PeriodStart: zeroStart, PeriodEnd: zeroEnd, Completeness: financial.CoverageComplete, ObservedAt: zeroEnd,
		}
		if err := store.SaveCoverage(ctx, coverage); err != nil {
			return fmt.Errorf("save zero-balance %s coverage: %w", stage, err)
		}
	}
	zero, err := store.Balance(ctx, instrumentID, zeroAllocation, zeroStart, zeroEnd)
	if err != nil {
		return err
	}
	if zero.Amount == nil || zero.Amount.String() != "0.00" || zero.Completeness != financial.CoverageComplete {
		return fmt.Errorf("complete zero balance = %+v, want 0.00", zero)
	}
	return nil
}
