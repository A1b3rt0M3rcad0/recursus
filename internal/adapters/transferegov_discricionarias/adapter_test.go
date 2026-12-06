package transferegov_discricionarias

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transferegov_candidates"
)

func TestProposalAndInstrumentRemainDistinctAcrossJSONAndCSV(t *testing.T) {
	if len(DatasetIDs()) != 4 {
		t.Fatalf("FED-04 datasets=%v", DatasetIDs())
	}
	var proposal, instrument transferegov_candidates.Record
	_, err := ImportJSON(context.Background(), "propostas_discricionarias", strings.NewReader(`[{"proposal_id":"000017","program_id":"000002","municipality_ibge_code":"4207304","proposed_amount_brl":500}]`), transferegov_candidates.Options{}, func(record transferegov_candidates.Record) error {
		proposal = record
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ImportCSV(context.Background(), "instrumentos_discricionarias", strings.NewReader("instrument_id;proposal_id;exercise;instrument_value_brl\n000041;000017;2025;400\n"), transferegov_candidates.Options{Encoding: "utf8", Delimiter: ';'}, func(record transferegov_candidates.Record) error {
		instrument = record
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if proposal.SourceID != SourceID || instrument.SourceID != SourceID || proposal.DatasetID == instrument.DatasetID ||
		proposal.CandidateEntityType != "proposal" || instrument.CandidateEntityType != "instrument" || proposal.EntityType != "administrative_observation" {
		t.Fatalf("proposal/instrument distinction lost: proposal=%#v instrument=%#v", proposal, instrument)
	}
	orphans := transferegov_candidates.FindOrphans([]transferegov_candidates.Record{instrument}, []transferegov_candidates.Record{proposal}, "proposal_id", "proposal_id")
	if len(orphans) != 0 {
		t.Fatalf("proposal relation was not linked by its ID: %#v", orphans)
	}
	if proposal.ExternalKey != "000017" {
		t.Fatalf("proposal key should use its official candidate ID only: %q", proposal.ExternalKey)
	}
	unknown := transferegov_candidates.CompareIdentifiers([]transferegov_candidates.Record{instrument}, []transferegov_candidates.Record{instrument}, "instrument_id", "instrument_id", false)
	if unknown.Status != "UNKNOWN_UNVERIFIED" {
		t.Fatalf("cross-source namespace equivalence was assumed: %#v", unknown)
	}
}

func TestContractForReturnsIndependentContract(t *testing.T) {
	contract, ok := ContractFor("propostas_discricionarias")
	if !ok {
		t.Fatal("proposal contract not found")
	}
	contract.KeyFields[0] = "mutated"
	contract.CandidateFields[0] = "mutated"
	contract.RelationshipFields[0] = "mutated"
	contract.CandidateTypes["proposal_id"] = "number"
	second, _ := ContractFor("propostas_discricionarias")
	if second.KeyFields[0] != "proposal_id" || second.CandidateFields[0] != "proposal_id" || second.RelationshipFields[0] != "program_id" || second.CandidateTypes["proposal_id"] != "string" {
		t.Fatalf("ContractFor exposed shared contract state: %#v", second)
	}
}

func TestImportCSVRejectsDatasetsOutsideFormatManifest(t *testing.T) {
	emitted := false
	_, err := ImportCSV(context.Background(), "propostas_discricionarias", strings.NewReader("proposal_id;program_id;municipality_ibge_code;proposed_amount_brl\n1;p;4207304;10\n"), transferegov_candidates.Options{Encoding: "utf8", Delimiter: ';'}, func(transferegov_candidates.Record) error {
		emitted = true
		return nil
	})
	if !errors.Is(err, transferegov_candidates.ErrInvalidInput) || emitted {
		t.Fatalf("CSV outside the FED-04 format manifest must be rejected: err=%v emitted=%v", err, emitted)
	}
}
