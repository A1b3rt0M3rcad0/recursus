package authorization

import "errors"

type ActorType string

const (
	ActorUser           ActorType = "user"
	ActorServiceAccount ActorType = "service_account"
)

type Role string

const (
	RolePublicReader   Role = "public_reader"
	RoleTenantReader   Role = "tenant_reader"
	RoleAnalyst        Role = "analyst"
	RoleApprover       Role = "approver"
	RoleSourceOperator Role = "source_operator"
	RoleAuditor        Role = "auditor"
	RoleTenantAdmin    Role = "tenant_admin"
	RolePlatformAdmin  Role = "platform_admin"
)

const (
	ScopeTenantRead            = "tenant:read"
	ScopeTenantWrite           = "tenant:write"
	ScopeFundingRead           = "funding:read"
	ScopeReconciliationRead    = "reconciliation:read"
	ScopeReconciliationPropose = "reconciliation:propose"
	ScopeReconciliationApprove = "reconciliation:approve"
	ScopeReconciliationApply   = "reconciliation:apply"
	ScopeSourceSync            = "source:sync"
	ScopeAuditRead             = "audit:read"
)

type Principal struct {
	Subject          string
	ClientID         string
	ActorType        ActorType
	TenantIDs        []string
	MunicipalityIBGE string
	Roles            []Role
	Scopes           []string
}

func (principal Principal) HasRole(role Role) bool {
	for _, candidate := range principal.Roles {
		if candidate == role {
			return true
		}
	}
	return false
}

func (principal Principal) HasScope(scope string) bool {
	for _, candidate := range principal.Scopes {
		if candidate == scope {
			return true
		}
	}
	return false
}

type Permission struct {
	Scope    string
	TenantID string
}

type TenantAccess struct {
	TenantIDs            []string
	MunicipalityIBGE     string
	PlatformAdmin        bool
	PublicSourceIngestor bool
}

var ErrDenied = errors.New("authorization denied")

var ErrIdentityProviderUnavailable = errors.New("identity provider unavailable")
