package queries

import "github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"

// ApplyPrincipalTerritory makes a principal's municipality claim authoritative
// over any municipality requested by a client.
func ApplyPrincipalTerritory(filters Filters, principal authorization.Principal) Filters {
	if principal.MunicipalityIBGE != "" {
		filters.Municipality = principal.MunicipalityIBGE
	}
	return filters
}
