package financial

import (
	"errors"
	"math/big"
	"regexp"
	"strings"
	"time"
)

var (
	ErrInvalid       = errors.New("invalid financial record")
	ErrInvalidAmount = errors.New("invalid monetary amount")
	ErrLimitExceeded = errors.New("financial amount limit exceeded")
	ErrConflict      = errors.New("financial record conflict")

	amountPattern = regexp.MustCompile(`^([0-9]+)(?:\.([0-9]{1,2}))?$`)
	uuidPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

type Amount string
type SignedAmount string

type Phase string

const (
	PhaseOrigin Phase = "origin"
	PhaseLocal  Phase = "local"
)

type Stage string

const (
	StagePlanned    Stage = "planned"
	StageCommitted  Stage = "committed"
	StageLiquidated Stage = "liquidated"
	StagePaid       Stage = "paid"
	StageReceived   Stage = "received"
	StageReversed   Stage = "reversed"
	StageUnknown    Stage = "unknown"
)

type CoverageState string

const (
	CoverageComplete CoverageState = "complete"
	CoveragePartial  CoverageState = "partial"
	CoverageUnknown  CoverageState = "unknown"
)

type Event struct {
	ID                  string     `json:"id"`
	Namespace           string     `json:"namespace"`
	ExternalKey         string     `json:"external_key"`
	Stage               Stage      `json:"stage"`
	Phase               Phase      `json:"phase"`
	TransferID          *string    `json:"transfer_id,omitempty"`
	EntityID            *string    `json:"entity_id,omitempty"`
	InstrumentID        *string    `json:"instrument_id,omitempty"`
	EventDate           *time.Time `json:"event_date,omitempty"`
	SourceObservationID *string    `json:"source_observation_id,omitempty"`
	Amount              Amount     `json:"amount"`
	ReversesID          *string    `json:"reverses_id,omitempty"`
}

type Transfer struct {
	ID                  string     `json:"id"`
	Namespace           string     `json:"namespace"`
	ExternalKey         string     `json:"external_key"`
	InstrumentID        *string    `json:"instrument_id,omitempty"`
	SenderEntityID      *string    `json:"sender_entity_id,omitempty"`
	ReceiverEntityID    *string    `json:"receiver_entity_id,omitempty"`
	TransferDate        *time.Time `json:"transfer_date,omitempty"`
	SourceObservationID *string    `json:"source_observation_id,omitempty"`
	Amount              Amount     `json:"amount"`
	ReversesID          *string    `json:"reverses_id,omitempty"`
}

type Attribution struct {
	EventID               string  `json:"event_id"`
	AllocationID          string  `json:"allocation_id"`
	Amount                Amount  `json:"amount"`
	EvidenceObservationID *string `json:"evidence_observation_id,omitempty"`
}

type Coverage struct {
	ID                  string        `json:"id"`
	Namespace           string        `json:"namespace"`
	ExternalKey         string        `json:"external_key"`
	InstrumentID        string        `json:"instrument_id"`
	AllocationID        string        `json:"allocation_id"`
	Phase               Phase         `json:"phase"`
	Stage               Stage         `json:"stage"`
	PeriodStart         time.Time     `json:"period_start"`
	PeriodEnd           time.Time     `json:"period_end"`
	Completeness        CoverageState `json:"completeness"`
	ObservedAt          time.Time     `json:"observed_at"`
	SourceObservationID *string       `json:"source_observation_id,omitempty"`
}

type Balance struct {
	Received     *Amount       `json:"received"`
	Paid         *Amount       `json:"paid"`
	Amount       *SignedAmount `json:"balance"`
	Completeness CoverageState `json:"completeness"`
}

func ParseAmount(value string) (Amount, error) {
	if len(value) == 0 || len(value) > 64 {
		return "", ErrInvalidAmount
	}
	parts := amountPattern.FindStringSubmatch(value)
	if parts == nil {
		return "", ErrInvalidAmount
	}
	whole := strings.TrimLeft(parts[1], "0")
	if whole == "" {
		whole = "0"
	}
	if len(whole) > 18 {
		return "", ErrInvalidAmount
	}
	fraction := parts[2]
	if len(fraction) == 0 {
		fraction = "00"
	} else if len(fraction) == 1 {
		fraction += "0"
	}
	return Amount(whole + "." + fraction), nil
}

func (amount Amount) String() string { return string(amount) }

func (amount SignedAmount) String() string { return string(amount) }

func (amount Amount) Add(other Amount) (Amount, error) {
	left, ok := amount.minorUnits()
	if !ok {
		return "", ErrInvalidAmount
	}
	right, ok := other.minorUnits()
	if !ok {
		return "", ErrInvalidAmount
	}
	left.Add(left, right)
	result, ok := formatMinorUnits(left, false)
	if !ok {
		return "", ErrInvalidAmount
	}
	return Amount(result), nil
}

func (amount Amount) Subtract(other Amount) (SignedAmount, error) {
	left, ok := amount.minorUnits()
	if !ok {
		return "", ErrInvalidAmount
	}
	right, ok := other.minorUnits()
	if !ok {
		return "", ErrInvalidAmount
	}
	left.Sub(left, right)
	result, ok := formatMinorUnits(left, true)
	if !ok {
		return "", ErrInvalidAmount
	}
	return SignedAmount(result), nil
}

func (amount Amount) Compare(other Amount) (int, error) {
	left, ok := amount.minorUnits()
	if !ok {
		return 0, ErrInvalidAmount
	}
	right, ok := other.minorUnits()
	if !ok {
		return 0, ErrInvalidAmount
	}
	return left.Cmp(right), nil
}

func (amount Amount) IsZero() bool {
	minor, ok := amount.minorUnits()
	return ok && minor.Sign() == 0
}

func (amount Amount) minorUnits() (*big.Int, bool) {
	parsed, err := ParseAmount(string(amount))
	if err != nil || parsed != amount {
		return nil, false
	}
	minor := strings.ReplaceAll(string(parsed), ".", "")
	value, ok := new(big.Int).SetString(minor, 10)
	return value, ok
}

func formatMinorUnits(value *big.Int, allowNegative bool) (string, bool) {
	if value == nil || (!allowNegative && value.Sign() < 0) {
		return "", false
	}
	negative := value.Sign() < 0
	absolute := new(big.Int).Abs(value).String()
	if len(absolute) > 20 {
		return "", false
	}
	for len(absolute) < 3 {
		absolute = "0" + absolute
	}
	whole := strings.TrimLeft(absolute[:len(absolute)-2], "0")
	if whole == "" {
		whole = "0"
	}
	if len(whole) > 18 {
		return "", false
	}
	prefix := ""
	if negative {
		prefix = "-"
	}
	return prefix + whole + "." + absolute[len(absolute)-2:], true
}

func (event Event) Validate() error {
	if !validUUID(event.ID) || !validText(event.Namespace, 128) || !validText(event.ExternalKey, 512) ||
		!oneOf(string(event.Phase), string(PhaseOrigin), string(PhaseLocal)) || !validStage(event.Stage) ||
		!validAmount(event.Amount) || !validOptionalUUID(event.TransferID) || !validOptionalUUID(event.EntityID) ||
		!validOptionalUUID(event.InstrumentID) || !validOptionalUUID(event.ReversesID) ||
		!validOptionalUUID(event.SourceObservationID) ||
		(event.Stage == StageReversed) != (event.ReversesID != nil) ||
		(event.Stage == StageReversed && event.Amount.IsZero()) {
		return ErrInvalid
	}
	return nil
}

func (event Event) ValidateReversal(original Event) error {
	if event.Validate() != nil || original.Validate() != nil || event.Stage != StageReversed || original.Stage == StageReversed ||
		event.ReversesID == nil || *event.ReversesID != original.ID || event.Namespace != original.Namespace ||
		event.Phase != original.Phase || !sameOptional(event.InstrumentID, original.InstrumentID) {
		return ErrInvalid
	}
	comparison, err := event.Amount.Compare(original.Amount)
	if err != nil {
		return ErrInvalidAmount
	}
	if comparison > 0 {
		return ErrLimitExceeded
	}
	return nil
}

func (transfer Transfer) Validate() error {
	amount, err := transfer.Amount.Compare(Amount("0.00"))
	if !validUUID(transfer.ID) || !validText(transfer.Namespace, 128) || !validText(transfer.ExternalKey, 512) ||
		!validOptionalUUID(transfer.InstrumentID) || !validOptionalUUID(transfer.SenderEntityID) ||
		!validOptionalUUID(transfer.ReceiverEntityID) || !validOptionalUUID(transfer.ReversesID) ||
		!validOptionalUUID(transfer.SourceObservationID) ||
		!validAmount(transfer.Amount) || err != nil || amount <= 0 ||
		(transfer.SenderEntityID != nil && transfer.ReceiverEntityID != nil && *transfer.SenderEntityID == *transfer.ReceiverEntityID) {
		return ErrInvalid
	}
	return nil
}

func (transfer Transfer) ValidateReversal(original Transfer) error {
	if transfer.Validate() != nil || original.Validate() != nil || transfer.ReversesID == nil ||
		*transfer.ReversesID != original.ID || transfer.Namespace != original.Namespace ||
		!sameOptional(transfer.InstrumentID, original.InstrumentID) ||
		!sameOptional(transfer.SenderEntityID, original.ReceiverEntityID) ||
		!sameOptional(transfer.ReceiverEntityID, original.SenderEntityID) {
		return ErrInvalid
	}
	comparison, err := transfer.Amount.Compare(original.Amount)
	if err != nil {
		return ErrInvalidAmount
	}
	if comparison > 0 {
		return ErrLimitExceeded
	}
	return nil
}

func (attribution Attribution) Validate() error {
	comparison, err := attribution.Amount.Compare(Amount("0.00"))
	if !validUUID(attribution.EventID) || !validUUID(attribution.AllocationID) || !validAmount(attribution.Amount) ||
		(attribution.EvidenceObservationID != nil && !validUUID(*attribution.EvidenceObservationID)) || err != nil || comparison <= 0 {
		return ErrInvalid
	}
	return nil
}

func (coverage Coverage) Validate() error {
	if !validUUID(coverage.ID) || !validText(coverage.Namespace, 128) || !validText(coverage.ExternalKey, 512) ||
		!validUUID(coverage.InstrumentID) || !validUUID(coverage.AllocationID) ||
		!oneOf(string(coverage.Phase), string(PhaseOrigin), string(PhaseLocal)) || !validCoverageStage(coverage.Stage) ||
		coverage.PeriodStart.IsZero() || coverage.PeriodEnd.IsZero() || coverage.PeriodStart.After(coverage.PeriodEnd) ||
		!oneOf(string(coverage.Completeness), string(CoverageComplete), string(CoveragePartial), string(CoverageUnknown)) ||
		coverage.ObservedAt.IsZero() || !validOptionalUUID(coverage.SourceObservationID) {
		return ErrInvalid
	}
	return nil
}

func CalculateBalance(received, paid Amount, receivedCoverage, paidCoverage CoverageState) (Balance, error) {
	if !validAmount(received) || !validAmount(paid) {
		return Balance{}, ErrInvalidAmount
	}
	if receivedCoverage != CoverageComplete || paidCoverage != CoverageComplete {
		return Balance{Completeness: CoverageUnknown}, nil
	}
	amount, err := received.Subtract(paid)
	if err != nil {
		return Balance{}, err
	}
	return Balance{
		Received: &received, Paid: &paid, Amount: &amount, Completeness: CoverageComplete,
	}, nil
}

func validAmount(amount Amount) bool {
	parsed, err := ParseAmount(string(amount))
	return err == nil && parsed == amount
}

func validStage(stage Stage) bool {
	return oneOf(string(stage), string(StagePlanned), string(StageCommitted), string(StageLiquidated),
		string(StagePaid), string(StageReceived), string(StageReversed), string(StageUnknown))
}

func validCoverageStage(stage Stage) bool { return validStage(stage) && stage != StageReversed }

func validUUID(value string) bool { return uuidPattern.MatchString(value) }

func validOptionalUUID(value *string) bool { return value == nil || validUUID(*value) }

func validText(value string, limit int) bool {
	return value != "" && len(value) <= limit && strings.TrimSpace(value) == value
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func sameOptional(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}
