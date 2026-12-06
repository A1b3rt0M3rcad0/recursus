package queries

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/financial"
	"golang.org/x/text/unicode/norm"
)

var (
	ErrInvalidRequest = errors.New("invalid canonical query request")
	ErrInvalidCursor  = errors.New("invalid or stale canonical query cursor")
	uuidPattern       = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	ibgePattern       = regexp.MustCompile(`^[0-9]{7}$`)
	sourceIDPattern   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)
)

const (
	DefaultPageSize = 50
	MaxPageSize     = 100
	MaxQueryRunes   = 250
	CursorVersion   = 1
)

type Filters struct {
	AmendmentID   string     `json:"amendment_id,omitempty"`
	OriginSphere  string     `json:"origin_sphere,omitempty"`
	UF            string     `json:"uf,omitempty"`
	Municipality  string     `json:"municipality_ibge,omitempty"`
	ExerciseFrom  int        `json:"exercise_from,omitempty"`
	ExerciseTo    int        `json:"exercise_to,omitempty"`
	Organization  string     `json:"organization,omitempty"`
	AuthorID      string     `json:"author_id,omitempty"`
	Query         string     `json:"query,omitempty"`
	AmendmentType string     `json:"amendment_type,omitempty"`
	Status        string     `json:"status,omitempty"`
	Beneficiary   string     `json:"beneficiary,omitempty"`
	Object        string     `json:"object,omitempty"`
	SourceID      string     `json:"source_id,omitempty"`
	UpdatedSince  *time.Time `json:"updated_since,omitempty"`
	PeriodFrom    *time.Time `json:"period_from,omitempty"`
	PeriodTo      *time.Time `json:"period_to,omitempty"`
}

type Request struct {
	Filters Filters `json:"filters"`
	Limit   int     `json:"limit,omitempty"`
	Cursor  string  `json:"cursor,omitempty"`
}

type Amendment struct {
	ID                 string       `json:"id"`
	OriginSphere       string       `json:"origin_sphere"`
	OriginJurisdiction string       `json:"origin_jurisdiction"`
	BudgetYear         int          `json:"budget_year"`
	OfficialCode       *string      `json:"official_code,omitempty"`
	ProvisionalKey     *string      `json:"provisional_key,omitempty"`
	Type               *string      `json:"type,omitempty"`
	ObjectOriginal     *string      `json:"object_original,omitempty"`
	Status             string       `json:"status"`
	AuthorizedAmount   *string      `json:"authorized_amount,omitempty"`
	Completeness       string       `json:"completeness"`
	Authors            []Author     `json:"authors"`
	Allocations        []Allocation `json:"allocations"`
	DestinedAmount     *string      `json:"destined_amount,omitempty"`
	Sources            []string     `json:"sources"`
}

type Author struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type Allocation struct {
	ID               string  `json:"id"`
	MunicipalityIBGE *string `json:"municipality_ibge,omitempty"`
	MunicipalityName *string `json:"municipality_name,omitempty"`
	BeneficiaryName  *string `json:"beneficiary_name,omitempty"`
	UF               *string `json:"uf,omitempty"`
	TerritoryRole    string  `json:"territory_role"`
	ObjectOriginal   *string `json:"object_original,omitempty"`
	Amount           *string `json:"allocated_amount,omitempty"`
	Status           string  `json:"status"`
}

type AmountMetric struct {
	Value           *string `json:"value"`
	Currency        string  `json:"currency"`
	Completeness    string  `json:"completeness"`
	KnownRecords    int64   `json:"known_records"`
	EligibleRecords int64   `json:"eligible_records"`
	Attribution     string  `json:"attribution"`
}

type Coverage struct {
	EligibleAllocations int64    `json:"eligible_allocations"`
	OriginPaidComplete  int64    `json:"origin_paid_complete_allocations"`
	OriginPaidPartial   int64    `json:"origin_paid_partial_allocations"`
	OriginPaidUnknown   int64    `json:"origin_paid_unknown_allocations"`
	ReceivedComplete    int64    `json:"received_complete_allocations"`
	ReceivedPartial     int64    `json:"received_partial_allocations"`
	ReceivedUnknown     int64    `json:"received_unknown_allocations"`
	PaidComplete        int64    `json:"paid_complete_allocations"`
	PaidPartial         int64    `json:"paid_partial_allocations"`
	PaidUnknown         int64    `json:"paid_unknown_allocations"`
	PeriodFrom          *string  `json:"period_from,omitempty"`
	PeriodTo            *string  `json:"period_to,omitempty"`
	SourceNamespaces    []string `json:"source_namespaces"`
}

type Metrics struct {
	AmendmentCount   int64        `json:"amendment_count"`
	AuthorCount      int64        `json:"author_count"`
	AllocationCount  int64        `json:"allocation_count"`
	Authorized       AmountMetric `json:"authorized"`
	Destined         AmountMetric `json:"destined"`
	OriginPaid       AmountMetric `json:"origin_paid"`
	LocalReceived    AmountMetric `json:"local_received"`
	LocalPaid        AmountMetric `json:"local_paid"`
	EstimatedBalance AmountMetric `json:"estimated_balance"`
}

type Snapshot struct {
	Items    []Amendment `json:"items"`
	Total    int64       `json:"total"`
	HasMore  bool        `json:"-"`
	AsOf     time.Time   `json:"as_of"`
	Metrics  Metrics     `json:"metrics"`
	Coverage Coverage    `json:"coverage"`
}

type Result struct {
	Items      []Amendment `json:"items"`
	Total      int64       `json:"total"`
	NextCursor string      `json:"next_cursor"`
	AsOf       time.Time   `json:"as_of"`
	Metrics    Metrics     `json:"metrics"`
	Coverage   Coverage    `json:"coverage"`
}

// SeriesRow contains grouped authorized and destined values from the same
// canonical filter set. Financial execution stages remain available through
// the summary endpoint and are not inferred from amendment allocations.
type SeriesRow struct {
	Dimension          string `json:"dimension"`
	Key                string `json:"key"`
	Label              string `json:"label"`
	AmendmentCount     int64  `json:"amendment_count"`
	AuthorizedSum      string `json:"authorized_sum"`
	AuthorizedKnown    int64  `json:"authorized_known"`
	AuthorizedEligible int64  `json:"authorized_eligible"`
	DestinedSum        string `json:"destined_sum"`
	DestinedKnown      int64  `json:"destined_known"`
	DestinedEligible   int64  `json:"destined_eligible"`
}

type SeriesSnapshot struct {
	Rows []SeriesRow `json:"rows"`
	AsOf time.Time   `json:"as_of"`
}

type SeriesPoint struct {
	Dimension      string       `json:"dimension"`
	Key            string       `json:"key"`
	Label          string       `json:"label"`
	AmendmentCount int64        `json:"amendment_count"`
	Authorized     AmountMetric `json:"authorized"`
	Destined       AmountMetric `json:"destined"`
}

type SeriesResult struct {
	Items []SeriesPoint `json:"items"`
	AsOf  time.Time     `json:"as_of"`
}

type Position struct {
	BudgetYear int
	ID         string
}

type Repository interface {
	Search(context.Context, Filters, *Position, int) (Snapshot, error)
}

type SeriesRepository interface {
	Series(context.Context, Filters) (SeriesSnapshot, error)
}

type Service struct{ repository Repository }

func NewService(repository Repository) Service { return Service{repository: repository} }

func (service Service) Search(ctx context.Context, request Request) (Result, error) {
	filters, err := NormalizeFilters(request.Filters)
	if err != nil || ctx == nil || service.repository == nil {
		return Result{}, ErrInvalidRequest
	}
	limit := request.Limit
	if limit == 0 {
		limit = DefaultPageSize
	}
	if limit < 1 || limit > MaxPageSize {
		return Result{}, ErrInvalidRequest
	}
	var position *Position
	if request.Cursor != "" {
		position, err = decodeCursor(request.Cursor, filters)
		if err != nil {
			return Result{}, err
		}
	}
	snapshot, err := service.repository.Search(ctx, filters, position, limit)
	if err != nil {
		return Result{}, err
	}
	if snapshot.Items == nil {
		snapshot.Items = []Amendment{}
	}
	if snapshot.Coverage.SourceNamespaces == nil {
		snapshot.Coverage.SourceNamespaces = []string{}
	}
	snapshot.Metrics.EstimatedBalance = estimateBalance(snapshot.Metrics.LocalReceived, snapshot.Metrics.LocalPaid)
	result := Result{
		Items: snapshot.Items, Total: snapshot.Total, AsOf: snapshot.AsOf,
		Metrics: snapshot.Metrics, Coverage: snapshot.Coverage,
	}
	if snapshot.HasMore && len(snapshot.Items) > 0 {
		last := snapshot.Items[len(snapshot.Items)-1]
		result.NextCursor, err = encodeCursor(filters, Position{BudgetYear: last.BudgetYear, ID: last.ID})
		if err != nil {
			return Result{}, ErrInvalidCursor
		}
	}
	return result, nil
}

func (service Service) Series(ctx context.Context, filters Filters) (SeriesResult, error) {
	normalized, err := NormalizeFilters(filters)
	repository, ok := service.repository.(SeriesRepository)
	if err != nil || ctx == nil || !ok {
		return SeriesResult{}, ErrInvalidRequest
	}
	snapshot, err := repository.Series(ctx, normalized)
	if err != nil {
		return SeriesResult{}, err
	}
	result := SeriesResult{Items: make([]SeriesPoint, 0, len(snapshot.Rows)), AsOf: snapshot.AsOf.UTC()}
	for _, row := range snapshot.Rows {
		result.Items = append(result.Items, SeriesPoint{
			Dimension: row.Dimension, Key: row.Key, Label: row.Label, AmendmentCount: row.AmendmentCount,
			Authorized: aggregateAmountMetric(row.AuthorizedSum, row.AuthorizedKnown, row.AuthorizedEligible, "AMENDMENT_AUTHORIZED_AMOUNT_ONCE"),
			Destined:   aggregateAmountMetric(row.DestinedSum, row.DestinedKnown, row.DestinedEligible, "UNIQUE_CURRENT_ALLOCATION_AMOUNT_IN_FILTERED_TERRITORY"),
		})
	}
	return result, nil
}

func aggregateAmountMetric(value string, known, eligible int64, attribution string) AmountMetric {
	metric := AmountMetric{Currency: "BRL", Completeness: "unknown", KnownRecords: known, EligibleRecords: eligible, Attribution: attribution}
	if eligible <= 0 || known <= 0 {
		return metric
	}
	if known == eligible {
		metric.Completeness = "complete"
		metric.Value = optionalMetricValue(value)
	} else {
		metric.Completeness = "partial"
	}
	return metric
}

func optionalMetricValue(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func NormalizeFilters(filters Filters) (Filters, error) {
	return normalizeAndValidate(filters)
}

func normalizeAndValidate(filters Filters) (Filters, error) {
	filters.AmendmentID = strings.ToLower(strings.TrimSpace(filters.AmendmentID))
	if filters.AmendmentID != "" && !uuidPattern.MatchString(filters.AmendmentID) {
		return Filters{}, ErrInvalidRequest
	}
	filters.OriginSphere = strings.ToLower(strings.TrimSpace(filters.OriginSphere))
	if filters.OriginSphere != "" && filters.OriginSphere != "federal" && filters.OriginSphere != "state" && filters.OriginSphere != "municipal" {
		return Filters{}, ErrInvalidRequest
	}
	filters.UF = strings.ToUpper(strings.TrimSpace(filters.UF))
	if filters.UF != "" && !validUF(filters.UF) {
		return Filters{}, ErrInvalidRequest
	}
	filters.Municipality = strings.TrimSpace(filters.Municipality)
	if filters.Municipality != "" && !ibgePattern.MatchString(filters.Municipality) {
		return Filters{}, ErrInvalidRequest
	}
	if filters.ExerciseFrom != 0 && (filters.ExerciseFrom < 1800 || filters.ExerciseFrom > 9999) ||
		filters.ExerciseTo != 0 && (filters.ExerciseTo < 1800 || filters.ExerciseTo > 9999) ||
		filters.ExerciseFrom != 0 && filters.ExerciseTo != 0 && filters.ExerciseFrom > filters.ExerciseTo {
		return Filters{}, ErrInvalidRequest
	}
	filters.Organization = normalizeSearch(filters.Organization)
	filters.Query = normalizeSearch(filters.Query)
	filters.AmendmentType = normalizeSearch(filters.AmendmentType)
	filters.Beneficiary = normalizeSearch(filters.Beneficiary)
	filters.Object = normalizeSearch(filters.Object)
	filters.Status = strings.ToLower(strings.TrimSpace(filters.Status))
	if filters.Status != "" && filters.Status != "proposed" && filters.Status != "authorized" && filters.Status != "blocked" && filters.Status != "cancelled" && filters.Status != "unknown" {
		return Filters{}, ErrInvalidRequest
	}
	filters.SourceID = strings.TrimSpace(filters.SourceID)
	if filters.SourceID != "" && !sourceIDPattern.MatchString(filters.SourceID) {
		return Filters{}, ErrInvalidRequest
	}
	if utf8RuneCount(filters.Organization) > 128 || utf8RuneCount(filters.Query) > MaxQueryRunes ||
		utf8RuneCount(filters.AmendmentType) > 128 || utf8RuneCount(filters.Beneficiary) > 128 || utf8RuneCount(filters.Object) > MaxQueryRunes {
		return Filters{}, ErrInvalidRequest
	}
	filters.AuthorID = strings.ToLower(strings.TrimSpace(filters.AuthorID))
	if filters.AuthorID != "" && !uuidPattern.MatchString(filters.AuthorID) {
		return Filters{}, ErrInvalidRequest
	}
	filters.PeriodFrom = normalizeDate(filters.PeriodFrom)
	filters.PeriodTo = normalizeDate(filters.PeriodTo)
	if filters.UpdatedSince != nil {
		updatedSince := filters.UpdatedSince.UTC()
		filters.UpdatedSince = &updatedSince
	}
	if (filters.PeriodFrom == nil) != (filters.PeriodTo == nil) ||
		filters.PeriodFrom != nil && filters.PeriodFrom.After(*filters.PeriodTo) {
		return Filters{}, ErrInvalidRequest
	}
	return filters, nil
}

func normalizeDate(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	date := time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
	return &date
}

func normalizeSearch(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = norm.NFD.String(value)
	var normalized strings.Builder
	for _, character := range value {
		if unicode.Is(unicode.Mn, character) {
			continue
		}
		normalized.WriteRune(unicode.ToLower(character))
	}
	return strings.Join(strings.Fields(normalized.String()), " ")
}

func utf8RuneCount(value string) int { return len([]rune(value)) }

func validUF(value string) bool {
	switch value {
	case "AC", "AL", "AP", "AM", "BA", "CE", "DF", "ES", "GO", "MA", "MT", "MS", "MG", "PA", "PB", "PR", "PE", "PI", "RJ", "RN", "RS", "RO", "RR", "SC", "SP", "SE", "TO":
		return true
	default:
		return false
	}
}

func filterDigest(filters Filters) (string, error) {
	encoded, err := json.Marshal(filters)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

type cursorPayload struct {
	Version    int    `json:"v"`
	BudgetYear int    `json:"year"`
	ID         string `json:"id"`
	FilterHash string `json:"filters"`
}

func encodeCursor(filters Filters, position Position) (string, error) {
	if position.BudgetYear < 1800 || position.BudgetYear > 9999 || !uuidPattern.MatchString(position.ID) {
		return "", ErrInvalidCursor
	}
	hash, err := filterDigest(filters)
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(cursorPayload{Version: CursorVersion, BudgetYear: position.BudgetYear, ID: strings.ToLower(position.ID), FilterHash: hash})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

func decodeCursor(cursor string, filters Filters) (*Position, error) {
	if len(cursor) == 0 || len(cursor) > 1024 {
		return nil, ErrInvalidCursor
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, ErrInvalidCursor
	}
	var payload cursorPayload
	decoder := json.NewDecoder(strings.NewReader(string(decoded)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || payload.Version != CursorVersion ||
		payload.BudgetYear < 1800 || payload.BudgetYear > 9999 || !uuidPattern.MatchString(payload.ID) {
		return nil, ErrInvalidCursor
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return nil, ErrInvalidCursor
	}
	hash, err := filterDigest(filters)
	if err != nil || payload.FilterHash != hash {
		return nil, ErrInvalidCursor
	}
	return &Position{BudgetYear: payload.BudgetYear, ID: strings.ToLower(payload.ID)}, nil
}

func estimateBalance(received, paid AmountMetric) AmountMetric {
	result := AmountMetric{Currency: "BRL", Completeness: "unknown", KnownRecords: 0, EligibleRecords: max(received.EligibleRecords, paid.EligibleRecords), Attribution: "LOCAL_RECEIVED_MINUS_LOCAL_PAID_SAME_SCOPE_AND_PERIOD"}
	if received.Completeness == "partial" || paid.Completeness == "partial" {
		result.Completeness = "partial"
		result.KnownRecords = min(received.KnownRecords, paid.KnownRecords)
	}
	if received.Completeness != "complete" || paid.Completeness != "complete" || received.Value == nil || paid.Value == nil {
		return result
	}
	receivedAmount, err := financial.ParseAmount(*received.Value)
	if err != nil {
		return result
	}
	paidAmount, err := financial.ParseAmount(*paid.Value)
	if err != nil {
		return result
	}
	balance, err := receivedAmount.Subtract(paidAmount)
	if err != nil {
		return result
	}
	value := string(balance)
	result.Value = &value
	result.Completeness = "complete"
	result.KnownRecords = min(received.KnownRecords, paid.KnownRecords)
	return result
}
