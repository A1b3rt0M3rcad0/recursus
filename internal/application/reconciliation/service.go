package reconciliation

import (
	"context"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/reconciliation"
)

type Repository interface {
	Create(context.Context, authorization.TenantAccess, domain.CreateRequest) (domain.CommandResult, error)
	RefreshExternalSnapshot(context.Context, authorization.TenantAccess, domain.RefreshExternalSnapshotRequest) (domain.CommandResult, error)
	AddEvidence(context.Context, authorization.TenantAccess, domain.AddEvidenceRequest) (domain.CommandResult, error)
	Propose(context.Context, authorization.TenantAccess, domain.ProposeRequest) (domain.CommandResult, error)
	Decide(context.Context, authorization.TenantAccess, domain.DecideRequest) (domain.CommandResult, error)
	CreateExternalLink(context.Context, authorization.TenantAccess, domain.CreateExternalLinkRequest) (domain.CommandResult, error)
	RecordExternalResult(context.Context, authorization.TenantAccess, domain.RecordExternalResultRequest) (domain.CommandResult, error)
	RevokeExternalLink(context.Context, authorization.TenantAccess, domain.RevokeExternalLinkRequest) (domain.CommandResult, error)
	Get(context.Context, authorization.TenantAccess, string, string) (domain.Reconciliation, error)
	GetExternalLink(context.Context, authorization.TenantAccess, string, string) (domain.ExternalLink, error)
}

type Service struct{ repository Repository }

func NewService(repository Repository) Service { return Service{repository: repository} }

func (service Service) Create(ctx context.Context, principal authorization.Principal, tenantID, idempotencyKey string, input domain.CreateRequest) (domain.CommandResult, error) {
	if err := service.authorize(principal, authorization.ScopeReconciliationPropose, tenantID); err != nil {
		return domain.CommandResult{}, err
	}
	input.TenantID, input.Actor, input.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if service.repository == nil || input.Validate() != nil {
		return domain.CommandResult{}, domain.ErrInvalid
	}
	return service.repository.Create(ctx, principal.TenantAccess(), input)
}

func (service Service) RefreshExternalSnapshot(ctx context.Context, principal authorization.Principal, tenantID, idempotencyKey string, input domain.RefreshExternalSnapshotRequest) (domain.CommandResult, error) {
	if err := service.authorize(principal, authorization.ScopeReconciliationPropose, tenantID); err != nil {
		return domain.CommandResult{}, err
	}
	input.TenantID, input.Actor, input.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if service.repository == nil || input.Validate() != nil {
		return domain.CommandResult{}, domain.ErrInvalid
	}
	return service.repository.RefreshExternalSnapshot(ctx, principal.TenantAccess(), input)
}

func (service Service) AddEvidence(ctx context.Context, principal authorization.Principal, tenantID, idempotencyKey string, input domain.AddEvidenceRequest) (domain.CommandResult, error) {
	if err := service.authorize(principal, authorization.ScopeReconciliationPropose, tenantID); err != nil {
		return domain.CommandResult{}, err
	}
	input.TenantID, input.Actor, input.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if service.repository == nil || input.Validate() != nil {
		return domain.CommandResult{}, domain.ErrInvalid
	}
	return service.repository.AddEvidence(ctx, principal.TenantAccess(), input)
}

func (service Service) Propose(ctx context.Context, principal authorization.Principal, tenantID, idempotencyKey string, input domain.ProposeRequest) (domain.CommandResult, error) {
	if err := service.authorize(principal, authorization.ScopeReconciliationPropose, tenantID); err != nil {
		return domain.CommandResult{}, err
	}
	input.TenantID, input.Actor, input.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if service.repository == nil || input.Validate() != nil {
		return domain.CommandResult{}, domain.ErrInvalid
	}
	return service.repository.Propose(ctx, principal.TenantAccess(), input)
}

func (service Service) Decide(ctx context.Context, principal authorization.Principal, tenantID, idempotencyKey string, input domain.DecideRequest) (domain.CommandResult, error) {
	if err := service.authorize(principal, authorization.ScopeReconciliationApprove, tenantID); err != nil {
		return domain.CommandResult{}, err
	}
	input.TenantID, input.Actor, input.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if service.repository == nil || input.Validate() != nil {
		return domain.CommandResult{}, domain.ErrInvalid
	}
	return service.repository.Decide(ctx, principal.TenantAccess(), input)
}

func (service Service) CreateExternalLink(ctx context.Context, principal authorization.Principal, tenantID, idempotencyKey string, input domain.CreateExternalLinkRequest) (domain.CommandResult, error) {
	if err := service.authorize(principal, authorization.ScopeReconciliationApply, tenantID); err != nil {
		return domain.CommandResult{}, err
	}
	input.TenantID, input.Actor, input.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if service.repository == nil || input.Validate() != nil {
		return domain.CommandResult{}, domain.ErrInvalid
	}
	return service.repository.CreateExternalLink(ctx, principal.TenantAccess(), input)
}

func (service Service) RecordExternalResult(ctx context.Context, principal authorization.Principal, tenantID, idempotencyKey string, input domain.RecordExternalResultRequest) (domain.CommandResult, error) {
	if err := service.authorize(principal, authorization.ScopeReconciliationApply, tenantID); err != nil {
		return domain.CommandResult{}, err
	}
	input.TenantID, input.Actor, input.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if service.repository == nil || input.Validate() != nil {
		return domain.CommandResult{}, domain.ErrInvalid
	}
	return service.repository.RecordExternalResult(ctx, principal.TenantAccess(), input)
}

func (service Service) RevokeExternalLink(ctx context.Context, principal authorization.Principal, tenantID, idempotencyKey string, input domain.RevokeExternalLinkRequest) (domain.CommandResult, error) {
	if err := service.authorize(principal, authorization.ScopeReconciliationApply, tenantID); err != nil {
		return domain.CommandResult{}, err
	}
	input.TenantID, input.Actor, input.IdempotencyKey = tenantID, principal.Subject, idempotencyKey
	if service.repository == nil || input.Validate() != nil {
		return domain.CommandResult{}, domain.ErrInvalid
	}
	return service.repository.RevokeExternalLink(ctx, principal.TenantAccess(), input)
}

func (service Service) Get(ctx context.Context, principal authorization.Principal, tenantID, reconciliationID string) (domain.Reconciliation, error) {
	if err := service.authorize(principal, authorization.ScopeReconciliationRead, tenantID); err != nil {
		return domain.Reconciliation{}, err
	}
	if service.repository == nil || reconciliationID == "" {
		return domain.Reconciliation{}, domain.ErrInvalid
	}
	return service.repository.Get(ctx, principal.TenantAccess(), tenantID, reconciliationID)
}

func (service Service) GetExternalLink(ctx context.Context, principal authorization.Principal, tenantID, linkID string) (domain.ExternalLink, error) {
	if err := service.authorize(principal, authorization.ScopeReconciliationRead, tenantID); err != nil {
		return domain.ExternalLink{}, err
	}
	if service.repository == nil || linkID == "" {
		return domain.ExternalLink{}, domain.ErrInvalid
	}
	return service.repository.GetExternalLink(ctx, principal.TenantAccess(), tenantID, linkID)
}

func (service Service) authorize(principal authorization.Principal, scope, tenantID string) error {
	return (authorization.Policy{}).Authorize(principal, authorization.Permission{Scope: scope, TenantID: tenantID})
}
