package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

const ExpectedSchemaVersion int64 = 11

type Readiness struct {
	pool *pgxpool.Pool
}

func NewReadiness(pool *pgxpool.Pool) Readiness {
	return Readiness{pool: pool}
}

func (r Readiness) Ping(ctx context.Context) error {
	return r.pool.Ping(ctx)
}

func (r Readiness) SchemaCompatible(ctx context.Context) error {
	var version int64
	if err := r.pool.QueryRow(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version); err != nil {
		return err
	}
	if version != ExpectedSchemaVersion {
		return errors.New("incompatible schema version")
	}
	return nil
}
