package reconciliation

import (
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/financial"
)

var (
	ErrInvalid                 = errors.New("invalid reconciliation")
	ErrNotFound                = errors.New("reconciliation not found")
	ErrConflict                = errors.New("reconciliation conflict")
	ErrStale                   = errors.New("reconciliation version is stale")
	ErrCeilingExceeded         = errors.New("external link exceeds allocation ceiling")
	ErrCeilingUnavailable      = errors.New("allocation has no known ceiling")
	ErrIdempotencyConflict     = errors.New("idempotency key was reused for another command")
	ErrEvidenceNotFound        = errors.New("reconciliation evidence not found")
	ErrExternalReferenceExists = errors.New("external reference already linked")

	uuidPattern           = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
	systemPattern         = regexp.MustCompile("^[a-z][a-z0-9._:-]{0,63}$")
	idempotencyKeyPattern = regexp.MustCompile("^[A-Za-z0-9._:-]{16,128}$")
	hashPattern           = regexp.MustCompile("^[a-f0-9]{64}$")
	fieldPattern          = regexp.MustCompile("^[a-z][a-z0-9_.:-]{0,63}$")
)

type State string

const (
	StateCandidate     State = "candidate"
	StateInvestigating State = "investigating"
	StateProposed      State = "proposed"
	StateApproved      State = "approved"
	StateRejected      State = "rejected"
	StateApplied       State = "applied"
	StateVerified      State = "verified"
	StateFailed        State = "failed"
	StateStale         State = "stale"
)

type LinkState string

const (
	LinkPendingExternal              LinkState = "pending_external"
	LinkExternalAppliedPendingRecord LinkState = "external_applied_pending_record"
	LinkFailed                       LinkState = "failed"
	LinkVerified                     LinkState = "verified"
	LinkRevoked                      LinkState = "revoked"
)

type Reconciliation struct {
	ID                   string        "json:\"id\""
	TenantID             string        "json:\"tenant_id\""
	AllocationID         string        "json:\"allocation_id\""
	ExternalReferenceID  string        "json:\"external_reference_id\""
	ExternalSystem       string        "json:\"external_system\""
	ExternalEntityID     string        "json:\"external_entity_id\""
	ExternalSnapshotHash string        "json:\"external_snapshot_hash\""
	State                State         "json:\"state\""
	Version              int64         "json:\"version\""
	EvidenceVersion      int64         "json:\"evidence_version\""
	Rationale            string        "json:\"rationale\""
	CreatedBy            string        "json:\"created_by\""
	ApprovedBy           string        "json:\"approved_by,omitempty\""
	ApprovedVersion      int64         "json:\"approved_version,omitempty\""
	Evidence             []Evidence    "json:\"evidence\""
	Proposal             *Proposal     "json:\"proposal,omitempty\""
	Decisions            []Decision    "json:\"decisions\""
	Divergences          []Divergence  "json:\"divergences\""
	ExternalLink         *ExternalLink "json:\"external_link,omitempty\""
	History              []Event       "json:\"history\""
	CreatedAt            time.Time     "json:\"created_at\""
	UpdatedAt            time.Time     "json:\"updated_at\""
}

type Evidence struct {
	ID              string          "json:\"id\""
	ObservationID   string          "json:\"observation_id,omitempty\""
	SnapshotHash    string          "json:\"snapshot_hash\""
	ExternalLocator json.RawMessage "json:\"external_locator,omitempty\""
	Rationale       string          "json:\"rationale\""
	CreatedBy       string          "json:\"created_by\""
	CreatedAt       time.Time       "json:\"created_at\""
}

type Proposal struct {
	Version         int64        "json:\"version\""
	EvidenceVersion int64        "json:\"evidence_version\""
	SnapshotHash    string       "json:\"snapshot_hash\""
	Amount          string       "json:\"amount,omitempty\""
	Rationale       string       "json:\"rationale\""
	EvidenceIDs     []string     "json:\"evidence_ids\""
	Divergences     []Divergence "json:\"divergences\""
	ProposedBy      string       "json:\"proposed_by\""
	CreatedAt       time.Time    "json:\"created_at\""
}

type Decision struct {
	Version      int64     "json:\"version\""
	Decision     string    "json:\"decision\""
	SnapshotHash string    "json:\"snapshot_hash\""
	Rationale    string    "json:\"rationale\""
	Actor        string    "json:\"actor\""
	CreatedAt    time.Time "json:\"created_at\""
}

type Divergence struct {
	Field         string "json:\"field\""
	InternalValue string "json:\"internal_value\""
	ExternalValue string "json:\"external_value\""
}

type ExternalLink struct {
	ID                   string      "json:\"id\""
	TenantID             string      "json:\"tenant_id\""
	ReconciliationID     string      "json:\"reconciliation_id\""
	AllocationID         string      "json:\"allocation_id\""
	ExternalReferenceID  string      "json:\"external_reference_id\""
	Amount               string      "json:\"amount\""
	State                LinkState   "json:\"state\""
	Version              int64       "json:\"version\""
	ExpectedSnapshotHash string      "json:\"expected_snapshot_hash\""
	ReadbackSnapshotHash string      "json:\"readback_snapshot_hash,omitempty\""
	ReadbackAmount       string      "json:\"readback_amount,omitempty\""
	Events               []LinkEvent "json:\"events\""
	CreatedAt            time.Time   "json:\"created_at\""
	UpdatedAt            time.Time   "json:\"updated_at\""
}

type LinkEvent struct {
	Version        int64     "json:\"version\""
	Outcome        string    "json:\"outcome\""
	Rationale      string    "json:\"rationale\""
	Actor          string    "json:\"actor\""
	SnapshotHash   string    "json:\"snapshot_hash,omitempty\""
	ReadbackAmount string    "json:\"readback_amount,omitempty\""
	CreatedAt      time.Time "json:\"created_at\""
}

type Event struct {
	Version   int64           "json:\"version\""
	Type      string          "json:\"type\""
	Actor     string          "json:\"actor\""
	Details   json.RawMessage "json:\"details,omitempty\""
	CreatedAt time.Time       "json:\"created_at\""
}

type CommandResult struct {
	ID        string "json:\"id\""
	Version   int64  "json:\"version\""
	State     string "json:\"state\""
	RequestID string "json:\"request_id,omitempty\""
}

type CreateRequest struct {
	TenantID             string
	AllocationID         string
	ExternalSystem       string
	ExternalEntityID     string
	ExternalSnapshotHash string
	Rationale            string
	Actor                string
	IdempotencyKey       string
}

type RefreshExternalSnapshotRequest struct {
	TenantID                    string
	ReconciliationID            string
	ExpectedVersion             int64
	ExpectedCurrentSnapshotHash string
	SnapshotHash                string
	Rationale                   string
	Actor                       string
	IdempotencyKey              string
}

type AddEvidenceRequest struct {
	TenantID                    string
	ReconciliationID            string
	ExpectedVersion             int64
	ExpectedCurrentSnapshotHash string
	ObservationID               string
	ExternalLocator             json.RawMessage
	Rationale                   string
	Actor                       string
	IdempotencyKey              string
}

type ProposeRequest struct {
	TenantID         string
	ReconciliationID string
	ExpectedVersion  int64
	Amount           string
	Rationale        string
	EvidenceIDs      []string
	Divergences      []Divergence
	Actor            string
	IdempotencyKey   string
}

type DecideRequest struct {
	TenantID         string
	ReconciliationID string
	ExpectedVersion  int64
	Decision         string
	Rationale        string
	Actor            string
	IdempotencyKey   string
}

type CreateExternalLinkRequest struct {
	TenantID             string
	ReconciliationID     string
	ExpectedVersion      int64
	Amount               string
	ExpectedSnapshotHash string
	Actor                string
	IdempotencyKey       string
}

type RecordExternalResultRequest struct {
	TenantID                    string
	LinkID                      string
	ExpectedVersion             int64
	Outcome                     string
	ExpectedCurrentSnapshotHash string
	SnapshotHash                string
	ReadbackAmount              string
	NoEffectConfirmed           bool
	Rationale                   string
	Actor                       string
	IdempotencyKey              string
}

type RevokeExternalLinkRequest struct {
	TenantID        string
	LinkID          string
	ExpectedVersion int64
	Rationale       string
	Actor           string
	IdempotencyKey  string
}

func (request CreateRequest) Validate() error {
	if !validUUID(request.TenantID) || !validUUID(request.AllocationID) ||
		!systemPattern.MatchString(request.ExternalSystem) || !validText(request.ExternalEntityID, 512) ||
		!hashPattern.MatchString(request.ExternalSnapshotHash) || !validText(request.Rationale, 4000) ||
		!validActor(request.Actor) || !validIdempotencyKey(request.IdempotencyKey) {
		return ErrInvalid
	}
	return nil
}

func (request RefreshExternalSnapshotRequest) Validate() error {
	if !validUUID(request.TenantID) || !validUUID(request.ReconciliationID) || request.ExpectedVersion < 1 ||
		!hashPattern.MatchString(request.ExpectedCurrentSnapshotHash) || !hashPattern.MatchString(request.SnapshotHash) || !validText(request.Rationale, 4000) ||
		!validActor(request.Actor) || !validIdempotencyKey(request.IdempotencyKey) {
		return ErrInvalid
	}
	return nil
}

func (request AddEvidenceRequest) Validate() error {
	if !validUUID(request.TenantID) || !validUUID(request.ReconciliationID) || request.ExpectedVersion < 1 ||
		!hashPattern.MatchString(request.ExpectedCurrentSnapshotHash) ||
		(request.ObservationID != "" && !validUUID(request.ObservationID)) ||
		(request.ObservationID == "" && len(request.ExternalLocator) == 0) ||
		!validExternalLocator(request.ExternalLocator) || !validText(request.Rationale, 4000) ||
		!validActor(request.Actor) || !validIdempotencyKey(request.IdempotencyKey) {
		return ErrInvalid
	}
	return nil
}

func (request ProposeRequest) Validate() error {
	if !validUUID(request.TenantID) || !validUUID(request.ReconciliationID) || request.ExpectedVersion < 1 ||
		(request.Amount != "" && !validAmount(request.Amount, true)) || !validText(request.Rationale, 4000) ||
		len(request.EvidenceIDs) == 0 || len(request.EvidenceIDs) > 100 ||
		len(request.Divergences) > 50 || !validActor(request.Actor) || !validIdempotencyKey(request.IdempotencyKey) {
		return ErrInvalid
	}
	seen := make(map[string]struct{}, len(request.EvidenceIDs))
	for _, id := range request.EvidenceIDs {
		if !validUUID(id) {
			return ErrInvalid
		}
		if _, exists := seen[strings.ToLower(id)]; exists {
			return ErrInvalid
		}
		seen[strings.ToLower(id)] = struct{}{}
	}
	for _, divergence := range request.Divergences {
		if !fieldPattern.MatchString(divergence.Field) || !validText(divergence.InternalValue, 512) ||
			!validText(divergence.ExternalValue, 512) {
			return ErrInvalid
		}
	}
	return nil
}

func (request DecideRequest) Validate() error {
	if !validUUID(request.TenantID) || !validUUID(request.ReconciliationID) || request.ExpectedVersion < 1 ||
		(request.Decision != "approve" && request.Decision != "reject") ||
		!validText(request.Rationale, 4000) || !validActor(request.Actor) || !validIdempotencyKey(request.IdempotencyKey) {
		return ErrInvalid
	}
	return nil
}

func (request CreateExternalLinkRequest) Validate() error {
	if !validUUID(request.TenantID) || !validUUID(request.ReconciliationID) || request.ExpectedVersion < 1 ||
		!validAmount(request.Amount, false) || !hashPattern.MatchString(request.ExpectedSnapshotHash) ||
		!validActor(request.Actor) || !validIdempotencyKey(request.IdempotencyKey) {
		return ErrInvalid
	}
	return nil
}

func (request RecordExternalResultRequest) Validate() error {
	if !validUUID(request.TenantID) || !validUUID(request.LinkID) || request.ExpectedVersion < 1 ||
		(request.Outcome != "applied" && request.Outcome != "failed" && request.Outcome != "reversed") ||
		(request.Outcome == "failed" && !request.NoEffectConfirmed) ||
		(request.Outcome != "failed" && request.NoEffectConfirmed) ||
		(request.SnapshotHash != "" && !hashPattern.MatchString(request.SnapshotHash)) ||
		(request.ReadbackAmount != "" && !validAmount(request.ReadbackAmount, true)) ||
		(request.Outcome == "failed" && request.Rationale == "") ||
		!validText(request.Rationale, 4000) || !validActor(request.Actor) || !validIdempotencyKey(request.IdempotencyKey) {
		return ErrInvalid
	}
	if request.ReadbackAmount != "" && request.SnapshotHash == "" {
		return ErrInvalid
	}
	if request.ExpectedCurrentSnapshotHash != "" && !hashPattern.MatchString(request.ExpectedCurrentSnapshotHash) {
		return ErrInvalid
	}
	if request.SnapshotHash != "" && !hashPattern.MatchString(request.ExpectedCurrentSnapshotHash) {
		return ErrInvalid
	}
	if request.Outcome == "reversed" {
		if request.SnapshotHash == "" || request.ReadbackAmount == "" {
			return ErrInvalid
		}
		comparison, err := CompareAmounts(request.ReadbackAmount, "0.00")
		if err != nil || comparison != 0 {
			return ErrInvalid
		}
	}
	return nil
}

func (request RevokeExternalLinkRequest) Validate() error {
	if !validUUID(request.TenantID) || !validUUID(request.LinkID) || request.ExpectedVersion < 1 ||
		!validText(request.Rationale, 4000) || !validActor(request.Actor) || !validIdempotencyKey(request.IdempotencyKey) {
		return ErrInvalid
	}
	return nil
}

func CompareAmounts(left, right string) (int, error) {
	leftMinor, err := amountMinorUnits(left)
	if err != nil {
		return 0, err
	}
	rightMinor, err := amountMinorUnits(right)
	if err != nil {
		return 0, err
	}
	return leftMinor.Cmp(rightMinor), nil
}

func amountMinorUnits(value string) (*big.Int, error) {
	parsed, err := financial.ParseAmount(value)
	if err != nil {
		return nil, ErrInvalid
	}
	parts := strings.Split(parsed.String(), ".")
	whole, ok := new(big.Int).SetString(parts[0], 10)
	if !ok {
		return nil, ErrInvalid
	}
	whole.Mul(whole, big.NewInt(100))
	fraction, ok := new(big.Int).SetString(parts[1], 10)
	if !ok {
		return nil, ErrInvalid
	}
	return whole.Add(whole, fraction), nil
}

func validAmount(value string, allowZero bool) bool {
	parsed, err := financial.ParseAmount(value)
	if err != nil {
		return false
	}
	if allowZero {
		return true
	}
	minor, err := amountMinorUnits(parsed.String())
	return err == nil && minor.Sign() > 0
}

func validExternalLocator(value json.RawMessage) bool {
	if len(value) == 0 {
		return true
	}
	if len(value) > 4096 {
		return false
	}
	var locator map[string]json.RawMessage
	return json.Unmarshal(value, &locator) == nil && locator != nil
}

func validUUID(value string) bool { return uuidPattern.MatchString(value) }

func validIdempotencyKey(value string) bool { return idempotencyKeyPattern.MatchString(value) }

func validActor(value string) bool { return validText(value, 255) }

func validText(value string, max int) bool {
	return value == strings.TrimSpace(value) && strings.TrimSpace(value) != "" && len(value) <= max &&
		!strings.ContainsAny(value, "\x00\r\n")
}
