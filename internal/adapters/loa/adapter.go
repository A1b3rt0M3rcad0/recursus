// Package loa maps candidate municipal LOA/amendment records and published
// acts. Documents remain evidence candidates and do not prove local execution.
package loa

import (
	"context"
	"io"
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/municipal_candidate"
)

const SourceID = "MUN-02"

const MunicipalityCode = "4207304"

const (
	DocumentHashUnverified = "UNVERIFIED_SOURCE_HASH_CLAIM"
	DocumentHashVerified   = "VERIFIED_STORED_PDF_BYTES"
	ValueAttributionNone   = "UNATTRIBUTED"
)

var contracts = map[string]municipal_candidate.Contract{
	"loa_emendas_atos": {
		SourceID: SourceID, DatasetID: "loa_emendas_atos", CandidateType: "municipal_loa_amendment_candidate",
		LayoutVersion: municipal_candidate.CandidateLayoutV1,
		Fields: []municipal_candidate.Field{
			{Name: "municipality_ibge_code", Kind: "municipality", Required: true},
			{Name: "exercise", Kind: "integer", Required: true},
			{Name: "document_type", Kind: "string", Required: true},
			{Name: "law_reference", Kind: "string", Required: true},
			{Name: "amendment_code", Kind: "string", Required: true},
			{Name: "author_label", Kind: "string", Required: true},
			{Name: "object_description", Kind: "string", Required: true},
			{Name: "beneficiary_label", Kind: "string", Required: true},
			{Name: "amount_brl", Kind: "decimal", Required: true},
			{Name: "documented_status", Kind: "string", Required: true},
			{Name: "edition", Kind: "string", Required: true},
			{Name: "page_number", Kind: "string", Required: true},
			{Name: "document_url", Kind: "url", Required: true},
			{Name: "document_hash", Kind: "string", Required: true},
		},
		KeyFields:  []string{"exercise", "law_reference", "amendment_code", "document_type", "edition", "page_number"},
		DateFields: []string{}, MoneyFields: []string{"amount_brl"},
	},
	"atos_retificacoes": {
		SourceID: SourceID, DatasetID: "atos_retificacoes", CandidateType: "municipal_amendment_act_candidate",
		LayoutVersion: municipal_candidate.CandidateLayoutV1,
		Fields: []municipal_candidate.Field{
			{Name: "municipality_ibge_code", Kind: "municipality", Required: true},
			{Name: "act_id", Kind: "string", Required: true},
			{Name: "target_amendment_code", Kind: "string", Required: true},
			{Name: "act_type", Kind: "string", Required: true},
			{Name: "publication_date", Kind: "date", Required: true},
			{Name: "previous_status", Kind: "string", Required: true},
			{Name: "new_status", Kind: "string", Required: true},
			{Name: "edition", Kind: "string", Required: true},
			{Name: "page_number", Kind: "string", Required: true},
			{Name: "document_url", Kind: "url", Required: true},
			{Name: "document_hash", Kind: "string", Required: true},
		},
		KeyFields:  []string{"act_id", "edition", "page_number"},
		DateFields: []string{"publication_date"},
	},
}

type Options = municipal_candidate.Options
type Summary = municipal_candidate.Summary

type AmendmentCandidate struct {
	Record                 municipal_candidate.Record
	StatusCandidate        string
	SourceStatusClaim      string
	AmountBRL              string
	DocumentHashClaim      string
	DocumentHashClaimState string
	ValueAttributionStatus string
}

type ActCandidate struct {
	Record                 municipal_candidate.Record
	ActTypeCandidate       string
	TargetAmendmentCode    string
	PreviousStatusClaim    string
	NewStatusClaim         string
	DocumentHashClaim      string
	DocumentHashClaimState string
}

type AmendmentHandler func(AmendmentCandidate) error
type ActHandler func(ActCandidate) error

func DatasetIDs() []string { return []string{"loa_emendas_atos", "atos_retificacoes"} }

func ContractFor(datasetID string) (municipal_candidate.Contract, bool) {
	contract, ok := contracts[datasetID]
	return municipal_candidate.CloneContract(contract), ok
}

func ImportAmendmentsCSV(ctx context.Context, options Options, input io.Reader, emit AmendmentHandler) (Summary, error) {
	if emit == nil || options.ExpectedMunicipalityCode != MunicipalityCode {
		return Summary{}, municipal_candidate.ErrInvalidInput
	}
	contract, ok := ContractFor("loa_emendas_atos")
	if !ok {
		return Summary{}, municipal_candidate.ErrInvalidInput
	}
	var candidates []AmendmentCandidate
	summary, err := municipal_candidate.StreamCSV(ctx, contract, input, options, func(record municipal_candidate.Record) error {
		status, ok := amendmentStatus(record.Fields["documented_status"])
		if !ok || !municipal_candidate.ValidateExercise(record.Fields["exercise"]) {
			return municipal_candidate.ErrInvalidRecord
		}
		candidates = append(candidates, AmendmentCandidate{
			Record: record, StatusCandidate: status, SourceStatusClaim: record.Fields["documented_status"],
			AmountBRL:         record.NormalizedAmounts["amount_brl"],
			DocumentHashClaim: record.Fields["document_hash"], DocumentHashClaimState: DocumentHashUnverified,
			ValueAttributionStatus: ValueAttributionNone,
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

func ImportActsCSV(ctx context.Context, options Options, input io.Reader, emit ActHandler) (Summary, error) {
	if emit == nil || options.ExpectedMunicipalityCode != MunicipalityCode {
		return Summary{}, municipal_candidate.ErrInvalidInput
	}
	contract, ok := ContractFor("atos_retificacoes")
	if !ok {
		return Summary{}, municipal_candidate.ErrInvalidInput
	}
	var candidates []ActCandidate
	summary, err := municipal_candidate.StreamCSV(ctx, contract, input, options, func(record municipal_candidate.Record) error {
		actType, ok := actType(record.Fields["act_type"])
		if !ok {
			return municipal_candidate.ErrInvalidRecord
		}
		candidates = append(candidates, ActCandidate{
			Record: record, ActTypeCandidate: actType, TargetAmendmentCode: record.Fields["target_amendment_code"],
			PreviousStatusClaim: record.Fields["previous_status"], NewStatusClaim: record.Fields["new_status"],
			DocumentHashClaim: record.Fields["document_hash"], DocumentHashClaimState: DocumentHashUnverified,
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

func amendmentStatus(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "proposta", "proposed":
		return "PROPOSED", true
	case "prevista", "planned":
		return "DOCUMENTED_AS_PLANNED", true
	case "aprovada_no_documento", "authorized_in_document":
		return "DOCUMENTED_AS_APPROVED", true
	case "alterada_no_documento", "changed_in_document":
		return "DOCUMENTED_AS_CHANGED", true
	case "impedida_no_documento", "blocked_in_document":
		return "DOCUMENTED_AS_BLOCKED", true
	default:
		return "", false
	}
}

func actType(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "alteracao", "alteração":
		return "AMENDMENT_CHANGE", true
	case "remanejamento":
		return "REALLOCATION", true
	case "retificacao", "retificação":
		return "CORRECTION", true
	default:
		return "", false
	}
}
