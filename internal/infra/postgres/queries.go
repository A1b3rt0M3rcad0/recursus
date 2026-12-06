package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/queries"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type CanonicalQueryStore struct{ pool *pgxpool.Pool }

func NewCanonicalQueryStore(pool *pgxpool.Pool) CanonicalQueryStore {
	return CanonicalQueryStore{pool: pool}
}

func (store CanonicalQueryStore) Search(ctx context.Context, filters queries.Filters, position *queries.Position, limit int) (queries.Snapshot, error) {
	if store.pool == nil || ctx == nil || limit < 1 || limit > queries.MaxPageSize ||
		(filters.PeriodFrom == nil) != (filters.PeriodTo == nil) ||
		(filters.PeriodFrom != nil && filters.PeriodFrom.After(*filters.PeriodTo)) {
		return queries.Snapshot{}, queries.ErrInvalidRequest
	}
	tx, err := store.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return queries.Snapshot{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return queries.Snapshot{}, err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.municipality_ibge', $1, true)", filters.Municipality); err != nil {
		return queries.Snapshot{}, err
	}

	args := queryFilterArgs(filters)
	pageArgs := append([]any(nil), args[:8]...)
	var afterYear any
	var afterID any
	if position != nil {
		afterYear, afterID = position.BudgetYear, position.ID
	}
	pageArgs = append(pageArgs, afterYear, afterID)
	pageArgs = append(pageArgs, args[10:]...)
	pageArgs = append(pageArgs, limit+1)
	items, hasMore, err := readQueryPage(ctx, tx, pageArgs, limit)
	if err != nil {
		return queries.Snapshot{}, err
	}
	snapshot, err := readQueryMetrics(ctx, tx, args, filters, items, hasMore)
	if err != nil {
		return queries.Snapshot{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return queries.Snapshot{}, err
	}
	return snapshot, nil
}

func (store CanonicalQueryStore) Series(ctx context.Context, filters queries.Filters) (queries.SeriesSnapshot, error) {
	if store.pool == nil || ctx == nil || (filters.PeriodFrom == nil) != (filters.PeriodTo == nil) ||
		(filters.PeriodFrom != nil && filters.PeriodFrom.After(*filters.PeriodTo)) {
		return queries.SeriesSnapshot{}, queries.ErrInvalidRequest
	}
	tx, err := store.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return queries.SeriesSnapshot{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return queries.SeriesSnapshot{}, err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.municipality_ibge', $1, true)", filters.Municipality); err != nil {
		return queries.SeriesSnapshot{}, err
	}

	snapshot := queries.SeriesSnapshot{Rows: []queries.SeriesRow{}}
	if err := tx.QueryRow(ctx, `SELECT transaction_timestamp()`).Scan(&snapshot.AsOf); err != nil {
		return queries.SeriesSnapshot{}, err
	}

	rows, err := tx.Query(ctx, querySeriesSQL, queryFilterArgs(filters)...)
	if err != nil {
		return queries.SeriesSnapshot{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var row queries.SeriesRow
		if err := rows.Scan(&row.Dimension, &row.Key, &row.Label, &row.AmendmentCount,
			&row.AuthorizedSum, &row.AuthorizedKnown, &row.AuthorizedEligible,
			&row.DestinedSum, &row.DestinedKnown, &row.DestinedEligible); err != nil {
			return queries.SeriesSnapshot{}, err
		}
		snapshot.Rows = append(snapshot.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return queries.SeriesSnapshot{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return queries.SeriesSnapshot{}, err
	}
	snapshot.AsOf = snapshot.AsOf.UTC()
	return snapshot, nil
}

func queryFilterArgs(filters queries.Filters) []any {
	var authorID any
	if filters.AuthorID != "" {
		authorID = filters.AuthorID
	}
	var periodFrom, periodTo any
	if filters.PeriodFrom != nil {
		periodFrom = filters.PeriodFrom.Format("2006-01-02")
	}
	if filters.PeriodTo != nil {
		periodTo = filters.PeriodTo.Format("2006-01-02")
	}
	var amendmentID any
	if filters.AmendmentID != "" {
		amendmentID = filters.AmendmentID
	}
	var updatedSince any
	if filters.UpdatedSince != nil {
		updatedSince = filters.UpdatedSince
	}
	return []any{
		filters.OriginSphere, filters.UF, filters.Municipality, filters.ExerciseFrom,
		filters.ExerciseTo, filters.Organization, authorID, filters.Query, periodFrom, periodTo, amendmentID,
		filters.AmendmentType, filters.Status, filters.Beneficiary, filters.Object, filters.SourceID, updatedSince,
	}
}

func readQueryPage(ctx context.Context, tx pgx.Tx, args []any, limit int) ([]queries.Amendment, bool, error) {
	rows, err := tx.Query(ctx, queryPageSQL, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := make([]queries.Amendment, 0, limit)
	hasMore := false
	for rows.Next() {
		var item queries.Amendment
		var officialCode, provisionalKey, amendmentType, objectOriginal, authorizedAmount string
		var authorsJSON, allocationsJSON, sourcesJSON []byte
		var destinedAmount *string
		if err := rows.Scan(&item.ID, &item.OriginSphere, &item.OriginJurisdiction, &item.BudgetYear,
			&officialCode, &provisionalKey, &amendmentType, &objectOriginal, &item.Status,
			&authorizedAmount, &item.Completeness, &authorsJSON, &allocationsJSON, &destinedAmount, &sourcesJSON); err != nil {
			return nil, false, err
		}
		item.OfficialCode = optionalString(officialCode)
		item.ProvisionalKey = optionalString(provisionalKey)
		item.Type = optionalString(amendmentType)
		item.ObjectOriginal = optionalString(objectOriginal)
		item.AuthorizedAmount = optionalString(authorizedAmount)
		item.DestinedAmount = destinedAmount
		item.Sources = []string{}
		if len(authorsJSON) == 0 || json.Unmarshal(authorsJSON, &item.Authors) != nil {
			return nil, false, errors.New("canonical query returned invalid author projection")
		}
		if len(allocationsJSON) == 0 || json.Unmarshal(allocationsJSON, &item.Allocations) != nil {
			return nil, false, errors.New("canonical query returned invalid allocation projection")
		}
		if len(sourcesJSON) == 0 || json.Unmarshal(sourcesJSON, &item.Sources) != nil {
			return nil, false, errors.New("canonical query returned invalid source projection")
		}
		if len(items) == limit {
			hasMore = true
			break
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	return items, hasMore, nil
}

func readQueryMetrics(ctx context.Context, tx pgx.Tx, args []any, filters queries.Filters, items []queries.Amendment, hasMore bool) (queries.Snapshot, error) {
	var result queries.Snapshot
	var authorizedSum, destinedSum, originPaidSum, receivedSum, localPaidSum string
	var authorizedKnown, authorizedEligible int64
	var destinedKnown, destinedEligible int64
	var authorCount int64
	var coverage queries.Coverage
	var originUncertain, receivedUncertain, paidUncertain bool
	var asOf time.Time
	if err := tx.QueryRow(ctx, queryMetricsSQL, args...).Scan(
		&result.Total,
		&authorCount,
		&authorizedKnown, &authorizedEligible, &authorizedSum,
		&destinedKnown, &destinedEligible, &destinedSum,
		&coverage.EligibleAllocations,
		&coverage.OriginPaidComplete, &coverage.OriginPaidPartial, &coverage.OriginPaidUnknown,
		&coverage.ReceivedComplete, &coverage.ReceivedPartial, &coverage.ReceivedUnknown,
		&coverage.PaidComplete, &coverage.PaidPartial, &coverage.PaidUnknown,
		&originPaidSum, &receivedSum, &localPaidSum,
		&originUncertain, &receivedUncertain, &paidUncertain,
		&coverage.SourceNamespaces, &asOf,
	); err != nil {
		return queries.Snapshot{}, err
	}
	if filters.PeriodFrom != nil && filters.PeriodTo != nil {
		periodFrom := filters.PeriodFrom.Format("2006-01-02")
		periodTo := filters.PeriodTo.Format("2006-01-02")
		coverage.PeriodFrom, coverage.PeriodTo = &periodFrom, &periodTo
	} else {
		coverage.OriginPaidComplete, coverage.OriginPaidPartial, coverage.OriginPaidUnknown = 0, 0, coverage.EligibleAllocations
		coverage.ReceivedComplete, coverage.ReceivedPartial, coverage.ReceivedUnknown = 0, 0, coverage.EligibleAllocations
		coverage.PaidComplete, coverage.PaidPartial, coverage.PaidUnknown = 0, 0, coverage.EligibleAllocations
	}
	metrics := queries.Metrics{AmendmentCount: result.Total, AuthorCount: authorCount, AllocationCount: coverage.EligibleAllocations}
	metrics.Authorized = amountMetric(authorizedSum, authorizedKnown, authorizedEligible, "AMENDMENT_AUTHORIZED_AMOUNT_ONCE", false)
	metrics.Destined = amountMetric(destinedSum, destinedKnown, destinedEligible, "UNIQUE_CURRENT_ALLOCATION_AMOUNT_IN_FILTERED_TERRITORY", false)
	metrics.OriginPaid = financialMetric(originPaidSum, coverage.EligibleAllocations, coverage.OriginPaidComplete, coverage.OriginPaidPartial, originUncertain, filters.PeriodFrom != nil, "ATTRIBUTED_ORIGIN_PAID_NET_OF_REVERSALS")
	metrics.LocalReceived = financialMetric(receivedSum, coverage.EligibleAllocations, coverage.ReceivedComplete, coverage.ReceivedPartial, receivedUncertain, filters.PeriodFrom != nil, "ATTRIBUTED_LOCAL_RECEIVED_NET_OF_REVERSALS")
	metrics.LocalPaid = financialMetric(localPaidSum, coverage.EligibleAllocations, coverage.PaidComplete, coverage.PaidPartial, paidUncertain, filters.PeriodFrom != nil, "ATTRIBUTED_LOCAL_PAID_NET_OF_REVERSALS")
	result.Items, result.HasMore, result.AsOf, result.Metrics, result.Coverage = items, hasMore, asOf.UTC(), metrics, coverage
	return result, nil
}

func amountMetric(value string, known, eligible int64, attribution string, forceUnknown bool) queries.AmountMetric {
	metric := queries.AmountMetric{Currency: "BRL", Completeness: "unknown", KnownRecords: known, EligibleRecords: eligible, Attribution: attribution}
	if forceUnknown || eligible == 0 {
		return metric
	}
	if known == eligible {
		metric.Completeness = "complete"
		metric.Value = optionalString(value)
	} else if known > 0 {
		metric.Completeness = "partial"
	}
	return metric
}

func financialMetric(value string, eligible, complete, partial int64, uncertain, hasPeriod bool, attribution string) queries.AmountMetric {
	metric := queries.AmountMetric{Currency: "BRL", Completeness: "unknown", KnownRecords: complete, EligibleRecords: eligible, Attribution: attribution}
	if !hasPeriod || eligible == 0 {
		return metric
	}
	if uncertain {
		metric.Completeness = "partial"
		return metric
	}
	if complete == eligible {
		metric.Completeness = "complete"
		metric.Value = optionalString(value)
	} else if complete+partial > 0 {
		metric.Completeness = "partial"
	}
	return metric
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

const queryBaseCTE = `
WITH scoped_allocations AS MATERIALIZED (
	SELECT al.id, al.amendment_id, al.municipality_ibge,
           COALESCE(al.municipality_ibge, beneficiary.municipality_ibge) AS scope_municipality,
	       municipality.name AS municipality_name, municipality.uf, beneficiary.name AS beneficiary_name,
           al.territory_role, al.object_original, al.allocated_amount, al.status, al.updated_at
    FROM allocation al
    LEFT JOIN public_entity beneficiary ON beneficiary.id=al.beneficiary_entity_id
    LEFT JOIN municipality ON municipality.ibge=COALESCE(al.municipality_ibge,beneficiary.municipality_ibge)
    WHERE ($2='' OR municipality.uf=$2)
      AND ($3='' OR COALESCE(al.municipality_ibge,beneficiary.municipality_ibge)=$3)
), matched AS MATERIALIZED (
    SELECT amendment.*
    FROM amendment
    WHERE ($11::uuid IS NULL OR amendment.id=$11::uuid)
      AND ($1='' OR amendment.origin_sphere=$1)
      AND ($4=0 OR amendment.budget_year >= $4)
      AND ($5=0 OR amendment.budget_year <= $5)
      AND ($2='' OR amendment.origin_jurisdiction=$2 OR EXISTS (
          SELECT 1 FROM scoped_allocations region_allocation
          WHERE region_allocation.amendment_id=amendment.id AND region_allocation.uf=$2
      ))
      AND ($3='' OR EXISTS (
          SELECT 1 FROM scoped_allocations municipal_allocation
          WHERE municipal_allocation.amendment_id=amendment.id AND municipal_allocation.scope_municipality=$3
      ))
      AND ($7::uuid IS NULL OR EXISTS (
          SELECT 1 FROM amendment_author filtered_author
          WHERE filtered_author.amendment_id=amendment.id AND filtered_author.author_id=$7::uuid
      ))
      AND ($6='' OR EXISTS (
          SELECT 1
          FROM scoped_allocations organization_allocation
          JOIN instrument_funding funding ON funding.allocation_id=organization_allocation.id AND funding.status='confirmed'
          JOIN instrument ON instrument.id=funding.instrument_id
          LEFT JOIN public_entity grantor ON grantor.id=instrument.grantor_entity_id
          LEFT JOIN public_entity grantee ON grantee.id=instrument.grantee_entity_id
          LEFT JOIN allocation organization_source ON organization_source.id=organization_allocation.id
          LEFT JOIN public_entity beneficiary ON beneficiary.id=organization_source.beneficiary_entity_id
          WHERE organization_allocation.amendment_id=amendment.id
            AND (strpos(translate(lower(COALESCE(grantor.name,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$6)>0 OR strpos(translate(lower(COALESCE(grantee.name,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$6)>0 OR strpos(translate(lower(COALESCE(beneficiary.name,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$6)>0)
      ))
      AND ($12='' OR translate(lower(COALESCE(amendment.amendment_type,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn')=$12)
      AND ($13='' OR amendment.status=$13)
      AND ($14='' OR EXISTS (
          SELECT 1 FROM scoped_allocations beneficiary_allocation
          JOIN allocation beneficiary_source ON beneficiary_source.id=beneficiary_allocation.id
          JOIN public_entity filtered_beneficiary ON filtered_beneficiary.id=beneficiary_source.beneficiary_entity_id
          WHERE beneficiary_allocation.amendment_id=amendment.id
            AND strpos(translate(lower(COALESCE(filtered_beneficiary.name,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$14)>0
      ))
      AND ($15='' OR strpos(translate(lower(COALESCE(amendment.object_original,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$15)>0 OR EXISTS (
          SELECT 1 FROM scoped_allocations object_allocation
          WHERE object_allocation.amendment_id=amendment.id
            AND strpos(translate(lower(COALESCE(object_allocation.object_original,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$15)>0
      ))
      AND ($16='' OR EXISTS (
          SELECT 1
          FROM canonical_revision source_revision
          JOIN observation source_observation ON source_observation.id=source_revision.source_observation_id
          WHERE source_revision.entity_type='amendment'
            AND source_revision.entity_id=amendment.id
            AND source_observation.source_id=$16
      ))
      AND ($17::timestamptz IS NULL OR amendment.updated_at >= $17::timestamptz OR EXISTS (
          SELECT 1 FROM scoped_allocations updated_allocation
          WHERE updated_allocation.amendment_id=amendment.id AND updated_allocation.updated_at >= $17::timestamptz
      ))
      AND ($8='' OR
          strpos(translate(lower(COALESCE(amendment.official_code,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0 OR
          strpos(translate(lower(COALESCE(amendment.provisional_key,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0 OR
          strpos(translate(lower(COALESCE(amendment.object_original,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0 OR
          strpos(translate(lower(COALESCE(amendment.amendment_type,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0 OR
          strpos(translate(lower(COALESCE(amendment.origin_jurisdiction,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0 OR
          EXISTS (
              SELECT 1 FROM amendment_author search_author
              JOIN author ON author.id=search_author.author_id
              WHERE search_author.amendment_id=amendment.id AND strpos(translate(lower(COALESCE(author.name,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0
          ) OR
          EXISTS (
              SELECT 1 FROM scoped_allocations search_allocation
              LEFT JOIN allocation search_source ON search_source.id=search_allocation.id
              LEFT JOIN public_entity beneficiary ON beneficiary.id=search_source.beneficiary_entity_id
              WHERE search_allocation.amendment_id=amendment.id AND (
                  strpos(translate(lower(COALESCE(search_allocation.object_original,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0 OR
                  strpos(translate(lower(COALESCE(beneficiary.name,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0
              )
          ) OR
          EXISTS (
              SELECT 1 FROM scoped_allocations search_allocation
              JOIN instrument_funding funding ON funding.allocation_id=search_allocation.id
              JOIN instrument ON instrument.id=funding.instrument_id
              LEFT JOIN public_entity grantor ON grantor.id=instrument.grantor_entity_id
              LEFT JOIN public_entity grantee ON grantee.id=instrument.grantee_entity_id
              WHERE search_allocation.amendment_id=amendment.id AND (
                  strpos(translate(lower(COALESCE(instrument.code,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0 OR
                  strpos(translate(lower(COALESCE(instrument.proposal_code,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0 OR
                  strpos(translate(lower(COALESCE(grantor.name,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0 OR
                  strpos(translate(lower(COALESCE(grantee.name,'')), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$8)>0
              )
          )
      )
)`

const queryPageSQL = queryBaseCTE + `,
eligible_allocations AS MATERIALIZED (
    SELECT scoped_allocations.*
    FROM scoped_allocations
    JOIN matched ON matched.id=scoped_allocations.amendment_id
    WHERE scoped_allocations.status IN ('authorized','allocated')
), page AS (
    SELECT matched.*
    FROM matched
    WHERE $9::integer IS NULL OR matched.budget_year < $9::integer OR
          (matched.budget_year=$9::integer AND matched.id < $10::uuid)
    ORDER BY matched.budget_year DESC, matched.id DESC
    LIMIT $18
)
SELECT page.id::text, page.origin_sphere, page.origin_jurisdiction, page.budget_year,
       COALESCE(page.official_code,''), COALESCE(page.provisional_key,''), COALESCE(page.amendment_type,''),
       COALESCE(page.object_original,''), page.status, COALESCE(page.authorized_amount::text,''), page.completeness,
       COALESCE((
           SELECT jsonb_agg(jsonb_build_object('id',author.id::text,'name',author.name,'role',aa.role) ORDER BY aa.role,author.name,author.id)
           FROM amendment_author aa JOIN author ON author.id=aa.author_id WHERE aa.amendment_id=page.id
       ), '[]'::jsonb)::text,
       COALESCE((
           SELECT jsonb_agg(jsonb_build_object(
	               'id',sa.id::text, 'municipality_ibge',sa.scope_municipality,'municipality_name',sa.municipality_name,'beneficiary_name',sa.beneficiary_name,'uf',sa.uf,
               'territory_role',sa.territory_role,'object_original',sa.object_original,'allocated_amount',sa.allocated_amount::text,'status',sa.status
           ) ORDER BY sa.id)
           FROM scoped_allocations sa WHERE sa.amendment_id=page.id
       ), '[]'::jsonb)::text,
       (
           SELECT CASE
               WHEN page.completeness='complete'
                AND count(*) > 0
                AND count(ea.allocated_amount)=count(*)
               THEN sum(ea.allocated_amount)::text
           END
           FROM eligible_allocations ea
           WHERE ea.amendment_id=page.id
	       ) AS destined_amount,
	       COALESCE((
	           SELECT jsonb_agg(DISTINCT source_observation.source_id ORDER BY source_observation.source_id)
	           FROM canonical_revision source_revision
	           JOIN observation source_observation ON source_observation.id=source_revision.source_observation_id
	           WHERE source_revision.entity_type='amendment' AND source_revision.entity_id=page.id
	       ), '[]'::jsonb)::text AS sources
FROM page
ORDER BY page.budget_year DESC, page.id DESC`

const queryMetricsSQL = queryBaseCTE + `,
eligible_allocations AS MATERIALIZED (
    SELECT scoped_allocations.*, matched.completeness AS amendment_completeness
    FROM scoped_allocations
    JOIN matched ON matched.id=scoped_allocations.amendment_id
    WHERE scoped_allocations.status IN ('authorized','allocated')
), coverage_latest AS MATERIALIZED (
    SELECT DISTINCT ON (coverage.allocation_id,coverage.phase,coverage.stage,coverage.namespace)
           coverage.id,coverage.allocation_id,coverage.phase,coverage.stage,coverage.namespace,
           coverage.period_start,coverage.period_end,coverage.completeness
    FROM financial_coverage coverage
    JOIN eligible_allocations ON eligible_allocations.id=coverage.allocation_id
    WHERE coverage.phase IN ('origin','local') AND coverage.stage IN ('paid','received')
      AND coverage.observed_at <= transaction_timestamp()
    ORDER BY coverage.allocation_id,coverage.phase,coverage.stage,coverage.namespace,coverage.observed_at DESC,coverage.id DESC
), coverage_by_allocation AS (
    SELECT eligible_allocations.id,
           count(coverage_latest.id) FILTER (WHERE coverage_latest.phase='origin' AND coverage_latest.stage='paid') AS origin_sources,
           count(coverage_latest.id) FILTER (WHERE coverage_latest.phase='origin' AND coverage_latest.stage='paid' AND coverage_latest.completeness='complete' AND coverage_latest.period_start <= $9::date AND coverage_latest.period_end >= $10::date) AS origin_complete_sources,
           count(coverage_latest.id) FILTER (WHERE coverage_latest.phase='local' AND coverage_latest.stage='received') AS received_sources,
           count(coverage_latest.id) FILTER (WHERE coverage_latest.phase='local' AND coverage_latest.stage='received' AND coverage_latest.completeness='complete' AND coverage_latest.period_start <= $9::date AND coverage_latest.period_end >= $10::date) AS received_complete_sources,
           count(coverage_latest.id) FILTER (WHERE coverage_latest.phase='local' AND coverage_latest.stage='paid') AS paid_sources,
           count(coverage_latest.id) FILTER (WHERE coverage_latest.phase='local' AND coverage_latest.stage='paid' AND coverage_latest.completeness='complete' AND coverage_latest.period_start <= $9::date AND coverage_latest.period_end >= $10::date) AS paid_complete_sources
    FROM eligible_allocations
    LEFT JOIN coverage_latest ON coverage_latest.allocation_id=eligible_allocations.id
    GROUP BY eligible_allocations.id
), coverage_rollup AS (
    SELECT count(*) AS eligible_allocations,
	       count(*) FILTER (WHERE origin_sources>0 AND origin_sources=origin_complete_sources) AS origin_paid_complete,
	       count(*) FILTER (WHERE origin_sources>0 AND origin_sources>origin_complete_sources) AS origin_paid_partial,
	       count(*) FILTER (WHERE origin_sources=0) AS origin_paid_unknown,
           count(*) FILTER (WHERE received_sources>0 AND received_sources=received_complete_sources) AS received_complete,
           count(*) FILTER (WHERE received_sources>0 AND received_sources>received_complete_sources) AS received_partial,
           count(*) FILTER (WHERE received_sources=0) AS received_unknown,
           count(*) FILTER (WHERE paid_sources>0 AND paid_sources=paid_complete_sources) AS paid_complete,
           count(*) FILTER (WHERE paid_sources>0 AND paid_sources>paid_complete_sources) AS paid_partial,
           count(*) FILTER (WHERE paid_sources=0) AS paid_unknown
    FROM coverage_by_allocation
), amendment_totals AS (
    SELECT count(*) AS eligible,
           (SELECT count(DISTINCT aa.author_id)
            FROM amendment_author aa JOIN matched ON matched.id=aa.amendment_id) AS authors,
           count(*) FILTER (WHERE completeness='complete' AND authorized_amount IS NOT NULL) AS known,
           COALESCE(sum(authorized_amount) FILTER (WHERE completeness='complete'),0.00)::text AS amount
    FROM matched
), allocation_totals AS (
    SELECT count(*) AS eligible,
           count(*) FILTER (WHERE amendment_completeness='complete' AND allocated_amount IS NOT NULL) AS known,
           COALESCE(sum(allocated_amount) FILTER (WHERE amendment_completeness='complete'),0.00)::text AS amount
    FROM eligible_allocations
), event_totals AS (
    SELECT COALESCE(sum(CASE WHEN event.reverses_id IS NULL THEN attribution.amount ELSE -attribution.amount END)
               FILTER (WHERE COALESCE(original.stage,event.stage)='paid' AND COALESCE(original.phase,event.phase)='origin'),0.00)::text AS origin_paid,
           COALESCE(sum(CASE WHEN event.reverses_id IS NULL THEN attribution.amount ELSE -attribution.amount END)
               FILTER (WHERE COALESCE(original.stage,event.stage)='received' AND COALESCE(original.phase,event.phase)='local'),0.00)::text AS local_received,
           COALESCE(sum(CASE WHEN event.reverses_id IS NULL THEN attribution.amount ELSE -attribution.amount END)
               FILTER (WHERE COALESCE(original.stage,event.stage)='paid' AND COALESCE(original.phase,event.phase)='local'),0.00)::text AS local_paid
    FROM financial_attribution attribution
    JOIN financial_event event ON event.id=attribution.event_id
    LEFT JOIN financial_event original ON original.id=event.reverses_id
    JOIN eligible_allocations ON eligible_allocations.id=attribution.allocation_id
    WHERE ($9::date IS NULL OR event.event_date BETWEEN $9::date AND $10::date)
), eligible_instruments AS MATERIALIZED (
    SELECT DISTINCT funding.instrument_id
    FROM instrument_funding funding JOIN eligible_allocations ON eligible_allocations.id=funding.allocation_id
    WHERE funding.status='confirmed'
), uncertain_events AS (
    SELECT
       EXISTS (
           SELECT 1 FROM financial_event event
           LEFT JOIN financial_event original ON original.id=event.reverses_id
           WHERE COALESCE(original.phase,event.phase)='origin' AND COALESCE(original.stage,event.stage) IN ('paid','unknown')
             AND (COALESCE(original.instrument_id,event.instrument_id) IN (SELECT instrument_id FROM eligible_instruments)
                  OR EXISTS (SELECT 1 FROM financial_attribution a JOIN eligible_allocations ea ON ea.id=a.allocation_id WHERE a.event_id=event.id))
             AND ($9::date IS NULL OR event.event_date IS NULL OR event.event_date BETWEEN $9::date AND $10::date)
             AND (COALESCE(original.stage,event.stage)='unknown' OR COALESCE(original.instrument_id,event.instrument_id) IS NULL OR
                  event.event_date IS NULL OR event.amount <> COALESCE((SELECT sum(a.amount) FROM financial_attribution a WHERE a.event_id=event.id),0))
       ) AS origin_uncertain,
       EXISTS (
           SELECT 1 FROM financial_event event
           LEFT JOIN financial_event original ON original.id=event.reverses_id
           WHERE COALESCE(original.phase,event.phase)='local' AND COALESCE(original.stage,event.stage) IN ('received','unknown')
             AND (COALESCE(original.instrument_id,event.instrument_id) IN (SELECT instrument_id FROM eligible_instruments)
                  OR EXISTS (SELECT 1 FROM financial_attribution a JOIN eligible_allocations ea ON ea.id=a.allocation_id WHERE a.event_id=event.id))
             AND ($9::date IS NULL OR event.event_date IS NULL OR event.event_date BETWEEN $9::date AND $10::date)
             AND (COALESCE(original.stage,event.stage)='unknown' OR COALESCE(original.instrument_id,event.instrument_id) IS NULL OR
                  event.event_date IS NULL OR event.amount <> COALESCE((SELECT sum(a.amount) FROM financial_attribution a WHERE a.event_id=event.id),0))
       ) AS received_uncertain,
       EXISTS (
           SELECT 1 FROM financial_event event
           LEFT JOIN financial_event original ON original.id=event.reverses_id
           WHERE COALESCE(original.phase,event.phase)='local' AND COALESCE(original.stage,event.stage) IN ('paid','unknown')
             AND (COALESCE(original.instrument_id,event.instrument_id) IN (SELECT instrument_id FROM eligible_instruments)
                  OR EXISTS (SELECT 1 FROM financial_attribution a JOIN eligible_allocations ea ON ea.id=a.allocation_id WHERE a.event_id=event.id))
             AND ($9::date IS NULL OR event.event_date IS NULL OR event.event_date BETWEEN $9::date AND $10::date)
             AND (COALESCE(original.stage,event.stage)='unknown' OR COALESCE(original.instrument_id,event.instrument_id) IS NULL OR
                  event.event_date IS NULL OR event.amount <> COALESCE((SELECT sum(a.amount) FROM financial_attribution a WHERE a.event_id=event.id),0))
       ) AS paid_uncertain
)
SELECT amendment_totals.eligible,amendment_totals.authors,
       amendment_totals.known,amendment_totals.eligible,amendment_totals.amount,
       allocation_totals.known,allocation_totals.eligible,allocation_totals.amount,
       coverage_rollup.eligible_allocations,
	       coverage_rollup.origin_paid_complete,coverage_rollup.origin_paid_partial,coverage_rollup.origin_paid_unknown,
       coverage_rollup.received_complete,coverage_rollup.received_partial,coverage_rollup.received_unknown,
       coverage_rollup.paid_complete,coverage_rollup.paid_partial,coverage_rollup.paid_unknown,
       event_totals.origin_paid,event_totals.local_received,event_totals.local_paid,
       uncertain_events.origin_uncertain,uncertain_events.received_uncertain,uncertain_events.paid_uncertain,
       COALESCE((SELECT array_agg(DISTINCT namespace ORDER BY namespace) FROM coverage_latest),'{}'::text[]) AS source_namespaces,
       transaction_timestamp() AS as_of
FROM amendment_totals CROSS JOIN allocation_totals CROSS JOIN coverage_rollup CROSS JOIN event_totals CROSS JOIN uncertain_events`

const querySeriesSQL = queryBaseCTE + `,
series_period AS MATERIALIZED (
    -- Keep the shared query argument positions typed; event-period filters do not change authorized/destined totals.
    SELECT $9::date AS period_from, $10::date AS period_to
),
grouped_amendments AS MATERIALIZED (
    SELECT 'year'::text AS dimension, budget_year::text AS dimension_key, budget_year::text AS dimension_label,
           id AS amendment_id, completeness, authorized_amount
    FROM matched
    UNION ALL
    SELECT 'origin'::text, origin_sphere, CASE origin_sphere
             WHEN 'federal' THEN 'Federal' WHEN 'state' THEN 'Estadual' ELSE 'Municipal' END,
           id, completeness, authorized_amount
    FROM matched
    UNION ALL
    SELECT 'area'::text, 'unknown'::text, 'Área não classificada'::text,
           id, completeness, authorized_amount
    FROM matched
), amendment_series AS (
    SELECT dimension, dimension_key, dimension_label, count(*) AS amendment_count,
           count(*) FILTER (WHERE completeness='complete' AND authorized_amount IS NOT NULL) AS authorized_known,
           count(*) AS authorized_eligible,
           COALESCE(sum(authorized_amount) FILTER (WHERE completeness='complete' AND authorized_amount IS NOT NULL),0.00)::text AS authorized_sum
    FROM grouped_amendments
    GROUP BY dimension, dimension_key, dimension_label
), destination_series AS (
    SELECT grouped.dimension, grouped.dimension_key,
           count(*) FILTER (WHERE grouped.completeness='complete' AND scoped_allocations.allocated_amount IS NOT NULL) AS destined_known,
           count(*) AS destined_eligible,
           COALESCE(sum(scoped_allocations.allocated_amount) FILTER (WHERE grouped.completeness='complete' AND scoped_allocations.allocated_amount IS NOT NULL),0.00)::text AS destined_sum
    FROM grouped_amendments grouped
    JOIN scoped_allocations ON scoped_allocations.amendment_id=grouped.amendment_id
    WHERE scoped_allocations.status IN ('authorized','allocated')
    GROUP BY grouped.dimension, grouped.dimension_key
)
SELECT amendment_series.dimension, amendment_series.dimension_key, amendment_series.dimension_label,
       amendment_series.amendment_count, amendment_series.authorized_sum,
       amendment_series.authorized_known, amendment_series.authorized_eligible,
       COALESCE(destination_series.destined_sum,'0.00'),
       COALESCE(destination_series.destined_known,0), COALESCE(destination_series.destined_eligible,0)
FROM amendment_series
LEFT JOIN destination_series USING (dimension,dimension_key)
ORDER BY CASE amendment_series.dimension WHEN 'year' THEN 1 WHEN 'origin' THEN 2 ELSE 3 END,
         CASE WHEN amendment_series.dimension='year' THEN amendment_series.dimension_key::integer END DESC,
         amendment_series.dimension_label, amendment_series.dimension_key`

var _ queries.Repository = CanonicalQueryStore{}
var _ queries.SeriesRepository = CanonicalQueryStore{}
