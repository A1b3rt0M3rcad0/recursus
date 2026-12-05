package postgres

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/financial"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type FinancialStore struct{ pool *pgxpool.Pool }

var financialUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func NewFinancialStore(pool *pgxpool.Pool) FinancialStore { return FinancialStore{pool: pool} }

func (store FinancialStore) SaveTransfer(ctx context.Context, transfer domain.Transfer) error {
	if err := transfer.Validate(); err != nil {
		return err
	}
	return store.insert(ctx, `INSERT INTO financial_transfer
		(id,namespace,external_key,instrument_id,sender_entity_id,receiver_entity_id,transfer_date,source_observation_id,amount,reverses_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		transfer.ID, transfer.Namespace, transfer.ExternalKey, transfer.InstrumentID, transfer.SenderEntityID,
		transfer.ReceiverEntityID, transfer.TransferDate, transfer.SourceObservationID, transfer.Amount.String(), transfer.ReversesID)
}

func (store FinancialStore) SaveEvent(ctx context.Context, event domain.Event) error {
	if err := event.Validate(); err != nil {
		return err
	}
	if event.Stage == domain.StageReversed {
		return domain.ErrInvalid
	}
	return store.insert(ctx, financialEventInsert, event.ID, event.Namespace, event.ExternalKey, event.Stage,
		event.Phase, event.TransferID, event.EntityID, event.InstrumentID, event.EventDate,
		event.SourceObservationID, event.Amount.String(), event.ReversesID)
}

func (store FinancialStore) SaveReversal(ctx context.Context, reversal, original domain.Event, attributions []domain.Attribution) error {
	if err := reversal.ValidateReversal(original); err != nil {
		return err
	}
	for _, attribution := range attributions {
		if err := attribution.Validate(); err != nil || attribution.EventID != reversal.ID {
			return domain.ErrInvalid
		}
	}
	return store.transaction(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, financialEventInsert, reversal.ID, reversal.Namespace, reversal.ExternalKey, reversal.Stage,
			reversal.Phase, reversal.TransferID, reversal.EntityID, reversal.InstrumentID, reversal.EventDate,
			reversal.SourceObservationID, reversal.Amount.String(), reversal.ReversesID); err != nil {
			return mapFinancialError(err)
		}
		for _, attribution := range attributions {
			if _, err := tx.Exec(ctx, financialAttributionInsert, attribution.EventID, attribution.AllocationID,
				attribution.Amount.String(), attribution.EvidenceObservationID); err != nil {
				return mapFinancialError(err)
			}
		}
		return nil
	})
}

func (store FinancialStore) SaveAttribution(ctx context.Context, attribution domain.Attribution) error {
	return store.SaveAttributions(ctx, []domain.Attribution{attribution})
}

func (store FinancialStore) SaveAttributions(ctx context.Context, attributions []domain.Attribution) error {
	if len(attributions) == 0 {
		return domain.ErrInvalid
	}
	for _, attribution := range attributions {
		if err := attribution.Validate(); err != nil {
			return err
		}
	}
	return store.transaction(ctx, func(tx pgx.Tx) error {
		for _, attribution := range attributions {
			if _, err := tx.Exec(ctx, financialAttributionInsert,
				attribution.EventID, attribution.AllocationID, attribution.Amount.String(), attribution.EvidenceObservationID); err != nil {
				return mapFinancialError(err)
			}
		}
		return nil
	})
}

func (store FinancialStore) SaveCoverage(ctx context.Context, coverage domain.Coverage) error {
	if err := coverage.Validate(); err != nil {
		return err
	}
	return store.insert(ctx, `INSERT INTO financial_coverage
		(id,namespace,external_key,instrument_id,allocation_id,phase,stage,period_start,period_end,completeness,observed_at,source_observation_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		coverage.ID, coverage.Namespace, coverage.ExternalKey, coverage.InstrumentID, coverage.AllocationID,
		coverage.Phase, coverage.Stage, coverage.PeriodStart, coverage.PeriodEnd, coverage.Completeness, coverage.ObservedAt,
		coverage.SourceObservationID)
}

func (store FinancialStore) Balance(ctx context.Context, instrumentID, allocationID string, periodStart, periodEnd time.Time) (domain.Balance, error) {
	if !financialUUIDPattern.MatchString(instrumentID) || !financialUUIDPattern.MatchString(allocationID) ||
		periodStart.IsZero() || periodEnd.IsZero() || periodStart.After(periodEnd) {
		return domain.Balance{}, domain.ErrInvalid
	}
	var covered, hasUncertainEvent bool
	var receivedText, paidText string
	err := store.pool.QueryRow(ctx, financialBalanceQuery, instrumentID, allocationID, periodStart, periodEnd).
		Scan(&covered, &hasUncertainEvent, &receivedText, &paidText)
	if err != nil {
		return domain.Balance{}, err
	}
	if !covered || hasUncertainEvent {
		return domain.Balance{Completeness: domain.CoverageUnknown}, nil
	}
	received, err := domain.ParseAmount(receivedText)
	if err != nil {
		return domain.Balance{}, err
	}
	paid, err := domain.ParseAmount(paidText)
	if err != nil {
		return domain.Balance{}, err
	}
	return domain.CalculateBalance(received, paid, domain.CoverageComplete, domain.CoverageComplete)
}

func (store FinancialStore) insert(ctx context.Context, query string, args ...any) error {
	return store.transaction(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			return mapFinancialError(err)
		}
		return nil
	})
}

func (store FinancialStore) transaction(ctx context.Context, persist func(pgx.Tx) error) error {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE recursos_app"); err != nil {
		return err
	}
	if err := persist(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return mapFinancialError(err)
	}
	return nil
}

func mapFinancialError(err error) error {
	var pgError *pgconn.PgError
	if !errors.As(err, &pgError) {
		return err
	}
	switch pgError.Code {
	case "23505":
		return domain.ErrConflict
	case "23503":
		return domain.ErrInvalid
	case "23514":
		if strings.Contains(pgError.ConstraintName, "limit") || strings.Contains(pgError.ConstraintName, "ceiling") {
			return domain.ErrLimitExceeded
		}
		return domain.ErrInvalid
	case "55000":
		return domain.ErrConflict
	default:
		return err
	}
}

const financialBalanceQuery = `
WITH coverage_rows AS (
    SELECT DISTINCT ON (namespace,stage) namespace,stage,completeness
    FROM financial_coverage
    WHERE instrument_id=$1 AND allocation_id=$2 AND phase='local'
      AND stage IN ('received','paid') AND period_start <= $3::date AND period_end >= $4::date
    ORDER BY namespace,stage,observed_at DESC,id DESC
), coverage AS (
    SELECT count(DISTINCT stage)=2 AND bool_and(completeness='complete') AS complete
    FROM coverage_rows
), uncertain AS (
    SELECT EXISTS (
        SELECT 1
        FROM financial_event e
        LEFT JOIN financial_event original_event ON original_event.id=e.reverses_id
        WHERE (
            COALESCE(original_event.instrument_id,e.instrument_id)=$1
            OR (
                COALESCE(original_event.instrument_id,e.instrument_id) IS NULL
                AND EXISTS (
                    SELECT 1 FROM financial_attribution scoped_a
                    WHERE scoped_a.event_id=e.id AND scoped_a.allocation_id=$2
                )
            )
        )
          AND COALESCE(original_event.phase,e.phase)='local'
          AND COALESCE(original_event.stage,e.stage) IN ('received','paid','unknown')
          AND (e.event_date IS NULL OR e.event_date BETWEEN $3::date AND $4::date)
          AND (COALESCE(original_event.stage,e.stage)='unknown'
               OR COALESCE(original_event.instrument_id,e.instrument_id) IS NULL
               OR e.amount <> COALESCE((SELECT sum(a.amount) FROM financial_attribution a WHERE a.event_id=e.id),0))
    ) AS has_uncertain_event
), received AS (
    SELECT COALESCE(sum(CASE WHEN e.reverses_id IS NULL THEN a.amount ELSE -a.amount END),0)::text AS amount
    FROM financial_attribution a
    JOIN financial_event e ON e.id=a.event_id
    LEFT JOIN financial_event original_event ON original_event.id=e.reverses_id
    WHERE a.allocation_id=$2
      AND COALESCE(original_event.instrument_id,e.instrument_id)=$1
      AND COALESCE(original_event.phase,e.phase)='local'
      AND COALESCE(original_event.stage,e.stage)='received'
      AND e.event_date BETWEEN $3::date AND $4::date
), paid AS (
    SELECT COALESCE(sum(CASE WHEN e.reverses_id IS NULL THEN a.amount ELSE -a.amount END),0)::text AS amount
    FROM financial_attribution a
    JOIN financial_event e ON e.id=a.event_id
    LEFT JOIN financial_event original_event ON original_event.id=e.reverses_id
    WHERE a.allocation_id=$2
      AND COALESCE(original_event.instrument_id,e.instrument_id)=$1
      AND COALESCE(original_event.phase,e.phase)='local'
      AND COALESCE(original_event.stage,e.stage)='paid'
      AND e.event_date BETWEEN $3::date AND $4::date
)
SELECT coverage.complete, uncertain.has_uncertain_event, received.amount, paid.amount
FROM coverage CROSS JOIN uncertain CROSS JOIN received CROSS JOIN paid`

const financialEventInsert = `INSERT INTO financial_event
	(id,namespace,external_key,stage,phase,transfer_id,entity_id,instrument_id,event_date,source_observation_id,amount,reverses_id)
	VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`

const financialAttributionInsert = `INSERT INTO financial_attribution
	(event_id,allocation_id,amount,evidence_observation_id) VALUES ($1,$2,$3,$4)`
