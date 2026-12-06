// Package transferegov_discricionarias contains candidate mappings for FED-04.
package transferegov_discricionarias

import (
	"context"
	"io"
	"sort"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transferegov_candidates"
)

const SourceID = "FED-04"

var contracts = map[string]transferegov_candidates.Contract{
	"programas_discricionarias": {
		SourceID: SourceID, DatasetID: "programas_discricionarias", CandidateEntityType: "program",
		KeyFields: []string{"program_id"}, CandidateFields: []string{"program_id", "exercise", "program_name"},
		CandidateTypes: map[string]string{"program_id": "string", "exercise": "integer", "program_name": "string"},
	},
	"propostas_discricionarias": {
		SourceID: SourceID, DatasetID: "propostas_discricionarias", CandidateEntityType: "proposal",
		KeyFields: []string{"proposal_id"}, CandidateFields: []string{"proposal_id", "program_id", "municipality_ibge_code", "proposed_amount_brl"},
		CandidateTypes:     map[string]string{"proposal_id": "string", "program_id": "string", "municipality_ibge_code": "string", "proposed_amount_brl": "number"},
		RelationshipFields: []string{"program_id"},
	},
	"metas_discricionarias": {
		SourceID: SourceID, DatasetID: "metas_discricionarias", CandidateEntityType: "goal",
		KeyFields: []string{"goal_id", "proposal_id"}, CandidateFields: []string{"goal_id", "proposal_id", "goal_description", "target_amount_brl"},
		CandidateTypes:     map[string]string{"goal_id": "string", "proposal_id": "string", "goal_description": "string", "target_amount_brl": "number"},
		RelationshipFields: []string{"proposal_id"},
	},
	"instrumentos_discricionarias": {
		SourceID: SourceID, DatasetID: "instrumentos_discricionarias", CandidateEntityType: "instrument",
		KeyFields: []string{"instrument_id", "proposal_id"}, CandidateFields: []string{"instrument_id", "proposal_id", "exercise", "instrument_value_brl"},
		CandidateTypes:     map[string]string{"instrument_id": "string", "proposal_id": "string", "exercise": "integer", "instrument_value_brl": "number"},
		RelationshipFields: []string{"proposal_id"},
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
	if datasetID != "instrumentos_discricionarias" {
		return transferegov_candidates.Summary{}, transferegov_candidates.ErrInvalidInput
	}
	contract, ok := ContractFor(datasetID)
	if !ok {
		return transferegov_candidates.Summary{}, transferegov_candidates.ErrInvalidInput
	}
	return transferegov_candidates.StreamCSV(ctx, contract, input, options, emit)
}
