// Package transparencia_municipal maps candidate exports from the Imbituba
// municipal transparency portal. It never fetches portal pages or links a
// local expense to an amendment without an explicit verified identifier.
package transparencia_municipal

import (
	"context"
	"io"
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/municipal_candidate"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/financial"
)

const SourceID = "MUN-01"

const MunicipalityCode = "4207304"

const (
	AttributionUnattributed = "UNATTRIBUTED"
	ReceiptNotTransfer      = "MUNICIPAL_REVENUE_NOT_TRANSFER_RECEIPT"
	ReversalUnlinked        = "ORIGINAL_EVENT_NOT_LINKED"
)

var expenseStageAliases = map[string]string{
	"empenho":    string(financial.StageCommitted),
	"liquidação": string(financial.StageLiquidated),
	"liquidacao": string(financial.StageLiquidated),
	"pagamento":  string(financial.StagePaid),
	"estorno":    string(financial.StageReversed),
}

var contracts = map[string]municipal_candidate.Contract{
	"despesas_municipais": {
		SourceID: SourceID, DatasetID: "despesas_municipais", CandidateType: "municipal_expense_candidate",
		LayoutVersion: municipal_candidate.CandidateLayoutV1,
		Fields: []municipal_candidate.Field{
			{Name: "municipality_ibge_code", Kind: "municipality", Required: true},
			{Name: "exercise", Kind: "integer", Required: true},
			{Name: "budget_unit_label", Kind: "string", Required: true},
			{Name: "expense_document_id", Kind: "string", Required: true},
			{Name: "execution_stage", Kind: "string", Required: true, KeyAliases: expenseStageAliases},
			{Name: "beneficiary_label", Kind: "string", Required: true},
			{Name: "event_date", Kind: "date", Required: true},
			{Name: "amount_brl", Kind: "decimal", Required: true},
			{Name: "reversal_amount_brl", Kind: "decimal", Required: true},
			{Name: "amendment_link_status", Kind: "string", Required: true},
		},
		KeyFields:  []string{"exercise", "budget_unit_label", "expense_document_id", "execution_stage", "event_date"},
		DateFields: []string{"event_date"}, MoneyFields: []string{"amount_brl", "reversal_amount_brl"},
	},
	"receitas_municipais": {
		SourceID: SourceID, DatasetID: "receitas_municipais", CandidateType: "municipal_revenue_candidate",
		LayoutVersion: municipal_candidate.CandidateLayoutV1,
		Fields: []municipal_candidate.Field{
			{Name: "municipality_ibge_code", Kind: "municipality", Required: true},
			{Name: "exercise", Kind: "integer", Required: true},
			{Name: "budget_unit_label", Kind: "string", Required: true},
			{Name: "revenue_code", Kind: "string", Required: true},
			{Name: "funding_source_label", Kind: "string", Required: true},
			{Name: "revenue_document_id", Kind: "string", Required: true},
			{Name: "event_date", Kind: "date", Required: true},
			{Name: "amount_brl", Kind: "decimal", Required: true},
			{Name: "adjustment_amount_brl", Kind: "decimal", Required: true, AllowNegative: true},
		},
		KeyFields:  []string{"exercise", "budget_unit_label", "revenue_code", "revenue_document_id", "event_date"},
		DateFields: []string{"event_date"}, MoneyFields: []string{"amount_brl", "adjustment_amount_brl"},
	},
}

type Options = municipal_candidate.Options
type Summary = municipal_candidate.Summary

type ExpenseCandidate struct {
	Record             municipal_candidate.Record
	Phase              financial.Phase
	Stage              financial.Stage
	AmountBRL          string
	ReversalAmountBRL  string
	ReversalLinkStatus string
	AttributionStatus  string
	AttributionReason  string
}

type RevenueCandidate struct {
	Record                municipal_candidate.Record
	Phase                 financial.Phase
	Stage                 financial.Stage
	AmountBRL             string
	AdjustmentAmountBRL   string
	ReceiptClassification string
	AttributionStatus     string
}

type ExpenseHandler func(ExpenseCandidate) error
type RevenueHandler func(RevenueCandidate) error

func DatasetIDs() []string { return []string{"despesas_municipais", "receitas_municipais"} }

func ContractFor(datasetID string) (municipal_candidate.Contract, bool) {
	contract, ok := contracts[datasetID]
	return municipal_candidate.CloneContract(contract), ok
}

func ImportExpensesCSV(ctx context.Context, options Options, input io.Reader, emit ExpenseHandler) (Summary, error) {
	if emit == nil || options.ExpectedMunicipalityCode != MunicipalityCode {
		return Summary{}, municipal_candidate.ErrInvalidInput
	}
	contract, ok := ContractFor("despesas_municipais")
	if !ok {
		return Summary{}, municipal_candidate.ErrInvalidInput
	}
	var candidates []ExpenseCandidate
	summary, err := municipal_candidate.StreamCSV(ctx, contract, input, options, func(record municipal_candidate.Record) error {
		stage, ok := expenseStage(record.Fields["execution_stage"])
		if !ok || !municipal_candidate.ValidateExercise(record.Fields["exercise"]) {
			return municipal_candidate.ErrInvalidRecord
		}
		candidate := ExpenseCandidate{
			Record: record, Phase: financial.PhaseLocal, Stage: stage,
			AmountBRL:         record.NormalizedAmounts["amount_brl"],
			ReversalAmountBRL: record.NormalizedAmounts["reversal_amount_brl"],
			AttributionStatus: AttributionUnattributed,
			AttributionReason: "NO_EXPLICIT_VERIFIED_AMENDMENT_IDENTIFIER",
		}
		if stage == financial.StageReversed || candidate.ReversalAmountBRL != "0.00" {
			candidate.ReversalLinkStatus = ReversalUnlinked
		}
		candidates = append(candidates, candidate)
		return nil
	})
	if err != nil {
		return Summary{}, err
	}
	for _, candidate := range candidates {
		if err := emit(candidate); err != nil {
			return Summary{}, err
		}
	}
	return summary, nil
}

func ImportRevenuesCSV(ctx context.Context, options Options, input io.Reader, emit RevenueHandler) (Summary, error) {
	if emit == nil || options.ExpectedMunicipalityCode != MunicipalityCode {
		return Summary{}, municipal_candidate.ErrInvalidInput
	}
	contract, ok := ContractFor("receitas_municipais")
	if !ok {
		return Summary{}, municipal_candidate.ErrInvalidInput
	}
	var candidates []RevenueCandidate
	summary, err := municipal_candidate.StreamCSV(ctx, contract, input, options, func(record municipal_candidate.Record) error {
		if !municipal_candidate.ValidateExercise(record.Fields["exercise"]) {
			return municipal_candidate.ErrInvalidRecord
		}
		candidates = append(candidates, RevenueCandidate{
			Record: record, Phase: financial.PhaseLocal, Stage: financial.StageUnknown,
			AmountBRL:             record.NormalizedAmounts["amount_brl"],
			AdjustmentAmountBRL:   record.NormalizedAmounts["adjustment_amount_brl"],
			ReceiptClassification: ReceiptNotTransfer, AttributionStatus: AttributionUnattributed,
		})
		return nil
	})
	if err != nil {
		return Summary{}, err
	}
	for _, candidate := range candidates {
		if err := emit(candidate); err != nil {
			return Summary{}, err
		}
	}
	return summary, nil
}

func expenseStage(value string) (financial.Stage, bool) {
	stage, ok := expenseStageAliases[strings.ToLower(strings.TrimSpace(value))]
	return financial.Stage(stage), ok
}
