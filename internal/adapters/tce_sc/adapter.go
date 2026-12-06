// Package tce_sc validates candidate exports from TCE/SC Farol and e-Sfinge.
// These records are secondary evidence and mirrors until source grain and
// deduplication are confirmed. They are never summed as primary facts.
package tce_sc

import (
	"context"
	"io"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_evidence"
)

const SourceID = "SC-05"

var contracts = map[string]sc_evidence.Contract{
	"painel_emendas_agregadas": {
		SourceID: SourceID, DatasetID: "painel_emendas_agregadas", CandidateType: "aggregated_amendment_mirror_candidate",
		LayoutVersion: sc_evidence.CandidateLayoutV1,
		Fields: []sc_evidence.Field{
			{Name: "exercise", Kind: "integer", Required: true},
			{Name: "source_sphere", Kind: "string", Required: true, AllowedValues: []string{"federal", "state", "municipal"}},
			{Name: "origin_source_label", Kind: "string", Required: true}, {Name: "amendment_code", Kind: "string", Required: true},
			{Name: "municipality_code", Kind: "string", Required: true}, {Name: "beneficiary_label", Kind: "string", Required: true},
			{Name: "amount_brl", Kind: "decimal", Required: true},
			{Name: "aggregation_role", Kind: "string", Required: true, AllowedValues: []string{"MIRROR"}},
		},
		KeyFields:      []string{"exercise", "source_sphere", "origin_source_label", "amendment_code", "municipality_code", "beneficiary_label"},
		RelationFields: []string{"amendment_code", "origin_source_label"}, MoneyFields: []string{"amount_brl"},
		FixedValues: map[string]string{"aggregation_role": "MIRROR"}, SecondaryEvidence: true, Mirror: true,
		LocationField: "municipality_code", LocationRole: "reported_municipality_not_execution_site",
	},
	"pagamentos_rastreaveis": {
		SourceID: SourceID, DatasetID: "pagamentos_rastreaveis", CandidateType: "payment_mirror_candidate",
		LayoutVersion: sc_evidence.CandidateLayoutV1,
		Fields: []sc_evidence.Field{
			{Name: "payment_id", Kind: "string", Required: true}, {Name: "exercise", Kind: "integer", Required: true},
			{Name: "origin_source_label", Kind: "string", Required: true}, {Name: "amendment_code", Kind: "string", Required: true},
			{Name: "payment_date", Kind: "date", Required: true}, {Name: "municipality_code", Kind: "string", Required: true},
			{Name: "supplier_label", Kind: "string"}, {Name: "amount_brl", Kind: "decimal", Required: true},
		},
		KeyFields: []string{"origin_source_label", "payment_id"}, RelationFields: []string{"amendment_code", "origin_source_label"},
		DateFields: []string{"payment_date"}, MoneyFields: []string{"amount_brl"}, SecondaryEvidence: true,
		Mirror: true, LocationField: "municipality_code", LocationRole: "reported_municipality_not_execution_site",
	},
	"esfinge_declaracoes": {
		SourceID: SourceID, DatasetID: "esfinge_declaracoes", CandidateType: "municipal_declaration_candidate",
		LayoutVersion: sc_evidence.CandidateLayoutV1,
		Fields: []sc_evidence.Field{
			{Name: "declaration_id", Kind: "string", Required: true}, {Name: "exercise", Kind: "integer", Required: true},
			{Name: "declaring_municipality_code", Kind: "string", Required: true}, {Name: "amendment_code", Kind: "string", Required: true},
			{Name: "reported_amount_brl", Kind: "decimal", Required: true}, {Name: "reporting_status", Kind: "string", Required: true},
			{Name: "is_secondary_evidence", Kind: "boolean", Required: true, AllowedValues: []string{"true"}},
		},
		KeyFields: []string{"declaration_id"}, RelationFields: []string{"amendment_code", "declaring_municipality_code"},
		MoneyFields: []string{"reported_amount_brl"}, FixedValues: map[string]string{"is_secondary_evidence": "true"},
		SecondaryEvidence: true, LocationField: "declaring_municipality_code", LocationRole: "declaring_municipality_not_execution_site",
	},
}

func DatasetIDs() []string {
	return []string{"esfinge_declaracoes", "pagamentos_rastreaveis", "painel_emendas_agregadas"}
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

func FindPotentialPrimaryOverlaps(candidates []sc_evidence.Record, primary []sc_evidence.PrimaryReference) []sc_evidence.PotentialOverlap {
	return sc_evidence.FindPotentialPrimaryOverlaps(candidates, primary)
}
