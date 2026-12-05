package syncjobs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	ErrInvalid             = errors.New("invalid sync job")
	ErrNotFound            = errors.New("sync job not found")
	ErrLeaseLost           = errors.New("sync partition lease lost")
	ErrIdempotencyConflict = errors.New("sync run key reused with different request")
	ErrQueueFull           = errors.New("sync queue admission limit reached")
	ErrRetryExhausted      = errors.New("sync partition retry limit exhausted")
	sourceIDPattern        = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)
	datasetIDPattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	tenantIDPattern        = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

const (
	DefaultMaxActivePartitionsPerSource = 5000
	DefaultMaxActivePartitionsPerTenant = 1000
	MaxSyncAttempts                     = 3
)

type RunStatus string

const (
	RunQueued     RunStatus = "queued"
	RunRunning    RunStatus = "running"
	RunRetryWait  RunStatus = "retry_wait"
	RunSucceeded  RunStatus = "succeeded"
	RunFailed     RunStatus = "failed"
	RunDeadLetter RunStatus = "dead_letter"
)

type PartitionStatus string

const (
	PartitionQueued     PartitionStatus = "queued"
	PartitionRunning    PartitionStatus = "running"
	PartitionRetryWait  PartitionStatus = "retry_wait"
	PartitionSucceeded  PartitionStatus = "succeeded"
	PartitionFailed     PartitionStatus = "failed"
	PartitionDeadLetter PartitionStatus = "dead_letter"
)

type EnqueueRequest struct {
	SourceID    string
	DatasetID   string
	TenantID    string
	RunKey      string
	Partitions  []string
	Priority    int
	MaxAttempts int
	Coverage    json.RawMessage
}

type Counts struct {
	Input     int64 `json:"input"`
	Accepted  int64 `json:"accepted"`
	Rejected  int64 `json:"rejected"`
	Ignored   int64 `json:"ignored"`
	Duplicate int64 `json:"duplicate"`
	Published int64 `json:"published"`
}

func (c Counts) Validate() error {
	if c.Input < 0 || c.Accepted < 0 || c.Rejected < 0 || c.Ignored < 0 || c.Duplicate < 0 || c.Published < 0 || c.Published > c.Accepted {
		return ErrInvalid
	}
	return nil
}

func (c Counts) Add(other Counts) Counts {
	return Counts{
		Input: c.Input + other.Input, Accepted: c.Accepted + other.Accepted,
		Rejected: c.Rejected + other.Rejected, Ignored: c.Ignored + other.Ignored,
		Duplicate: c.Duplicate + other.Duplicate, Published: c.Published + other.Published,
	}
}

type Run struct {
	ID             string              `json:"id"`
	SourceID       string              `json:"source_id"`
	DatasetID      string              `json:"dataset_id"`
	TenantID       string              `json:"tenant_id,omitempty"`
	RunKey         string              `json:"run_key"`
	Status         RunStatus           `json:"status"`
	Priority       int                 `json:"priority"`
	MaxAttempts    int                 `json:"max_attempts"`
	PartitionCount int                 `json:"partition_count"`
	Partitions     []PartitionProgress `json:"partitions"`
	Counts         Counts              `json:"counts"`
	Coverage       json.RawMessage     `json:"coverage"`
	LastErrorCode  string              `json:"last_error_code,omitempty"`
	CreatedAt      time.Time           `json:"created_at"`
	StartedAt      *time.Time          `json:"started_at,omitempty"`
	FinishedAt     *time.Time          `json:"finished_at,omitempty"`
}

type PartitionProgress struct {
	ID             string          `json:"id"`
	Key            string          `json:"key"`
	Status         PartitionStatus `json:"status"`
	Attempts       int             `json:"attempts"`
	MaxAttempts    int             `json:"max_attempts"`
	LastHTTPStatus *int            `json:"last_http_status,omitempty"`
	LastErrorCode  string          `json:"last_error_code,omitempty"`
	AvailableAt    time.Time       `json:"available_at"`
	StartedAt      *time.Time      `json:"started_at,omitempty"`
	FinishedAt     *time.Time      `json:"finished_at,omitempty"`
}

type Claim struct {
	RunID        string
	PartitionID  string
	SourceID     string
	DatasetID    string
	TenantID     string
	RunKey       string
	PartitionKey string
	WorkerID     string
	Attempt      int
	MaxAttempts  int
	Cursor       json.RawMessage
	LeaseUntil   time.Time
}

type Result struct {
	NextCursor json.RawMessage
	Counts     Counts
}

// AttemptError describes an upstream or parsing failure without retaining a
// response body, credentials, or other source-controlled text.
type AttemptError struct {
	Code       string
	HTTPStatus int
	RetryAfter time.Duration
}

func (e AttemptError) Error() string {
	if e.Code != "" {
		return "sync attempt failed: " + e.Code
	}
	return "sync attempt failed"
}

func (e AttemptError) Retryable() bool {
	return e.HTTPStatus == 408 || e.HTTPStatus == 425 || e.HTTPStatus == 429 || e.HTTPStatus >= 500
}

type FailureResult struct {
	Status      PartitionStatus
	RunStatus   RunStatus
	Attempt     int
	NextAttempt time.Time
}

type ClaimLimits struct {
	MaxPerSource int
	MaxPerTenant int
}

type AdmissionLimits struct {
	MaxActivePartitionsPerSource int
	MaxActivePartitionsPerTenant int
}

type AdapterKey struct {
	SourceID  string
	DatasetID string
}

func (r EnqueueRequest) Validate() error {
	if !sourceIDPattern.MatchString(r.SourceID) || !datasetIDPattern.MatchString(r.DatasetID) ||
		(r.TenantID != "" && !tenantIDPattern.MatchString(r.TenantID)) ||
		!validToken(r.RunKey, 200) || len(r.Partitions) == 0 || len(r.Partitions) > 1000 || r.Priority < 0 || r.Priority > 9 ||
		r.MaxAttempts < 1 || r.MaxAttempts > MaxSyncAttempts {
		return ErrInvalid
	}
	seen := make(map[string]struct{}, len(r.Partitions))
	for _, partition := range r.Partitions {
		if !validToken(partition, 512) {
			return ErrInvalid
		}
		if _, exists := seen[partition]; exists {
			return ErrInvalid
		}
		seen[partition] = struct{}{}
	}
	coverage := r.Coverage
	if len(coverage) == 0 {
		coverage = json.RawMessage(`{}`)
	}
	if !validJSONObject(coverage, 64<<10) {
		return ErrInvalid
	}
	return nil
}

func (c Claim) Validate() error {
	if c.RunID == "" || c.PartitionID == "" || c.WorkerID == "" ||
		!validToken(c.WorkerID, 128) || !validToken(c.PartitionKey, 512) || c.Attempt < 1 || c.MaxAttempts < 1 ||
		len(c.Cursor) == 0 || len(c.Cursor) > 64<<10 || !json.Valid(c.Cursor) {
		return ErrInvalid
	}
	return nil
}

func (r Result) Validate() error {
	if r.Counts.Validate() != nil || len(r.NextCursor) == 0 || len(r.NextCursor) > 64<<10 || !validJSONObject(r.NextCursor, 64<<10) {
		return ErrInvalid
	}
	return nil
}

func RequestHash(r EnqueueRequest) (string, error) {
	partitions := append([]string(nil), r.Partitions...)
	sort.Strings(partitions)
	coverage := r.Coverage
	if len(coverage) == 0 {
		coverage = json.RawMessage(`{}`)
	}
	canonicalCoverage, err := canonicalJSON(coverage)
	if err != nil {
		return "", ErrInvalid
	}
	value, err := json.Marshal(struct {
		SourceID    string          `json:"source_id"`
		DatasetID   string          `json:"dataset_id"`
		TenantID    string          `json:"tenant_id"`
		RunKey      string          `json:"run_key"`
		Partitions  []string        `json:"partitions"`
		Priority    int             `json:"priority"`
		MaxAttempts int             `json:"max_attempts"`
		Coverage    json.RawMessage `json:"coverage"`
	}{r.SourceID, r.DatasetID, r.TenantID, r.RunKey, partitions, r.Priority, r.MaxAttempts, canonicalCoverage})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:]), nil
}

func Backoff(runID, partitionKey string, attempt int, retryAfter time.Duration) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	exponent := attempt - 1
	if exponent > 10 {
		exponent = 10
	}
	base := 1 * time.Second * time.Duration(1<<exponent)
	if base > 5*time.Minute {
		base = 5 * time.Minute
	}
	seed := sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d", runID, partitionKey, attempt)))
	// Stable per run/partition/attempt jitter keeps retries spread out while
	// making state transitions and tests deterministic.
	jitterPermille := int(seed[0])%401 - 200
	base += time.Duration(int64(base) * int64(jitterPermille) / 1000)
	if retryAfter > base {
		base = retryAfter
	}
	if base > 24*time.Hour {
		return 24 * time.Hour
	}
	if base < 0 {
		return 0
	}
	return base
}

func validToken(value string, max int) bool {
	return value != "" && len(value) <= max && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\x00\r\n")
}

func validJSONObject(value []byte, max int) bool {
	if len(value) == 0 || len(value) > max || !json.Valid(value) {
		return false
	}
	var object map[string]json.RawMessage
	return json.Unmarshal(value, &object) == nil && object != nil
}

func canonicalJSON(value []byte) ([]byte, error) {
	var decoded any
	if err := json.Unmarshal(value, &decoded); err != nil {
		return nil, err
	}
	return json.Marshal(decoded)
}
