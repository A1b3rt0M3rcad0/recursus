// Package sc_transferencias contains SC-01 candidate mappings. The candidate
// layout is suitable for validating an explicitly supplied manual export; no
// official CSV layout has been observed or verified in this environment.
package sc_transferencias

import (
	"context"
	"io"
	"sort"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_candidates"
)

const (
	SourceID          = "SC-01"
	CandidateLayoutV1 = "candidate-v1"
)

var contracts = map[string]sc_candidates.Contract{
	"transferencias_instrumentos": {
		SourceID: SourceID, DatasetID: "transferencias_instrumentos", CandidateEntityType: "state_instrument", LayoutVersion: CandidateLayoutV1,
		CandidateFields: []string{"exercise", "instrument_code", "instrument_type", "beneficiary_label", "beneficiary_municipality_code", "object_description", "ordinance_number", "planned_amount_brl", "transferred_amount_brl", "status"},
		CandidateTypes:  map[string]string{"exercise": "integer", "instrument_code": "string", "instrument_type": "string", "beneficiary_label": "string", "beneficiary_municipality_code": "string", "object_description": "string", "ordinance_number": "string", "planned_amount_brl": "number", "transferred_amount_brl": "number", "status": "string"},
		KeyFields:       []string{"instrument_code"}, MoneyFields: []string{"planned_amount_brl", "transferred_amount_brl"},
	},
	"repasses_eventos": {
		SourceID: SourceID, DatasetID: "repasses_eventos", CandidateEntityType: "transfer_event", LayoutVersion: CandidateLayoutV1,
		CandidateFields: []string{"instrument_code", "event_id", "event_type", "event_date", "amount_brl", "event_status"},
		CandidateTypes:  map[string]string{"instrument_code": "string", "event_id": "string", "event_type": "string", "event_date": "string", "amount_brl": "number", "event_status": "string"},
		KeyFields:       []string{"instrument_code", "event_id"}, RelationshipFields: []string{"instrument_code"},
		MoneyFields: []string{"amount_brl"}, DateFields: []string{"event_date"},
	},
	"despesas_prestacao": {
		SourceID: SourceID, DatasetID: "despesas_prestacao", CandidateEntityType: "expense_observation", LayoutVersion: CandidateLayoutV1,
		CandidateFields: []string{"instrument_code", "expense_document_id", "expense_date", "amount_brl", "accountability_status"},
		CandidateTypes:  map[string]string{"instrument_code": "string", "expense_document_id": "string", "expense_date": "string", "amount_brl": "number", "accountability_status": "string"},
		KeyFields:       []string{"instrument_code", "expense_document_id"}, RelationshipFields: []string{"instrument_code"},
		MoneyFields: []string{"amount_brl"}, DateFields: []string{"expense_date"},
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

func ContractFor(datasetID string) (sc_candidates.Contract, bool) {
	contract, ok := contracts[datasetID]
	return sc_candidates.CloneContract(contract), ok
}

func ContractForVersion(datasetID, layoutVersion string) (sc_candidates.Contract, bool) {
	contract, ok := ContractFor(datasetID)
	if !ok || contract.LayoutVersion != layoutVersion {
		return sc_candidates.Contract{}, false
	}
	return contract, true
}

func ImportCSV(ctx context.Context, datasetID string, options sc_candidates.Options, input io.Reader, emit sc_candidates.Handler) (sc_candidates.Summary, error) {
	contract, ok := ContractForVersion(datasetID, options.LayoutVersion)
	if !ok {
		return sc_candidates.Summary{}, sc_candidates.ErrInvalidInput
	}
	return sc_candidates.StreamCSV(ctx, contract, input, options, emit)
}
