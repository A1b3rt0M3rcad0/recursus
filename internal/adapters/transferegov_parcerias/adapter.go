// Package transferegov_parcerias contains candidate mappings for FED-03.
package transferegov_parcerias

import (
	"context"
	"io"
	"sort"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transferegov_candidates"
)

const SourceID = "FED-03"

var contracts = map[string]transferegov_candidates.Contract{
	"programas_parcerias": {
		SourceID: SourceID, DatasetID: "programas_parcerias", CandidateEntityType: "program",
		KeyFields: []string{"program_id"}, CandidateFields: []string{"program_id", "program_name", "agency_code"},
		CandidateTypes: map[string]string{"program_id": "string", "program_name": "string", "agency_code": "string"},
	},
	"instrumentos_parcerias": {
		SourceID: SourceID, DatasetID: "instrumentos_parcerias", CandidateEntityType: "instrument",
		KeyFields: []string{"instrument_id"}, CandidateFields: []string{"instrument_id", "program_id", "municipality_ibge_code", "total_value_brl"},
		CandidateTypes:     map[string]string{"instrument_id": "string", "program_id": "string", "municipality_ibge_code": "string", "total_value_brl": "number"},
		RelationshipFields: []string{"program_id"},
	},
	"eventos_financeiros": {
		SourceID: SourceID, DatasetID: "eventos_financeiros", CandidateEntityType: "financial_event",
		KeyFields: []string{"financial_event_id"}, CandidateFields: []string{"financial_event_id", "instrument_id", "event_type", "amount_brl"},
		CandidateTypes:     map[string]string{"financial_event_id": "string", "instrument_id": "string", "event_type": "string", "amount_brl": "number"},
		RelationshipFields: []string{"instrument_id"},
	},
	"planos_trabalho_parcerias": {
		SourceID: SourceID, DatasetID: "planos_trabalho_parcerias", CandidateEntityType: "work_plan",
		KeyFields: []string{"work_plan_id", "instrument_id"}, CandidateFields: []string{"work_plan_id", "instrument_id", "plan_status", "planned_amount_brl"},
		CandidateTypes:     map[string]string{"work_plan_id": "string", "instrument_id": "string", "plan_status": "string", "planned_amount_brl": "number"},
		RelationshipFields: []string{"instrument_id"},
	},
	"prestacao_contas_parcerias": {
		SourceID: SourceID, DatasetID: "prestacao_contas_parcerias", CandidateEntityType: "accountability",
		KeyFields: []string{"accountability_id", "instrument_id"}, CandidateFields: []string{"accountability_id", "instrument_id", "accountability_status", "submitted_at"},
		CandidateTypes:     map[string]string{"accountability_id": "string", "instrument_id": "string", "accountability_status": "string", "submitted_at": "string"},
		RelationshipFields: []string{"instrument_id"},
	},
}

func DatasetIDs() []string {
	result := make([]string, 0, len(contracts))
	for datasetID := range contracts {
		result = append(result, datasetID)
	}
	sort.Strings(result)
	return result
}

func ContractFor(datasetID string) (transferegov_candidates.Contract, bool) {
	contract, ok := contracts[datasetID]
	return transferegov_candidates.CloneContract(contract), ok
}

func ImportJSON(ctx context.Context, datasetID string, input io.Reader, options transferegov_candidates.Options, emit transferegov_candidates.Handler) (transferegov_candidates.Summary, error) {
	contract, ok := ContractFor(datasetID)
	if !ok {
		return transferegov_candidates.Summary{}, transferegov_candidates.ErrInvalidInput
	}
	return transferegov_candidates.StreamJSON(ctx, contract, input, options, emit)
}

func ImportCSV(ctx context.Context, datasetID string, input io.Reader, options transferegov_candidates.Options, emit transferegov_candidates.Handler) (transferegov_candidates.Summary, error) {
	contract, ok := ContractFor(datasetID)
	if !ok {
		return transferegov_candidates.Summary{}, transferegov_candidates.ErrInvalidInput
	}
	return transferegov_candidates.StreamCSV(ctx, contract, input, options, emit)
}
