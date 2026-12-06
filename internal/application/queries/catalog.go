package queries

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"time"
)

type TraceCatalogKind string

const (
	TraceCatalogInstruments TraceCatalogKind = "instruments"
	TraceCatalogAuthors     TraceCatalogKind = "authors"
	TraceCatalogTransfers   TraceCatalogKind = "transfers"
	TraceCatalogEvents      TraceCatalogKind = "events"
)

type TraceCatalogRequest struct {
	Kind           TraceCatalogKind
	ResourceID     string
	ResourceStatus string
	Filters        Filters
	Limit          int
	Cursor         string
}

type TraceCatalogItem struct {
	ID                  string     `json:"id"`
	RelationID          string     `json:"relation_id"`
	Label               string     `json:"label"`
	Kind                string     `json:"kind"`
	Namespace           string     `json:"namespace"`
	AmendmentID         string     `json:"amendment_id"`
	AmendmentCode       string     `json:"amendment_code"`
	BudgetYear          int        `json:"budget_year"`
	MunicipalityIBGE    *string    `json:"municipality_ibge,omitempty"`
	Status              string     `json:"status"`
	Phase               string     `json:"phase,omitempty"`
	Stage               string     `json:"stage,omitempty"`
	Date                *time.Time `json:"date,omitempty"`
	Amount              *string    `json:"amount,omitempty"`
	RelatedID           *string    `json:"related_id,omitempty"`
	RelatedLabel        *string    `json:"related_label,omitempty"`
	SourceObservationID *string    `json:"source_observation_id,omitempty"`
	SourceID            *string    `json:"source_id,omitempty"`
	CursorID            string     `json:"-"`
}

type TraceCatalogSnapshot struct {
	Items   []TraceCatalogItem
	HasMore bool
	AsOf    time.Time
}

type TraceCatalogResult struct {
	Kind       TraceCatalogKind   `json:"kind"`
	Items      []TraceCatalogItem `json:"items"`
	NextCursor string             `json:"next_cursor"`
	AsOf       time.Time          `json:"as_of"`
}

type TraceCatalogRepository interface {
	TraceCatalog(context.Context, TraceCatalogKind, string, string, Filters, string, int) (TraceCatalogSnapshot, error)
}

type traceCatalogCursor struct {
	Version    int              `json:"v"`
	Kind       TraceCatalogKind `json:"kind"`
	Status     string           `json:"status"`
	ID         string           `json:"id"`
	FilterHash string           `json:"filters"`
}

func (service Service) TraceCatalog(ctx context.Context, request TraceCatalogRequest) (TraceCatalogResult, error) {
	if ctx == nil || !validTraceCatalogKind(request.Kind) ||
		request.ResourceID != "" && !uuidPattern.MatchString(strings.TrimSpace(request.ResourceID)) {
		return TraceCatalogResult{}, ErrInvalidRequest
	}
	filters, err := NormalizeFilters(request.Filters)
	if err != nil {
		return TraceCatalogResult{}, err
	}
	status := strings.ToLower(strings.TrimSpace(request.ResourceStatus))
	if !validTraceCatalogStatus(request.Kind, status) {
		return TraceCatalogResult{}, ErrInvalidRequest
	}
	limit := request.Limit
	if limit == 0 {
		limit = DefaultPageSize
	}
	if limit < 1 || limit > MaxPageSize {
		return TraceCatalogResult{}, ErrInvalidRequest
	}
	repository, ok := service.repository.(TraceCatalogRepository)
	if !ok || service.repository == nil {
		return TraceCatalogResult{}, ErrInvalidRequest
	}
	afterID := ""
	if request.Cursor != "" {
		afterID, err = decodeTraceCatalogCursor(request.Cursor, request.Kind, status, filters)
		if err != nil {
			return TraceCatalogResult{}, err
		}
	}
	snapshot, err := repository.TraceCatalog(ctx, request.Kind, strings.ToLower(strings.TrimSpace(request.ResourceID)), status, filters, afterID, limit)
	if err != nil {
		return TraceCatalogResult{}, err
	}
	if snapshot.Items == nil {
		snapshot.Items = []TraceCatalogItem{}
	}
	result := TraceCatalogResult{Kind: request.Kind, Items: snapshot.Items, AsOf: snapshot.AsOf.UTC()}
	if snapshot.HasMore && len(snapshot.Items) > 0 {
		result.NextCursor, err = encodeTraceCatalogCursor(request.Kind, status, filters, snapshot.Items[len(snapshot.Items)-1].CursorID)
		if err != nil {
			return TraceCatalogResult{}, ErrInvalidCursor
		}
	}
	return result, nil
}

func validTraceCatalogKind(kind TraceCatalogKind) bool {
	switch kind {
	case TraceCatalogInstruments, TraceCatalogAuthors, TraceCatalogTransfers, TraceCatalogEvents:
		return true
	default:
		return false
	}
}

func validTraceCatalogStatus(kind TraceCatalogKind, status string) bool {
	if status == "" {
		return true
	}
	switch kind {
	case TraceCatalogInstruments:
		return status == "proposed" || status == "signed" || status == "active" || status == "expired" || status == "closed" || status == "cancelled" || status == "unknown"
	case TraceCatalogEvents:
		return status == "planned" || status == "committed" || status == "liquidated" || status == "paid" || status == "received" || status == "reversed" || status == "unknown"
	default:
		return false
	}
}

func encodeTraceCatalogCursor(kind TraceCatalogKind, status string, filters Filters, id string) (string, error) {
	if !uuidPattern.MatchString(id) {
		return "", ErrInvalidCursor
	}
	hash, err := traceCatalogFilterDigest(kind, status, filters)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(traceCatalogCursor{Version: CursorVersion, Kind: kind, Status: status, ID: strings.ToLower(id), FilterHash: hash})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

func decodeTraceCatalogCursor(cursor string, kind TraceCatalogKind, status string, filters Filters) (string, error) {
	if len(cursor) == 0 || len(cursor) > 1024 {
		return "", ErrInvalidCursor
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", ErrInvalidCursor
	}
	var payload traceCatalogCursor
	decoder := json.NewDecoder(strings.NewReader(string(decoded)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || payload.Version != CursorVersion || payload.Kind != kind || payload.Status != status || !uuidPattern.MatchString(payload.ID) {
		return "", ErrInvalidCursor
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return "", ErrInvalidCursor
	}
	hash, err := traceCatalogFilterDigest(kind, status, filters)
	if err != nil || payload.FilterHash != hash {
		return "", ErrInvalidCursor
	}
	return strings.ToLower(payload.ID), nil
}

func traceCatalogFilterDigest(kind TraceCatalogKind, status string, filters Filters) (string, error) {
	encoded, err := json.Marshal(struct {
		Kind   TraceCatalogKind `json:"kind"`
		Status string           `json:"status"`
		Filter Filters          `json:"filters"`
	}{Kind: kind, Status: status, Filter: filters})
	if err != nil {
		return "", err
	}
	// Reuse the stable SHA-256 representation used by amendment cursors.
	return filterDigest(Filters{Query: string(encoded)})
}
