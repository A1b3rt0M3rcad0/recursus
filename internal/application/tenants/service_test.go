package tenants

import (
	"context"
	"errors"
	"testing"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/tenant"
)

const tenantA = "11111111-1111-4111-8111-111111111111"
const tenantB = "22222222-2222-4222-8222-222222222222"

type fakeReader struct {
	record tenant.Tenant
	access authorization.TenantAccess
	calls  int
	err    error
}

func (reader *fakeReader) GetByID(_ context.Context, _ string, access authorization.TenantAccess) (tenant.Tenant, error) {
	reader.calls++
	reader.access = access
	return reader.record, reader.err
}

func TestServiceEnforcesTenantAndMunicipalityScopeBeforeReturningRecord(t *testing.T) {
	municipality := "4207304"
	reader := &fakeReader{record: tenant.Tenant{ID: tenantA, Name: "Tenant A", MunicipalityIBGE: &municipality}}
	service := NewService(reader)
	principal := authorization.Principal{
		Subject: "user-123", ActorType: authorization.ActorUser, TenantIDs: []string{tenantA},
		MunicipalityIBGE: municipality, Roles: []authorization.Role{authorization.RoleTenantReader},
		Scopes: []string{authorization.ScopeTenantRead},
	}

	got, err := service.Get(context.Background(), principal, tenantA)
	if err != nil || got.Name != "Tenant A" {
		t.Fatalf("Get() = (%#v, %v), want tenant A", got, err)
	}
	if reader.access.MunicipalityIBGE != municipality || reader.calls != 1 {
		t.Fatalf("repository did not receive caller scope: %#v, calls=%d", reader.access, reader.calls)
	}
	if _, err := service.Get(context.Background(), principal, tenantB); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("cross-tenant Get() error = %v, want authorization denial", err)
	}
	if reader.calls != 1 {
		t.Fatalf("repository called for unauthorized tenant: calls=%d", reader.calls)
	}
}

func TestServiceRechecksMunicipalityScopeAfterRepositoryRead(t *testing.T) {
	otherMunicipality := "4205407"
	reader := &fakeReader{record: tenant.Tenant{ID: tenantA, Name: "Tenant A", MunicipalityIBGE: &otherMunicipality}}
	service := NewService(reader)
	principal := authorization.Principal{
		Subject: "user-123", ActorType: authorization.ActorUser, TenantIDs: []string{tenantA},
		MunicipalityIBGE: "4207304", Roles: []authorization.Role{authorization.RoleTenantReader},
		Scopes: []string{authorization.ScopeTenantRead},
	}
	if _, err := service.Get(context.Background(), principal, tenantA); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("municipality mismatch returned error %v, want authorization denial", err)
	}
}
