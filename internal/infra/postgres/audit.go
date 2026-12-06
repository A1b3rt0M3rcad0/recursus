package postgres

import (
	"context"
	"regexp"
	"strings"
	"unicode"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	auditRequestID = regexp.MustCompile(`^[a-f0-9]{32}$`)
	auditUUID      = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	auditCode      = regexp.MustCompile(`^[a-z][a-z0-9_.:-]{0,63}$`)
)

type AuditStore struct {
	pool *pgxpool.Pool
}

func NewAuditStore(pool *pgxpool.Pool) AuditStore {
	return AuditStore{pool: pool}
}

func (store AuditStore) Record(ctx context.Context, event audit.Event) error {
	if !validAuditEvent(event) {
		return audit.ErrInvalidEvent
	}
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return err
	}
	if err := recordAuditInTx(ctx, tx, event); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func recordAuditInTx(ctx context.Context, tx pgx.Tx, event audit.Event) error {
	if !validAuditEvent(event) {
		return audit.ErrInvalidEvent
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO audit_event
		 (request_id, transport, actor_sub, actor_type, tenant_id, action, resource_type, resource_id, outcome, reason_code)
		 VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, '')::uuid, $6, NULLIF($7, ''), NULLIF($8, '')::uuid, $9, $10)`,
		event.RequestID, event.Transport, event.ActorSubject, event.ActorType, event.TenantID, event.Action,
		event.ResourceType, event.ResourceID, string(event.Outcome), event.ReasonCode,
	)
	return err
}

func validAuditEvent(event audit.Event) bool {
	if !auditRequestID.MatchString(event.RequestID) ||
		(event.Transport != "rest" && event.Transport != "mcp" && event.Transport != "worker") ||
		!auditCode.MatchString(event.Action) || !auditCode.MatchString(event.ReasonCode) {
		return false
	}
	if event.Transport == "worker" && event.ActorType != string(authorization.ActorServiceAccount) {
		return false
	}
	if event.ActorSubject != "" && (len(event.ActorSubject) > 255 || strings.TrimSpace(event.ActorSubject) != event.ActorSubject || hasControlCharacter(event.ActorSubject)) {
		return false
	}
	if event.ActorType != "" && event.ActorType != string(authorization.ActorUser) && event.ActorType != string(authorization.ActorServiceAccount) {
		return false
	}
	if event.TenantID != "" && !auditUUID.MatchString(event.TenantID) {
		return false
	}
	if event.ResourceID != "" && !auditUUID.MatchString(event.ResourceID) {
		return false
	}
	if event.ResourceType != "" && !auditCode.MatchString(event.ResourceType) {
		return false
	}
	switch event.Outcome {
	case audit.OutcomeAllowed, audit.OutcomeDenied, audit.OutcomeError:
		return true
	default:
		return false
	}
}

func hasControlCharacter(value string) bool {
	for _, character := range value {
		if unicode.IsControl(character) {
			return true
		}
	}
	return false
}
