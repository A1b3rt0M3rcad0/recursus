package queries

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeRepository struct {
	filters        Filters
	position       *Position
	limit          int
	called         int
	seriesFilters  Filters
	seriesCalled   int
	snapshot       Snapshot
	seriesSnapshot SeriesSnapshot
	err            error
}

func (repository *fakeRepository) Search(_ context.Context, filters Filters, position *Position, limit int) (Snapshot, error) {
	repository.called++
	repository.filters, repository.position, repository.limit = filters, position, limit
	return repository.snapshot, repository.err
}

func (repository *fakeRepository) Series(_ context.Context, filters Filters) (SeriesSnapshot, error) {
	repository.seriesCalled++
	repository.seriesFilters = filters
	return repository.seriesSnapshot, repository.err
}

func TestSeriesNormalizesFiltersAndKeepsUnknownDistinctFromZero(t *testing.T) {
	repository := &fakeRepository{seriesSnapshot: SeriesSnapshot{
		Rows: []SeriesRow{
			{Dimension: "year", Key: "2025", Label: "2025", AmendmentCount: 2, AuthorizedSum: "120.00", AuthorizedKnown: 2, AuthorizedEligible: 2, DestinedSum: "0.00", DestinedKnown: 1, DestinedEligible: 2},
			{Dimension: "origin", Key: "federal", Label: "Federal", AmendmentCount: 1, AuthorizedSum: "0.00", AuthorizedKnown: 1, AuthorizedEligible: 1, DestinedSum: "0.00", DestinedKnown: 1, DestinedEligible: 1},
			{Dimension: "area", Key: "unknown", Label: "Área não classificada", AmendmentCount: 1, AuthorizedSum: "0.00", AuthorizedKnown: 0, AuthorizedEligible: 1, DestinedSum: "0.00", DestinedKnown: 0, DestinedEligible: 1},
		},
		AsOf: time.Date(2026, time.December, 6, 12, 0, 0, 0, time.UTC),
	}}
	service := NewService(repository)
	result, err := service.Series(context.Background(), Filters{OriginSphere: " FEDERAL ", UF: "sc", Query: " SÃO JOSÉ "})
	if err != nil {
		t.Fatal(err)
	}
	if repository.seriesCalled != 1 || repository.seriesFilters.OriginSphere != "federal" || repository.seriesFilters.UF != "SC" || repository.seriesFilters.Query != "sao jose" {
		t.Fatalf("series filters were not normalized: calls=%d filters=%#v", repository.seriesCalled, repository.seriesFilters)
	}
	if len(result.Items) != 3 || result.Items[0].Authorized.Value == nil || *result.Items[0].Authorized.Value != "120.00" || result.Items[0].Destined.Value != nil || result.Items[0].Destined.Completeness != "partial" {
		t.Fatalf("unexpected complete/partial series metrics: %#v", result.Items)
	}
	if result.Items[1].Authorized.Value == nil || *result.Items[1].Authorized.Value != "0.00" || result.Items[1].Authorized.Completeness != "complete" {
		t.Fatalf("complete zero was not preserved: %#v", result.Items[1].Authorized)
	}
	if result.Items[2].Authorized.Value != nil || result.Items[2].Authorized.Completeness != "unknown" {
		t.Fatalf("unknown was presented as zero: %#v", result.Items[2].Authorized)
	}
}

func TestSeriesRejectsInvalidFiltersOrUnavailableRepositoryBeforeReading(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository)
	if _, err := service.Series(context.Background(), Filters{OriginSphere: "planet"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("invalid series filters returned %v", err)
	}
	if repository.seriesCalled != 0 {
		t.Fatalf("invalid filters reached series repository %d times", repository.seriesCalled)
	}
	if _, err := NewService(nil).Series(context.Background(), Filters{}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatal("series query without a repository was accepted")
	}
}

func TestSearchNormalizesAccentsAndReturnsStableFilterBoundCursor(t *testing.T) {
	repository := &fakeRepository{snapshot: Snapshot{
		Items: []Amendment{{BudgetYear: 2025, ID: "123e4567-e89b-12d3-a456-426614174000"}},
		Total: 2, HasMore: true, AsOf: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
		Metrics: Metrics{
			LocalReceived: AmountMetric{Value: stringPointer("100.00"), Currency: "BRL", Completeness: "complete", KnownRecords: 2, EligibleRecords: 2},
			LocalPaid:     AmountMetric{Value: stringPointer("130.00"), Currency: "BRL", Completeness: "complete", KnownRecords: 2, EligibleRecords: 2},
		},
	}}
	service := NewService(repository)
	updatedSince := time.Date(2026, time.December, 5, 20, 0, 0, 0, time.FixedZone("BRT", -3*60*60))
	request := Request{Filters: Filters{
		OriginSphere: " STATE ", UF: "sc", Query: "  SÃO   JoSé  ", AmendmentType: " TRANSFERÊNCIA ",
		Status: " AUTHORIZED ", Beneficiary: " Prefeitura São José ", Object: " Obra Pública ",
		SourceID: " SOURCE-A ", UpdatedSince: &updatedSince,
	}, Limit: 1}
	first, err := service.Search(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if repository.filters.Query != "sao jose" || repository.filters.OriginSphere != "state" || repository.filters.UF != "SC" ||
		repository.filters.AmendmentType != "transferencia" || repository.filters.Status != "authorized" ||
		repository.filters.Beneficiary != "prefeitura sao jose" || repository.filters.Object != "obra publica" ||
		repository.filters.SourceID != "SOURCE-A" || repository.filters.UpdatedSince == nil || repository.filters.UpdatedSince.Location() != time.UTC ||
		repository.limit != 1 || first.NextCursor == "" || first.Metrics.EstimatedBalance.Value == nil || *first.Metrics.EstimatedBalance.Value != "-30.00" {
		t.Fatalf("unexpected normalized query or result: filters=%#v result=%#v", repository.filters, first)
	}

	request.Cursor = first.NextCursor
	request.Filters.Query = "sao jose"
	if _, err := service.Search(context.Background(), request); err != nil {
		t.Fatalf("cursor did not survive equivalent normalized filters: %v", err)
	}
	if repository.position == nil || repository.position.BudgetYear != 2025 || repository.position.ID != "123e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("cursor position changed: %#v", repository.position)
	}
	request.Filters.Query = "other"
	if _, err := service.Search(context.Background(), request); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cursor was accepted for different filters: %v", err)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(first.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	request.Filters.Query = "sao jose"
	request.Cursor = base64.RawURLEncoding.EncodeToString(append(decoded, []byte(` {}`)...))
	if _, err := service.Search(context.Background(), request); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cursor with trailing JSON was accepted: %v", err)
	}
}

func TestSearchRejectsInvalidFiltersLimitsAndMalformedCursorsBeforeReading(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository)
	invalid := []Request{
		{Filters: Filters{OriginSphere: "planet"}},
		{Filters: Filters{UF: "XX"}},
		{Filters: Filters{Municipality: "420730"}},
		{Filters: Filters{ExerciseFrom: 2026, ExerciseTo: 2025}},
		{Filters: Filters{PeriodFrom: datePointer(2025, time.January, 1)}},
		{Filters: Filters{PeriodFrom: datePointer(2025, time.January, 2), PeriodTo: datePointer(2025, time.January, 1)}},
		{Filters: Filters{AuthorID: "not-a-uuid"}},
		{Filters: Filters{AmendmentID: "not-a-uuid"}},
		{Filters: Filters{Status: "in-progress"}},
		{Filters: Filters{SourceID: "source-lowercase"}},
		{Filters: Filters{Query: strings.Repeat("x", MaxQueryRunes+1)}},
		{Limit: MaxPageSize + 1},
		{Cursor: "not-base64"},
	}
	for _, request := range invalid {
		if _, err := service.Search(context.Background(), request); !errors.Is(err, ErrInvalidRequest) && !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("invalid request %#v returned %v", request, err)
		}
	}
	if repository.called != 0 {
		t.Fatalf("invalid requests reached repository %d times", repository.called)
	}
}

func TestSearchKeepsUnknownBalanceNullAndPropagatesRepositoryErrors(t *testing.T) {
	repository := &fakeRepository{snapshot: Snapshot{Metrics: Metrics{
		LocalReceived: AmountMetric{Completeness: "unknown", EligibleRecords: 1},
		LocalPaid:     AmountMetric{Value: stringPointer("0.00"), Completeness: "complete", KnownRecords: 1, EligibleRecords: 1},
	}}}
	service := NewService(repository)
	result, err := service.Search(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Metrics.EstimatedBalance.Value != nil || result.Metrics.EstimatedBalance.Completeness != "unknown" {
		t.Fatalf("incomplete financial coverage was presented as a balance: %#v", result.Metrics.EstimatedBalance)
	}
	repository.snapshot.Metrics.LocalReceived = AmountMetric{Completeness: "partial", KnownRecords: 1, EligibleRecords: 2}
	result, err = service.Search(context.Background(), Request{})
	if err != nil || result.Metrics.EstimatedBalance.Value != nil || result.Metrics.EstimatedBalance.Completeness != "partial" {
		t.Fatalf("partial financial coverage was not reported as an incomplete balance: %#v err=%v", result.Metrics.EstimatedBalance, err)
	}
	want := errors.New("database unavailable")
	repository.err = want
	if _, err := service.Search(context.Background(), Request{}); !errors.Is(err, want) {
		t.Fatalf("repository error was lost: %v", err)
	}
}

func TestNormalizeSearchRemovesCombiningMarksAndCollapsesWhitespace(t *testing.T) {
	if got := normalizeSearch("  AÇÃO   PÚBLICA "); got != "acao publica" {
		t.Fatalf("normalizeSearch() = %q", got)
	}
}

func stringPointer(value string) *string { return &value }

func datePointer(year int, month time.Month, day int) *time.Time {
	value := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return &value
}
