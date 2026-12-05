package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"time"

	application "github.com/A1b3rt0M3rcad0/recursus/internal/application/amendments"
	"github.com/A1b3rt0M3rcad0/recursus/internal/application/queries"
	amendmentDomain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/amendments"
	financialDomain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/financial"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "canonical query smoke failed:", err)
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
		return errors.New("connect to canonical query smoke database")
	}
	defer pool.Close()

	write := application.NewService(postgres.NewAmendmentStore(pool))
	read := queries.NewService(postgres.NewCanonicalQueryStore(pool))
	fixture, err := seed(ctx, write, postgres.NewFinancialStore(pool))
	if err != nil {
		return err
	}

	filters := queries.Filters{
		OriginSphere: "state", UF: "SC", Municipality: "4207304", ExerciseFrom: 2025, ExerciseTo: 2025,
		Organization: "Secretaria de Educação", Query: "SÃO JOSÉ",
		PeriodFrom: date(2025, time.January, 1), PeriodTo: date(2025, time.December, 31),
	}
	first, err := read.Search(ctx, queries.Request{Filters: filters, Limit: 1})
	if err != nil {
		return fmt.Errorf("search canonical page: %w", err)
	}
	if first.Total != 2 || len(first.Items) != 1 || first.NextCursor == "" || first.Metrics.AmendmentCount != 2 {
		return fmt.Errorf("unexpected first page: total=%d items=%d cursor=%t", first.Total, len(first.Items), first.NextCursor != "")
	}
	second, err := read.Search(ctx, queries.Request{Filters: filters, Limit: 1, Cursor: first.NextCursor})
	if err != nil {
		return fmt.Errorf("read next canonical page: %w", err)
	}
	if second.Total != first.Total || len(second.Items) != 1 || second.NextCursor != "" || first.Items[0].ID == second.Items[0].ID {
		return fmt.Errorf("keyset pagination repeated or skipped a record: first=%#v second=%#v", first.Items, second.Items)
	}
	authorCount := len(first.Items[0].Authors) + len(second.Items[0].Authors)
	if len(fixture.authorIDs) != 2 || authorCount != 3 || len(first.Items[0].Authors) > 2 || len(second.Items[0].Authors) > 2 {
		return errors.New("canonical author projection was missing")
	}
	if first.Metrics.AuthorCount != 2 || first.Metrics.AllocationCount != 3 {
		return fmt.Errorf("deduplicated counts mismatch: authors=%d allocations=%d", first.Metrics.AuthorCount, first.Metrics.AllocationCount)
	}

	authorized, err := addAmounts(first.Items[0].AuthorizedAmount, second.Items[0].AuthorizedAmount)
	if err != nil || first.Metrics.Authorized.Value == nil || authorized != *first.Metrics.Authorized.Value || authorized != "1800.00" {
		return fmt.Errorf("authorized metric does not reproduce from paged drill-down: drilldown=%s metric=%v err=%v", authorized, first.Metrics.Authorized.Value, err)
	}
	destined, err := addAmounts(first.Items[0].DestinedAmount, second.Items[0].DestinedAmount)
	if err != nil || first.Metrics.Destined.Value == nil || destined != *first.Metrics.Destined.Value || destined != "1500.00" {
		return fmt.Errorf("destined metric does not reproduce from paged drill-down: drilldown=%s metric=%v err=%v", destined, first.Metrics.Destined.Value, err)
	}
	if first.Metrics.OriginPaid.Value == nil || *first.Metrics.OriginPaid.Value != "400.00" ||
		first.Metrics.LocalReceived.Value == nil || *first.Metrics.LocalReceived.Value != "450.00" ||
		first.Metrics.LocalPaid.Value == nil || *first.Metrics.LocalPaid.Value != "100.00" ||
		first.Metrics.EstimatedBalance.Value == nil || *first.Metrics.EstimatedBalance.Value != "350.00" ||
		first.Coverage.OriginPaidComplete != 3 || first.Coverage.ReceivedComplete != 3 || first.Coverage.PaidComplete != 3 {
		return fmt.Errorf("financial metrics/reversal/coverage mismatch: metrics=%#v coverage=%#v", first.Metrics, first.Coverage)
	}

	authorFilter := filters
	authorFilter.AuthorID = fixture.authorIDs[1]
	byAuthor, err := read.Search(ctx, queries.Request{Filters: authorFilter})
	if err != nil || byAuthor.Total != 1 {
		return fmt.Errorf("author filter mismatch: total=%d err=%v", byAuthor.Total, err)
	}
	otherUF := filters
	otherUF.UF = "PR"
	noMatch, err := read.Search(ctx, queries.Request{Filters: otherUF})
	if err != nil || noMatch.Total != 0 || len(noMatch.Items) != 0 || noMatch.Metrics.Authorized.Value != nil {
		return fmt.Errorf("out-of-scope territory did not stay empty/unknown: total=%d items=%d metric=%v err=%v", noMatch.Total, len(noMatch.Items), noMatch.Metrics.Authorized.Value, err)
	}
	withoutPeriod := filters
	withoutPeriod.PeriodFrom, withoutPeriod.PeriodTo = nil, nil
	unknownFinancial, err := read.Search(ctx, queries.Request{Filters: withoutPeriod})
	if err != nil || unknownFinancial.Metrics.OriginPaid.Value != nil || unknownFinancial.Metrics.OriginPaid.Completeness != "unknown" {
		return fmt.Errorf("financial totals without a date window were not unknown: metric=%#v err=%v", unknownFinancial.Metrics.OriginPaid, err)
	}
	partialFilter := filters
	partialFilter.Query = ""
	partial, err := read.Search(ctx, queries.Request{Filters: partialFilter})
	if err != nil || partial.Total != 3 || partial.Metrics.OriginPaid.Value != nil || partial.Metrics.OriginPaid.Completeness != "partial" ||
		partial.Coverage.OriginPaidComplete != 3 || partial.Coverage.OriginPaidPartial != 1 ||
		partial.Metrics.LocalReceived.Value != nil || partial.Metrics.LocalReceived.Completeness != "partial" ||
		partial.Metrics.EstimatedBalance.Value != nil || partial.Metrics.EstimatedBalance.Completeness != "partial" {
		return fmt.Errorf("partial coverage was presented as a complete total: metrics=%#v coverage=%#v err=%v", partial.Metrics, partial.Coverage, err)
	}
	zeroFilter := filters
	zeroFilter.Query = "reforma"
	zero, err := read.Search(ctx, queries.Request{Filters: zeroFilter})
	if err != nil || zero.Total != 1 || zero.Metrics.OriginPaid.Value == nil || *zero.Metrics.OriginPaid.Value != "0.00" ||
		zero.Metrics.LocalReceived.Value == nil || *zero.Metrics.LocalReceived.Value != "0.00" ||
		zero.Metrics.LocalPaid.Value == nil || *zero.Metrics.LocalPaid.Value != "0.00" ||
		zero.Metrics.EstimatedBalance.Value == nil || *zero.Metrics.EstimatedBalance.Value != "0.00" {
		return fmt.Errorf("complete zero-valued financial totals were confused with missing values: metrics=%#v err=%v", zero.Metrics, err)
	}

	fmt.Println("Canonical query filters: sphere, UF, municipality, exercise, organization and accent-insensitive text PASS")
	fmt.Println("Canonical query drill-down: author filtering, multiple authors, page cursor and KPI reconciliation PASS")
	fmt.Println("Canonical query metrics: reversal netting, partial/zero/null handling, separate origin/local phases, coverage and cutoff PASS")
	return nil
}

type seededFixture struct{ authorIDs []string }

func seed(ctx context.Context, write application.Service, finance postgres.FinancialStore) (seededFixture, error) {
	beneficiary, err := write.SavePublicEntity(ctx, amendmentDomain.PublicEntity{
		IdentityNamespace: "r020-smoke:entity", ExternalKey: "beneficiary", Jurisdiction: "SC", Name: "Município de São José",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save synthetic query beneficiary: %w", err)
	}
	grantor, err := write.SavePublicEntity(ctx, amendmentDomain.PublicEntity{
		IdentityNamespace: "r020-smoke:entity", ExternalKey: "grantor", Jurisdiction: "SC", Name: "Secretaria de Educação",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save synthetic query grantor: %w", err)
	}
	authorOne, err := write.SaveAuthor(ctx, amendmentDomain.Author{
		IdentityNamespace: "r020-smoke:author", ExternalKey: "author-one", Jurisdiction: "SC", Kind: "person", Name: "Autora Sintética Um",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save first synthetic author: %w", err)
	}
	authorTwo, err := write.SaveAuthor(ctx, amendmentDomain.Author{
		IdentityNamespace: "r020-smoke:author", ExternalKey: "author-two", Jurisdiction: "SC", Kind: "person", Name: "Autor Sintético Dois",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save second synthetic author: %w", err)
	}
	instrument, err := write.SaveInstrument(ctx, amendmentDomain.Instrument{
		Namespace: "r020-smoke:instrument", Code: "R020-INSTRUMENT-1", Kind: "agreement",
		GrantorEntityID: &grantor.ID, GranteeEntityID: &beneficiary.ID, Status: "active",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save synthetic query instrument: %w", err)
	}
	partialBeneficiary, err := write.SavePublicEntity(ctx, amendmentDomain.PublicEntity{
		IdentityNamespace: "r020-smoke:entity", ExternalKey: "partial-beneficiary", Jurisdiction: "SC", Name: "Synthetic Sports Facility",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save partial-coverage beneficiary: %w", err)
	}
	partialInstrument, err := write.SaveInstrument(ctx, amendmentDomain.Instrument{
		Namespace: "r020-smoke:instrument", Code: "R020-INSTRUMENT-2", Kind: "agreement",
		GrantorEntityID: &grantor.ID, GranteeEntityID: &partialBeneficiary.ID, Status: "active",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save partial-coverage instrument: %w", err)
	}

	first, err := saveAmendment(ctx, write, authorOne, authorTwo, instrument, beneficiary.ID,
		"R020-001", "Escola Municipal São José", "1000.00", []string{"700.00", "300.00"})
	if err != nil {
		return seededFixture{}, err
	}
	second, err := saveAmendment(ctx, write, authorOne, amendmentDomain.Author{}, instrument, beneficiary.ID,
		"R020-002", "Escola São José - reforma", "800.00", []string{"500.00"})
	if err != nil {
		return seededFixture{}, err
	}
	partial, err := saveAmendment(ctx, write, authorOne, amendmentDomain.Author{}, partialInstrument, partialBeneficiary.ID,
		"R020-003", "Quadra esportiva", "400.00", []string{"400.00"})
	if err != nil {
		return seededFixture{}, err
	}
	for _, allocationID := range first.allocationIDs {
		if err := writeCoverage(ctx, finance, instrument.ID, allocationID, "R020-FIN-"+allocationID); err != nil {
			return seededFixture{}, err
		}
	}
	for _, allocationID := range second.allocationIDs {
		if err := writeCoverage(ctx, finance, instrument.ID, allocationID, "R020-FIN-"+allocationID); err != nil {
			return seededFixture{}, err
		}
	}
	for _, allocationID := range partial.allocationIDs {
		if err := writePartialCoverage(ctx, finance, instrument.ID, allocationID, "R020-PARTIAL-"+allocationID); err != nil {
			return seededFixture{}, err
		}
	}
	if err := writeEvents(ctx, finance, instrument.ID, first.allocationIDs[0]); err != nil {
		return seededFixture{}, err
	}
	return seededFixture{authorIDs: []string{authorOne.ID, authorTwo.ID}}, nil
}

type savedAmendment struct{ allocationIDs []string }

func saveAmendment(ctx context.Context, write application.Service, authorOne, authorTwo amendmentDomain.Author, instrument amendmentDomain.Instrument, beneficiaryID, code, object, amount string, allocationAmounts []string) (savedAmendment, error) {
	amendment, err := write.SaveAmendment(ctx, amendmentDomain.Amendment{
		OriginSphere: amendmentDomain.SphereState, OriginJurisdiction: "SC", BudgetYear: 2025,
		CodeNamespace: "r020-smoke:amendment", OfficialCode: &code, ObjectOriginal: &object,
		Status: amendmentDomain.StatusAuthorized, AuthorizedAmount: &amount, Completeness: "complete",
	})
	if err != nil {
		return savedAmendment{}, fmt.Errorf("save synthetic query amendment %s: %w", code, err)
	}
	for _, author := range []amendmentDomain.Author{authorOne, authorTwo} {
		if author.ID == "" {
			continue
		}
		if _, err := write.SaveAmendmentAuthor(ctx, amendmentDomain.AmendmentAuthor{
			AmendmentID: amendment.ID, AuthorID: author.ID, Role: "author",
		}); err != nil {
			return savedAmendment{}, fmt.Errorf("link synthetic author to %s: %w", code, err)
		}
	}
	result := savedAmendment{allocationIDs: make([]string, 0, len(allocationAmounts))}
	for index, allocationAmount := range allocationAmounts {
		key := fmt.Sprintf("%s-%d", code, index+1)
		allocation, err := write.SaveAllocation(ctx, amendmentDomain.Allocation{
			AmendmentID: amendment.ID, IdentityNamespace: "r020-smoke:allocation", ExternalKey: key,
			BeneficiaryEntityID: &beneficiaryID, MunicipalityIBGE: stringPointer("4207304"),
			TerritoryRole: "beneficiary", ObjectOriginal: &object, AllocatedAmount: &allocationAmount, Status: "allocated",
		})
		if err != nil {
			return savedAmendment{}, fmt.Errorf("save synthetic allocation %s: %w", key, err)
		}
		if _, err := write.SaveInstrumentFunding(ctx, amendmentDomain.InstrumentFunding{
			InstrumentID: instrument.ID, AllocationID: allocation.ID, AttributedAmount: &allocationAmount, Status: "confirmed",
		}); err != nil {
			return savedAmendment{}, fmt.Errorf("link synthetic instrument funding %s: %w", key, err)
		}
		result.allocationIDs = append(result.allocationIDs, allocation.ID)
	}
	return result, nil
}

func writeCoverage(ctx context.Context, store postgres.FinancialStore, instrumentID, allocationID, keyPrefix string) error {
	for _, item := range []struct {
		phase financialDomain.Phase
		stage financialDomain.Stage
		key   string
	}{
		{financialDomain.PhaseOrigin, financialDomain.StagePaid, "origin-paid"},
		{financialDomain.PhaseLocal, financialDomain.StageReceived, "local-received"},
		{financialDomain.PhaseLocal, financialDomain.StagePaid, "local-paid"},
	} {
		coverage := financialDomain.Coverage{
			ID: uuidFor(item.key + allocationID), Namespace: "r020-smoke:coverage", ExternalKey: keyPrefix + ":" + item.key,
			InstrumentID: instrumentID, AllocationID: allocationID, Phase: item.phase, Stage: item.stage,
			PeriodStart:  time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			PeriodEnd:    time.Date(2025, time.December, 31, 0, 0, 0, 0, time.UTC),
			Completeness: financialDomain.CoverageComplete, ObservedAt: time.Now().UTC(),
		}
		if err := store.SaveCoverage(ctx, coverage); err != nil {
			return fmt.Errorf("save complete financial coverage %s: %w", item.key, err)
		}
	}
	return nil
}

func writePartialCoverage(ctx context.Context, store postgres.FinancialStore, instrumentID, allocationID, keyPrefix string) error {
	for _, item := range []struct {
		phase financialDomain.Phase
		stage financialDomain.Stage
		key   string
	}{
		{financialDomain.PhaseOrigin, financialDomain.StagePaid, "origin-paid"},
		{financialDomain.PhaseLocal, financialDomain.StageReceived, "local-received"},
		{financialDomain.PhaseLocal, financialDomain.StagePaid, "local-paid"},
	} {
		coverage := financialDomain.Coverage{
			ID: uuidFor(item.key + allocationID + "partial"), Namespace: "r020-smoke:coverage", ExternalKey: keyPrefix + ":" + item.key,
			InstrumentID: instrumentID, AllocationID: allocationID, Phase: item.phase, Stage: item.stage,
			PeriodStart:  time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			PeriodEnd:    time.Date(2025, time.December, 31, 0, 0, 0, 0, time.UTC),
			Completeness: financialDomain.CoveragePartial, ObservedAt: time.Now().UTC(),
		}
		if err := store.SaveCoverage(ctx, coverage); err != nil {
			return fmt.Errorf("save partial financial coverage %s: %w", item.key, err)
		}
	}
	return nil
}

func writeEvents(ctx context.Context, store postgres.FinancialStore, instrumentID, allocationID string) error {
	date := time.Date(2025, time.May, 15, 0, 0, 0, 0, time.UTC)
	paid := financialDomain.Event{
		ID: "82000000-0000-4000-8000-000000000001", Namespace: "r020-smoke:event", ExternalKey: "origin-paid",
		Stage: financialDomain.StagePaid, Phase: financialDomain.PhaseOrigin, InstrumentID: &instrumentID,
		EventDate: &date, Amount: financialDomain.Amount("500.00"),
	}
	if err := store.SaveEvent(ctx, paid); err != nil {
		return fmt.Errorf("save origin payment: %w", err)
	}
	if err := store.SaveAttribution(ctx, financialDomain.Attribution{EventID: paid.ID, AllocationID: allocationID, Amount: financialDomain.Amount("500.00")}); err != nil {
		return fmt.Errorf("attribute origin payment: %w", err)
	}
	reversal := financialDomain.Event{
		ID: "82000000-0000-4000-8000-000000000002", Namespace: "r020-smoke:event", ExternalKey: "origin-reversal",
		Stage: financialDomain.StageReversed, Phase: financialDomain.PhaseOrigin, InstrumentID: &instrumentID,
		EventDate: &date, Amount: financialDomain.Amount("100.00"), ReversesID: &paid.ID,
	}
	if err := store.SaveReversal(ctx, reversal, paid, []financialDomain.Attribution{{
		EventID: reversal.ID, AllocationID: allocationID, Amount: financialDomain.Amount("100.00"),
	}}); err != nil {
		return fmt.Errorf("save payment reversal: %w", err)
	}
	for _, event := range []financialDomain.Event{
		{ID: "82000000-0000-4000-8000-000000000003", Namespace: "r020-smoke:event", ExternalKey: "local-received", Stage: financialDomain.StageReceived, Phase: financialDomain.PhaseLocal, InstrumentID: &instrumentID, EventDate: &date, Amount: financialDomain.Amount("450.00")},
		{ID: "82000000-0000-4000-8000-000000000004", Namespace: "r020-smoke:event", ExternalKey: "local-paid", Stage: financialDomain.StagePaid, Phase: financialDomain.PhaseLocal, InstrumentID: &instrumentID, EventDate: &date, Amount: financialDomain.Amount("100.00")},
	} {
		if err := store.SaveEvent(ctx, event); err != nil {
			return fmt.Errorf("save local financial event %s: %w", event.ExternalKey, err)
		}
		if err := store.SaveAttribution(ctx, financialDomain.Attribution{EventID: event.ID, AllocationID: allocationID, Amount: event.Amount}); err != nil {
			return fmt.Errorf("attribute local financial event %s: %w", event.ExternalKey, err)
		}
	}
	return nil
}

func addAmounts(values ...*string) (string, error) {
	total := financialDomain.Amount("0.00")
	for _, value := range values {
		if value == nil {
			return "", errors.New("a drill-down amount was null")
		}
		var err error
		total, err = total.Add(financialDomain.Amount(*value))
		if err != nil {
			return "", err
		}
	}
	return string(total), nil
}

func date(year int, month time.Month, day int) *time.Time {
	value := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return &value
}

func stringPointer(value string) *string { return &value }

func uuidFor(value string) string {
	sum := sha256.Sum256([]byte(value))
	encoded := hex.EncodeToString(sum[:16])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32]
}
