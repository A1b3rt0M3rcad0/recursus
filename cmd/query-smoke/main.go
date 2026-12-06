package main

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"time"

	application "github.com/A1b3rt0M3rcad0/recursus/internal/application/amendments"
	"github.com/A1b3rt0M3rcad0/recursus/internal/application/queries"
	applicationSources "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	amendmentDomain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/amendments"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	financialDomain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/financial"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/A1b3rt0M3rcad0/recursus/internal/transport/httpapi"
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
		Organization: "Secretaria de Educação", Query: "SÃO JOSÉ", AmendmentType: "transfer", Status: "authorized",
		Beneficiary: "São José", Object: "Escola", UpdatedSince: timePointer(time.Now().UTC().Add(-time.Hour)),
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

	series, err := read.Series(ctx, filters)
	if err != nil || len(series.Items) != 3 {
		return fmt.Errorf("summary series did not return year/origin/area groups: items=%d err=%v", len(series.Items), err)
	}
	for _, dimension := range []string{"year", "origin", "area"} {
		var match *queries.SeriesPoint
		for index := range series.Items {
			if series.Items[index].Dimension == dimension {
				match = &series.Items[index]
				break
			}
		}
		if match == nil || match.AmendmentCount != 2 || match.Authorized.Value == nil || *match.Authorized.Value != "1800.00" ||
			match.Destined.Value == nil || *match.Destined.Value != "1500.00" {
			return fmt.Errorf("%s series did not reconcile with filtered list: point=%#v", dimension, match)
		}
		if dimension == "area" && (match.Key != "unknown" || match.Label != "Área não classificada") {
			return fmt.Errorf("area series inferred an unclassified area: point=%#v", match)
		}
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
	additionalFilters := queries.Filters{OriginSphere: "state", UF: "SC", Municipality: "4207304", ExerciseFrom: 2025, ExerciseTo: 2025}
	for name, filter := range map[string]queries.Filters{
		"modality": func() queries.Filters { value := additionalFilters; value.AmendmentType = "transfer"; return value }(),
		"status":   func() queries.Filters { value := additionalFilters; value.Status = "blocked"; return value }(),
		"beneficiary": func() queries.Filters {
			value := additionalFilters
			value.Beneficiary = "Sports Facility"
			return value
		}(),
		"object": func() queries.Filters { value := additionalFilters; value.Object = "Quadra"; return value }(),
		"updated_since": func() queries.Filters {
			value := additionalFilters
			value.UpdatedSince = timePointer(time.Now().UTC().Add(time.Hour))
			return value
		}(),
	} {
		result, searchErr := read.Search(ctx, queries.Request{Filters: filter})
		want := int64(0)
		switch name {
		case "modality":
			want = 3
		case "beneficiary", "object":
			want = 1
		}
		if searchErr != nil || result.Total != want {
			return fmt.Errorf("dedicated %s filter returned total=%d, want %d: %v", name, result.Total, want, searchErr)
		}
	}
	otherUF := filters
	otherUF.UF = "PR"
	noMatch, err := read.Search(ctx, queries.Request{Filters: otherUF})
	if err != nil || noMatch.Total != 0 || len(noMatch.Items) != 0 || noMatch.Metrics.Authorized.Value != nil {
		return fmt.Errorf("out-of-scope territory did not stay empty/unknown: total=%d items=%d metric=%v err=%v", noMatch.Total, len(noMatch.Items), noMatch.Metrics.Authorized.Value, err)
	}
	emptySeries, err := read.Series(ctx, otherUF)
	if err != nil || len(emptySeries.Items) != 0 || emptySeries.AsOf.IsZero() {
		return fmt.Errorf("empty series did not preserve an empty result and snapshot time: items=%d as_of=%s err=%v", len(emptySeries.Items), emptySeries.AsOf, err)
	}
	withoutPeriod := filters
	withoutPeriod.PeriodFrom, withoutPeriod.PeriodTo = nil, nil
	unknownFinancial, err := read.Search(ctx, queries.Request{Filters: withoutPeriod})
	if err != nil || unknownFinancial.Metrics.OriginPaid.Value != nil || unknownFinancial.Metrics.OriginPaid.Completeness != "unknown" {
		return fmt.Errorf("financial totals without a date window were not unknown: metric=%#v err=%v", unknownFinancial.Metrics.OriginPaid, err)
	}
	partialFilter := filters
	partialFilter.Query, partialFilter.Beneficiary, partialFilter.Object = "", "", ""
	partial, err := read.Search(ctx, queries.Request{Filters: partialFilter})
	if err != nil || partial.Total != 3 || partial.Metrics.OriginPaid.Value != nil || partial.Metrics.OriginPaid.Completeness != "partial" ||
		partial.Coverage.OriginPaidComplete != 3 || partial.Coverage.OriginPaidPartial != 1 ||
		partial.Metrics.LocalReceived.Value != nil || partial.Metrics.LocalReceived.Completeness != "partial" ||
		partial.Metrics.EstimatedBalance.Value != nil || partial.Metrics.EstimatedBalance.Completeness != "partial" {
		return fmt.Errorf("partial coverage was presented as a complete total: metrics=%#v coverage=%#v err=%v", partial.Metrics, partial.Coverage, err)
	}
	partialSeries, err := read.Series(ctx, partialFilter)
	if err != nil || len(partialSeries.Items) != 3 {
		return fmt.Errorf("partial series did not return each overview dimension: groups=%d err=%v", len(partialSeries.Items), err)
	}
	for _, point := range partialSeries.Items {
		if !sameAmountMetric(point.Authorized, partial.Metrics.Authorized) || !sameAmountMetric(point.Destined, partial.Metrics.Destined) {
			return fmt.Errorf("%s series amounts did not match their canonical summary metrics: point=%#v summary=%#v", point.Dimension, point, partial.Metrics)
		}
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
	if err := smokeReadAPI(ctx, pool, read, filters, fixture); err != nil {
		return err
	}
	if err := smokeUpdatedSinceIncludesAllocations(ctx, pool, read, filters); err != nil {
		return err
	}

	fmt.Println("Canonical query filters: sphere, UF, municipality, exercise, organization, type, status, beneficiary, object, amendment/allocation update time and source PASS")
	fmt.Println("Canonical query drill-down: author filtering, multiple authors, page cursor and KPI reconciliation PASS")
	fmt.Println("Canonical query metrics: reversal netting, partial/zero/null handling, separate origin/local phases, coverage and cutoff PASS")
	fmt.Println("Overview series: year/origin/area groups, explicit unknown area and reconciliation with filtered metrics PASS")
	fmt.Println("REST API smoke: list/detail/summary/source/CSV, principal territory, KPI parity, CSV metadata and source metadata redaction PASS")
	return nil
}

func smokeReadAPI(ctx context.Context, pool *pgxpool.Pool, read queries.Service, filters queries.Filters, fixture seededFixture) error {
	sourceStore := postgres.NewSourceStore(pool)
	amendmentID, err := seedQuerySmokeProvenance(ctx, pool, sourceStore, read, filters, fixture.firstAmendmentID)
	if err != nil {
		return err
	}
	catalogFilters := filters
	catalogFilters.Query, catalogFilters.SourceID = "", ""
	for _, kind := range []queries.TraceCatalogKind{
		queries.TraceCatalogInstruments, queries.TraceCatalogAuthors, queries.TraceCatalogTransfers, queries.TraceCatalogEvents,
	} {
		catalog, catalogErr := read.TraceCatalog(ctx, queries.TraceCatalogRequest{Kind: kind, Filters: catalogFilters, Limit: queries.MaxPageSize})
		if catalogErr != nil || catalog.Kind != kind || len(catalog.Items) == 0 || catalog.AsOf.IsZero() {
			return fmt.Errorf("%s catalog query returned no scoped rows: items=%d err=%v", kind, len(catalog.Items), catalogErr)
		}
	}
	instrumentFilter := catalogFilters
	instrumentFilter.Query = "R020-INSTRUMENT-1"
	filteredInstruments, err := read.TraceCatalog(ctx, queries.TraceCatalogRequest{Kind: queries.TraceCatalogInstruments, Filters: instrumentFilter})
	if err != nil || len(filteredInstruments.Items) == 0 || filteredInstruments.Items[0].Label != "R020-INSTRUMENT-1" {
		return fmt.Errorf("instrument catalog did not apply resource search: items=%#v err=%v", filteredInstruments.Items, err)
	}
	noInstrumentMatch := instrumentFilter
	noInstrumentMatch.Query = "R020-INSTRUMENT-NOT-FOUND"
	filteredInstruments, err = read.TraceCatalog(ctx, queries.TraceCatalogRequest{Kind: queries.TraceCatalogInstruments, Filters: noInstrumentMatch})
	if err != nil || len(filteredInstruments.Items) != 0 {
		return fmt.Errorf("instrument catalog ignored its resource search: items=%#v err=%v", filteredInstruments.Items, err)
	}
	scopedTrace, err := read.Trace(ctx, amendmentID, filters.Municipality)
	if err != nil {
		return fmt.Errorf("canonical amendment trace query failed: %w", err)
	}
	if len(scopedTrace.Instruments) != 1 || len(scopedTrace.Instruments[0].Funding) != 2 ||
		len(scopedTrace.Transfers) != 1 || len(scopedTrace.Events) != 5 || len(scopedTrace.Documents) != 3 {
		return fmt.Errorf("municipality-scoped trace exposed records outside its authorized territory: %#v", scopedTrace)
	}
	if scopedTrace.Instruments[0].TotalAmount != nil || scopedTrace.Instruments[0].PlannedTransfer != nil ||
		scopedTrace.Instruments[0].DocumentedCounterpart != nil || len(scopedTrace.Instruments[0].Accountability) != 0 {
		return fmt.Errorf("municipality-scoped trace exposed totals or accountability for a shared instrument: %#v", scopedTrace.Instruments[0])
	}
	for _, funding := range scopedTrace.Instruments[0].Funding {
		if funding.MunicipalityIBGE == nil || *funding.MunicipalityIBGE != filters.Municipality {
			return fmt.Errorf("trace exposed funding outside authorized municipality %s: %#v", filters.Municipality, funding)
		}
	}
	for _, event := range scopedTrace.Events {
		if event.Amount == "900.00" || event.Amount == "902.00" {
			return fmt.Errorf("trace exposed out-of-scope or unclassified financial event %s", event.Amount)
		}
	}
	outsideObservationID, err := seedCrossMunicipalityObservation(ctx, sourceStore, filters.Municipality)
	if err != nil {
		return err
	}
	var inScopeEventID string
	for _, event := range scopedTrace.Events {
		if event.TransferID != nil {
			inScopeEventID = event.ID
			break
		}
	}
	if inScopeEventID == "" {
		return errors.New("query smoke did not find an in-scope event for provenance scoping regression")
	}
	write := application.NewService(postgres.NewAmendmentStore(pool))
	document, err := write.SaveDocument(ctx, amendmentDomain.Document{
		OriginNamespace: "r026-smoke:document", OfficialID: stringPointer("R026-OUTSIDE-SOURCE-DOC"),
		Title: "Documento com origem fora do município de teste", Type: "receipt", Visibility: "public",
		SourceObservationID: &outsideObservationID,
	})
	if err != nil {
		return fmt.Errorf("save cross-municipality source document: %w", err)
	}
	if _, err := write.SaveDocumentLink(ctx, amendmentDomain.DocumentLink{
		EntityType: "financial_event", EntityID: inScopeEventID, DocumentID: document.ID, Role: "receipt",
	}); err != nil {
		return fmt.Errorf("link cross-municipality source document: %w", err)
	}
	scopedTrace, err = read.Trace(ctx, amendmentID, filters.Municipality)
	if err != nil {
		return fmt.Errorf("re-read trace after provenance scoping regression: %w", err)
	}
	if len(scopedTrace.Documents) != 4 {
		return fmt.Errorf("trace omitted the in-scope event document or included out-of-scope data: documents=%d", len(scopedTrace.Documents))
	}
	visibleObservation := func(id *string) bool { return id != nil && *id == outsideObservationID }
	for _, author := range scopedTrace.Authors {
		if visibleObservation(author.SourceObservationID) {
			return errors.New("municipality-scoped trace exposed a cross-municipality author provenance ID")
		}
	}
	for _, instrument := range scopedTrace.Instruments {
		if visibleObservation(instrument.SourceObservationID) {
			return errors.New("municipality-scoped trace exposed a cross-municipality instrument provenance ID")
		}
		for _, funding := range instrument.Funding {
			if visibleObservation(funding.SourceObservationID) {
				return errors.New("municipality-scoped trace exposed a cross-municipality funding provenance ID")
			}
		}
	}
	for _, document := range scopedTrace.Documents {
		if visibleObservation(document.LinkSourceID) || visibleObservation(document.DocumentSourceID) {
			return errors.New("municipality-scoped trace exposed a cross-municipality document provenance ID")
		}
	}
	for _, revision := range scopedTrace.History {
		if visibleObservation(revision.SourceObservationID) {
			return errors.New("municipality-scoped trace exposed a cross-municipality revision provenance ID")
		}
	}
	for _, source := range scopedTrace.Sources {
		if source.ObservationID == outsideObservationID {
			return errors.New("municipality-scoped trace exposed source metadata from another municipality")
		}
	}
	sourceFilter := filters
	sourceFilter.SourceID = "R021-SYNTHETIC"
	bySource, err := read.Search(ctx, queries.Request{Filters: sourceFilter})
	if err != nil || bySource.Total != 1 || len(bySource.Items) != 1 || bySource.Items[0].ID != amendmentID {
		return fmt.Errorf("source filter did not select the amendment with matching provenance: total=%d items=%d err=%v", bySource.Total, len(bySource.Items), err)
	}
	sourceFilter.SourceID = "R021-UNKNOWN"
	withoutSource, err := read.Search(ctx, queries.Request{Filters: sourceFilter})
	if err != nil || withoutSource.Total != 0 {
		return fmt.Errorf("source filter did not exclude amendments without matching provenance: total=%d err=%v", withoutSource.Total, err)
	}
	sourceService := applicationSources.NewService(sourceStore, nil)
	principal := authorization.Principal{
		Subject: "query-smoke", ActorType: authorization.ActorUser, MunicipalityIBGE: filters.Municipality,
		Roles: []authorization.Role{authorization.RolePublicReader}, Scopes: []string{authorization.ScopeFundingRead},
	}
	router := httpapi.NewSecureRouterWithReadAPI(nil, querySmokeVerifier{principal: principal}, nil,
		querySmokeAuditSink{}, sourceService, nil, nil, nil, read, sourceService)
	token := "synthetic-query-smoke-token"
	queryValues := url.Values{
		"origin_sphere": {filters.OriginSphere}, "uf": {filters.UF}, "municipality_ibge": {filters.Municipality},
		"budget_year": {fmt.Sprint(filters.ExerciseFrom)}, "organization": {filters.Organization}, "query": {filters.Query},
		"amendment_type": {filters.AmendmentType}, "status": {filters.Status}, "beneficiary": {filters.Beneficiary},
		"object": {filters.Object}, "updated_since": {filters.UpdatedSince.Format(time.RFC3339Nano)},
		"period_from": {filters.PeriodFrom.Format("2006-01-02")}, "period_to": {filters.PeriodTo.Format("2006-01-02")},
		"limit": {"1"},
	}
	listResponse := performSmokeHTTPRequest(router, http.MethodGet, "/v1/amendments?"+queryValues.Encode(), token)
	if listResponse.Code != http.StatusOK {
		return fmt.Errorf("REST amendment list returned status %d", listResponse.Code)
	}
	var page queries.Result
	if err := json.Unmarshal(listResponse.Body.Bytes(), &page); err != nil || page.Total != 2 || len(page.Items) != 1 ||
		page.Metrics.Authorized.Value == nil || *page.Metrics.Authorized.Value != "1800.00" || page.NextCursor == "" {
		return fmt.Errorf("REST amendment list did not preserve canonical page and KPI: total=%d items=%d metric=%v err=%v", page.Total, len(page.Items), page.Metrics.Authorized.Value, err)
	}

	detailResponse := performSmokeHTTPRequest(router, http.MethodGet, "/v1/amendments/"+page.Items[0].ID, token)
	var detail struct {
		Item    queries.Amendment      `json:"item"`
		Metrics queries.Metrics        `json:"metrics"`
		Trace   queries.AmendmentTrace `json:"trace"`
	}
	if detailResponse.Code != http.StatusOK || json.Unmarshal(detailResponse.Body.Bytes(), &detail) != nil || detail.Item.ID != page.Items[0].ID {
		return fmt.Errorf("REST amendment detail did not match its canonical list item: status=%d body=%s", detailResponse.Code, detailResponse.Body.String())
	}
	if len(detail.Trace.Instruments) == 0 {
		return errors.New("REST amendment detail omitted linked canonical instruments")
	}
	for _, allocation := range detail.Item.Allocations {
		if allocation.MunicipalityIBGE == nil || *allocation.MunicipalityIBGE != filters.Municipality {
			return fmt.Errorf("REST amendment detail returned allocation outside principal territory: %#v", allocation)
		}
	}
	traceResponse := performSmokeHTTPRequest(router, http.MethodGet, "/v1/amendments/"+amendmentID, token)
	var traced struct {
		Trace queries.AmendmentTrace `json:"trace"`
	}
	if traceResponse.Code != http.StatusOK || json.Unmarshal(traceResponse.Body.Bytes(), &traced) != nil ||
		len(traced.Trace.Authors) != 2 || len(traced.Trace.Instruments) != 1 || len(traced.Trace.Instruments[0].Funding) != 2 ||
		len(traced.Trace.Transfers) != 1 || len(traced.Trace.Events) != 5 || len(traced.Trace.Documents) != 4 ||
		len(traced.Trace.History) < 1 || len(traced.Trace.Sources) < 1 || traced.Trace.Sources[0].SourceID != "R021-SYNTHETIC" {
		return fmt.Errorf("REST amendment trace did not return instrument, transfer, event, document and source history: status=%d trace=%#v", traceResponse.Code, traced.Trace)
	}
	linkedEventDocument, linkedTransferDocument := false, false
	for _, document := range traced.Trace.Documents {
		linkedEventDocument = linkedEventDocument || document.EntityType == "financial_event"
		linkedTransferDocument = linkedTransferDocument || document.EntityType == "transfer"
	}
	if !linkedEventDocument || !linkedTransferDocument {
		return errors.New("REST amendment trace omitted event or transfer documents")
	}
	for _, funding := range traced.Trace.Instruments[0].Funding {
		if funding.MunicipalityIBGE == nil || *funding.MunicipalityIBGE != filters.Municipality {
			return fmt.Errorf("REST amendment trace returned funding outside principal territory: %#v", funding)
		}
	}
	for _, source := range traced.Trace.Sources {
		if source.ObservationID == outsideObservationID || source.MunicipalityIBGE != filters.Municipality {
			return fmt.Errorf("REST trace exposed source metadata outside principal territory: %#v", source)
		}
	}

	summaryValues := url.Values{}
	for key, values := range queryValues {
		if key != "limit" {
			summaryValues[key] = values
		}
	}
	summaryResponse := performSmokeHTTPRequest(router, http.MethodGet, "/v1/summary?"+summaryValues.Encode(), token)
	var summary struct {
		Total   int64           `json:"total"`
		Metrics queries.Metrics `json:"metrics"`
	}
	if summaryResponse.Code != http.StatusOK || json.Unmarshal(summaryResponse.Body.Bytes(), &summary) != nil ||
		summary.Total != page.Total || summary.Metrics.Authorized.Value == nil || *summary.Metrics.Authorized.Value != *page.Metrics.Authorized.Value {
		return fmt.Errorf("REST summary KPI did not match canonical page: status=%d total=%d metric=%v", summaryResponse.Code, summary.Total, summary.Metrics.Authorized.Value)
	}
	seriesResponse := performSmokeHTTPRequest(router, http.MethodGet, "/v1/summary/series?"+summaryValues.Encode(), token)
	var series queries.SeriesResult
	if seriesResponse.Code != http.StatusOK || json.Unmarshal(seriesResponse.Body.Bytes(), &series) != nil || len(series.Items) != 3 {
		return fmt.Errorf("REST summary series returned status=%d groups=%d", seriesResponse.Code, len(series.Items))
	}
	for _, item := range series.Items {
		if item.Authorized.Value == nil || *item.Authorized.Value != *summary.Metrics.Authorized.Value || item.AmendmentCount != summary.Total {
			return fmt.Errorf("REST %s series did not reconcile with the canonical summary: %#v", item.Dimension, item)
		}
		if item.Dimension == "area" && (item.Key != "unknown" || item.Label != "Área não classificada") {
			return fmt.Errorf("REST summary series inferred an unknown functional area: %#v", item)
		}
	}
	sourceValues := url.Values{}
	for key, values := range queryValues {
		sourceValues[key] = values
	}
	sourceValues.Set("source_id", "R021-SYNTHETIC")
	sourceResponse := performSmokeHTTPRequest(router, http.MethodGet, "/v1/amendments?"+sourceValues.Encode(), token)
	var sourceResult queries.Result
	if sourceResponse.Code != http.StatusOK || json.Unmarshal(sourceResponse.Body.Bytes(), &sourceResult) != nil ||
		sourceResult.Total != 1 || len(sourceResult.Items) != 1 || sourceResult.Items[0].ID != amendmentID {
		return fmt.Errorf("REST source filter did not return the provenance-matched amendment: status=%d total=%d", sourceResponse.Code, sourceResult.Total)
	}

	csvResponse := performSmokeHTTPRequest(router, http.MethodGet, "/v1/amendments/export.csv?"+queryValues.Encode(), token)
	if csvResponse.Code != http.StatusOK || !strings.HasPrefix(csvResponse.Body.String(), "\uFEFF# recursus_metadata,") || csvResponse.Header().Get("X-Next-Cursor") == "" {
		return fmt.Errorf("REST CSV export status or pagination mismatch: status=%d", csvResponse.Code)
	}
	csvReader := csv.NewReader(strings.NewReader(strings.TrimPrefix(csvResponse.Body.String(), "\uFEFF")))
	csvReader.FieldsPerRecord = -1
	csvRows, err := csvReader.ReadAll()
	if err != nil || len(csvRows) != 3 || len(csvRows[0]) != 2 || len(csvRows[1]) == 0 || len(csvRows[2]) == 0 ||
		csvRows[0][0] != "# recursus_metadata" || csvRows[1][0] != "id" || csvRows[2][0] != page.Items[0].ID {
		return fmt.Errorf("REST CSV rows did not match the requested canonical page: rows=%#v err=%v", csvRows, err)
	}
	var csvMetadata struct {
		SchemaVersion string           `json:"schema_version"`
		AsOf          time.Time        `json:"as_of"`
		Currency      string           `json:"currency"`
		Filters       queries.Filters  `json:"filters"`
		Coverage      queries.Coverage `json:"coverage"`
	}
	if err := json.Unmarshal([]byte(csvRows[0][1]), &csvMetadata); err != nil || csvMetadata.SchemaVersion != "1" || csvMetadata.AsOf.IsZero() ||
		csvMetadata.Currency != "BRL" || csvMetadata.Filters.Municipality != filters.Municipality ||
		csvMetadata.Filters.UF != filters.UF || csvMetadata.Filters.Organization != "secretaria de educacao" ||
		csvMetadata.Filters.Query != "sao jose" || csvMetadata.Filters.AmendmentType != "transfer" ||
		csvMetadata.Filters.Status != "authorized" || csvMetadata.Filters.Beneficiary != "sao jose" ||
		csvMetadata.Filters.Object != "escola" || csvMetadata.Filters.UpdatedSince == nil ||
		!csvMetadata.Filters.UpdatedSince.Equal(*filters.UpdatedSince) || !reflect.DeepEqual(csvMetadata.Coverage, page.Coverage) {
		return fmt.Errorf("REST CSV metadata omitted cutoff, BRL, effective filters, or canonical coverage: metadata=%#v err=%v", csvMetadata, err)
	}

	sourcesResponse := performSmokeHTTPRequest(router, http.MethodGet, "/v1/sources?limit=10", token)
	var sources applicationSources.SourcePage
	if sourcesResponse.Code != http.StatusOK || json.Unmarshal(sourcesResponse.Body.Bytes(), &sources) != nil || len(sources.Items) != 1 ||
		sources.Items[0].ID != "R021-SYNTHETIC" || len(sources.Items[0].Metadata) != 0 ||
		sources.Coverage.SourceCount != 1 || strings.Contains(sourcesResponse.Body.String(), "query-smoke-private-marker") {
		return fmt.Errorf("REST source catalog included private metadata or missed the synthetic source: status=%d items=%d", sourcesResponse.Code, len(sources.Items))
	}
	return nil
}

func seedCrossMunicipalityObservation(ctx context.Context, sourceStore postgres.SourceStore, inScopeMunicipality string) (string, error) {
	municipality := "4207305"
	if municipality == inScopeMunicipality {
		municipality = "4207306"
	}
	content := []byte(`{"fixture":"R-026 out-of-scope provenance"}`)
	digest := sha256.Sum256(content)
	digestHex := hex.EncodeToString(digest[:])
	observedAt := time.Now().UTC()
	fields, err := json.Marshal(map[string]string{"municipality_ibge": municipality})
	if err != nil {
		return "", fmt.Errorf("encode out-of-scope synthetic observation: %w", err)
	}
	artifact := domainsources.RawArtifact{
		ID: uuidFor("r026-outside-source-artifact"), SourceID: "R021-SYNTHETIC", DatasetID: "amendments",
		Visibility: domainsources.VisibilityPublic, MunicipalityIBGE: municipality,
		ExternalKey: "r026-outside-source", ContentSHA256: digestHex,
		StorageKey: domainsources.StorageKey(digestHex), ContentType: "application/json", SizeBytes: int64(len(content)),
		SourceURL: "https://example.invalid/r021/outside", Version: 1, FetchedAt: observedAt, Metadata: json.RawMessage(`{}`),
	}
	observation := domainsources.Observation{
		ID: uuidFor("r026-outside-source-observation"), ArtifactID: artifact.ID,
		SourceID: artifact.SourceID, DatasetID: artifact.DatasetID, Visibility: domainsources.VisibilityPublic,
		MunicipalityIBGE: municipality, ExternalKey: artifact.ExternalKey, ObservedAt: observedAt,
		ContentSHA256: digestHex, SchemaVersion: "v1", MappingVersion: "query-smoke-v1", EntityType: "financial_event",
		Metadata: json.RawMessage(`{}`), Coverage: json.RawMessage(`{}`), Fields: fields, Locator: json.RawMessage(`{}`), Version: 1,
	}
	if err := artifact.Validate(); err != nil {
		return "", fmt.Errorf("validate out-of-scope synthetic artifact: %w", err)
	}
	if err := observation.Validate(); err != nil {
		return "", fmt.Errorf("validate out-of-scope synthetic observation: %w", err)
	}
	stored, err := sourceStore.StoreArtifact(ctx, artifact, observation,
		authorization.TenantAccess{PlatformAdmin: true, MunicipalityIBGE: municipality}, audit.Event{
			RequestID: "00000000000000000000000000000024", Transport: "rest", ActorSubject: "query-smoke",
			ActorType: string(authorization.ActorUser), Action: "artifact.ingest", ResourceType: "artifact",
			Outcome: audit.OutcomeAllowed, ReasonCode: "success",
		})
	if err != nil {
		return "", fmt.Errorf("seed out-of-scope synthetic observation: %w", err)
	}
	return stored.Observation.ID, nil
}

func smokeUpdatedSinceIncludesAllocations(ctx context.Context, pool *pgxpool.Pool, read queries.Service, filters queries.Filters) error {
	page, err := read.Search(ctx, queries.Request{Filters: filters, Limit: queries.MaxPageSize})
	if err != nil || len(page.Items) == 0 || len(page.Items[0].Allocations) == 0 {
		return fmt.Errorf("select amendment/allocation for update watermark regression: items=%d err=%v", len(page.Items), err)
	}
	cutoff := time.Now().UTC().Add(-time.Second)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin update watermark regression: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return fmt.Errorf("set update watermark regression role: %w", err)
	}
	for _, item := range page.Items {
		if _, err := tx.Exec(ctx, "UPDATE amendment SET updated_at=$2 WHERE id=$1::uuid", item.ID, cutoff.Add(-time.Minute)); err != nil {
			return fmt.Errorf("age synthetic amendment watermark: %w", err)
		}
		for _, allocation := range item.Allocations {
			if _, err := tx.Exec(ctx, "UPDATE allocation SET updated_at=$2 WHERE id=$1::uuid", allocation.ID, cutoff.Add(-time.Minute)); err != nil {
				return fmt.Errorf("age synthetic allocation watermark: %w", err)
			}
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE allocation SET updated_at=$2 WHERE id=$1::uuid", page.Items[0].Allocations[0].ID, cutoff.Add(time.Second)); err != nil {
		return fmt.Errorf("advance synthetic allocation watermark: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit update watermark regression: %w", err)
	}
	updated := filters
	updated.UpdatedSince = &cutoff
	result, err := read.Search(ctx, queries.Request{Filters: updated})
	if err != nil || result.Total != 1 || len(result.Items) != 1 || result.Items[0].ID != page.Items[0].ID {
		return fmt.Errorf("updated_since missed a recently updated visible allocation: total=%d items=%d err=%v", result.Total, len(result.Items), err)
	}
	return nil
}

func seedQuerySmokeProvenance(ctx context.Context, pool *pgxpool.Pool, sourceStore postgres.SourceStore, read queries.Service, filters queries.Filters, amendmentID string) (string, error) {
	filters.AmendmentID = amendmentID
	page, err := read.Search(ctx, queries.Request{Filters: filters, Limit: 1})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != amendmentID {
		return "", fmt.Errorf("select synthetic amendment for provenance: items=%d err=%v", len(page.Items), err)
	}
	if err := sourceStore.RegisterSource(ctx, domainsources.DataSource{
		ID: "R021-SYNTHETIC", Name: "Synthetic query smoke source", Scope: "reference", DiscoveryStatus: "D",
		OfficialURL: "https://example.invalid/r021", ProposedMethod: "manual",
		Metadata: json.RawMessage(`{"internal_marker":"query-smoke-private-marker"}`),
	}, audit.Event{
		RequestID: "00000000000000000000000000000021", Transport: "rest", ActorSubject: "query-smoke",
		ActorType: string(authorization.ActorUser), Action: "source.register", ResourceType: "source",
		Outcome: audit.OutcomeAllowed, ReasonCode: "success",
	}); err != nil {
		return "", fmt.Errorf("seed synthetic source catalog entry: %w", err)
	}
	if err := sourceStore.RegisterDataset(ctx, domainsources.Dataset{
		DatasetManifest: domainsources.DatasetManifest{
			SourceID: "R021-SYNTHETIC", DatasetID: "amendments", AdapterVersion: "query-smoke-v1",
			SchemaVersion: "v1", AuthRef: "none", Coverage: json.RawMessage(`{}`),
			PaginationType: "manual", Cadence: "manual", Keys: []string{"external_id"},
			SourceTimezone: "UTC", License: "synthetic", Visibility: domainsources.VisibilityPublic,
		},
		Name: "Synthetic query smoke amendments",
	}, audit.Event{
		RequestID: "00000000000000000000000000000022", Transport: "rest", ActorSubject: "query-smoke",
		ActorType: string(authorization.ActorUser), Action: "dataset.register", ResourceType: "dataset",
		Outcome: audit.OutcomeAllowed, ReasonCode: "success",
	}); err != nil {
		return "", fmt.Errorf("seed synthetic source dataset: %w", err)
	}
	content := []byte(`{"fixture":"R-021 query smoke provenance"}`)
	digest := sha256.Sum256(content)
	digestHex := hex.EncodeToString(digest[:])
	observedAt := time.Now().UTC()
	fields, err := json.Marshal(map[string]string{"municipality_ibge": filters.Municipality})
	if err != nil {
		return "", fmt.Errorf("encode synthetic observation: %w", err)
	}
	artifact := domainsources.RawArtifact{
		ID: uuidFor("r021-query-smoke-artifact"), SourceID: "R021-SYNTHETIC", DatasetID: "amendments",
		Visibility: domainsources.VisibilityPublic, MunicipalityIBGE: filters.Municipality,
		ExternalKey: "r021-row", ContentSHA256: digestHex,
		StorageKey: domainsources.StorageKey(digestHex), ContentType: "application/json", SizeBytes: int64(len(content)),
		SourceURL: "https://example.invalid/r021/amendments", Version: 1, FetchedAt: observedAt,
		Metadata: json.RawMessage(`{}`),
	}
	observation := domainsources.Observation{
		ID: uuidFor("r021-query-smoke-observation"), ArtifactID: artifact.ID,
		SourceID: "R021-SYNTHETIC", DatasetID: "amendments",
		Visibility: domainsources.VisibilityPublic, MunicipalityIBGE: filters.Municipality,
		ExternalKey: "r021-row", ObservedAt: observedAt,
		ContentSHA256: digestHex, SchemaVersion: "v1", MappingVersion: "query-smoke-v1", EntityType: "amendment",
		Metadata: json.RawMessage(`{}`), Coverage: json.RawMessage(`{}`), Fields: fields,
		Locator: json.RawMessage(`{}`), Version: 1,
	}
	if err := artifact.Validate(); err != nil {
		return "", fmt.Errorf("validate synthetic source artifact: %w", err)
	}
	if err := observation.Validate(); err != nil {
		return "", fmt.Errorf("validate synthetic source observation: %w", err)
	}
	stored, err := sourceStore.StoreArtifact(ctx, artifact, observation,
		authorization.TenantAccess{PlatformAdmin: true, MunicipalityIBGE: filters.Municipality}, audit.Event{
			RequestID: "00000000000000000000000000000023", Transport: "rest", ActorSubject: "query-smoke",
			ActorType: string(authorization.ActorUser), Action: "artifact.ingest", ResourceType: "artifact",
			Outcome: audit.OutcomeAllowed, ReasonCode: "success",
		})
	if err != nil {
		return "", fmt.Errorf("seed synthetic source observation: %w", err)
	}
	snapshot, err := json.Marshal(map[string]string{"fixture": "R-021 synthetic", "source_id": stored.Observation.SourceID})
	if err != nil {
		return "", fmt.Errorf("encode synthetic canonical revision: %w", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin synthetic canonical revision: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return "", fmt.Errorf("set synthetic canonical revision role: %w", err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO canonical_revision (entity_type,entity_id,version,change_kind,source_observation_id,snapshot)
		SELECT 'amendment',$1::uuid,COALESCE(MAX(version),0)+1,'updated',$2::uuid,$3::jsonb
		FROM canonical_revision WHERE entity_type='amendment' AND entity_id=$1::uuid`,
		amendmentID, stored.Observation.ID, snapshot)
	if err != nil {
		return "", fmt.Errorf("seed synthetic canonical provenance: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit synthetic canonical provenance: %w", err)
	}
	return amendmentID, nil
}

type querySmokeVerifier struct{ principal authorization.Principal }

func (verifier querySmokeVerifier) Verify(context.Context, string) (authorization.Principal, error) {
	return verifier.principal, nil
}

type querySmokeAuditSink struct{}

func (querySmokeAuditSink) Record(context.Context, audit.Event) error { return nil }

func performSmokeHTTPRequest(router http.Handler, method, path, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

type seededFixture struct {
	authorIDs        []string
	firstAmendmentID string
}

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
		GrantorEntityID: &grantor.ID, GranteeEntityID: &beneficiary.ID, TotalAmount: stringPointer("5000.00"),
		PlannedTransfer: stringPointer("4000.00"), DocumentedCounterpart: stringPointer("1000.00"), Status: "active",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save synthetic query instrument: %w", err)
	}
	if _, err := write.SaveAccountability(ctx, amendmentDomain.Accountability{
		ID: uuidFor("r026-shared-instrument-accountability"), InstrumentID: instrument.ID,
		CycleKey: "2025", DueAt: stringPointer("2025-12-31"), Status: "due",
	}); err != nil {
		return seededFixture{}, fmt.Errorf("save shared synthetic instrument accountability: %w", err)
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
	outsideAllocation, err := write.SaveAllocation(ctx, amendmentDomain.Allocation{
		ID: uuidFor("r026-outside-allocation"), AmendmentID: first.amendmentID,
		IdentityNamespace: "r020-smoke:allocation", ExternalKey: "R020-001-outside",
		BeneficiaryEntityID: &beneficiary.ID, MunicipalityIBGE: stringPointer("4207305"),
		TerritoryRole: "beneficiary", ObjectOriginal: stringPointer("Outside authorized municipality"),
		AllocatedAmount: stringPointer("900.00"), Status: "allocated",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save out-of-scope synthetic allocation: %w", err)
	}
	if _, err := write.SaveInstrumentFunding(ctx, amendmentDomain.InstrumentFunding{
		ID: uuidFor("r026-outside-funding"), InstrumentID: instrument.ID, AllocationID: outsideAllocation.ID,
		AttributedAmount: stringPointer("900.00"), Status: "confirmed",
	}); err != nil {
		return seededFixture{}, fmt.Errorf("link out-of-scope synthetic instrument funding: %w", err)
	}
	unclassifiedAllocation, err := write.SaveAllocation(ctx, amendmentDomain.Allocation{
		ID: uuidFor("r026-unclassified-allocation"), AmendmentID: first.amendmentID,
		IdentityNamespace: "r020-smoke:allocation", ExternalKey: "R020-001-unclassified",
		TerritoryRole: "unknown", ObjectOriginal: stringPointer("Unclassified territory"),
		AllocatedAmount: stringPointer("901.00"), Status: "allocated",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save unclassified synthetic allocation: %w", err)
	}
	if _, err := write.SaveInstrumentFunding(ctx, amendmentDomain.InstrumentFunding{
		ID: uuidFor("r026-unclassified-funding"), InstrumentID: instrument.ID, AllocationID: unclassifiedAllocation.ID,
		AttributedAmount: stringPointer("901.00"), Status: "confirmed",
	}); err != nil {
		return seededFixture{}, fmt.Errorf("link unclassified synthetic instrument funding: %w", err)
	}
	outsideEvent := financialDomain.Event{
		ID: uuidFor("r026-outside-event"), Namespace: "r020-smoke:event", ExternalKey: "outside-scope-hidden",
		Stage: financialDomain.StageCommitted, Phase: financialDomain.PhaseOrigin, InstrumentID: &instrument.ID,
		EventDate: timePointer(time.Date(2025, time.May, 16, 0, 0, 0, 0, time.UTC)), Amount: financialDomain.Amount("900.00"),
	}
	if err := finance.SaveEvent(ctx, outsideEvent); err != nil {
		return seededFixture{}, fmt.Errorf("save out-of-scope financial event: %w", err)
	}
	if err := finance.SaveAttribution(ctx, financialDomain.Attribution{
		EventID: outsideEvent.ID, AllocationID: outsideAllocation.ID, Amount: outsideEvent.Amount,
	}); err != nil {
		return seededFixture{}, fmt.Errorf("attribute out-of-scope financial event: %w", err)
	}
	crossScopeTransfer := financialDomain.Transfer{
		ID: uuidFor("r026-cross-scope-transfer"), Namespace: "r020-smoke:transfer", ExternalKey: "cross-scope-transfer",
		InstrumentID: &instrument.ID, Amount: financialDomain.Amount("902.00"),
	}
	if err := finance.SaveTransfer(ctx, crossScopeTransfer); err != nil {
		return seededFixture{}, fmt.Errorf("save cross-scope synthetic transfer: %w", err)
	}
	crossScopeEvent := financialDomain.Event{
		ID: uuidFor("r026-cross-scope-event"), Namespace: "r020-smoke:event", ExternalKey: "cross-scope-hidden",
		Stage: financialDomain.StageCommitted, Phase: financialDomain.PhaseOrigin, TransferID: &crossScopeTransfer.ID,
		InstrumentID: &instrument.ID, Amount: crossScopeTransfer.Amount,
	}
	if err := finance.SaveEvent(ctx, crossScopeEvent); err != nil {
		return seededFixture{}, fmt.Errorf("save cross-scope synthetic event: %w", err)
	}
	for _, allocationID := range []string{first.allocationIDs[0], unclassifiedAllocation.ID} {
		if err := finance.SaveAttribution(ctx, financialDomain.Attribution{
			EventID: crossScopeEvent.ID, AllocationID: allocationID, Amount: financialDomain.Amount("100.00"),
		}); err != nil {
			return seededFixture{}, fmt.Errorf("attribute cross-scope synthetic event: %w", err)
		}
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
	document, err := write.SaveDocument(ctx, amendmentDomain.Document{
		OriginNamespace: "r020-smoke:document", OfficialID: stringPointer("R020-DOC-1"), Title: "Ato de destinação sintético",
		Type: "publication", Visibility: "public",
	})
	if err != nil {
		return seededFixture{}, fmt.Errorf("save synthetic trace document: %w", err)
	}
	if _, err := write.SaveDocumentLink(ctx, amendmentDomain.DocumentLink{EntityType: "amendment", EntityID: first.amendmentID, DocumentID: document.ID, Role: "award"}); err != nil {
		return seededFixture{}, fmt.Errorf("link synthetic trace document: %w", err)
	}
	transferDate := time.Date(2025, time.May, 15, 0, 0, 0, 0, time.UTC)
	transfer := financialDomain.Transfer{
		ID: "83000000-0000-4000-8000-000000000001", Namespace: "r020-smoke:transfer", ExternalKey: "transfer-1",
		InstrumentID: &instrument.ID, SenderEntityID: &grantor.ID, ReceiverEntityID: &beneficiary.ID,
		TransferDate: &transferDate, Amount: financialDomain.Amount("250.00"),
	}
	if err := finance.SaveTransfer(ctx, transfer); err != nil {
		return seededFixture{}, fmt.Errorf("save synthetic trace transfer: %w", err)
	}
	transferEvent := financialDomain.Event{
		ID: uuidFor("r026-in-scope-transfer-event"), Namespace: "r020-smoke:event", ExternalKey: "trace-transfer-event",
		Stage: financialDomain.StageCommitted, Phase: financialDomain.PhaseOrigin, TransferID: &transfer.ID, InstrumentID: &instrument.ID,
		EventDate: &transferDate, Amount: transfer.Amount,
	}
	if err := finance.SaveEvent(ctx, transferEvent); err != nil {
		return seededFixture{}, fmt.Errorf("save synthetic transfer event: %w", err)
	}
	if err := finance.SaveAttribution(ctx, financialDomain.Attribution{
		EventID: transferEvent.ID, AllocationID: first.allocationIDs[0], Amount: transfer.Amount,
	}); err != nil {
		return seededFixture{}, fmt.Errorf("attribute synthetic transfer event: %w", err)
	}
	for _, evidence := range []struct {
		entityType string
		entityID   string
		key        string
		title      string
	}{
		{entityType: "financial_event", entityID: transferEvent.ID, key: "R026-EVENT-1", title: "Comprovante de evento sintético"},
		{entityType: "transfer", entityID: transfer.ID, key: "R026-TRANSFER-1", title: "Comprovante de transferência sintético"},
	} {
		document, err := write.SaveDocument(ctx, amendmentDomain.Document{
			OriginNamespace: "r026-smoke:document", OfficialID: stringPointer(evidence.key), Title: evidence.title,
			Type: "receipt", Visibility: "public",
		})
		if err != nil {
			return seededFixture{}, fmt.Errorf("save synthetic %s evidence: %w", evidence.entityType, err)
		}
		if _, err := write.SaveDocumentLink(ctx, amendmentDomain.DocumentLink{
			EntityType: evidence.entityType, EntityID: evidence.entityID, DocumentID: document.ID, Role: "receipt",
		}); err != nil {
			return seededFixture{}, fmt.Errorf("link synthetic %s evidence: %w", evidence.entityType, err)
		}
	}
	return seededFixture{authorIDs: []string{authorOne.ID, authorTwo.ID}, firstAmendmentID: first.amendmentID}, nil
}

type savedAmendment struct {
	amendmentID   string
	allocationIDs []string
}

func saveAmendment(ctx context.Context, write application.Service, authorOne, authorTwo amendmentDomain.Author, instrument amendmentDomain.Instrument, beneficiaryID, code, object, amount string, allocationAmounts []string) (savedAmendment, error) {
	amendment, err := write.SaveAmendment(ctx, amendmentDomain.Amendment{
		OriginSphere: amendmentDomain.SphereState, OriginJurisdiction: "SC", BudgetYear: 2025,
		CodeNamespace: "r020-smoke:amendment", OfficialCode: &code, Type: stringPointer("transfer"), ObjectOriginal: &object,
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
	result := savedAmendment{amendmentID: amendment.ID, allocationIDs: make([]string, 0, len(allocationAmounts))}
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

func sameAmountMetric(left, right queries.AmountMetric) bool {
	if left.Currency != right.Currency || left.Completeness != right.Completeness ||
		left.KnownRecords != right.KnownRecords || left.EligibleRecords != right.EligibleRecords ||
		left.Attribution != right.Attribution || (left.Value == nil) != (right.Value == nil) {
		return false
	}
	return left.Value == nil || *left.Value == *right.Value
}

func date(year int, month time.Month, day int) *time.Time {
	value := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return &value
}

func stringPointer(value string) *string { return &value }

func timePointer(value time.Time) *time.Time { return &value }

func uuidFor(value string) string {
	sum := sha256.Sum256([]byte(value))
	encoded := hex.EncodeToString(sum[:16])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32]
}
