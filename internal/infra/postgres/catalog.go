package postgres

import (
	"context"
	"fmt"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/queries"
	"github.com/jackc/pgx/v5"
)

func (store CanonicalQueryStore) TraceCatalog(ctx context.Context, kind queries.TraceCatalogKind, resourceID, status string,
	filters queries.Filters, afterID string, limit int) (queries.TraceCatalogSnapshot, error) {
	if store.pool == nil || ctx == nil || limit < 1 || limit > queries.MaxPageSize ||
		!validCatalogKind(kind) || (resourceID != "" && !financialUUIDPattern.MatchString(resourceID)) ||
		(afterID != "" && !financialUUIDPattern.MatchString(afterID)) {
		return queries.TraceCatalogSnapshot{}, queries.ErrInvalidRequest
	}
	filters.Status = ""
	tx, err := store.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return queries.TraceCatalogSnapshot{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return queries.TraceCatalogSnapshot{}, err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.municipality_ibge', $1, true)", filters.Municipality); err != nil {
		return queries.TraceCatalogSnapshot{}, err
	}
	snapshot := queries.TraceCatalogSnapshot{Items: []queries.TraceCatalogItem{}}
	if err := tx.QueryRow(ctx, "SELECT transaction_timestamp()").Scan(&snapshot.AsOf); err != nil {
		return queries.TraceCatalogSnapshot{}, err
	}
	var resourceIDArg, afterIDArg any
	if resourceID != "" {
		resourceIDArg = resourceID
	}
	if afterID != "" {
		afterIDArg = afterID
	}
	args := append(queryFilterArgs(filters), resourceIDArg, afterIDArg, limit+1, status, filters.Query, filters.SourceID)
	rows, err := tx.Query(ctx, traceCatalogSQL(kind), args...)
	if err != nil {
		return queries.TraceCatalogSnapshot{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var item queries.TraceCatalogItem
		if err := rows.Scan(&item.ID, &item.RelationID, &item.Label, &item.Kind, &item.Namespace, &item.AmendmentID,
			&item.AmendmentCode, &item.BudgetYear, &item.MunicipalityIBGE, &item.Status, &item.Phase, &item.Stage,
			&item.Date, &item.Amount, &item.RelatedID, &item.RelatedLabel, &item.SourceObservationID, &item.SourceID); err != nil {
			return queries.TraceCatalogSnapshot{}, err
		}
		item.CursorID = item.RelationID
		if len(snapshot.Items) == limit {
			snapshot.HasMore = true
			break
		}
		snapshot.Items = append(snapshot.Items, item)
	}
	if err := rows.Err(); err != nil {
		return queries.TraceCatalogSnapshot{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return queries.TraceCatalogSnapshot{}, err
	}
	snapshot.AsOf = snapshot.AsOf.UTC()
	return snapshot, nil
}

func validCatalogKind(kind queries.TraceCatalogKind) bool {
	switch kind {
	case queries.TraceCatalogInstruments, queries.TraceCatalogAuthors, queries.TraceCatalogTransfers, queries.TraceCatalogEvents:
		return true
	default:
		return false
	}
}

func traceCatalogSQL(kind queries.TraceCatalogKind) string {
	var candidates string
	switch kind {
	case queries.TraceCatalogInstruments:
		candidates = `SELECT DISTINCT ON (f.id)
	 i.id::text AS id,f.id::text AS relation_id,i.code AS label,i.kind AS kind,i.namespace AS namespace,a.id::text AS amendment_id,
	 COALESCE(a.official_code,a.provisional_key,'') AS amendment_code,a.budget_year AS budget_year,al.scope_municipality AS municipality_ibge,
	 i.status AS status,''::text AS phase,''::text AS stage,i.valid_until::timestamptz AS date,
	 CASE WHEN $3::text<>'' AND EXISTS (
	     SELECT 1 FROM instrument_funding other_funding
	     JOIN allocation other_allocation ON other_allocation.id=other_funding.allocation_id
	     LEFT JOIN public_entity other_beneficiary ON other_beneficiary.id=other_allocation.beneficiary_entity_id
	     WHERE other_funding.instrument_id=i.id
	       AND COALESCE(other_allocation.municipality_ibge,other_beneficiary.municipality_ibge) IS DISTINCT FROM $3::text
	 ) THEN NULL::text ELSE i.total_amount::text END AS amount,
	 i.id::text AS related_id,concat_ws(' → ',grantor.name,grantee.name) AS related_label,
	 source.id::text AS source_observation_id,source.source_id AS source_id
	FROM matched a
	JOIN scoped_allocations al ON al.amendment_id=a.id
	JOIN instrument_funding f ON f.allocation_id=al.id
	JOIN instrument i ON i.id=f.instrument_id
	LEFT JOIN public_entity grantor ON grantor.id=i.grantor_entity_id
	LEFT JOIN public_entity grantee ON grantee.id=i.grantee_entity_id
	LEFT JOIN LATERAL (SELECT source_observation_id AS observation_id FROM canonical_revision WHERE entity_type='instrument' AND entity_id=i.id ORDER BY version DESC LIMIT 1) provenance ON true
	LEFT JOIN observation source ON source.id=provenance.observation_id
	WHERE ($18::uuid IS NULL OR i.id=$18::uuid)
	  AND ($21::text='' OR i.status=$21::text)
	  AND ($22='' OR strpos(translate(lower(concat_ws(' ',i.code,i.kind,i.proposal_code,i.object_original,grantor.name,grantee.name,a.official_code,a.provisional_key,a.object_original)), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$22)>0)
	  AND ($23='' OR source.source_id=$23)
	  AND ($9::date IS NULL OR i.valid_from IS NULL OR i.valid_from<=$10::date)
	  AND ($10::date IS NULL OR i.valid_until IS NULL OR i.valid_until>=$9::date)
	ORDER BY f.id,a.budget_year DESC,a.id`
	case queries.TraceCatalogAuthors:
		candidates = `SELECT DISTINCT ON (aa.id)
	 author.id::text AS id,aa.id::text AS relation_id,author.name AS label,author.kind AS kind,author.identity_namespace AS namespace,
	 a.id::text AS amendment_id,COALESCE(a.official_code,a.provisional_key,'') AS amendment_code,a.budget_year AS budget_year,
	 scope.scope_municipality AS municipality_ibge,aa.role AS status,''::text AS phase,''::text AS stage,NULL::timestamptz AS date,NULL::text AS amount,
	 mandate.id::text AS related_id,
	 concat_ws(' · ',CASE WHEN mandate.id IS NULL THEN NULL ELSE 'Mandato '||mandate.start_year||'–'||COALESCE(mandate.end_year::text,'atual') END,mandate.party_label) AS related_label,
	 source.id::text AS source_observation_id,source.source_id AS source_id
	FROM matched a
	JOIN amendment_author aa ON aa.amendment_id=a.id
	JOIN author ON author.id=aa.author_id
	LEFT JOIN author_mandate mandate ON mandate.id=aa.author_mandate_id
	LEFT JOIN LATERAL (SELECT min(scope_municipality) AS scope_municipality FROM scoped_allocations WHERE amendment_id=a.id) scope ON true
	LEFT JOIN LATERAL (
	    SELECT COALESCE((SELECT source_observation_id FROM canonical_revision WHERE entity_type='amendment_author' AND entity_id=aa.id ORDER BY version DESC LIMIT 1),
	                    (SELECT source_observation_id FROM canonical_revision WHERE entity_type='author' AND entity_id=author.id ORDER BY version DESC LIMIT 1),
	                    (SELECT source_observation_id FROM canonical_revision WHERE entity_type='author_mandate' AND entity_id=mandate.id ORDER BY version DESC LIMIT 1)) AS observation_id
	) provenance ON true
	LEFT JOIN observation source ON source.id=provenance.observation_id
	WHERE ($18::uuid IS NULL OR author.id=$18::uuid)
	  AND $21::text=''
	  AND ($22='' OR strpos(translate(lower(concat_ws(' ',author.name,author.kind,mandate.party_label,a.official_code,a.provisional_key,a.object_original)), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$22)>0)
	  AND ($23='' OR source.source_id=$23)
	  AND ($9::date IS NULL OR a.effective_at IS NULL OR a.effective_at BETWEEN $9::date AND $10::date)
	ORDER BY aa.id,a.budget_year DESC,a.id`
	case queries.TraceCatalogTransfers:
		candidates = `WITH transfer_links AS (
	    SELECT DISTINCT t.id AS transfer_id,t.id AS relation_id,a.id AS amendment_id,al.scope_municipality
	    FROM matched a JOIN scoped_allocations al ON al.amendment_id=a.id
	    JOIN instrument_funding funding ON funding.allocation_id=al.id
	    JOIN financial_transfer t ON t.instrument_id=funding.instrument_id
	    WHERE NOT EXISTS (
	        SELECT 1 FROM instrument_funding other_funding
	        JOIN allocation other_allocation ON other_allocation.id=other_funding.allocation_id
	        LEFT JOIN public_entity other_beneficiary ON other_beneficiary.id=other_allocation.beneficiary_entity_id
	        WHERE other_funding.instrument_id=t.instrument_id AND $3::text<>''
	          AND COALESCE(other_allocation.municipality_ibge,other_beneficiary.municipality_ibge) IS DISTINCT FROM $3::text
	    )
	    UNION
	    SELECT DISTINCT t.id,t.id,a.id,al.scope_municipality
	    FROM matched a JOIN scoped_allocations al ON al.amendment_id=a.id
	    JOIN financial_attribution attribution ON attribution.allocation_id=al.id
	    JOIN financial_event e ON e.id=attribution.event_id
	    JOIN financial_transfer t ON t.id=e.transfer_id
	    WHERE NOT EXISTS (
	        SELECT 1 FROM financial_attribution other_attribution
	        JOIN allocation other_allocation ON other_allocation.id=other_attribution.allocation_id
	        LEFT JOIN public_entity other_beneficiary ON other_beneficiary.id=other_allocation.beneficiary_entity_id
	        WHERE other_attribution.event_id=e.id AND $3::text<>''
	          AND COALESCE(other_allocation.municipality_ibge,other_beneficiary.municipality_ibge) IS DISTINCT FROM $3::text
	    )
	), chosen AS (
	    SELECT DISTINCT ON (t.id) t.id::text AS id,t.id::text AS relation_id,t.namespace||':'||t.external_key AS label,
	    'transfer'::text AS kind,t.namespace AS namespace,a.id::text AS amendment_id,
	    COALESCE(a.official_code,a.provisional_key,'') AS amendment_code,a.budget_year AS budget_year,link.scope_municipality AS municipality_ibge,
	    'reported'::text AS status,''::text AS phase,''::text AS stage,t.transfer_date::timestamptz AS date,t.amount::text AS amount,
	    t.instrument_id::text AS related_id,concat_ws(' → ',sender.name,receiver.name) AS related_label,
	    source.id::text AS source_observation_id,source.source_id AS source_id
	    FROM transfer_links link JOIN financial_transfer t ON t.id=link.transfer_id
	    JOIN matched a ON a.id=link.amendment_id
	    LEFT JOIN public_entity sender ON sender.id=t.sender_entity_id
	    LEFT JOIN public_entity receiver ON receiver.id=t.receiver_entity_id
	    LEFT JOIN observation source ON source.id=t.source_observation_id
	    WHERE ($18::uuid IS NULL OR t.id=$18::uuid)
	      AND $21::text=''
	      AND ($22='' OR strpos(translate(lower(concat_ws(' ',t.namespace,t.external_key,sender.name,receiver.name,a.official_code,a.provisional_key,a.object_original)), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$22)>0)
	      AND ($23='' OR source.source_id=$23)
	      AND ($9::date IS NULL OR t.transfer_date BETWEEN $9::date AND $10::date)
	    ORDER BY t.id,a.budget_year DESC,a.id
	)
	SELECT * FROM chosen`
	case queries.TraceCatalogEvents:
		candidates = `SELECT DISTINCT ON (e.id)
	 e.id::text AS id,e.id::text AS relation_id,e.external_key AS label,e.stage AS kind,e.namespace AS namespace,
	 a.id::text AS amendment_id,COALESCE(a.official_code,a.provisional_key,'') AS amendment_code,a.budget_year AS budget_year,
	 al.scope_municipality AS municipality_ibge,e.stage AS status,e.phase AS phase,e.stage AS stage,e.event_date::timestamptz AS date,e.amount::text AS amount,
	 COALESCE(e.transfer_id,e.instrument_id)::text AS related_id,concat_ws(' / ',e.phase,e.stage) AS related_label,
	 source.id::text AS source_observation_id,source.source_id AS source_id
	FROM matched a
	JOIN scoped_allocations al ON al.amendment_id=a.id
	JOIN financial_attribution attribution ON attribution.allocation_id=al.id
	JOIN financial_event e ON e.id=attribution.event_id
	LEFT JOIN observation source ON source.id=e.source_observation_id
	WHERE ($18::uuid IS NULL OR e.id=$18::uuid)
	  AND ($21::text='' OR e.stage=$21::text)
	  AND ($22='' OR strpos(translate(lower(concat_ws(' ',e.namespace,e.external_key,e.phase,e.stage,a.official_code,a.provisional_key,a.object_original)), 'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),$22)>0)
	  AND ($23='' OR source.source_id=$23)
	  AND ($9::date IS NULL OR e.event_date BETWEEN $9::date AND $10::date)
	  AND NOT EXISTS (
	      SELECT 1 FROM financial_attribution other_attribution
	      JOIN allocation other_allocation ON other_allocation.id=other_attribution.allocation_id
	      LEFT JOIN public_entity other_beneficiary ON other_beneficiary.id=other_allocation.beneficiary_entity_id
	      WHERE other_attribution.event_id=e.id AND $3::text<>''
	        AND COALESCE(other_allocation.municipality_ibge,other_beneficiary.municipality_ibge) IS DISTINCT FROM $3::text
	  )
	ORDER BY e.id,a.budget_year DESC,a.id`
	default:
		return ""
	}
	return fmt.Sprintf(`%s, candidates AS MATERIALIZED (%s), page AS (
	 SELECT * FROM candidates WHERE ($19::uuid IS NULL OR relation_id::uuid>$19::uuid)
	 ORDER BY relation_id::uuid LIMIT $20
)
SELECT id,relation_id,label,kind,namespace,amendment_id,amendment_code,budget_year,municipality_ibge,status,phase,stage,date,amount,related_id,related_label,source_observation_id,source_id
FROM page ORDER BY relation_id::uuid`, queryBaseCTE, candidates)
}
