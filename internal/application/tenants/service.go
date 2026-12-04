package tenants

import (
	"context"
	"errors"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/tenant"
)

var ErrNotFound = errors.New("tenant not found")

type Reader interface {
	GetByID(context.Context, string, authorization.TenantAccess) (tenant.Tenant, error)
}

type Service struct {
	reader Reader
	policy authorization.Policy
}

func NewService(reader Reader) Service {
	return Service{reader: reader, policy: authorization.Policy{}}
}

func (service Service) Get(ctx context.Context, principal authorization.Principal, tenantID string) (tenant.Tenant, error) {
	if err := service.policy.Authorize(principal, authorization.Permission{
		Scope: authorization.ScopeTenantRead, TenantID: tenantID,
	}); err != nil {
		return tenant.Tenant{}, err
	}
	record, err := service.reader.GetByID(ctx, tenantID, principal.TenantAccess())
	if err != nil {
		return tenant.Tenant{}, err
	}
	if principal.MunicipalityIBGE != "" && (record.MunicipalityIBGE == nil || *record.MunicipalityIBGE != principal.MunicipalityIBGE) {
		return tenant.Tenant{}, authorization.ErrDenied
	}
	return record, nil
}
