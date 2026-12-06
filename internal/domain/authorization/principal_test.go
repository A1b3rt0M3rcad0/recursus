package authorization

import (
	"errors"
	"testing"
)

func TestPolicyRequiresScopeRoleAndTenantAssignment(t *testing.T) {
	policy := Policy{}
	principal := Principal{
		Subject:   "user-123",
		ActorType: ActorUser,
		TenantIDs: []string{"11111111-1111-4111-8111-111111111111"},
		Roles:     []Role{RoleTenantReader},
		Scopes:    []string{ScopeTenantRead},
	}

	if err := policy.Authorize(principal, Permission{Scope: ScopeTenantRead, TenantID: principal.TenantIDs[0]}); err != nil {
		t.Fatalf("authorized tenant read returned error: %v", err)
	}

	for name, permission := range map[string]Permission{
		"other tenant":                 {Scope: ScopeTenantRead, TenantID: "22222222-2222-4222-8222-222222222222"},
		"read-only token cannot write": {Scope: ScopeTenantWrite, TenantID: principal.TenantIDs[0]},
	} {
		t.Run(name, func(t *testing.T) {
			if err := policy.Authorize(principal, permission); !errors.Is(err, ErrDenied) {
				t.Fatalf("Authorize() error = %v, want ErrDenied", err)
			}
		})
	}
}

func TestPolicyRequiresRoleEvenWhenScopeIsPresent(t *testing.T) {
	principal := Principal{
		Subject:   "public-user",
		ActorType: ActorUser,
		TenantIDs: []string{"11111111-1111-4111-8111-111111111111"},
		Roles:     []Role{RolePublicReader},
		Scopes:    []string{ScopeTenantRead},
	}
	if err := (Policy{}).Authorize(principal, Permission{Scope: ScopeTenantRead, TenantID: principal.TenantIDs[0]}); !errors.Is(err, ErrDenied) {
		t.Fatalf("public_reader obtained tenant access: %v", err)
	}
}

func TestReadOnlyScopeCannotWriteEvenWithWriteRole(t *testing.T) {
	principal := Principal{
		Subject:   "tenant-admin",
		ActorType: ActorUser,
		TenantIDs: []string{"11111111-1111-4111-8111-111111111111"},
		Roles:     []Role{RoleTenantAdmin},
		Scopes:    []string{ScopeTenantRead},
	}
	if err := (Policy{}).Authorize(principal, Permission{Scope: ScopeTenantWrite, TenantID: principal.TenantIDs[0]}); !errors.Is(err, ErrDenied) {
		t.Fatalf("read-only scope allowed a write: %v", err)
	}
}

func TestServiceAccountCannotUseHumanOnlyRole(t *testing.T) {
	principal := Principal{
		Subject:   "sync-agent",
		ClientID:  "sync-agent",
		ActorType: ActorServiceAccount,
		TenantIDs: []string{"11111111-1111-4111-8111-111111111111"},
		Roles:     []Role{RoleApprover},
		Scopes:    []string{ScopeReconciliationApprove},
	}
	if err := (Policy{}).Authorize(principal, Permission{Scope: ScopeReconciliationApprove, TenantID: principal.TenantIDs[0]}); !errors.Is(err, ErrDenied) {
		t.Fatalf("service account obtained human approval permission: %v", err)
	}
}

func TestReconciliationReadAndApplyRequireTenantScope(t *testing.T) {
	tenantID := "11111111-1111-4111-8111-111111111111"
	principal := Principal{
		Subject: "analyst", ActorType: ActorUser, TenantIDs: []string{tenantID},
		Roles:  []Role{RoleAnalyst},
		Scopes: []string{ScopeReconciliationRead, ScopeReconciliationApply},
	}
	policy := Policy{}
	for _, permission := range []Permission{
		{Scope: ScopeReconciliationRead, TenantID: tenantID},
		{Scope: ScopeReconciliationApply, TenantID: tenantID},
	} {
		if err := policy.Authorize(principal, permission); err != nil {
			t.Fatalf("Authorize(%+v) error = %v", permission, err)
		}
		permission.TenantID = "22222222-2222-4222-8222-222222222222"
		if err := policy.Authorize(principal, permission); !errors.Is(err, ErrDenied) {
			t.Fatalf("cross-tenant Authorize(%+v) error = %v, want ErrDenied", permission, err)
		}
	}
}

func TestReconciliationReadDoesNotGrantApply(t *testing.T) {
	tenantID := "11111111-1111-4111-8111-111111111111"
	principal := Principal{
		Subject: "reader", ActorType: ActorUser, TenantIDs: []string{tenantID},
		Roles: []Role{RoleTenantReader}, Scopes: []string{ScopeReconciliationRead},
	}
	if err := (Policy{}).Authorize(principal, Permission{Scope: ScopeReconciliationApply, TenantID: tenantID}); !errors.Is(err, ErrDenied) {
		t.Fatalf("reconciliation reader obtained apply access: %v", err)
	}
}

func TestPublicReaderCanReadFundingWithoutTenantAssignment(t *testing.T) {
	principal := Principal{
		Subject: "public-user", ActorType: ActorUser,
		Roles: []Role{RolePublicReader}, Scopes: []string{ScopeFundingRead},
	}
	if err := (Policy{}).Authorize(principal, Permission{Scope: ScopeFundingRead}); err != nil {
		t.Fatalf("global public funding read returned error: %v", err)
	}
	principal.Scopes = []string{ScopeTenantRead}
	if err := (Policy{}).Authorize(principal, Permission{Scope: ScopeFundingRead}); !errors.Is(err, ErrDenied) {
		t.Fatalf("tenant-only scope obtained public funding access: %v", err)
	}
}
