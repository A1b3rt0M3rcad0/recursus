package authorization

import "strings"

type Policy struct{}

var roleByScope = map[string]map[Role]struct{}{
	ScopeFundingRead: {
		RolePublicReader: {}, RoleTenantReader: {}, RoleAnalyst: {}, RoleApprover: {},
		RoleSourceOperator: {}, RoleAuditor: {}, RoleTenantAdmin: {}, RolePlatformAdmin: {},
	},
	ScopeTenantRead: {
		RoleTenantReader: {}, RoleAnalyst: {}, RoleApprover: {}, RoleSourceOperator: {},
		RoleAuditor: {}, RoleTenantAdmin: {}, RolePlatformAdmin: {},
	},
	ScopeTenantWrite: {RoleTenantAdmin: {}, RolePlatformAdmin: {}},
	ScopeReconciliationRead: {
		RoleTenantReader: {}, RoleAnalyst: {}, RoleApprover: {}, RoleAuditor: {},
		RoleTenantAdmin: {}, RolePlatformAdmin: {},
	},
	ScopeReconciliationPropose: {RoleAnalyst: {}, RolePlatformAdmin: {}},
	ScopeReconciliationApprove: {RoleApprover: {}, RolePlatformAdmin: {}},
	ScopeReconciliationApply:   {RoleAnalyst: {}, RolePlatformAdmin: {}},
	ScopeSourceSync:            {RoleSourceOperator: {}, RolePlatformAdmin: {}},
	ScopeAuditRead:             {RoleAuditor: {}, RolePlatformAdmin: {}},
}

func (Policy) Authorize(principal Principal, permission Permission) error {
	globalRead := permission.Scope == ScopeFundingRead && permission.TenantID == ""
	if strings.TrimSpace(principal.Subject) == "" || !principal.HasScope(permission.Scope) ||
		(principal.ActorType != ActorUser && principal.ActorType != ActorServiceAccount) ||
		(!globalRead && !ValidTenantID(permission.TenantID)) {
		return ErrDenied
	}
	allowedRoles, knownScope := roleByScope[permission.Scope]
	if !knownScope {
		return ErrDenied
	}
	roleAllowed := false
	for role := range allowedRoles {
		if principal.HasRole(role) {
			roleAllowed = true
			break
		}
	}
	if !roleAllowed {
		return ErrDenied
	}
	if principal.ActorType == ActorServiceAccount && (principal.HasRole(RoleApprover) || principal.HasRole(RoleTenantAdmin) || principal.HasRole(RolePlatformAdmin)) {
		return ErrDenied
	}
	if globalRead {
		return nil
	}
	if principal.HasRole(RolePlatformAdmin) {
		return nil
	}
	for _, tenantID := range principal.TenantIDs {
		if strings.EqualFold(tenantID, permission.TenantID) {
			return nil
		}
	}
	return ErrDenied
}

func ValidTenantID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	for index, char := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			continue
		}
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
			return false
		}
	}
	return true
}

func (principal Principal) TenantAccess() TenantAccess {
	ids := append([]string(nil), principal.TenantIDs...)
	for index := range ids {
		ids[index] = strings.ToLower(ids[index])
	}
	return TenantAccess{
		TenantIDs:        ids,
		MunicipalityIBGE: principal.MunicipalityIBGE,
		PlatformAdmin:    principal.HasRole(RolePlatformAdmin),
		PublicSourceIngestor: principal.ActorType == ActorServiceAccount &&
			principal.HasRole(RoleSourceOperator) && principal.HasScope(ScopeSourceSync),
	}
}
