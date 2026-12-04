package tenant

import (
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/geography"
)

// Scope carries a tenant identity and an optional municipality restriction.
// Authentication is responsible for establishing the caller's TenantID.
type Scope struct {
	TenantID         string
	MunicipalityIBGE geography.IBGECode
}

func (scope Scope) Allows(resource Scope) bool {
	if strings.TrimSpace(scope.TenantID) == "" || scope.TenantID != resource.TenantID {
		return false
	}
	if !validMunicipalityScope(scope.MunicipalityIBGE) || !validMunicipalityScope(resource.MunicipalityIBGE) {
		return false
	}
	return scope.MunicipalityIBGE == "" || scope.MunicipalityIBGE == resource.MunicipalityIBGE
}

func validMunicipalityScope(code geography.IBGECode) bool {
	if code == "" {
		return true
	}
	_, err := geography.ParseIBGECode(string(code))
	return err == nil
}
