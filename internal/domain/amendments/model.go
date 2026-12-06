package amendments

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Sphere string

const (
	SphereFederal   Sphere = "federal"
	SphereState     Sphere = "state"
	SphereMunicipal Sphere = "municipal"
)

const (
	StatusProposed   = "proposed"
	StatusAuthorized = "authorized"
	StatusBlocked    = "blocked"
	StatusCancelled  = "cancelled"
	StatusUnknown    = "unknown"
)

var (
	ErrInvalid         = errors.New("invalid canonical record")
	ErrNotFound        = errors.New("canonical record not found")
	ErrConflict        = errors.New("canonical identity conflict")
	ErrVersionConflict = errors.New("canonical version conflict")

	uuidPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	moneyPattern  = regexp.MustCompile(`^[0-9]{1,18}(\.[0-9]{1,2})?$`)
	digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	cnpjPattern   = regexp.MustCompile(`^[0-9]{14}$`)
	ibgePattern   = regexp.MustCompile(`^[0-9]{7}$`)
)

type PublicEntity struct {
	ID                  string    `json:"id"`
	IdentityNamespace   string    `json:"identity_namespace"`
	ExternalKey         string    `json:"external_key"`
	Jurisdiction        string    `json:"jurisdiction"`
	CNPJ                *string   `json:"cnpj,omitempty"`
	Name                string    `json:"name"`
	MunicipalityIBGE    *string   `json:"municipality_ibge,omitempty"`
	Version             int64     `json:"version"`
	SourceObservationID *string   `json:"source_observation_id,omitempty"`
	UpdatedAt           time.Time `json:"updated_at,omitempty"`
}

func (entity PublicEntity) Validate() error {
	if !validUUID(entity.ID) || !validText(entity.IdentityNamespace, 128) || !validText(entity.ExternalKey, 256) ||
		!validText(entity.Jurisdiction, 128) || !validText(entity.Name, 256) || !validOptionalObservation(entity.SourceObservationID) ||
		(entity.CNPJ != nil && !cnpjPattern.MatchString(*entity.CNPJ)) ||
		(entity.MunicipalityIBGE != nil && !ibgePattern.MatchString(*entity.MunicipalityIBGE)) || !validVersion(entity.Version) {
		return ErrInvalid
	}
	return nil
}

type Author struct {
	ID                  string    `json:"id"`
	IdentityNamespace   string    `json:"identity_namespace"`
	ExternalKey         string    `json:"external_key"`
	Jurisdiction        string    `json:"jurisdiction"`
	Kind                string    `json:"kind"`
	Name                string    `json:"name"`
	Version             int64     `json:"version"`
	SourceObservationID *string   `json:"source_observation_id,omitempty"`
	UpdatedAt           time.Time `json:"updated_at,omitempty"`
}

func (author Author) Validate() error {
	if !validUUID(author.ID) || !validText(author.IdentityNamespace, 128) || !validText(author.ExternalKey, 256) ||
		!validText(author.Jurisdiction, 128) || !oneOf(author.Kind, "person", "party", "committee", "bench", "other") ||
		!validText(author.Name, 256) || !validVersion(author.Version) || !validOptionalObservation(author.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

type AuthorMandate struct {
	ID                  string    `json:"id"`
	AuthorID            string    `json:"author_id"`
	Jurisdiction        string    `json:"jurisdiction"`
	StartYear           int       `json:"start_year"`
	EndYear             *int      `json:"end_year,omitempty"`
	PartyNamespace      *string   `json:"party_namespace,omitempty"`
	PartyExternalKey    *string   `json:"party_external_key,omitempty"`
	PartyLabel          *string   `json:"party_label,omitempty"`
	Version             int64     `json:"version"`
	SourceObservationID *string   `json:"source_observation_id,omitempty"`
	UpdatedAt           time.Time `json:"updated_at,omitempty"`
}

func (mandate AuthorMandate) Validate() error {
	if !validUUID(mandate.ID) || !validUUID(mandate.AuthorID) || !validText(mandate.Jurisdiction, 128) ||
		mandate.StartYear < 1800 || mandate.StartYear > 9999 || (mandate.EndYear != nil && (*mandate.EndYear < mandate.StartYear || *mandate.EndYear > 9999)) ||
		!validOptionalText(mandate.PartyNamespace, 128) || !validOptionalText(mandate.PartyExternalKey, 256) ||
		!validOptionalText(mandate.PartyLabel, 256) || !validVersion(mandate.Version) || !validOptionalObservation(mandate.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

type Amendment struct {
	ID                  string     `json:"id"`
	OriginSphere        Sphere     `json:"origin_sphere"`
	OriginJurisdiction  string     `json:"origin_jurisdiction"`
	BudgetYear          int        `json:"budget_year"`
	CodeNamespace       string     `json:"code_namespace"`
	OfficialCode        *string    `json:"official_code,omitempty"`
	ProvisionalKey      *string    `json:"provisional_key,omitempty"`
	Type                *string    `json:"type,omitempty"`
	LOA                 *string    `json:"loa,omitempty"`
	ObjectOriginal      *string    `json:"object_original,omitempty"`
	Status              string     `json:"status"`
	AuthorizedAmount    *string    `json:"authorized_amount,omitempty"`
	EffectiveAt         *string    `json:"effective_at,omitempty"`
	PublishedAt         *time.Time `json:"published_at,omitempty"`
	ObservedAt          time.Time  `json:"observed_at"`
	Completeness        string     `json:"completeness"`
	Version             int64      `json:"version"`
	SourceObservationID *string    `json:"source_observation_id,omitempty"`
	UpdatedAt           time.Time  `json:"updated_at,omitempty"`
}

func (amendment Amendment) Validate() error {
	if !validUUID(amendment.ID) || !oneOf(string(amendment.OriginSphere), string(SphereFederal), string(SphereState), string(SphereMunicipal)) ||
		!validText(amendment.OriginJurisdiction, 128) || amendment.BudgetYear < 1800 || amendment.BudgetYear > 9999 ||
		!validText(amendment.CodeNamespace, 128) || !exactlyOneText(amendment.OfficialCode, amendment.ProvisionalKey) ||
		!validOptionalText(amendment.OfficialCode, 256) || !validOptionalText(amendment.ProvisionalKey, 256) ||
		!validOptionalText(amendment.Type, 128) || !validOptionalText(amendment.LOA, 256) ||
		!oneOf(amendment.Status, StatusProposed, StatusAuthorized, StatusBlocked, StatusCancelled, StatusUnknown) ||
		!validMoney(amendment.AuthorizedAmount) || !validDate(amendment.EffectiveAt) ||
		amendment.ObservedAt.IsZero() || !oneOf(amendment.Completeness, "complete", "partial", "unknown") || !validVersion(amendment.Version) ||
		!validOptionalObservation(amendment.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

type AmendmentAuthor struct {
	ID                  string    `json:"id"`
	AmendmentID         string    `json:"amendment_id"`
	AuthorID            string    `json:"author_id"`
	AuthorMandateID     *string   `json:"author_mandate_id,omitempty"`
	Role                string    `json:"role"`
	Version             int64     `json:"version"`
	SourceObservationID *string   `json:"source_observation_id,omitempty"`
	UpdatedAt           time.Time `json:"updated_at,omitempty"`
}

func (relation AmendmentAuthor) Validate() error {
	if !validUUID(relation.ID) || !validUUID(relation.AmendmentID) || !validUUID(relation.AuthorID) ||
		(relation.AuthorMandateID != nil && !validUUID(*relation.AuthorMandateID)) ||
		!oneOf(relation.Role, "author", "bench", "committee", "other") || !validVersion(relation.Version) ||
		!validOptionalObservation(relation.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

type Allocation struct {
	ID                  string          `json:"id"`
	AmendmentID         string          `json:"amendment_id"`
	IdentityNamespace   string          `json:"identity_namespace"`
	ExternalKey         string          `json:"external_key"`
	BeneficiaryEntityID *string         `json:"beneficiary_entity_id,omitempty"`
	MunicipalityIBGE    *string         `json:"municipality_ibge,omitempty"`
	TerritoryRole       string          `json:"territory_role"`
	ObjectOriginal      *string         `json:"object_original,omitempty"`
	AllocatedAmount     *string         `json:"allocated_amount,omitempty"`
	Classification      json.RawMessage `json:"classification,omitempty"`
	Status              string          `json:"status"`
	Version             int64           `json:"version"`
	SourceObservationID *string         `json:"source_observation_id,omitempty"`
	Documents           []Document      `json:"documents,omitempty"`
	UpdatedAt           time.Time       `json:"updated_at,omitempty"`
}

func (allocation Allocation) Validate() error {
	if !validUUID(allocation.ID) || !validUUID(allocation.AmendmentID) || !validText(allocation.IdentityNamespace, 128) ||
		!validText(allocation.ExternalKey, 256) || (allocation.BeneficiaryEntityID != nil && !validUUID(*allocation.BeneficiaryEntityID)) ||
		(allocation.MunicipalityIBGE != nil && !ibgePattern.MatchString(*allocation.MunicipalityIBGE)) ||
		!oneOf(allocation.TerritoryRole, "beneficiary", "execution", "unknown") || !validMoney(allocation.AllocatedAmount) ||
		!validJSONObject(allocation.Classification) || !oneOf(allocation.Status, "planned", "authorized", "allocated", "blocked", "cancelled", "unknown") ||
		!validVersion(allocation.Version) || !validOptionalObservation(allocation.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

type Instrument struct {
	ID                    string    `json:"id"`
	Namespace             string    `json:"namespace"`
	Code                  string    `json:"code"`
	Kind                  string    `json:"kind"`
	GrantorEntityID       *string   `json:"grantor_entity_id,omitempty"`
	GranteeEntityID       *string   `json:"grantee_entity_id,omitempty"`
	ProposalCode          *string   `json:"proposal_code,omitempty"`
	ObjectOriginal        *string   `json:"object_original,omitempty"`
	ValidFrom             *string   `json:"valid_from,omitempty"`
	ValidUntil            *string   `json:"valid_until,omitempty"`
	TotalAmount           *string   `json:"total_amount,omitempty"`
	PlannedTransfer       *string   `json:"planned_transfer,omitempty"`
	DocumentedCounterpart *string   `json:"documented_counterpart,omitempty"`
	Status                string    `json:"status"`
	Version               int64     `json:"version"`
	SourceObservationID   *string   `json:"source_observation_id,omitempty"`
	UpdatedAt             time.Time `json:"updated_at,omitempty"`
}

func (instrument Instrument) Validate() error {
	if !validUUID(instrument.ID) || !validText(instrument.Namespace, 128) || !validText(instrument.Code, 256) ||
		!validText(instrument.Kind, 128) || (instrument.GrantorEntityID != nil && !validUUID(*instrument.GrantorEntityID)) ||
		(instrument.GranteeEntityID != nil && !validUUID(*instrument.GranteeEntityID)) || !validOptionalText(instrument.ProposalCode, 256) ||
		!validDate(instrument.ValidFrom) || !validDate(instrument.ValidUntil) ||
		(instrument.ValidFrom != nil && instrument.ValidUntil != nil && *instrument.ValidUntil < *instrument.ValidFrom) ||
		!validMoney(instrument.TotalAmount) || !validMoney(instrument.PlannedTransfer) || !validMoney(instrument.DocumentedCounterpart) ||
		!oneOf(instrument.Status, "proposed", "signed", "active", "expired", "closed", "cancelled", "unknown") ||
		!validVersion(instrument.Version) || !validOptionalObservation(instrument.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

type InstrumentFunding struct {
	ID                  string    `json:"id"`
	InstrumentID        string    `json:"instrument_id"`
	AllocationID        string    `json:"allocation_id"`
	AttributedAmount    *string   `json:"attributed_amount,omitempty"`
	EvidenceDocumentID  *string   `json:"evidence_document_id,omitempty"`
	Status              string    `json:"status"`
	Version             int64     `json:"version"`
	SourceObservationID *string   `json:"source_observation_id,omitempty"`
	UpdatedAt           time.Time `json:"updated_at,omitempty"`
}

func (funding InstrumentFunding) Validate() error {
	if !validUUID(funding.ID) || !validUUID(funding.InstrumentID) || !validUUID(funding.AllocationID) ||
		!validMoney(funding.AttributedAmount) || (funding.EvidenceDocumentID != nil && !validUUID(*funding.EvidenceDocumentID)) ||
		!oneOf(funding.Status, "proposed", "confirmed", "rejected", "unknown") || !validVersion(funding.Version) ||
		!validOptionalObservation(funding.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

type Accountability struct {
	ID                  string     `json:"id"`
	InstrumentID        string     `json:"instrument_id"`
	CycleKey            string     `json:"cycle_key"`
	DueAt               *string    `json:"due_at,omitempty"`
	SubmittedAt         *time.Time `json:"submitted_at,omitempty"`
	Status              string     `json:"status"`
	Version             int64      `json:"version"`
	SourceObservationID *string    `json:"source_observation_id,omitempty"`
	Documents           []Document `json:"documents,omitempty"`
	UpdatedAt           time.Time  `json:"updated_at,omitempty"`
}

func (accountability Accountability) Validate() error {
	if !validUUID(accountability.ID) || !validUUID(accountability.InstrumentID) || !validText(accountability.CycleKey, 128) ||
		!validDate(accountability.DueAt) || !oneOf(accountability.Status, "not_due", "due", "submitted", "approved", "rejected", "unknown") ||
		!validVersion(accountability.Version) || !validOptionalObservation(accountability.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

type Document struct {
	ID                  string    `json:"id"`
	OriginNamespace     string    `json:"origin_namespace"`
	OfficialID          *string   `json:"official_id,omitempty"`
	ContentSHA256       *string   `json:"content_sha256,omitempty"`
	Title               string    `json:"title"`
	Type                string    `json:"type"`
	URL                 *string   `json:"url,omitempty"`
	Edition             *string   `json:"edition,omitempty"`
	Page                *string   `json:"page,omitempty"`
	Visibility          string    `json:"visibility"`
	Version             int64     `json:"version"`
	SourceObservationID *string   `json:"source_observation_id,omitempty"`
	UpdatedAt           time.Time `json:"updated_at,omitempty"`
}

func (document Document) Validate() error {
	if !validUUID(document.ID) || !validText(document.OriginNamespace, 128) || !exactlyOneText(document.OfficialID, document.ContentSHA256) ||
		!validOptionalText(document.OfficialID, 256) || (document.ContentSHA256 != nil && !digestPattern.MatchString(*document.ContentSHA256)) ||
		!validText(document.Title, 512) || !validText(document.Type, 128) || !validOptionalURL(document.URL) ||
		!validOptionalText(document.Edition, 128) || !validOptionalText(document.Page, 128) || document.Visibility != "public" ||
		!validVersion(document.Version) || !validOptionalObservation(document.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

type DocumentLink struct {
	ID                  string    `json:"id"`
	EntityType          string    `json:"entity_type"`
	EntityID            string    `json:"entity_id"`
	DocumentID          string    `json:"document_id"`
	Role                string    `json:"role"`
	Version             int64     `json:"version"`
	SourceObservationID *string   `json:"source_observation_id,omitempty"`
	UpdatedAt           time.Time `json:"updated_at,omitempty"`
}

func (link DocumentLink) Validate() error {
	if !validUUID(link.ID) || !oneOf(link.EntityType, "amendment", "allocation", "instrument", "accountability", "transfer", "financial_event") ||
		!validUUID(link.EntityID) || !validUUID(link.DocumentID) || !validText(link.Role, 128) || !validVersion(link.Version) ||
		!validOptionalObservation(link.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

type AmendmentAuthorRecord struct {
	Relation AmendmentAuthor `json:"relation"`
	Author   Author          `json:"author"`
	Mandate  *AuthorMandate  `json:"mandate,omitempty"`
}

type AmendmentRecord struct {
	Amendment   Amendment               `json:"amendment"`
	Authors     []AmendmentAuthorRecord `json:"authors"`
	Allocations []Allocation            `json:"allocations"`
	Documents   []Document              `json:"documents"`
}

type InstrumentRecord struct {
	Instrument     Instrument          `json:"instrument"`
	Funding        []InstrumentFunding `json:"funding"`
	Accountability []Accountability    `json:"accountability"`
	Documents      []Document          `json:"documents"`
}

type Revision struct {
	ID                  string          `json:"id"`
	EntityType          string          `json:"entity_type"`
	EntityID            string          `json:"entity_id"`
	Version             int64           `json:"version"`
	ChangeKind          string          `json:"change_kind"`
	SourceObservationID *string         `json:"source_observation_id,omitempty"`
	Snapshot            json.RawMessage `json:"snapshot"`
	RecordedAt          time.Time       `json:"recorded_at"`
}

func validUUID(value string) bool     { return uuidPattern.MatchString(value) }
func validVersion(version int64) bool { return version >= 0 }
func validText(value string, max int) bool {
	return value != "" && len(value) <= max && strings.TrimSpace(value) == value
}
func validOptionalText(value *string, max int) bool {
	return value == nil || validText(*value, max)
}
func exactlyOneText(a, b *string) bool {
	return (a == nil) != (b == nil)
}
func validMoney(value *string) bool { return value == nil || moneyPattern.MatchString(*value) }
func validDate(value *string) bool {
	if value == nil {
		return true
	}
	_, err := time.Parse("2006-01-02", *value)
	return err == nil
}
func validOptionalObservation(value *string) bool { return value == nil || validUUID(*value) }
func validJSONObject(value json.RawMessage) bool {
	if len(value) == 0 {
		return true
	}
	var object map[string]json.RawMessage
	return json.Unmarshal(value, &object) == nil && object != nil
}
func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}
func validOptionalURL(value *string) bool {
	if value == nil {
		return true
	}
	parsed, err := url.ParseRequestURI(*value)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" && parsed.User == nil
}
