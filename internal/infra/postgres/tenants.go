package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/tenants"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domaintenant "github.com/A1b3rt0M3rcad0/recursus/internal/domain/tenant"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type TenantStore struct {
	pool *pgxpool.Pool
}

func NewTenantStore(pool *pgxpool.Pool) TenantStore {
	return TenantStore{pool: pool}
}

func (store TenantStore) GetByID(ctx context.Context, id string, access authorization.TenantAccess) (domaintenant.Tenant, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return domaintenant.Tenant{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return domaintenant.Tenant{}, err
	}
	if _, err := tx.Exec(ctx,
		"SELECT set_config('app.tenant_ids', $1, true), set_config('app.platform_admin', $2, true), set_config('app.municipality_ibge', $3, true)",
		strings.Join(access.TenantIDs, ","), boolSetting(access.PlatformAdmin), access.MunicipalityIBGE,
	); err != nil {
		return domaintenant.Tenant{}, err
	}
	var result domaintenant.Tenant
	var municipality pgtype.Text
	err = tx.QueryRow(ctx,
		`SELECT id::text, name, municipality_ibge
		 FROM tenant
		 WHERE id = $1::uuid
		   AND ($4::boolean OR id::text = ANY($2::text[]))
		   AND ($3::text = '' OR municipality_ibge = $3)`,
		id, access.TenantIDs, access.MunicipalityIBGE, access.PlatformAdmin,
	).Scan(&result.ID, &result.Name, &municipality)
	if errors.Is(err, pgx.ErrNoRows) {
		return domaintenant.Tenant{}, tenants.ErrNotFound
	}
	if err != nil {
		return domaintenant.Tenant{}, err
	}
	if municipality.Valid {
		result.MunicipalityIBGE = &municipality.String
	}
	if err := tx.Commit(ctx); err != nil {
		return domaintenant.Tenant{}, err
	}
	return result, nil
}

func boolSetting(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
