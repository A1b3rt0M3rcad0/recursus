package queries

import (
	"context"
	"errors"
	"testing"
)

type traceRepository struct {
	fakeRepository
	trace AmendmentTrace
	err   error
}

func (repository traceRepository) Trace(context.Context, string, string) (AmendmentTrace, error) {
	return repository.trace, repository.err
}

func TestTraceRejectsInvalidRequestsAndReturnsInitializedCollections(t *testing.T) {
	service := NewService(&traceRepository{})
	if _, err := service.Trace(context.Background(), "not-a-uuid", ""); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("invalid amendment ID error = %v", err)
	}
	if _, err := service.Trace(nil, "123e4567-e89b-42d3-a456-426614174000", ""); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("nil context error = %v", err)
	}
	if _, err := service.Trace(context.Background(), "123e4567-e89b-42d3-a456-426614174000", "123"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("invalid municipality error = %v", err)
	}
	if _, err := NewService(&fakeRepository{}).Trace(context.Background(), "123e4567-e89b-42d3-a456-426614174000", ""); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("repository without trace support error = %v", err)
	}

	trace, err := service.Trace(context.Background(), "123e4567-e89b-42d3-a456-426614174000", "4207304")
	if err != nil {
		t.Fatalf("empty trace error = %v", err)
	}
	if trace.Authors == nil || trace.Instruments == nil || trace.Transfers == nil || trace.Events == nil || trace.Documents == nil || trace.History == nil || trace.Sources == nil {
		t.Fatalf("empty trace collections must be arrays: %#v", trace)
	}
}

func TestTracePropagatesRepositoryErrors(t *testing.T) {
	want := errors.New("trace database unavailable")
	service := NewService(&traceRepository{err: want})
	if _, err := service.Trace(context.Background(), "123e4567-e89b-42d3-a456-426614174000", ""); !errors.Is(err, want) {
		t.Fatalf("trace error = %v, want %v", err, want)
	}
}
