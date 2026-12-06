package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
	"time"

	application "github.com/A1b3rt0M3rcad0/recursus/internal/application/amendments"
	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/amendments"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "canonical smoke failed:", err)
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
		return errors.New("connect to canonical smoke database")
	}
	defer pool.Close()
	service := application.NewService(postgres.NewAmendmentStore(pool))

	beneficiary, err := service.SavePublicEntity(ctx, domain.PublicEntity{
		IdentityNamespace: "r009-smoke:entity", ExternalKey: "beneficiary-1", Jurisdiction: "SC", Name: "R-009 Synthetic Beneficiary",
	})
	if err != nil {
		return fmt.Errorf("save synthetic beneficiary: %w", err)
	}
	author, err := service.SaveAuthor(ctx, domain.Author{
		IdentityNamespace: "r009-smoke:author", ExternalKey: "person-1", Jurisdiction: "SC", Kind: "person", Name: "R-009 Synthetic Author",
	})
	if err != nil {
		return fmt.Errorf("save synthetic author: %w", err)
	}
	bench, err := service.SaveAuthor(ctx, domain.Author{
		IdentityNamespace: "r009-smoke:author", ExternalKey: "bench-1", Jurisdiction: "SC", Kind: "bench", Name: "R-009 Synthetic Bench",
	})
	if err != nil {
		return fmt.Errorf("save synthetic bench: %w", err)
	}
	partyNamespace, partyCode, partyLabel := "r009-smoke:party", "PSD", "Historical party label"
	mandate, err := service.SaveAuthorMandate(ctx, domain.AuthorMandate{
		AuthorID: author.ID, Jurisdiction: "SC", StartYear: 2023, EndYear: intPointer(2026),
		PartyNamespace: &partyNamespace, PartyExternalKey: &partyCode, PartyLabel: &partyLabel,
	})
	if err != nil {
		return fmt.Errorf("save author mandate: %w", err)
	}
	fileID := "R009-ACT-1"
	sourceObservationID := "99999999-0000-4000-8000-999999999999"
	document, err := service.SaveDocument(ctx, domain.Document{
		OriginNamespace: "r009-smoke:official-doc", OfficialID: &fileID,
		Title: "R-009 Synthetic Act", Type: "official-act", Visibility: "public",
	})
	if err != nil {
		return fmt.Errorf("save synthetic document: %w", err)
	}
	secondFileID := "R009-ACT-2"
	secondDocument, err := service.SaveDocument(ctx, domain.Document{
		OriginNamespace: "r009-smoke:official-doc", OfficialID: &secondFileID,
		Title: "R-009 Synthetic Supporting Act", Type: "official-act", Visibility: "public",
	})
	if err != nil {
		return fmt.Errorf("save second synthetic document: %w", err)
	}

	code := "A-77"
	amendment, err := service.SaveAmendment(ctx, domain.Amendment{
		OriginSphere: domain.SphereState, OriginJurisdiction: "SC", BudgetYear: 2025, CodeNamespace: "r009-smoke:ale-sc",
		OfficialCode: &code, Type: stringPointer("individual"), ObjectOriginal: stringPointer("Synthetic destination total"),
		Status: domain.StatusAuthorized, AuthorizedAmount: stringPointer("500000.00"), Completeness: "partial",
		SourceObservationID: &sourceObservationID,
	})
	if err != nil {
		return fmt.Errorf("save 2025 amendment: %w", err)
	}
	for _, relation := range []domain.AmendmentAuthor{
		{AmendmentID: amendment.ID, AuthorID: author.ID, AuthorMandateID: &mandate.ID, Role: "author"},
		{AmendmentID: amendment.ID, AuthorID: bench.ID, Role: "bench"},
	} {
		if _, err := service.SaveAmendmentAuthor(ctx, relation); err != nil {
			return fmt.Errorf("link amendment author: %w", err)
		}
	}
	if _, err := service.SaveDocumentLink(ctx, domain.DocumentLink{EntityType: "amendment", EntityID: amendment.ID, DocumentID: document.ID, Role: "authorization"}); err != nil {
		return fmt.Errorf("link amendment document: %w", err)
	}
	if _, err := service.SaveDocumentLink(ctx, domain.DocumentLink{EntityType: "amendment", EntityID: amendment.ID, DocumentID: secondDocument.ID, Role: "supporting"}); err != nil {
		return fmt.Errorf("link second amendment document: %w", err)
	}

	allocationOne, err := service.SaveAllocation(ctx, domain.Allocation{
		AmendmentID: amendment.ID, IdentityNamespace: "r009-smoke:destination", ExternalKey: "destination-1",
		BeneficiaryEntityID: &beneficiary.ID, TerritoryRole: "beneficiary", AllocatedAmount: stringPointer("300000.00"),
		Classification: []byte(`{"function":"10"}`), Status: "allocated",
	})
	if err != nil {
		return fmt.Errorf("save first allocation: %w", err)
	}
	allocationTwo, err := service.SaveAllocation(ctx, domain.Allocation{
		AmendmentID: amendment.ID, IdentityNamespace: "r009-smoke:destination", ExternalKey: "destination-2",
		TerritoryRole: "execution", AllocatedAmount: stringPointer("200000.00"), Status: "allocated",
	})
	if err != nil {
		return fmt.Errorf("save second allocation: %w", err)
	}

	instrument, err := service.SaveInstrument(ctx, domain.Instrument{
		Namespace: "r009-smoke:transfers", Code: "instrument-1", Kind: "convenio", ProposalCode: stringPointer("proposal-1"),
		Status: "active", TotalAmount: stringPointer("450000.00"),
	})
	if err != nil {
		return fmt.Errorf("save instrument: %w", err)
	}
	unlinked, err := service.SaveInstrument(ctx, domain.Instrument{
		Namespace: "r009-smoke:transfers", Code: "instrument-unlinked", Kind: "transfer", Status: "unknown",
	})
	if err != nil {
		return fmt.Errorf("save instrument without amendment link: %w", err)
	}
	fundingOne, err := service.SaveInstrumentFunding(ctx, domain.InstrumentFunding{
		InstrumentID: instrument.ID, AllocationID: allocationOne.ID, AttributedAmount: stringPointer("250000.00"),
		EvidenceDocumentID: &document.ID, Status: "confirmed",
	})
	if err != nil {
		return fmt.Errorf("link first allocation to instrument: %w", err)
	}
	if _, err := service.SaveInstrumentFunding(ctx, domain.InstrumentFunding{
		InstrumentID: instrument.ID, AllocationID: allocationTwo.ID, AttributedAmount: stringPointer("200000.00"), Status: "confirmed",
	}); err != nil {
		return fmt.Errorf("link second allocation to instrument: %w", err)
	}
	instrumentTwo, err := service.SaveInstrument(ctx, domain.Instrument{
		Namespace: "r009-smoke:transfers", Code: "instrument-2", Kind: "transfer", Status: "active",
	})
	if err != nil {
		return fmt.Errorf("save second instrument: %w", err)
	}
	if _, err := service.SaveInstrumentFunding(ctx, domain.InstrumentFunding{
		InstrumentID: instrumentTwo.ID, AllocationID: allocationOne.ID, AttributedAmount: stringPointer("50000.00"), Status: "confirmed",
	}); err != nil {
		return fmt.Errorf("link one allocation to a second instrument: %w", err)
	}

	accountability, err := service.SaveAccountability(ctx, domain.Accountability{
		InstrumentID: instrument.ID, CycleKey: "2025", DueAt: stringPointer("2026-12-31"), Status: "due",
	})
	if err != nil {
		return fmt.Errorf("save accountability: %w", err)
	}
	if _, err := service.SaveDocumentLink(ctx, domain.DocumentLink{
		EntityType: "accountability", EntityID: accountability.ID, DocumentID: document.ID, Role: "submission",
	}); err != nil {
		return fmt.Errorf("link accountability document: %w", err)
	}

	// The same official code is a distinct record in another budget year; nulls stay unknown.
	nextYear, err := service.SaveAmendment(ctx, domain.Amendment{
		OriginSphere: domain.SphereState, OriginJurisdiction: "SC", BudgetYear: 2026, CodeNamespace: "r009-smoke:ale-sc",
		OfficialCode: &code, Status: domain.StatusUnknown, Completeness: "unknown",
	})
	if err != nil {
		return fmt.Errorf("save repeated code in different year: %w", err)
	}
	provisionalKey := "candidate-unknown-code"
	if _, err := service.SaveAmendment(ctx, domain.Amendment{
		OriginSphere: domain.SphereMunicipal, OriginJurisdiction: "4207304", BudgetYear: 2025, CodeNamespace: "r009-smoke:municipal",
		ProvisionalKey: &provisionalKey, Status: "proposed", Completeness: "partial",
	}); err != nil {
		return fmt.Errorf("save provisional amendment identity: %w", err)
	}

	amendmentRecord, err := service.GetAmendment(ctx, amendment.ID)
	if err != nil {
		return fmt.Errorf("read amendment relations: %w", err)
	}
	if len(amendmentRecord.Authors) != 2 || len(amendmentRecord.Allocations) != 2 || len(amendmentRecord.Documents) != 2 || amendmentRecord.Amendment.LOA != nil {
		return fmt.Errorf("amendment relationship/null readback mismatch: authors=%d allocations=%d docs=%d", len(amendmentRecord.Authors), len(amendmentRecord.Allocations), len(amendmentRecord.Documents))
	}
	allocationTotal, err := sumMoney([]*string{amendmentRecord.Allocations[0].AllocatedAmount, amendmentRecord.Allocations[1].AllocatedAmount})
	if err != nil || allocationTotal != "500000.00" {
		return fmt.Errorf("allocation totals were duplicated or lost: %s", allocationTotal)
	}
	for _, item := range amendmentRecord.Authors {
		if item.Author.ID == "" {
			return errors.New("author identity missing from amendment readback")
		}
		if item.Mandate != nil && item.Mandate.PartyLabel == nil {
			return errors.New("historical party was not preserved")
		}
	}
	instrumentRecord, err := service.GetInstrument(ctx, instrument.ID)
	if err != nil {
		return fmt.Errorf("read instrument relations: %w", err)
	}
	if len(instrumentRecord.Funding) != 2 || len(instrumentRecord.Accountability) != 1 || len(instrumentRecord.Accountability[0].Documents) != 1 {
		return fmt.Errorf("instrument relation readback mismatch: funding=%d accountability=%d", len(instrumentRecord.Funding), len(instrumentRecord.Accountability))
	}
	fundingTotal, err := sumMoney([]*string{instrumentRecord.Funding[0].AttributedAmount, instrumentRecord.Funding[1].AttributedAmount})
	if err != nil || fundingTotal != "450000.00" {
		return fmt.Errorf("funding totals were duplicated or lost: %s", fundingTotal)
	}
	unlinkedRecord, err := service.GetInstrument(ctx, unlinked.ID)
	if err != nil || len(unlinkedRecord.Funding) != 0 {
		return fmt.Errorf("instrument without amendment/funding was not preserved: %v", err)
	}
	nextYearRecord, err := service.GetAmendment(ctx, nextYear.ID)
	if err != nil || nextYearRecord.Amendment.AuthorizedAmount != nil || nextYearRecord.Amendment.OfficialCode == nil {
		return fmt.Errorf("null amount or repeated-year code was not preserved: %v", err)
	}

	updated := amendment
	updated.LOA = stringPointer("LOA-2025")
	updated, err = service.SaveAmendment(ctx, updated)
	if err != nil || updated.Version != 2 {
		return fmt.Errorf("versioned amendment update failed: %v", err)
	}
	stale := amendment
	stale.LOA = stringPointer("stale")
	if _, err := service.SaveAmendment(ctx, stale); !errors.Is(err, domain.ErrVersionConflict) {
		return fmt.Errorf("stale update should conflict, got %v", err)
	}
	history, err := service.History(ctx, "amendment", amendment.ID)
	if err != nil || len(history) != 2 || history[0].Version != 1 || history[1].Version != 2 {
		return fmt.Errorf("amendment history mismatch: revisions=%d err=%v", len(history), err)
	}
	if history[0].SourceObservationID == nil || *history[0].SourceObservationID != sourceObservationID || !json.Valid(history[0].Snapshot) {
		return errors.New("source observation provenance or revision snapshot was not preserved")
	}
	badAmount := "1.001"
	invalid := domain.Amendment{OriginSphere: domain.SphereState, OriginJurisdiction: "SC", BudgetYear: 2025, CodeNamespace: "x",
		OfficialCode: &code, Status: "unknown", AuthorizedAmount: &badAmount, Completeness: "unknown"}
	if _, err := service.SaveAmendment(ctx, invalid); !errors.Is(err, domain.ErrInvalid) {
		return fmt.Errorf("invalid money must fail validation, got %v", err)
	}

	fmt.Println("Canonical core: authors/mandate, amendment codes by year, provisional identity and nulls persisted")
	fmt.Println("Canonical relations: two destinations, two authors and two documents read without join multiplication")
	fmt.Printf("Instrument funding: 2 allocations total %s; N:N link across second instrument; unlinked instrument retained\n", fundingTotal)
	fmt.Println("Documents/accountability: linked evidence read back; source observation, version history and stale-write conflict verified")
	_ = fundingOne
	return nil
}

func sumMoney(values []*string) (string, error) {
	total := new(big.Int)
	for _, value := range values {
		if value == nil {
			continue
		}
		parts := strings.Split(*value, ".")
		whole := new(big.Int)
		if _, ok := whole.SetString(parts[0], 10); !ok {
			return "", errors.New("invalid whole amount")
		}
		fraction := "00"
		if len(parts) == 2 {
			fraction = parts[1] + strings.Repeat("0", 2-len(parts[1]))
		}
		cents := new(big.Int)
		if _, ok := cents.SetString(fraction, 10); !ok {
			return "", errors.New("invalid fractional amount")
		}
		whole.Mul(whole, big.NewInt(100))
		total.Add(total, whole)
		total.Add(total, cents)
	}
	whole, cents := new(big.Int), new(big.Int)
	whole.QuoRem(total, big.NewInt(100), cents)
	return fmt.Sprintf("%s.%02d", whole.String(), cents.Int64()), nil
}

func stringPointer(value string) *string { return &value }
func intPointer(value int) *int          { return &value }
