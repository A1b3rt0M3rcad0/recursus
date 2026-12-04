package audit

import (
	"context"
	"errors"
)

type Outcome string

const (
	OutcomeAllowed Outcome = "allowed"
	OutcomeDenied  Outcome = "denied"
	OutcomeError   Outcome = "error"
)

type Event struct {
	RequestID    string
	Transport    string
	ActorSubject string
	ActorType    string
	TenantID     string
	Action       string
	ResourceType string
	ResourceID   string
	Outcome      Outcome
	ReasonCode   string
}

var ErrInvalidEvent = errors.New("invalid audit event")

type Sink interface {
	Record(context.Context, Event) error
}
