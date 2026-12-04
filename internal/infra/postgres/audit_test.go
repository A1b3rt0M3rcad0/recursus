package postgres

import (
	"testing"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
)

func TestAuditEventValidationRejectsControlCharactersAndUnknownValues(t *testing.T) {
	event := audit.Event{
		RequestID: "0123456789abcdef0123456789abcdef", Transport: "rest", ActorSubject: "user-123",
		ActorType: string(authorization.ActorUser), TenantID: "11111111-1111-4111-8111-111111111111",
		Action: "tenant.read", ResourceType: "tenant", ResourceID: "11111111-1111-4111-8111-111111111111",
		Outcome: audit.OutcomeAllowed, ReasonCode: "success",
	}
	if !validAuditEvent(event) {
		t.Fatal("valid audit event was rejected")
	}
	event.ActorSubject = "user-123\nforged-entry"
	if validAuditEvent(event) {
		t.Fatal("audit event accepted a subject with a control character")
	}
	event.ActorSubject = "user-123"
	event.ReasonCode = "arbitrary internal error"
	if validAuditEvent(event) {
		t.Fatal("audit event accepted an unrestricted reason value")
	}
}
