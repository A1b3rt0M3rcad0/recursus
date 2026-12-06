package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/amendments"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AmendmentStore struct{ pool *pgxpool.Pool }

func NewAmendmentStore(pool *pgxpool.Pool) AmendmentStore { return AmendmentStore{pool: pool} }

type revisionSnapshot func(int64) any

type versionedSave func(context.Context, pgx.Tx) (int64, error)

func (store AmendmentStore) saveVersioned(ctx context.Context, entityType, entityID string, expectedVersion int64, sourceObservationID *string, persist versionedSave, snapshot revisionSnapshot) (int64, error) {
	tx, err := store.begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	version, err := persist(ctx, tx)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, domain.ErrVersionConflict
		}
		return 0, mapCanonicalError(err)
	}
	encoded, err := json.Marshal(snapshot(version))
	if err != nil {
		return 0, err
	}
	change := "created"
	if expectedVersion > 0 {
		change = "updated"
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO canonical_revision (entity_type, entity_id, version, change_kind, source_observation_id, snapshot)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb)`, entityType, entityID, version, change, sourceObservationID, encoded); err != nil {
		return 0, mapCanonicalError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, mapCanonicalError(err)
	}
	return version, nil
}

func (store AmendmentStore) begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func (store AmendmentStore) SavePublicEntity(ctx context.Context, entity domain.PublicEntity) (domain.PublicEntity, error) {
	if err := entity.Validate(); err != nil {
		return domain.PublicEntity{}, err
	}
	version, err := store.saveVersioned(ctx, "public_entity", entity.ID, entity.Version, entity.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			var version int64
			if entity.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO public_entity (id, identity_namespace, external_key, jurisdiction, cnpj, name, municipality_ibge)
				 VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING version`, entity.ID, entity.IdentityNamespace, entity.ExternalKey,
					entity.Jurisdiction, entity.CNPJ, entity.Name, entity.MunicipalityIBGE).Scan(&version)
				return version, err
			}
			err := tx.QueryRow(ctx, `UPDATE public_entity SET identity_namespace=$2, external_key=$3, jurisdiction=$4, cnpj=$5,
			 name=$6, municipality_ibge=$7, version=version+1, updated_at=now() WHERE id=$1 AND version=$8 RETURNING version`,
				entity.ID, entity.IdentityNamespace, entity.ExternalKey, entity.Jurisdiction, entity.CNPJ, entity.Name, entity.MunicipalityIBGE, entity.Version).Scan(&version)
			return version, err
		}, func(version int64) any { entity.Version = version; return entity })
	if err != nil {
		return domain.PublicEntity{}, err
	}
	entity.Version = version
	return entity, nil
}

func (store AmendmentStore) SaveAuthor(ctx context.Context, author domain.Author) (domain.Author, error) {
	if err := author.Validate(); err != nil {
		return domain.Author{}, err
	}
	version, err := store.saveVersioned(ctx, "author", author.ID, author.Version, author.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			var version int64
			if author.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO author (id, identity_namespace, external_key, jurisdiction, kind, name)
				 VALUES ($1,$2,$3,$4,$5,$6) RETURNING version`, author.ID, author.IdentityNamespace, author.ExternalKey, author.Jurisdiction, author.Kind, author.Name).Scan(&version)
				return version, err
			}
			err := tx.QueryRow(ctx, `UPDATE author SET identity_namespace=$2, external_key=$3, jurisdiction=$4, kind=$5,
			 name=$6, version=version+1, updated_at=now() WHERE id=$1 AND version=$7 RETURNING version`,
				author.ID, author.IdentityNamespace, author.ExternalKey, author.Jurisdiction, author.Kind, author.Name, author.Version).Scan(&version)
			return version, err
		}, func(version int64) any { author.Version = version; return author })
	if err != nil {
		return domain.Author{}, err
	}
	author.Version = version
	return author, nil
}

func (store AmendmentStore) SaveAuthorMandate(ctx context.Context, mandate domain.AuthorMandate) (domain.AuthorMandate, error) {
	if err := mandate.Validate(); err != nil {
		return domain.AuthorMandate{}, err
	}
	version, err := store.saveVersioned(ctx, "author_mandate", mandate.ID, mandate.Version, mandate.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			var version int64
			if mandate.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO author_mandate (id,author_id,jurisdiction,start_year,end_year,party_namespace,party_external_key,party_label)
				 VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING version`, mandate.ID, mandate.AuthorID, mandate.Jurisdiction, mandate.StartYear,
					mandate.EndYear, mandate.PartyNamespace, mandate.PartyExternalKey, mandate.PartyLabel).Scan(&version)
				return version, err
			}
			err := tx.QueryRow(ctx, `UPDATE author_mandate SET author_id=$2,jurisdiction=$3,start_year=$4,end_year=$5,party_namespace=$6,
			 party_external_key=$7,party_label=$8,version=version+1,updated_at=now() WHERE id=$1 AND version=$9 RETURNING version`,
				mandate.ID, mandate.AuthorID, mandate.Jurisdiction, mandate.StartYear, mandate.EndYear, mandate.PartyNamespace,
				mandate.PartyExternalKey, mandate.PartyLabel, mandate.Version).Scan(&version)
			return version, err
		}, func(version int64) any { mandate.Version = version; return mandate })
	if err != nil {
		return domain.AuthorMandate{}, err
	}
	mandate.Version = version
	return mandate, nil
}

func (store AmendmentStore) SaveAmendment(ctx context.Context, amendment domain.Amendment) (domain.Amendment, error) {
	if err := amendment.Validate(); err != nil {
		return domain.Amendment{}, err
	}
	version, err := store.saveVersioned(ctx, "amendment", amendment.ID, amendment.Version, amendment.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			var version int64
			if amendment.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO amendment
				 (id,origin_sphere,origin_jurisdiction,budget_year,code_namespace,official_code,provisional_key,amendment_type,loa,object_original,status,authorized_amount,effective_at,published_at,observed_at,completeness)
				 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,COALESCE($15,now()),$16) RETURNING version`,
					amendment.ID, amendment.OriginSphere, amendment.OriginJurisdiction, amendment.BudgetYear, amendment.CodeNamespace,
					amendment.OfficialCode, amendment.ProvisionalKey, amendment.Type, amendment.LOA, amendment.ObjectOriginal, amendment.Status,
					amendment.AuthorizedAmount, amendment.EffectiveAt, amendment.PublishedAt, nullableTime(amendment.ObservedAt), amendment.Completeness).Scan(&version)
				return version, err
			}
			err := tx.QueryRow(ctx, `UPDATE amendment SET origin_sphere=$2,origin_jurisdiction=$3,budget_year=$4,code_namespace=$5,official_code=$6,
			 provisional_key=$7,amendment_type=$8,loa=$9,object_original=$10,status=$11,authorized_amount=$12,effective_at=$13,published_at=$14,
			 observed_at=COALESCE($15,observed_at),completeness=$16,version=version+1,updated_at=now() WHERE id=$1 AND version=$17 RETURNING version`,
				amendment.ID, amendment.OriginSphere, amendment.OriginJurisdiction, amendment.BudgetYear, amendment.CodeNamespace,
				amendment.OfficialCode, amendment.ProvisionalKey, amendment.Type, amendment.LOA, amendment.ObjectOriginal, amendment.Status,
				amendment.AuthorizedAmount, amendment.EffectiveAt, amendment.PublishedAt, nullableTime(amendment.ObservedAt), amendment.Completeness, amendment.Version).Scan(&version)
			return version, err
		}, func(version int64) any { amendment.Version = version; return amendment })
	if err != nil {
		return domain.Amendment{}, err
	}
	amendment.Version = version
	return amendment, nil
}

func nullableTime(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	return &value
}

func (store AmendmentStore) SaveAmendmentAuthor(ctx context.Context, relation domain.AmendmentAuthor) (domain.AmendmentAuthor, error) {
	if err := relation.Validate(); err != nil {
		return domain.AmendmentAuthor{}, err
	}
	version, err := store.saveVersioned(ctx, "amendment_author", relation.ID, relation.Version, relation.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			var version int64
			if relation.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO amendment_author (id,amendment_id,author_id,author_mandate_id,role)
				 VALUES ($1,$2,$3,$4,$5) RETURNING version`, relation.ID, relation.AmendmentID, relation.AuthorID, relation.AuthorMandateID, relation.Role).Scan(&version)
				return version, err
			}
			err := tx.QueryRow(ctx, `UPDATE amendment_author SET amendment_id=$2,author_id=$3,author_mandate_id=$4,role=$5,
			 version=version+1,updated_at=now() WHERE id=$1 AND version=$6 RETURNING version`, relation.ID, relation.AmendmentID,
				relation.AuthorID, relation.AuthorMandateID, relation.Role, relation.Version).Scan(&version)
			return version, err
		}, func(version int64) any { relation.Version = version; return relation })
	if err != nil {
		return domain.AmendmentAuthor{}, err
	}
	relation.Version = version
	return relation, nil
}

func (store AmendmentStore) SaveAllocation(ctx context.Context, allocation domain.Allocation) (domain.Allocation, error) {
	if err := allocation.Validate(); err != nil {
		return domain.Allocation{}, err
	}
	classification := allocation.Classification
	if len(classification) == 0 {
		classification = []byte(`{}`)
	}
	version, err := store.saveVersioned(ctx, "allocation", allocation.ID, allocation.Version, allocation.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			var version int64
			if allocation.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO allocation (id,amendment_id,identity_namespace,external_key,beneficiary_entity_id,municipality_ibge,territory_role,object_original,allocated_amount,classification,status)
				 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11) RETURNING version`, allocation.ID, allocation.AmendmentID,
					allocation.IdentityNamespace, allocation.ExternalKey, allocation.BeneficiaryEntityID, allocation.MunicipalityIBGE,
					allocation.TerritoryRole, allocation.ObjectOriginal, allocation.AllocatedAmount, classification, allocation.Status).Scan(&version)
				return version, err
			}
			err := tx.QueryRow(ctx, `UPDATE allocation SET amendment_id=$2,identity_namespace=$3,external_key=$4,beneficiary_entity_id=$5,municipality_ibge=$6,
			 territory_role=$7,object_original=$8,allocated_amount=$9,classification=$10::jsonb,status=$11,version=version+1,updated_at=now()
			 WHERE id=$1 AND version=$12 RETURNING version`, allocation.ID, allocation.AmendmentID, allocation.IdentityNamespace,
				allocation.ExternalKey, allocation.BeneficiaryEntityID, allocation.MunicipalityIBGE, allocation.TerritoryRole,
				allocation.ObjectOriginal, allocation.AllocatedAmount, classification, allocation.Status, allocation.Version).Scan(&version)
			return version, err
		}, func(version int64) any { allocation.Version = version; return allocation })
	if err != nil {
		return domain.Allocation{}, err
	}
	allocation.Version = version
	return allocation, nil
}

func (store AmendmentStore) SaveInstrument(ctx context.Context, instrument domain.Instrument) (domain.Instrument, error) {
	if err := instrument.Validate(); err != nil {
		return domain.Instrument{}, err
	}
	version, err := store.saveVersioned(ctx, "instrument", instrument.ID, instrument.Version, instrument.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			var version int64
			if instrument.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO instrument (id,namespace,code,kind,grantor_entity_id,grantee_entity_id,proposal_code,object_original,valid_from,valid_until,total_amount,planned_transfer,documented_counterpart,status)
				 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING version`, instrument.ID, instrument.Namespace,
					instrument.Code, instrument.Kind, instrument.GrantorEntityID, instrument.GranteeEntityID, instrument.ProposalCode,
					instrument.ObjectOriginal, instrument.ValidFrom, instrument.ValidUntil, instrument.TotalAmount,
					instrument.PlannedTransfer, instrument.DocumentedCounterpart, instrument.Status).Scan(&version)
				return version, err
			}
			err := tx.QueryRow(ctx, `UPDATE instrument SET namespace=$2,code=$3,kind=$4,grantor_entity_id=$5,grantee_entity_id=$6,proposal_code=$7,
			 object_original=$8,valid_from=$9,valid_until=$10,total_amount=$11,planned_transfer=$12,documented_counterpart=$13,status=$14,
			 version=version+1,updated_at=now() WHERE id=$1 AND version=$15 RETURNING version`, instrument.ID, instrument.Namespace,
				instrument.Code, instrument.Kind, instrument.GrantorEntityID, instrument.GranteeEntityID, instrument.ProposalCode,
				instrument.ObjectOriginal, instrument.ValidFrom, instrument.ValidUntil, instrument.TotalAmount,
				instrument.PlannedTransfer, instrument.DocumentedCounterpart, instrument.Status, instrument.Version).Scan(&version)
			return version, err
		}, func(version int64) any { instrument.Version = version; return instrument })
	if err != nil {
		return domain.Instrument{}, err
	}
	instrument.Version = version
	return instrument, nil
}

func (store AmendmentStore) SaveInstrumentFunding(ctx context.Context, funding domain.InstrumentFunding) (domain.InstrumentFunding, error) {
	if err := funding.Validate(); err != nil {
		return domain.InstrumentFunding{}, err
	}
	version, err := store.saveVersioned(ctx, "instrument_funding", funding.ID, funding.Version, funding.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			var version int64
			if funding.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO instrument_funding (id,instrument_id,allocation_id,attributed_amount,evidence_document_id,status)
				 VALUES ($1,$2,$3,$4,$5,$6) RETURNING version`, funding.ID, funding.InstrumentID, funding.AllocationID,
					funding.AttributedAmount, funding.EvidenceDocumentID, funding.Status).Scan(&version)
				return version, err
			}
			err := tx.QueryRow(ctx, `UPDATE instrument_funding SET instrument_id=$2,allocation_id=$3,attributed_amount=$4,evidence_document_id=$5,
			 status=$6,version=version+1,updated_at=now() WHERE id=$1 AND version=$7 RETURNING version`, funding.ID, funding.InstrumentID,
				funding.AllocationID, funding.AttributedAmount, funding.EvidenceDocumentID, funding.Status, funding.Version).Scan(&version)
			return version, err
		}, func(version int64) any { funding.Version = version; return funding })
	if err != nil {
		return domain.InstrumentFunding{}, err
	}
	funding.Version = version
	return funding, nil
}

func (store AmendmentStore) SaveAccountability(ctx context.Context, accountability domain.Accountability) (domain.Accountability, error) {
	if err := accountability.Validate(); err != nil {
		return domain.Accountability{}, err
	}
	version, err := store.saveVersioned(ctx, "accountability", accountability.ID, accountability.Version, accountability.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			var version int64
			if accountability.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO accountability (id,instrument_id,cycle_key,due_at,submitted_at,status)
				 VALUES ($1,$2,$3,$4,$5,$6) RETURNING version`, accountability.ID, accountability.InstrumentID,
					accountability.CycleKey, accountability.DueAt, accountability.SubmittedAt, accountability.Status).Scan(&version)
				return version, err
			}
			err := tx.QueryRow(ctx, `UPDATE accountability SET instrument_id=$2,cycle_key=$3,due_at=$4,submitted_at=$5,status=$6,
			 version=version+1,updated_at=now() WHERE id=$1 AND version=$7 RETURNING version`, accountability.ID, accountability.InstrumentID,
				accountability.CycleKey, accountability.DueAt, accountability.SubmittedAt, accountability.Status, accountability.Version).Scan(&version)
			return version, err
		}, func(version int64) any { accountability.Version = version; return accountability })
	if err != nil {
		return domain.Accountability{}, err
	}
	accountability.Version = version
	return accountability, nil
}

func (store AmendmentStore) SaveDocument(ctx context.Context, document domain.Document) (domain.Document, error) {
	if err := document.Validate(); err != nil {
		return domain.Document{}, err
	}
	version, err := store.saveVersioned(ctx, "document", document.ID, document.Version, document.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			var version int64
			if document.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO document (id,origin_namespace,official_id,content_sha256,title,document_type,url,edition,page,visibility)
				 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING version`, document.ID, document.OriginNamespace,
					document.OfficialID, document.ContentSHA256, document.Title, document.Type, document.URL,
					document.Edition, document.Page, document.Visibility).Scan(&version)
				return version, err
			}
			err := tx.QueryRow(ctx, `UPDATE document SET origin_namespace=$2,official_id=$3,content_sha256=$4,title=$5,document_type=$6,
			 url=$7,edition=$8,page=$9,visibility=$10,version=version+1,updated_at=now() WHERE id=$1 AND version=$11 RETURNING version`,
				document.ID, document.OriginNamespace, document.OfficialID, document.ContentSHA256, document.Title, document.Type,
				document.URL, document.Edition, document.Page, document.Visibility, document.Version).Scan(&version)
			return version, err
		}, func(version int64) any { document.Version = version; return document })
	if err != nil {
		return domain.Document{}, err
	}
	document.Version = version
	return document, nil
}

func (store AmendmentStore) SaveDocumentLink(ctx context.Context, link domain.DocumentLink) (domain.DocumentLink, error) {
	if err := link.Validate(); err != nil {
		return domain.DocumentLink{}, err
	}
	version, err := store.saveVersioned(ctx, "document_link", link.ID, link.Version, link.SourceObservationID,
		func(ctx context.Context, tx pgx.Tx) (int64, error) {
			exists, err := documentTargetExists(ctx, tx, link.EntityType, link.EntityID)
			if err != nil {
				return 0, err
			}
			if !exists {
				return 0, domain.ErrNotFound
			}
			var version int64
			if link.Version == 0 {
				err := tx.QueryRow(ctx, `INSERT INTO document_link (id,entity_type,entity_id,document_id,role)
				 VALUES ($1,$2,$3,$4,$5) RETURNING version`, link.ID, link.EntityType, link.EntityID, link.DocumentID, link.Role).Scan(&version)
				return version, err
			}
			err = tx.QueryRow(ctx, `UPDATE document_link SET entity_type=$2,entity_id=$3,document_id=$4,role=$5,version=version+1,updated_at=now()
			 WHERE id=$1 AND version=$6 RETURNING version`, link.ID, link.EntityType, link.EntityID, link.DocumentID, link.Role, link.Version).Scan(&version)
			return version, err
		}, func(version int64) any { link.Version = version; return link })
	if err != nil {
		return domain.DocumentLink{}, err
	}
	link.Version = version
	return link, nil
}

func documentTargetExists(ctx context.Context, tx pgx.Tx, entityType, id string) (bool, error) {
	var exists bool
	var query string
	switch entityType {
	case "amendment":
		query = `SELECT EXISTS(SELECT 1 FROM amendment WHERE id=$1)`
	case "allocation":
		query = `SELECT EXISTS(SELECT 1 FROM allocation WHERE id=$1)`
	case "instrument":
		query = `SELECT EXISTS(SELECT 1 FROM instrument WHERE id=$1)`
	case "accountability":
		query = `SELECT EXISTS(SELECT 1 FROM accountability WHERE id=$1)`
	case "transfer":
		query = `SELECT EXISTS(SELECT 1 FROM financial_transfer WHERE id=$1)`
	case "financial_event":
		query = `SELECT EXISTS(SELECT 1 FROM financial_event WHERE id=$1)`
	default:
		return false, domain.ErrInvalid
	}
	err := tx.QueryRow(ctx, query, id).Scan(&exists)
	return exists, err
}

func (store AmendmentStore) GetAmendment(ctx context.Context, id string) (domain.AmendmentRecord, error) {
	tx, err := store.begin(ctx)
	if err != nil {
		return domain.AmendmentRecord{}, err
	}
	defer tx.Rollback(ctx)
	amendment, err := scanAmendment(tx.QueryRow(ctx, `SELECT id::text,origin_sphere,origin_jurisdiction,budget_year,code_namespace,official_code,provisional_key,
	 amendment_type,loa,object_original,status,authorized_amount::text,effective_at,published_at,observed_at,completeness,version,updated_at
	 FROM amendment WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AmendmentRecord{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.AmendmentRecord{}, err
	}
	record := domain.AmendmentRecord{Amendment: amendment, Authors: []domain.AmendmentAuthorRecord{}, Allocations: []domain.Allocation{}, Documents: []domain.Document{}}
	if record.Authors, err = getAmendmentAuthors(ctx, tx, id); err != nil {
		return domain.AmendmentRecord{}, err
	}
	if record.Allocations, err = getAllocations(ctx, tx, id); err != nil {
		return domain.AmendmentRecord{}, err
	}
	for i := range record.Allocations {
		record.Allocations[i].Documents, err = getDocuments(ctx, tx, "allocation", record.Allocations[i].ID)
		if err != nil {
			return domain.AmendmentRecord{}, err
		}
	}
	if record.Documents, err = getDocuments(ctx, tx, "amendment", id); err != nil {
		return domain.AmendmentRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AmendmentRecord{}, err
	}
	return record, nil
}

func scanAmendment(row interface{ Scan(...any) error }) (domain.Amendment, error) {
	var amendment domain.Amendment
	var officialCode, provisionalKey, kind, loa, object, amount *string
	var effective, published *time.Time
	err := row.Scan(&amendment.ID, &amendment.OriginSphere, &amendment.OriginJurisdiction, &amendment.BudgetYear, &amendment.CodeNamespace,
		&officialCode, &provisionalKey, &kind, &loa, &object, &amendment.Status, &amount, &effective, &published,
		&amendment.ObservedAt, &amendment.Completeness, &amendment.Version, &amendment.UpdatedAt)
	if err != nil {
		return domain.Amendment{}, err
	}
	amendment.OfficialCode, amendment.ProvisionalKey, amendment.Type, amendment.LOA, amendment.ObjectOriginal = officialCode, provisionalKey, kind, loa, object
	amendment.AuthorizedAmount, amendment.PublishedAt = amount, published
	if effective != nil {
		date := effective.Format("2006-01-02")
		amendment.EffectiveAt = &date
	}
	return amendment, nil
}

func getAmendmentAuthors(ctx context.Context, tx pgx.Tx, amendmentID string) ([]domain.AmendmentAuthorRecord, error) {
	rows, err := tx.Query(ctx, `SELECT aa.id::text,aa.amendment_id::text,aa.author_id::text,aa.author_mandate_id::text,aa.role,aa.version,aa.updated_at,
	 a.identity_namespace,a.external_key,a.jurisdiction,a.kind,a.name,a.version,a.updated_at,
	 m.id::text,m.jurisdiction,m.start_year,m.end_year,m.party_namespace,m.party_external_key,m.party_label,m.version,m.updated_at
	 FROM amendment_author aa JOIN author a ON a.id=aa.author_id LEFT JOIN author_mandate m ON m.id=aa.author_mandate_id
	 WHERE aa.amendment_id=$1 ORDER BY aa.role,a.name,a.id`, amendmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.AmendmentAuthorRecord{}
	for rows.Next() {
		var record domain.AmendmentAuthorRecord
		var relationMandateID, mandateID, mandateJurisdiction *string
		var mandateStartYear, mandateEndYear *int
		var partyNamespace, partyExternalKey, partyLabel *string
		var mandateVersion *int64
		var mandateUpdatedAt *time.Time
		if err := rows.Scan(&record.Relation.ID, &record.Relation.AmendmentID, &record.Relation.AuthorID, &relationMandateID,
			&record.Relation.Role, &record.Relation.Version, &record.Relation.UpdatedAt,
			&record.Author.IdentityNamespace, &record.Author.ExternalKey, &record.Author.Jurisdiction, &record.Author.Kind,
			&record.Author.Name, &record.Author.Version, &record.Author.UpdatedAt,
			&mandateID, &mandateJurisdiction, &mandateStartYear, &mandateEndYear, &partyNamespace, &partyExternalKey, &partyLabel,
			&mandateVersion, &mandateUpdatedAt); err != nil {
			return nil, err
		}
		record.Author.ID = record.Relation.AuthorID
		record.Relation.AuthorMandateID = relationMandateID
		if mandateID != nil && mandateStartYear != nil && mandateVersion != nil {
			record.Mandate = &domain.AuthorMandate{
				ID: *mandateID, AuthorID: record.Relation.AuthorID, Jurisdiction: dereference(mandateJurisdiction),
				StartYear: *mandateStartYear, EndYear: mandateEndYear, PartyNamespace: partyNamespace,
				PartyExternalKey: partyExternalKey, PartyLabel: partyLabel, Version: *mandateVersion,
			}
			if mandateUpdatedAt != nil {
				record.Mandate.UpdatedAt = *mandateUpdatedAt
			}
		}
		result = append(result, record)
	}
	return result, rows.Err()
}

func dereference(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (store AmendmentStore) GetInstrument(ctx context.Context, id string) (domain.InstrumentRecord, error) {
	tx, err := store.begin(ctx)
	if err != nil {
		return domain.InstrumentRecord{}, err
	}
	defer tx.Rollback(ctx)
	instrument, err := scanInstrument(tx.QueryRow(ctx, `SELECT id::text,namespace,code,kind,grantor_entity_id::text,grantee_entity_id::text,proposal_code,
	 object_original,valid_from,valid_until,total_amount::text,planned_transfer::text,documented_counterpart::text,status,version,updated_at
	 FROM instrument WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.InstrumentRecord{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.InstrumentRecord{}, err
	}
	record := domain.InstrumentRecord{Instrument: instrument, Funding: []domain.InstrumentFunding{}, Accountability: []domain.Accountability{}, Documents: []domain.Document{}}
	if record.Funding, err = getFunding(ctx, tx, id); err != nil {
		return domain.InstrumentRecord{}, err
	}
	if record.Accountability, err = getAccountability(ctx, tx, id); err != nil {
		return domain.InstrumentRecord{}, err
	}
	for i := range record.Accountability {
		record.Accountability[i].Documents, err = getDocuments(ctx, tx, "accountability", record.Accountability[i].ID)
		if err != nil {
			return domain.InstrumentRecord{}, err
		}
	}
	if record.Documents, err = getDocuments(ctx, tx, "instrument", id); err != nil {
		return domain.InstrumentRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.InstrumentRecord{}, err
	}
	return record, nil
}

func scanInstrument(row interface{ Scan(...any) error }) (domain.Instrument, error) {
	var instrument domain.Instrument
	var grantor, grantee, proposal, object, total, planned, counterpart *string
	var validFrom, validUntil *time.Time
	if err := row.Scan(&instrument.ID, &instrument.Namespace, &instrument.Code, &instrument.Kind, &grantor, &grantee, &proposal,
		&object, &validFrom, &validUntil, &total, &planned, &counterpart, &instrument.Status, &instrument.Version, &instrument.UpdatedAt); err != nil {
		return domain.Instrument{}, err
	}
	instrument.GrantorEntityID, instrument.GranteeEntityID, instrument.ProposalCode = grantor, grantee, proposal
	instrument.ObjectOriginal = object
	if validFrom != nil {
		date := validFrom.Format("2006-01-02")
		instrument.ValidFrom = &date
	}
	if validUntil != nil {
		date := validUntil.Format("2006-01-02")
		instrument.ValidUntil = &date
	}
	instrument.TotalAmount, instrument.PlannedTransfer, instrument.DocumentedCounterpart = total, planned, counterpart
	return instrument, nil
}

func getAllocations(ctx context.Context, tx pgx.Tx, amendmentID string) ([]domain.Allocation, error) {
	rows, err := tx.Query(ctx, `SELECT id::text,amendment_id::text,identity_namespace,external_key,beneficiary_entity_id::text,municipality_ibge,territory_role,
	 object_original,allocated_amount::text,classification,status,version,updated_at FROM allocation WHERE amendment_id=$1 ORDER BY id`, amendmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.Allocation{}
	for rows.Next() {
		var value domain.Allocation
		var beneficiary, municipality, object, amount *string
		if err := rows.Scan(&value.ID, &value.AmendmentID, &value.IdentityNamespace, &value.ExternalKey, &beneficiary, &municipality, &value.TerritoryRole,
			&object, &amount, &value.Classification, &value.Status, &value.Version, &value.UpdatedAt); err != nil {
			return nil, err
		}
		value.BeneficiaryEntityID, value.MunicipalityIBGE, value.ObjectOriginal, value.AllocatedAmount = beneficiary, municipality, object, amount
		result = append(result, value)
	}
	return result, rows.Err()
}

func getFunding(ctx context.Context, tx pgx.Tx, instrumentID string) ([]domain.InstrumentFunding, error) {
	rows, err := tx.Query(ctx, `SELECT id::text,instrument_id::text,allocation_id::text,attributed_amount::text,evidence_document_id::text,status,version,updated_at
	 FROM instrument_funding WHERE instrument_id=$1 ORDER BY allocation_id`, instrumentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.InstrumentFunding{}
	for rows.Next() {
		var value domain.InstrumentFunding
		var amount, evidence *string
		if err := rows.Scan(&value.ID, &value.InstrumentID, &value.AllocationID, &amount, &evidence, &value.Status, &value.Version, &value.UpdatedAt); err != nil {
			return nil, err
		}
		value.AttributedAmount, value.EvidenceDocumentID = amount, evidence
		result = append(result, value)
	}
	return result, rows.Err()
}

func getAccountability(ctx context.Context, tx pgx.Tx, instrumentID string) ([]domain.Accountability, error) {
	rows, err := tx.Query(ctx, `SELECT id::text,instrument_id::text,cycle_key,due_at,submitted_at,status,version,updated_at FROM accountability WHERE instrument_id=$1 ORDER BY cycle_key`, instrumentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.Accountability{}
	for rows.Next() {
		var value domain.Accountability
		var due *time.Time
		if err := rows.Scan(&value.ID, &value.InstrumentID, &value.CycleKey, &due, &value.SubmittedAt, &value.Status, &value.Version, &value.UpdatedAt); err != nil {
			return nil, err
		}
		if due != nil {
			date := due.Format("2006-01-02")
			value.DueAt = &date
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func getDocuments(ctx context.Context, tx pgx.Tx, entityType, entityID string) ([]domain.Document, error) {
	rows, err := tx.Query(ctx, `SELECT d.id::text,d.origin_namespace,d.official_id,d.content_sha256,d.title,d.document_type,d.url,d.edition,d.page,d.visibility,d.version,d.updated_at
	 FROM document_link l JOIN document d ON d.id=l.document_id WHERE l.entity_type=$1 AND l.entity_id=$2 ORDER BY l.role,d.id`, entityType, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.Document{}
	for rows.Next() {
		var value domain.Document
		var official, digest, url, edition, page *string
		if err := rows.Scan(&value.ID, &value.OriginNamespace, &official, &digest, &value.Title, &value.Type, &url, &edition, &page, &value.Visibility, &value.Version, &value.UpdatedAt); err != nil {
			return nil, err
		}
		value.OfficialID, value.ContentSHA256, value.URL, value.Edition, value.Page = official, digest, url, edition, page
		result = append(result, value)
	}
	return result, rows.Err()
}

func (store AmendmentStore) History(ctx context.Context, entityType, entityID string) ([]domain.Revision, error) {
	tx, err := store.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,entity_type,entity_id::text,version,change_kind,source_observation_id::text,snapshot,recorded_at
	 FROM canonical_revision WHERE entity_type=$1 AND entity_id=$2 ORDER BY version`, entityType, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.Revision{}
	for rows.Next() {
		var revision domain.Revision
		if err := rows.Scan(&revision.ID, &revision.EntityType, &revision.EntityID, &revision.Version, &revision.ChangeKind, &revision.SourceObservationID, &revision.Snapshot, &revision.RecordedAt); err != nil {
			return nil, err
		}
		result = append(result, revision)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

func mapCanonicalError(err error) error {
	var pgError *pgconn.PgError
	if errors.As(err, &pgError) {
		switch pgError.Code {
		case "23505":
			return domain.ErrConflict
		case "23503", "23514", "22P02", "22001", "22003", "22007":
			return domain.ErrInvalid
		}
	}
	return err
}
