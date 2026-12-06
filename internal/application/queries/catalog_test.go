package queries

import (
	"context"
	"errors"
	"testing"
	"time"
)

type traceCatalogRepoStub struct {
	kind, afterID, status string
	filters               Filters
	limit                 int
	snapshot              TraceCatalogSnapshot
	err                   error
}

func (stub *traceCatalogRepoStub) Search(context.Context, Filters, *Position, int) (Snapshot, error) {
	return Snapshot{}, nil
}

func (stub *traceCatalogRepoStub) TraceCatalog(_ context.Context, kind TraceCatalogKind, resourceID, status string, filters Filters, afterID string, limit int) (TraceCatalogSnapshot, error) {
	if resourceID != "" {
		stub.err = errors.New("unexpected detail id")
	}
	stub.kind, stub.status, stub.filters, stub.afterID, stub.limit = string(kind), status, filters, afterID, limit
	return stub.snapshot, stub.err
}

func TestTraceCatalogUsesNormalizedFilterBoundPagination(t *testing.T) {
	repository := &traceCatalogRepoStub{snapshot: TraceCatalogSnapshot{
		Items:   []TraceCatalogItem{{ID: "123e4567-e89b-42d3-a456-426614174000", CursorID: "123e4567-e89b-42d3-a456-426614174000"}},
		HasMore: true, AsOf: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
	}}
	service := NewService(repository)
	request := TraceCatalogRequest{Kind: TraceCatalogInstruments, ResourceStatus: " ACTIVE ", Filters: Filters{Municipality: "4207304", Query: " São José "}, Limit: 1}
	first, err := service.TraceCatalog(context.Background(), request)
	if err != nil || first.Kind != TraceCatalogInstruments || first.NextCursor == "" || len(first.Items) != 1 ||
		repository.status != "active" || repository.filters.Query != "sao jose" || repository.limit != 1 {
		t.Fatalf("first catalog page was not normalized and paged: result=%#v repository=%#v err=%v", first, repository, err)
	}
	repository.snapshot = TraceCatalogSnapshot{Items: []TraceCatalogItem{}, AsOf: first.AsOf}
	request.Filters.Query = "SAO JOSE"
	request.Cursor = first.NextCursor
	if _, err := service.TraceCatalog(context.Background(), request); err != nil || repository.afterID != "123e4567-e89b-42d3-a456-426614174000" {
		t.Fatalf("equivalent normalized filters did not accept the cursor: after=%q err=%v", repository.afterID, err)
	}
	request.Filters.Query = "different"
	if _, err := service.TraceCatalog(context.Background(), request); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cursor was accepted for different filters: %v", err)
	}
}

func TestTraceCatalogRejectsInvalidStatusKindCursorAndLimit(t *testing.T) {
	service := NewService(&traceCatalogRepoStub{})
	for name, request := range map[string]TraceCatalogRequest{
		"unknown kind":              {Kind: "accountability"},
		"invalid instrument status": {Kind: TraceCatalogInstruments, ResourceStatus: "posted"},
		"status on authors":         {Kind: TraceCatalogAuthors, ResourceStatus: "active"},
		"wrong event status":        {Kind: TraceCatalogEvents, ResourceStatus: "authorized"},
		"oversized page":            {Kind: TraceCatalogEvents, Limit: MaxPageSize + 1},
		"malformed cursor":          {Kind: TraceCatalogEvents, Cursor: "not-a-cursor"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := service.TraceCatalog(context.Background(), request); !errors.Is(err, ErrInvalidRequest) && !errors.Is(err, ErrInvalidCursor) {
				t.Fatalf("invalid catalog request returned %v", err)
			}
		})
	}
}
