package postgres

import (
	"context"
	"regexp"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/queries"
	"github.com/jackc/pgx/v5"
)

var traceIBGEPattern = regexp.MustCompile(`^[0-9]{7}$`)

// Trace reads canonical links, financial rows, public documents and revision
// metadata from one repeatable-read snapshot. It deliberately returns event
// rows separately instead of summing amounts from different stages.
func (store CanonicalQueryStore) Trace(ctx context.Context, amendmentID, municipality string) (queries.AmendmentTrace, error) {
	if store.pool == nil || ctx == nil || !financialUUIDPattern.MatchString(amendmentID) {
		return queries.AmendmentTrace{}, queries.ErrInvalidRequest
	}
	if municipality != "" && !traceIBGEPattern.MatchString(municipality) {
		return queries.AmendmentTrace{}, queries.ErrInvalidRequest
	}
	tx, err := store.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return queries.AmendmentTrace{}, err
	}
	// Keep provenance reads under the same municipal boundary as canonical rows.
	// Without this transaction-local setting, the observation RLS policy treats
	// an empty municipality as an unrestricted public-source read.
	if _, err := tx.Exec(ctx, "SELECT set_config('app.municipality_ibge', $1, true)", municipality); err != nil {
		return queries.AmendmentTrace{}, err
	}
	trace := queries.AmendmentTrace{
		Authors: []queries.TraceAuthor{}, Instruments: []queries.TraceInstrument{}, Transfers: []queries.TraceTransfer{}, Events: []queries.TraceEvent{},
		Documents: []queries.TraceDocument{}, History: []queries.TraceRevision{}, Sources: []queries.TraceSource{},
	}
	allocationIDs, authorIDs, relationIDs, mandateIDs := []string{}, []string{}, []string{}, []string{}
	rows, err := tx.Query(ctx, `SELECT allocation.id::text
	 FROM allocation
	 LEFT JOIN public_entity beneficiary ON beneficiary.id=allocation.beneficiary_entity_id
	 WHERE allocation.amendment_id=$1
	 AND ($2='' OR COALESCE(allocation.municipality_ibge,beneficiary.municipality_ibge)=$2)
	 ORDER BY allocation.id`, amendmentID, municipality)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		allocationIDs = append(allocationIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT author_id::text,id::text,author_mandate_id::text FROM amendment_author WHERE amendment_id=$1 ORDER BY author_id,role`, amendmentID)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	for rows.Next() {
		var authorID, relationID string
		var mandateID *string
		if err := rows.Scan(&authorID, &relationID, &mandateID); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		authorIDs = append(authorIDs, authorID)
		relationIDs = append(relationIDs, relationID)
		if mandateID != nil {
			mandateIDs = append(mandateIDs, *mandateID)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT a.id::text,a.name,a.kind,aa.role,m.id::text,m.start_year,m.end_year,m.party_label,visible_source.id::text
	 FROM amendment_author aa JOIN author a ON a.id=aa.author_id LEFT JOIN author_mandate m ON m.id=aa.author_mandate_id
	 LEFT JOIN LATERAL (SELECT COALESCE(
	     (SELECT source_observation_id FROM canonical_revision WHERE entity_type='amendment_author' AND entity_id=aa.id ORDER BY version DESC LIMIT 1),
	     (SELECT source_observation_id FROM canonical_revision WHERE entity_type='author' AND entity_id=a.id ORDER BY version DESC LIMIT 1),
	     (SELECT source_observation_id FROM canonical_revision WHERE entity_type='author_mandate' AND entity_id=m.id ORDER BY version DESC LIMIT 1)
	 ) AS observation_id) provenance ON true
	 LEFT JOIN observation visible_source ON visible_source.id=provenance.observation_id
	 WHERE aa.amendment_id=$1 ORDER BY aa.role,a.name,a.id`, amendmentID)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	for rows.Next() {
		var author queries.TraceAuthor
		var mandateID *string
		var startYear, endYear *int
		var party *string
		if err := rows.Scan(&author.ID, &author.Name, &author.Kind, &author.Role, &mandateID, &startYear, &endYear, &party, &author.SourceObservationID); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		if mandateID != nil && startYear != nil {
			author.Mandate = &queries.TraceMandate{ID: *mandateID, StartYear: *startYear, EndYear: endYear, Party: party}
		}
		trace.Authors = append(trace.Authors, author)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()
	instrumentIDs, fundingIDs, accountabilityIDs := []string{}, []string{}, []string{}
	accountabilityInstrumentIDs := []string{}
	rows, err = tx.Query(ctx, `SELECT i.id::text,i.namespace,i.code,i.kind,i.proposal_code,i.object_original,i.valid_from,i.valid_until,
	 i.total_amount::text,i.planned_transfer::text,i.documented_counterpart::text,i.status,grantor.name,grantee.name,
	 f.id::text,f.allocation_id::text,f.attributed_amount::text,a.allocated_amount::text,COALESCE(a.municipality_ibge,beneficiary.municipality_ibge),f.status,f.evidence_document_id::text,
	 instrument_source.id::text,funding_source.id::text,
	 ($2::text<>'' AND EXISTS (
	     SELECT 1 FROM instrument_funding outside_funding
	     JOIN allocation outside_allocation ON outside_allocation.id=outside_funding.allocation_id
	     LEFT JOIN public_entity outside_beneficiary ON outside_beneficiary.id=outside_allocation.beneficiary_entity_id
	     WHERE outside_funding.instrument_id=i.id
	       AND COALESCE(outside_allocation.municipality_ibge,outside_beneficiary.municipality_ibge) IS DISTINCT FROM $2::text
	 ))
	 FROM instrument i JOIN instrument_funding f ON f.instrument_id=i.id JOIN allocation a ON a.id=f.allocation_id
	 LEFT JOIN public_entity grantor ON grantor.id=i.grantor_entity_id LEFT JOIN public_entity grantee ON grantee.id=i.grantee_entity_id
	 LEFT JOIN public_entity beneficiary ON beneficiary.id=a.beneficiary_entity_id
	 LEFT JOIN LATERAL (SELECT source_observation_id AS observation_id FROM canonical_revision WHERE entity_type='instrument' AND entity_id=i.id ORDER BY version DESC LIMIT 1) instrument_provenance ON true
	 LEFT JOIN LATERAL (SELECT source_observation_id AS observation_id FROM canonical_revision WHERE entity_type='instrument_funding' AND entity_id=f.id ORDER BY version DESC LIMIT 1) funding_provenance ON true
	 LEFT JOIN observation instrument_source ON instrument_source.id=instrument_provenance.observation_id
	 LEFT JOIN observation funding_source ON funding_source.id=funding_provenance.observation_id
	 WHERE a.amendment_id=$1
	 AND ($2='' OR COALESCE(a.municipality_ibge,beneficiary.municipality_ibge)=$2)
	 ORDER BY i.id,f.id`, amendmentID, municipality)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	instrumentIndex := map[string]int{}
	for rows.Next() {
		var instrument queries.TraceInstrument
		var funding queries.TraceInstrumentFunding
		var validFrom, validUntil *time.Time
		var hasOutOfScopeFunding bool
		if err := rows.Scan(&instrument.ID, &instrument.Namespace, &instrument.Code, &instrument.Kind, &instrument.ProposalCode, &instrument.ObjectOriginal,
			&validFrom, &validUntil, &instrument.TotalAmount, &instrument.PlannedTransfer, &instrument.DocumentedCounterpart, &instrument.Status,
			&instrument.Grantor, &instrument.Grantee, &funding.ID, &funding.AllocationID, &funding.AttributedAmount, &funding.AllocatedAmount,
			&funding.MunicipalityIBGE, &funding.Status, &funding.EvidenceDocumentID, &instrument.SourceObservationID, &funding.SourceObservationID, &hasOutOfScopeFunding); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		if hasOutOfScopeFunding {
			// Instrument totals and accountability cycles are not apportioned by
			// municipality in the canonical model. Suppress them for a shared
			// instrument while retaining only this scope's funding rows.
			instrument.TotalAmount = nil
			instrument.PlannedTransfer = nil
			instrument.DocumentedCounterpart = nil
		} else {
			accountabilityInstrumentIDs = append(accountabilityInstrumentIDs, instrument.ID)
		}
		if validFrom != nil {
			value := validFrom.Format("2006-01-02")
			instrument.ValidFrom = &value
		}
		if validUntil != nil {
			value := validUntil.Format("2006-01-02")
			instrument.ValidUntil = &value
		}
		index, exists := instrumentIndex[instrument.ID]
		if !exists {
			instrument.Funding = []queries.TraceInstrumentFunding{}
			instrument.Accountability = []queries.TraceAccountability{}
			instrumentIndex[instrument.ID] = len(trace.Instruments)
			trace.Instruments = append(trace.Instruments, instrument)
			index = len(trace.Instruments) - 1
			instrumentIDs = append(instrumentIDs, instrument.ID)
		}
		trace.Instruments[index].Funding = append(trace.Instruments[index].Funding, funding)
		fundingIDs = append(fundingIDs, funding.ID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()
	accountabilityInstrumentIDs = uniqueStrings(accountabilityInstrumentIDs)
	rows, err = tx.Query(ctx, `SELECT accountability.id::text,accountability.instrument_id::text,accountability.cycle_key,accountability.due_at,accountability.submitted_at,accountability.status,source.id::text
	 FROM accountability
	 LEFT JOIN LATERAL (
	     SELECT visible_source.id FROM canonical_revision revision
	     JOIN observation visible_source ON visible_source.id=revision.source_observation_id
	     WHERE revision.entity_type='accountability' AND revision.entity_id=accountability.id
	     ORDER BY revision.version DESC LIMIT 1
	 ) source ON true
	 WHERE accountability.instrument_id::text=ANY($1::text[]) ORDER BY accountability.instrument_id,accountability.cycle_key`, accountabilityInstrumentIDs)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	for rows.Next() {
		var item queries.TraceAccountability
		var dueAt *time.Time
		var owner string
		if err := rows.Scan(&item.ID, &owner, &item.CycleKey, &dueAt, &item.SubmittedAt, &item.Status, &item.SourceObservationID); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		if dueAt != nil {
			date := dueAt.Format("2006-01-02")
			item.DueAt = &date
		}
		if index, ok := instrumentIndex[owner]; ok {
			trace.Instruments[index].Accountability = append(trace.Instruments[index].Accountability, item)
		}
		accountabilityIDs = append(accountabilityIDs, item.ID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()

	rows, err = tx.Query(ctx, `SELECT l.id::text,l.entity_type,l.entity_id::text,l.role,d.id::text,d.origin_namespace,d.official_id,d.content_sha256,
	 d.title,d.document_type,d.url,d.edition,d.page,
	 (SELECT visible_source.id::text FROM canonical_revision r JOIN observation visible_source ON visible_source.id=r.source_observation_id WHERE r.entity_type='document_link' AND r.entity_id=l.id ORDER BY r.version DESC LIMIT 1),
	 (SELECT visible_source.id::text FROM canonical_revision r JOIN observation visible_source ON visible_source.id=r.source_observation_id WHERE r.entity_type='document' AND r.entity_id=d.id ORDER BY r.version DESC LIMIT 1)
	 FROM document_link l JOIN document d ON d.id=l.document_id
	 WHERE (l.entity_type='amendment' AND l.entity_id=$1)
	 OR (l.entity_type='allocation' AND l.entity_id::text=ANY($2::text[]))
	 OR (l.entity_type='instrument' AND l.entity_id::text=ANY($3::text[]))
	 OR (l.entity_type='accountability' AND l.entity_id::text=ANY($4::text[]))
	 ORDER BY l.entity_type,l.entity_id,l.role,d.id`, amendmentID, allocationIDs, instrumentIDs, accountabilityIDs)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	documentIDs, linkIDs := []string{}, []string{}
	for rows.Next() {
		var item queries.TraceDocument
		var linkID string
		if err := rows.Scan(&linkID, &item.EntityType, &item.EntityID, &item.Role, &item.ID, &item.OriginNamespace, &item.OfficialID, &item.ContentSHA256,
			&item.Title, &item.Type, &item.URL, &item.Edition, &item.Page, &item.LinkSourceID, &item.DocumentSourceID); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		linkIDs = append(linkIDs, linkID)
		documentIDs = append(documentIDs, item.ID)
		trace.Documents = append(trace.Documents, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT f.id::text,'instrument_funding',f.id::text,'funding evidence',d.id::text,d.origin_namespace,d.official_id,d.content_sha256,
	 d.title,d.document_type,d.url,d.edition,d.page,NULL::text,
	 (SELECT visible_source.id::text FROM canonical_revision r JOIN observation visible_source ON visible_source.id=r.source_observation_id WHERE r.entity_type='document' AND r.entity_id=d.id ORDER BY r.version DESC LIMIT 1)
	 FROM instrument_funding f JOIN document d ON d.id=f.evidence_document_id WHERE f.id::text=ANY($1::text[]) ORDER BY f.id,d.id`, fundingIDs)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	for rows.Next() {
		var item queries.TraceDocument
		var unusedLinkID string
		if err := rows.Scan(&unusedLinkID, &item.EntityType, &item.EntityID, &item.Role, &item.ID, &item.OriginNamespace, &item.OfficialID, &item.ContentSHA256,
			&item.Title, &item.Type, &item.URL, &item.Edition, &item.Page, &item.LinkSourceID, &item.DocumentSourceID); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		documentIDs = append(documentIDs, item.ID)
		trace.Documents = append(trace.Documents, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()

	transferIDs := []string{}
	rows, err = tx.Query(ctx, `WITH direct AS (
	 SELECT DISTINCT t.id FROM financial_transfer t
	 LEFT JOIN financial_event e ON e.transfer_id=t.id
	 LEFT JOIN financial_attribution a ON a.event_id=e.id
	 WHERE (t.instrument_id::text=ANY($1::text[]) AND NOT EXISTS (
	     SELECT 1 FROM instrument_funding outside_funding
	     JOIN allocation outside_allocation ON outside_allocation.id=outside_funding.allocation_id
	     LEFT JOIN public_entity outside_beneficiary ON outside_beneficiary.id=outside_allocation.beneficiary_entity_id
	     WHERE outside_funding.instrument_id=t.instrument_id AND $3::text<>''
	       AND COALESCE(outside_allocation.municipality_ibge,outside_beneficiary.municipality_ibge) IS DISTINCT FROM $3::text
	 )) OR (a.allocation_id::text=ANY($2::text[]) AND NOT EXISTS (
	     SELECT 1 FROM financial_attribution outside_attribution
	     JOIN allocation outside_allocation ON outside_allocation.id=outside_attribution.allocation_id
	     LEFT JOIN public_entity outside_beneficiary ON outside_beneficiary.id=outside_allocation.beneficiary_entity_id
	     WHERE outside_attribution.event_id=e.id AND $3::text<>''
	       AND COALESCE(outside_allocation.municipality_ibge,outside_beneficiary.municipality_ibge) IS DISTINCT FROM $3::text
	 ))
	), linked AS (
	 SELECT id FROM direct UNION SELECT reverses_id FROM financial_transfer WHERE id IN (SELECT id FROM direct) AND reverses_id IS NOT NULL
	 UNION SELECT id FROM financial_transfer WHERE reverses_id IN (SELECT id FROM direct)
	)
	SELECT t.id::text,t.namespace,t.instrument_id::text,sender.name,receiver.name,t.transfer_date,t.amount::text,t.reverses_id::text,visible_source.id::text
	FROM financial_transfer t LEFT JOIN public_entity sender ON sender.id=t.sender_entity_id LEFT JOIN public_entity receiver ON receiver.id=t.receiver_entity_id
	LEFT JOIN observation visible_source ON visible_source.id=t.source_observation_id
	WHERE t.id::text IN (SELECT id::text FROM linked) ORDER BY t.transfer_date NULLS LAST,t.id`, instrumentIDs, allocationIDs, municipality)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	for rows.Next() {
		var item queries.TraceTransfer
		if err := rows.Scan(&item.ID, &item.Namespace, &item.InstrumentID, &item.Sender, &item.Receiver, &item.TransferDate, &item.Amount, &item.ReversesID, &item.SourceObservationID); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		transferIDs = append(transferIDs, item.ID)
		trace.Transfers = append(trace.Transfers, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()

	rows, err = tx.Query(ctx, `WITH direct AS (
		SELECT DISTINCT e.id FROM financial_event e JOIN financial_attribution a ON a.event_id=e.id
		 WHERE a.allocation_id::text=ANY($1::text[])
		 AND NOT EXISTS (
		     SELECT 1 FROM financial_attribution outside_attribution
		     JOIN allocation outside_allocation ON outside_allocation.id=outside_attribution.allocation_id
		     LEFT JOIN public_entity outside_beneficiary ON outside_beneficiary.id=outside_allocation.beneficiary_entity_id
	     WHERE outside_attribution.event_id=e.id AND $2::text<>''
	       AND COALESCE(outside_allocation.municipality_ibge,outside_beneficiary.municipality_ibge) IS DISTINCT FROM $2::text
		 )
	), linked AS (
	 SELECT id FROM direct UNION SELECT reverses_id FROM financial_event WHERE id IN (SELECT id FROM direct) AND reverses_id IS NOT NULL
	 UNION SELECT id FROM financial_event WHERE reverses_id IN (SELECT id FROM direct)
	)
	SELECT e.id::text,e.stage,e.phase,e.transfer_id::text,e.instrument_id::text,e.event_date,e.amount::text,e.reverses_id::text,
		 event_source.id::text,a.allocation_id::text,a.amount::text,attribution_source.id::text
	FROM financial_event e LEFT JOIN financial_attribution a ON a.event_id=e.id
	LEFT JOIN observation event_source ON event_source.id=e.source_observation_id
	LEFT JOIN observation attribution_source ON attribution_source.id=a.evidence_observation_id
	WHERE e.id::text IN (SELECT id::text FROM linked) ORDER BY e.event_date NULLS LAST,e.id,a.allocation_id`, allocationIDs, municipality)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	eventIndex, eventIDs := map[string]int{}, []string{}
	for rows.Next() {
		var item queries.TraceEvent
		var allocationID, attributionAmount *string
		var evidenceID *string
		if err := rows.Scan(&item.ID, &item.Stage, &item.Phase, &item.TransferID, &item.InstrumentID, &item.EventDate, &item.Amount, &item.ReversesID,
			&item.SourceObservationID, &allocationID, &attributionAmount, &evidenceID); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		index, ok := eventIndex[item.ID]
		if !ok {
			item.Attributions = []queries.TraceAttribution{}
			eventIndex[item.ID] = len(trace.Events)
			trace.Events = append(trace.Events, item)
			eventIDs = append(eventIDs, item.ID)
			index = len(trace.Events) - 1
		}
		if allocationID != nil && attributionAmount != nil {
			trace.Events[index].Attributions = append(trace.Events[index].Attributions, queries.TraceAttribution{AllocationID: *allocationID, Amount: *attributionAmount, EvidenceObservationID: evidenceID})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT l.id::text,l.entity_type,l.entity_id::text,l.role,d.id::text,d.origin_namespace,d.official_id,d.content_sha256,
	 d.title,d.document_type,d.url,d.edition,d.page,
	 (SELECT visible_source.id::text FROM canonical_revision r JOIN observation visible_source ON visible_source.id=r.source_observation_id WHERE r.entity_type='document_link' AND r.entity_id=l.id ORDER BY r.version DESC LIMIT 1),
	 (SELECT visible_source.id::text FROM canonical_revision r JOIN observation visible_source ON visible_source.id=r.source_observation_id WHERE r.entity_type='document' AND r.entity_id=d.id ORDER BY r.version DESC LIMIT 1)
	 FROM document_link l JOIN document d ON d.id=l.document_id
	 WHERE (l.entity_type='transfer' AND l.entity_id::text=ANY($1::text[]))
	 OR (l.entity_type='financial_event' AND l.entity_id::text=ANY($2::text[]))
	 ORDER BY l.entity_type,l.entity_id,l.role,d.id`, transferIDs, eventIDs)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	for rows.Next() {
		var item queries.TraceDocument
		var linkID string
		if err := rows.Scan(&linkID, &item.EntityType, &item.EntityID, &item.Role, &item.ID, &item.OriginNamespace, &item.OfficialID, &item.ContentSHA256,
			&item.Title, &item.Type, &item.URL, &item.Edition, &item.Page, &item.LinkSourceID, &item.DocumentSourceID); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		linkIDs = append(linkIDs, linkID)
		documentIDs = append(documentIDs, item.ID)
		trace.Documents = append(trace.Documents, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()

	allocationIDs = uniqueStrings(allocationIDs)
	authorIDs = uniqueStrings(authorIDs)
	relationIDs = uniqueStrings(relationIDs)
	mandateIDs = uniqueStrings(mandateIDs)
	instrumentIDs = uniqueStrings(instrumentIDs)
	fundingIDs = uniqueStrings(fundingIDs)
	accountabilityIDs = uniqueStrings(accountabilityIDs)
	documentIDs = uniqueStrings(documentIDs)
	linkIDs = uniqueStrings(linkIDs)
	entityTypes, entityIDs := []string{"amendment"}, []string{amendmentID}
	appendEntities := func(entityType string, ids []string) {
		for _, id := range ids {
			entityTypes = append(entityTypes, entityType)
			entityIDs = append(entityIDs, id)
		}
	}
	appendEntities("allocation", allocationIDs)
	appendEntities("author", authorIDs)
	appendEntities("amendment_author", relationIDs)
	appendEntities("author_mandate", mandateIDs)
	appendEntities("instrument", instrumentIDs)
	appendEntities("instrument_funding", fundingIDs)
	appendEntities("accountability", accountabilityIDs)
	appendEntities("document", documentIDs)
	appendEntities("document_link", linkIDs)
	rows, err = tx.Query(ctx, `SELECT r.entity_type,r.entity_id::text,r.version,r.change_kind,visible_source.id::text,r.recorded_at
	 FROM canonical_revision r JOIN unnest($1::text[],$2::text[]) AS wanted(entity_type,entity_id)
	 ON r.entity_type=wanted.entity_type AND r.entity_id::text=wanted.entity_id
	 LEFT JOIN observation visible_source ON visible_source.id=r.source_observation_id
	 ORDER BY r.recorded_at,r.entity_type,r.entity_id,r.version`, entityTypes, entityIDs)
	if err != nil {
		return queries.AmendmentTrace{}, err
	}
	sourceIDs := []string{}
	for rows.Next() {
		var item queries.TraceRevision
		if err := rows.Scan(&item.EntityType, &item.EntityID, &item.Version, &item.ChangeKind, &item.SourceObservationID, &item.RecordedAt); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		if item.SourceObservationID != nil {
			sourceIDs = append(sourceIDs, *item.SourceObservationID)
		}
		trace.History = append(trace.History, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return queries.AmendmentTrace{}, err
	}
	rows.Close()
	for _, document := range trace.Documents {
		if document.LinkSourceID != nil {
			sourceIDs = append(sourceIDs, *document.LinkSourceID)
		}
		if document.DocumentSourceID != nil {
			sourceIDs = append(sourceIDs, *document.DocumentSourceID)
		}
	}
	for _, transfer := range trace.Transfers {
		if transfer.SourceObservationID != nil {
			sourceIDs = append(sourceIDs, *transfer.SourceObservationID)
		}
	}
	for _, event := range trace.Events {
		if event.SourceObservationID != nil {
			sourceIDs = append(sourceIDs, *event.SourceObservationID)
		}
		for _, attribution := range event.Attributions {
			if attribution.EvidenceObservationID != nil {
				sourceIDs = append(sourceIDs, *attribution.EvidenceObservationID)
			}
		}
	}
	sourceIDs = uniqueStrings(sourceIDs)
	if len(sourceIDs) > 0 {
		rows, err = tx.Query(ctx, `SELECT id::text,source_id,dataset_id,entity_type,municipality_ibge,observed_at,content_sha256 FROM observation WHERE id::text=ANY($1::text[]) ORDER BY observed_at,id`, sourceIDs)
		if err != nil {
			return queries.AmendmentTrace{}, err
		}
		for rows.Next() {
			var item queries.TraceSource
			if err := rows.Scan(&item.ObservationID, &item.SourceID, &item.DatasetID, &item.EntityType, &item.MunicipalityIBGE, &item.ObservedAt, &item.ContentSHA256); err != nil {
				rows.Close()
				return queries.AmendmentTrace{}, err
			}
			trace.Sources = append(trace.Sources, item)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return queries.AmendmentTrace{}, err
		}
		rows.Close()
	}
	if err := tx.Commit(ctx); err != nil {
		return queries.AmendmentTrace{}, err
	}
	return trace, nil
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
