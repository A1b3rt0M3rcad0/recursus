package postgres

import (
	"errors"
	"testing"

	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/financial"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestMapFinancialError(t *testing.T) {
	plain := errors.New("connection lost")
	cases := []struct {
		name     string
		err      error
		want     error
		preserve bool
	}{
		{name: "duplicate identity", err: &pgconn.PgError{Code: "23505"}, want: domain.ErrConflict},
		{name: "allocation ceiling", err: &pgconn.PgError{Code: "23514", ConstraintName: "financial_attribution_allocation_ceiling"}, want: domain.ErrLimitExceeded},
		{name: "invalid reference", err: &pgconn.PgError{Code: "23503"}, want: domain.ErrInvalid},
		{name: "immutable record", err: &pgconn.PgError{Code: "55000"}, want: domain.ErrConflict},
		{name: "transport failure", err: plain, preserve: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := mapFinancialError(test.err)
			if test.preserve {
				if got != test.err {
					t.Fatalf("mapFinancialError() = %v, want original error", got)
				}
				return
			}
			if !errors.Is(got, test.want) {
				t.Fatalf("mapFinancialError() = %v, want %v", got, test.want)
			}
		})
	}
}
