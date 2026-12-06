package reconciliation

import (
	"context"
	"errors"
	"testing"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/reconciliation"
)

const reconciliationTestTenant = "11111111-1111-4111-8111-111111111111"

type repositorySpy struct {
	Repository
	createRequest domain.CreateRequest
	createAccess  authorization.TenantAccess
	createCalls   int
	decideRequest domain.DecideRequest
	decideCalls   int
}

func (repository *repositorySpy) Create(_ context.Context, access authorization.TenantAccess, request domain.CreateRequest) (domain.CommandResult, error) {
	repository.createCalls++
	repository.createAccess = access
	repository.createRequest = request
	return domain.CommandResult{ID: "33333333-3333-4333-8333-333333333333", Version: 1, State: "candidate"}, nil
}

func (repository *repositorySpy) Decide(_ context.Context, _ authorization.TenantAccess, request domain.DecideRequest) (domain.CommandResult, error) {
	repository.decideCalls++
	repository.decideRequest = request
	return domain.CommandResult{ID: request.ReconciliationID, Version: 3, State: "approved"}, nil
}

func TestCreateUsesAuthenticatedTenantAndActor(t *testing.T) {
	repository := &repositorySpy{}
	service := NewService(repository)
	principal := authorization.Principal{
		Subject: "analyst-7", ActorType: authorization.ActorUser,
		TenantIDs: []string{reconciliationTestTenant},
		Roles:     []authorization.Role{authorization.RoleAnalyst},
		Scopes:    []string{authorization.ScopeReconciliationPropose},
	}
	request := domain.CreateRequest{
		TenantID: "22222222-2222-4222-8222-222222222222", AllocationID: "44444444-4444-4444-8444-444444444444",
		ExternalSystem: "congres", ExternalEntityID: "project-18",
		ExternalSnapshotHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Rationale:            "Evidence supports this candidate",
		Actor:                "untrusted-body-actor", IdempotencyKey: "untrusted-body-key",
	}

	if _, err := service.Create(context.Background(), principal, reconciliationTestTenant, "create-request-0001", request); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if repository.createCalls != 1 || repository.createRequest.TenantID != reconciliationTestTenant ||
		repository.createRequest.Actor != principal.Subject || repository.createRequest.IdempotencyKey != "create-request-0001" {
		t.Fatalf("repository received caller-controlled identity: calls=%d request=%+v", repository.createCalls, repository.createRequest)
	}
	if len(repository.createAccess.TenantIDs) != 1 || repository.createAccess.TenantIDs[0] != reconciliationTestTenant {
		t.Fatalf("repository tenant access = %+v", repository.createAccess)
	}
}

func TestDecisionRequiresHumanApprover(t *testing.T) {
	request := domain.DecideRequest{
		ReconciliationID: "33333333-3333-4333-8333-333333333333", ExpectedVersion: 2,
		Decision: "approve", Rationale: "Reviewed evidence",
	}
	serviceAccount := authorization.Principal{
		Subject: "automation", ActorType: authorization.ActorServiceAccount,
		TenantIDs: []string{reconciliationTestTenant},
		Roles:     []authorization.Role{authorization.RoleApprover},
		Scopes:    []string{authorization.ScopeReconciliationApprove},
	}
	repository := &repositorySpy{}
	service := NewService(repository)
	if _, err := service.Decide(context.Background(), serviceAccount, reconciliationTestTenant, "decision-request-0001", request); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("service-account decision error = %v, want denied", err)
	}
	if repository.decideCalls != 0 {
		t.Fatalf("denied service account reached repository %d times", repository.decideCalls)
	}

	humanApprover := authorization.Principal{
		Subject: "approver-4", ActorType: authorization.ActorUser,
		TenantIDs: []string{reconciliationTestTenant},
		Roles:     []authorization.Role{authorization.RoleApprover},
		Scopes:    []string{authorization.ScopeReconciliationApprove},
	}
	if _, err := service.Decide(context.Background(), humanApprover, reconciliationTestTenant, "decision-request-0002", request); err != nil {
		t.Fatalf("human approver decision error = %v", err)
	}
	if repository.decideCalls != 1 || repository.decideRequest.Actor != humanApprover.Subject {
		t.Fatalf("repository did not receive human decision identity: calls=%d request=%+v", repository.decideCalls, repository.decideRequest)
	}
}
