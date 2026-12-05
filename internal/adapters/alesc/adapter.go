// Package alesc contains candidate mappings for ALESC emendas and work plans.
// These layouts validate explicit local files only; no official export has
// been observed or verified in this environment.
package alesc

import (
	"context"
	"io"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_evidence"
)

const SourceID = "SC-03"

var contracts = map[string]sc_evidence.Contract{
	"emendas_alesc": {
		SourceID: SourceID, DatasetID: "emendas_alesc", CandidateType: "state_amendment_candidate",
		LayoutVersion: sc_evidence.CandidateLayoutV1,
		Fields: []sc_evidence.Field{
			{Name: "exercise", Kind: "integer", Required: true}, {Name: "amendment_code", Kind: "string", Required: true},
			{Name: "author_label", Kind: "string", Required: true}, {Name: "group_label", Kind: "string", Required: true},
			{Name: "recipient_label", Kind: "string", Required: true}, {Name: "recipient_municipality_code", Kind: "string", Required: true},
			{Name: "amount_brl", Kind: "decimal", Required: true}, {Name: "amendment_status", Kind: "string", Required: true},
		},
		KeyFields: []string{"exercise", "amendment_code"}, MoneyFields: []string{"amount_brl"},
		LocationField: "recipient_municipality_code", LocationRole: "recipient_location_candidate",
	},
	"planos_trabalho": {
		SourceID: SourceID, DatasetID: "planos_trabalho", CandidateType: "work_plan_candidate",
		LayoutVersion: sc_evidence.CandidateLayoutV1,
		Fields: []sc_evidence.Field{
			{Name: "plan_code", Kind: "string", Required: true}, {Name: "amendment_code", Kind: "string", Required: true},
			{Name: "recipient_label", Kind: "string", Required: true}, {Name: "object_description", Kind: "string", Required: true},
			{Name: "plan_status", Kind: "string", Required: true}, {Name: "approved_amount_brl", Kind: "decimal", Required: true},
		},
		KeyFields: []string{"plan_code"}, RelationFields: []string{"amendment_code"}, MoneyFields: []string{"approved_amount_brl"},
	},
}

func DatasetIDs() []string {
	return []string{"emendas_alesc", "planos_trabalho"}
}

func ContractFor(datasetID string) (sc_evidence.Contract, bool) {
	contract, ok := contracts[datasetID]
	return sc_evidence.CloneContract(contract), ok
}

func ImportCSV(ctx context.Context, datasetID string, options sc_evidence.Options, input io.Reader, emit sc_evidence.Handler) (sc_evidence.Summary, error) {
	contract, ok := ContractFor(datasetID)
	if !ok || contract.LayoutVersion != options.LayoutVersion {
		return sc_evidence.Summary{}, sc_evidence.ErrInvalidInput
	}
	return sc_evidence.StreamCSV(ctx, contract, input, options, emit)
}
