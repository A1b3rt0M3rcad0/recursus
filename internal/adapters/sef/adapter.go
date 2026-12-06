// Package sef contains SC-02 state-emendment and budget-execution candidates.
// The layouts remain local candidates until the official exports are observed.
package sef

import (
	"context"
	"io"
	"sort"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_candidates"
)

const (
	SourceID          = "SC-02"
	CandidateLayoutV1 = "candidate-v1"
)

var contracts = map[string]sc_candidates.Contract{
	"emendas_estaduais": {
		SourceID: SourceID, DatasetID: "emendas_estaduais", CandidateEntityType: "state_amendment", LayoutVersion: CandidateLayoutV1,
		CandidateFields: []string{"exercise", "amendment_code", "author_label", "amendment_type", "beneficiary_label", "beneficiary_municipality_code", "funding_source", "amount_brl"},
		CandidateTypes:  map[string]string{"exercise": "integer", "amendment_code": "string", "author_label": "string", "amendment_type": "string", "beneficiary_label": "string", "beneficiary_municipality_code": "string", "funding_source": "string", "amount_brl": "number"},
		KeyFields:       []string{"amendment_code"}, MoneyFields: []string{"amount_brl"},
	},
	"execucao_orcamentaria": {
		SourceID: SourceID, DatasetID: "execucao_orcamentaria", CandidateEntityType: "budget_event", LayoutVersion: CandidateLayoutV1,
		CandidateFields: []string{"exercise", "execution_document_id", "amendment_code", "execution_stage", "event_date", "beneficiary_label", "amount_brl"},
		CandidateTypes:  map[string]string{"exercise": "integer", "execution_document_id": "string", "amendment_code": "string", "execution_stage": "string", "event_date": "string", "beneficiary_label": "string", "amount_brl": "number"},
		KeyFields:       []string{"execution_document_id"}, RelationshipFields: []string{"amendment_code"},
		MoneyFields: []string{"amount_brl"}, DateFields: []string{"event_date"}, StageField: "execution_stage",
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
