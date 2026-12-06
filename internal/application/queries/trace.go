package queries

import (
	"context"
	"time"
)

// AmendmentTrace contains the public, read-only records linked to one amendment.
// Monetary rows stay separate so callers do not accidentally add values from
// different financial stages together.
type AmendmentTrace struct {
	Authors     []TraceAuthor     `json:"authors"`
	Instruments []TraceInstrument `json:"instruments"`
	Transfers   []TraceTransfer   `json:"transfers"`
	Events      []TraceEvent      `json:"events"`
	Documents   []TraceDocument   `json:"documents"`
	History     []TraceRevision   `json:"history"`
	Sources     []TraceSource     `json:"sources"`
}

type TraceAuthor struct {
	ID                  string        `json:"id"`
	Name                string        `json:"name"`
	Kind                string        `json:"kind"`
	Role                string        `json:"role"`
	SourceObservationID *string       `json:"source_observation_id,omitempty"`
	Mandate             *TraceMandate `json:"mandate,omitempty"`
}

type TraceMandate struct {
	ID        string  `json:"id"`
	StartYear int     `json:"start_year"`
	EndYear   *int    `json:"end_year,omitempty"`
	Party     *string `json:"party,omitempty"`
}

type TraceInstrument struct {
	ID                    string                   `json:"id"`
	Namespace             string                   `json:"namespace"`
	Code                  string                   `json:"code"`
	Kind                  string                   `json:"kind"`
	ProposalCode          *string                  `json:"proposal_code,omitempty"`
	ObjectOriginal        *string                  `json:"object_original,omitempty"`
	ValidFrom             *string                  `json:"valid_from,omitempty"`
	ValidUntil            *string                  `json:"valid_until,omitempty"`
	TotalAmount           *string                  `json:"total_amount,omitempty"`
	PlannedTransfer       *string                  `json:"planned_transfer,omitempty"`
	DocumentedCounterpart *string                  `json:"documented_counterpart,omitempty"`
	Status                string                   `json:"status"`
	Grantor               *string                  `json:"grantor,omitempty"`
	Grantee               *string                  `json:"grantee,omitempty"`
	SourceObservationID   *string                  `json:"source_observation_id,omitempty"`
	Funding               []TraceInstrumentFunding `json:"funding"`
	Accountability        []TraceAccountability    `json:"accountability"`
}

type TraceInstrumentFunding struct {
	ID                  string  `json:"id"`
	AllocationID        string  `json:"allocation_id"`
	AttributedAmount    *string `json:"attributed_amount,omitempty"`
	AllocatedAmount     *string `json:"allocated_amount,omitempty"`
	MunicipalityIBGE    *string `json:"municipality_ibge,omitempty"`
	Status              string  `json:"status"`
	EvidenceDocumentID  *string `json:"evidence_document_id,omitempty"`
	SourceObservationID *string `json:"source_observation_id,omitempty"`
}

type TraceAccountability struct {
	ID                  string     `json:"id"`
	CycleKey            string     `json:"cycle_key"`
	DueAt               *string    `json:"due_at,omitempty"`
	SubmittedAt         *time.Time `json:"submitted_at,omitempty"`
	Status              string     `json:"status"`
	SourceObservationID *string    `json:"source_observation_id,omitempty"`
}

type TraceTransfer struct {
	ID                  string     `json:"id"`
	Namespace           string     `json:"namespace"`
	InstrumentID        *string    `json:"instrument_id,omitempty"`
	Sender              *string    `json:"sender,omitempty"`
	Receiver            *string    `json:"receiver,omitempty"`
	TransferDate        *time.Time `json:"transfer_date,omitempty"`
	Amount              string     `json:"amount"`
	ReversesID          *string    `json:"reverses_id,omitempty"`
	SourceObservationID *string    `json:"source_observation_id,omitempty"`
}

type TraceEvent struct {
	ID                  string             `json:"id"`
	Stage               string             `json:"stage"`
	Phase               string             `json:"phase"`
	TransferID          *string            `json:"transfer_id,omitempty"`
	InstrumentID        *string            `json:"instrument_id,omitempty"`
	EventDate           *time.Time         `json:"event_date,omitempty"`
	Amount              string             `json:"amount"`
	ReversesID          *string            `json:"reverses_id,omitempty"`
	SourceObservationID *string            `json:"source_observation_id,omitempty"`
	Attributions        []TraceAttribution `json:"attributions"`
}

type TraceAttribution struct {
	AllocationID          string  `json:"allocation_id"`
	Amount                string  `json:"amount"`
	EvidenceObservationID *string `json:"evidence_observation_id,omitempty"`
}

type TraceDocument struct {
	ID               string  `json:"id"`
	EntityType       string  `json:"entity_type"`
	EntityID         string  `json:"entity_id"`
	Role             string  `json:"role"`
	OriginNamespace  string  `json:"origin_namespace"`
	OfficialID       *string `json:"official_id,omitempty"`
	ContentSHA256    *string `json:"content_sha256,omitempty"`
	Title            string  `json:"title"`
	Type             string  `json:"type"`
	URL              *string `json:"url,omitempty"`
	Edition          *string `json:"edition,omitempty"`
	Page             *string `json:"page,omitempty"`
	LinkSourceID     *string `json:"link_source_observation_id,omitempty"`
	DocumentSourceID *string `json:"document_source_observation_id,omitempty"`
}

type TraceRevision struct {
	EntityType          string    `json:"entity_type"`
	EntityID            string    `json:"entity_id"`
	Version             int64     `json:"version"`
	ChangeKind          string    `json:"change_kind"`
	SourceObservationID *string   `json:"source_observation_id,omitempty"`
	RecordedAt          time.Time `json:"recorded_at"`
}

type TraceSource struct {
	ObservationID    string    `json:"observation_id"`
	SourceID         string    `json:"source_id"`
	DatasetID        string    `json:"dataset_id"`
	EntityType       string    `json:"entity_type"`
	MunicipalityIBGE string    `json:"municipality_ibge"`
	ObservedAt       time.Time `json:"observed_at"`
	ContentSHA256    string    `json:"content_sha256"`
}

// TraceRepository is implemented by query adapters that can provide the
// canonical evidence linked to an amendment.
type TraceRepository interface {
	Trace(context.Context, string, string) (AmendmentTrace, error)
}

func (service Service) Trace(ctx context.Context, amendmentID, municipality string) (AmendmentTrace, error) {
	filters, err := NormalizeFilters(Filters{AmendmentID: amendmentID, Municipality: municipality})
	repository, ok := service.repository.(TraceRepository)
	if err != nil || ctx == nil || !ok {
		return AmendmentTrace{}, ErrInvalidRequest
	}
	trace, err := repository.Trace(ctx, filters.AmendmentID, filters.Municipality)
	if err != nil {
		return AmendmentTrace{}, err
	}
	if trace.Authors == nil {
		trace.Authors = []TraceAuthor{}
	}
	if trace.Instruments == nil {
		trace.Instruments = []TraceInstrument{}
	}
	if trace.Transfers == nil {
		trace.Transfers = []TraceTransfer{}
	}
	if trace.Events == nil {
		trace.Events = []TraceEvent{}
	}
	if trace.Documents == nil {
		trace.Documents = []TraceDocument{}
	}
	if trace.History == nil {
		trace.History = []TraceRevision{}
	}
	if trace.Sources == nil {
		trace.Sources = []TraceSource{}
	}
	return trace, nil
}
