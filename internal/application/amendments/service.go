package amendments

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/amendments"
)

type Repository interface {
	SavePublicEntity(context.Context, domain.PublicEntity) (domain.PublicEntity, error)
	SaveAuthor(context.Context, domain.Author) (domain.Author, error)
	SaveAuthorMandate(context.Context, domain.AuthorMandate) (domain.AuthorMandate, error)
	SaveAmendment(context.Context, domain.Amendment) (domain.Amendment, error)
	SaveAmendmentAuthor(context.Context, domain.AmendmentAuthor) (domain.AmendmentAuthor, error)
	SaveAllocation(context.Context, domain.Allocation) (domain.Allocation, error)
	SaveInstrument(context.Context, domain.Instrument) (domain.Instrument, error)
	SaveInstrumentFunding(context.Context, domain.InstrumentFunding) (domain.InstrumentFunding, error)
	SaveAccountability(context.Context, domain.Accountability) (domain.Accountability, error)
	SaveDocument(context.Context, domain.Document) (domain.Document, error)
	SaveDocumentLink(context.Context, domain.DocumentLink) (domain.DocumentLink, error)
	GetAmendment(context.Context, string) (domain.AmendmentRecord, error)
	GetInstrument(context.Context, string) (domain.InstrumentRecord, error)
	History(context.Context, string, string) ([]domain.Revision, error)
}

type Service struct{ repository Repository }

func NewService(repository Repository) Service { return Service{repository: repository} }

func (service Service) SavePublicEntity(ctx context.Context, entity domain.PublicEntity) (domain.PublicEntity, error) {
	if err := prepareID(&entity.ID); err != nil {
		return domain.PublicEntity{}, err
	}
	if service.repository == nil || entity.Validate() != nil {
		return domain.PublicEntity{}, domain.ErrInvalid
	}
	return service.repository.SavePublicEntity(ctx, entity)
}

func (service Service) SaveAuthor(ctx context.Context, author domain.Author) (domain.Author, error) {
	if err := prepareID(&author.ID); err != nil {
		return domain.Author{}, err
	}
	if service.repository == nil || author.Validate() != nil {
		return domain.Author{}, domain.ErrInvalid
	}
	return service.repository.SaveAuthor(ctx, author)
}

func (service Service) SaveAuthorMandate(ctx context.Context, mandate domain.AuthorMandate) (domain.AuthorMandate, error) {
	if err := prepareID(&mandate.ID); err != nil {
		return domain.AuthorMandate{}, err
	}
	if service.repository == nil || mandate.Validate() != nil {
		return domain.AuthorMandate{}, domain.ErrInvalid
	}
	return service.repository.SaveAuthorMandate(ctx, mandate)
}

func (service Service) SaveAmendment(ctx context.Context, amendment domain.Amendment) (domain.Amendment, error) {
	if err := prepareID(&amendment.ID); err != nil {
		return domain.Amendment{}, err
	}
	if amendment.ObservedAt.IsZero() {
		amendment.ObservedAt = time.Now().UTC()
	}
	if service.repository == nil || amendment.Validate() != nil {
		return domain.Amendment{}, domain.ErrInvalid
	}
	return service.repository.SaveAmendment(ctx, amendment)
}

func (service Service) SaveAmendmentAuthor(ctx context.Context, relation domain.AmendmentAuthor) (domain.AmendmentAuthor, error) {
	if err := prepareID(&relation.ID); err != nil {
		return domain.AmendmentAuthor{}, err
	}
	if service.repository == nil || relation.Validate() != nil {
		return domain.AmendmentAuthor{}, domain.ErrInvalid
	}
	return service.repository.SaveAmendmentAuthor(ctx, relation)
}

func (service Service) SaveAllocation(ctx context.Context, allocation domain.Allocation) (domain.Allocation, error) {
	if err := prepareID(&allocation.ID); err != nil {
		return domain.Allocation{}, err
	}
	if service.repository == nil || allocation.Validate() != nil {
		return domain.Allocation{}, domain.ErrInvalid
	}
	return service.repository.SaveAllocation(ctx, allocation)
}

func (service Service) SaveInstrument(ctx context.Context, instrument domain.Instrument) (domain.Instrument, error) {
	if err := prepareID(&instrument.ID); err != nil {
		return domain.Instrument{}, err
	}
	if service.repository == nil || instrument.Validate() != nil {
		return domain.Instrument{}, domain.ErrInvalid
	}
	return service.repository.SaveInstrument(ctx, instrument)
}

func (service Service) SaveInstrumentFunding(ctx context.Context, funding domain.InstrumentFunding) (domain.InstrumentFunding, error) {
	if err := prepareID(&funding.ID); err != nil {
		return domain.InstrumentFunding{}, err
	}
	if service.repository == nil || funding.Validate() != nil {
		return domain.InstrumentFunding{}, domain.ErrInvalid
	}
	return service.repository.SaveInstrumentFunding(ctx, funding)
}

func (service Service) SaveAccountability(ctx context.Context, accountability domain.Accountability) (domain.Accountability, error) {
	if err := prepareID(&accountability.ID); err != nil {
		return domain.Accountability{}, err
	}
	if service.repository == nil || accountability.Validate() != nil {
		return domain.Accountability{}, domain.ErrInvalid
	}
	return service.repository.SaveAccountability(ctx, accountability)
}

func (service Service) SaveDocument(ctx context.Context, document domain.Document) (domain.Document, error) {
	if err := prepareID(&document.ID); err != nil {
		return domain.Document{}, err
	}
	if service.repository == nil || document.Validate() != nil {
		return domain.Document{}, domain.ErrInvalid
	}
	return service.repository.SaveDocument(ctx, document)
}

func (service Service) SaveDocumentLink(ctx context.Context, link domain.DocumentLink) (domain.DocumentLink, error) {
	if err := prepareID(&link.ID); err != nil {
		return domain.DocumentLink{}, err
	}
	if service.repository == nil || link.Validate() != nil {
		return domain.DocumentLink{}, domain.ErrInvalid
	}
	return service.repository.SaveDocumentLink(ctx, link)
}

func (service Service) GetAmendment(ctx context.Context, id string) (domain.AmendmentRecord, error) {
	if service.repository == nil || id == "" {
		return domain.AmendmentRecord{}, domain.ErrInvalid
	}
	return service.repository.GetAmendment(ctx, id)
}

func (service Service) GetInstrument(ctx context.Context, id string) (domain.InstrumentRecord, error) {
	if service.repository == nil || id == "" {
		return domain.InstrumentRecord{}, domain.ErrInvalid
	}
	return service.repository.GetInstrument(ctx, id)
}

func (service Service) History(ctx context.Context, entityType, entityID string) ([]domain.Revision, error) {
	if service.repository == nil || entityType == "" || entityID == "" {
		return nil, domain.ErrInvalid
	}
	return service.repository.History(ctx, entityType, entityID)
}

func prepareID(id *string) error {
	if *id != "" {
		return nil
	}
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return errors.New("generate canonical record id")
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	encoded := make([]byte, 32)
	hex.Encode(encoded, bytes[:])
	*id = string(encoded[0:8]) + "-" + string(encoded[8:12]) + "-" + string(encoded[12:16]) + "-" + string(encoded[16:20]) + "-" + string(encoded[20:32])
	return nil
}
