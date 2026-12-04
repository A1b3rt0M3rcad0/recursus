package tenant

import (
	"testing"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/geography"
)

func TestScopeAllowsOnlyMatchingTenantAndMunicipality(t *testing.T) {
	caller := Scope{TenantID: "tenant-a", MunicipalityIBGE: geography.IBGECode("4207304")}
	tests := []struct {
		name     string
		resource Scope
		want     bool
	}{
		{name: "same tenant and municipality", resource: caller, want: true},
		{name: "different tenant in same municipality", resource: Scope{TenantID: "tenant-b", MunicipalityIBGE: caller.MunicipalityIBGE}},
		{name: "same tenant in another municipality", resource: Scope{TenantID: caller.TenantID, MunicipalityIBGE: "4200001"}},
		{name: "missing tenant identity", resource: Scope{MunicipalityIBGE: caller.MunicipalityIBGE}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := caller.Allows(test.resource); got != test.want {
				t.Fatalf("Allows(%#v) = %v, want %v", test.resource, got, test.want)
			}
		})
	}
}

func TestScopeRejectsMalformedCallerMunicipality(t *testing.T) {
	caller := Scope{TenantID: "tenant-a", MunicipalityIBGE: "42A7304"}
	if caller.Allows(Scope{TenantID: caller.TenantID, MunicipalityIBGE: "42A7304"}) {
		t.Fatal("scope allowed malformed municipality codes")
	}
}

func TestScopeRejectsMalformedResourceMunicipality(t *testing.T) {
	scope := Scope{TenantID: "tenant-a"}
	if scope.Allows(Scope{TenantID: scope.TenantID, MunicipalityIBGE: "42A7304"}) {
		t.Fatal("scope allowed a resource with malformed municipality code")
	}
}

func TestUnscopedTenantCanCoverMultipleMunicipalitiesButNeverAnotherTenant(t *testing.T) {
	caller := Scope{TenantID: "tenant-wide"}
	if !caller.Allows(Scope{TenantID: caller.TenantID, MunicipalityIBGE: "4207304"}) {
		t.Fatal("unscoped tenant should allow a municipality in its tenant")
	}
	if caller.Allows(Scope{TenantID: "tenant-other", MunicipalityIBGE: "4207304"}) {
		t.Fatal("unscoped tenant must not allow a different tenant")
	}
}
