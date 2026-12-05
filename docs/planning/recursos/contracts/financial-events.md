# Financial events and balance contract

This contract implements R-010 and follows `specs/05-dominio.md` and `specs/06-qualidade-e-metricas.md`.

## Monetary representation

- Store BRL values as `NUMERIC(20,2)` and pass them between application layers as decimal strings. Binary floating point is not accepted.
- Values may have at most two fractional digits and eighteen integer digits. A zero event amount is explicit; a missing event or incomplete coverage is not zero.
- R-010 rejects non-BRL amounts. A future currency-aware domain must keep each currency separate.
- Transfers and attribution rows must be greater than zero. Financial event amounts are non-negative.

## Transfers, events and reversals

- A transfer identifies an amount and direction between entities. Origin and local events may refer to it; the transfer and its events are separate facts and must not be added together.
- An event has one source namespace, external key, stage and phase. Phases are `origin` and `local`; stages are `planned`, `committed`, `liquidated`, `paid`, `received`, `reversed` and `unknown`.
- Transfers, events and coverage may link to their immutable source observation. Namespace and external key remain present as the source identity even when a source observation is not yet available.
- Reversals are positive rows that reference an original row. An event reversal uses the `reversed` stage and keeps the original phase and instrument. Its sign is derived from the reference; reversal totals cannot exceed the original amount.
- Transfer reversals reference one original transfer and reverse its direction. Transfer, event and attribution rows are append-only; corrections use new reversal rows.
- Reimporting the same namespace/key/stage/phase event is a conflict, not a second event.

## Attribution

- An event may be assigned wholly or in parts to allocations. The total assigned to an event cannot exceed its net value after reversals.
- A reversal attribution uses the same allocation as the original attribution. The net attributed amount for a known allocation ceiling cannot exceed that ceiling within the same phase and stage.
- The database serializes the event and allocation checks with transaction-scoped advisory locks. Attribution corrections are represented with reversal events and matching reversal attribution rows in one transaction.

## Balance query

For one instrument, allocation and requested period, balance is:

```text
net local received attribution - net local paid attribution
```

- The query includes only `phase=local` and the `received` or `paid` stage. It does not add origin payments, transfer rows, commitments, liquidations or other stages.
- Coverage must include the full requested period and be complete for both local stages. Missing, partial or unknown coverage returns `balance: null` with `completeness: unknown`.
- An in-scope event with an unknown stage, missing date or any unattributed value also returns an unknown balance. If a local received/paid event has no instrument identifier but is attributed to the requested allocation, its instrument association is indeterminate, so the query returns an unknown balance instead of omitting it.
- Complete coverage with no matching event rows returns `0.00`. Negative balances remain negative and signal a discrepancy.

The synthetic database smoke has local received of `150000.00` and local paid net of `10000.00`; with both stages complete, the result is `140000.00`.
