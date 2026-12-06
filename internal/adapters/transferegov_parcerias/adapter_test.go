package transferegov_parcerias

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transferegov_candidates"
)

func TestFederatedParceriasContractsRemainIndependentAndLinkByIDs(t *testing.T) {
	if len(DatasetIDs()) != 5 {
		t.Fatalf("FED-03 datasets=%v", DatasetIDs())
	}
	var instrument, workPlan transferegov_candidates.Record
	_, err := ImportJSON(context.Background(), "instrumentos_parcerias", strings.NewReader(`[{"instrument_id":"000041","program_id":"000002","municipality_ibge_code":"4207304","total_value_brl":1000}]`), transferegov_candidates.Options{}, func(record transferegov_candidates.Record) error {
		instrument = record
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ImportJSON(context.Background(), "planos_trabalho_parcerias", strings.NewReader(`[{"work_plan_id":"000003","instrument_id":"000041","plan_status":"vigente","planned_amount_brl":900}]`), transferegov_candidates.Options{}, func(record transferegov_candidates.Record) error {
		workPlan = record
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if instrument.SourceID != SourceID || instrument.DatasetID == workPlan.DatasetID || instrument.CandidateEntityType != "instrument" || workPlan.CandidateEntityType != "work_plan" {
		t.Fatalf("FED-03 candidates collapsed: instrument=%#v workplan=%#v", instrument, workPlan)
	}
	orphans := transferegov_candidates.FindOrphans([]transferegov_candidates.Record{workPlan}, []transferegov_candidates.Record{instrument}, "instrument_id", "instrument_id")
	if len(orphans) != 0 {
		t.Fatalf("known exact instrument relation became orphan: %#v", orphans)
	}
	var fields map[string]any
	if err := json.Unmarshal(workPlan.Fields, &fields); err != nil || fields["candidate_schema_verified"] != false {
		t.Fatalf("work plan not preserved as unverified: fields=%s err=%v", workPlan.Fields, err)
	}
}

func TestContractForReturnsIndependentContract(t *testing.T) {
	contract, ok := ContractFor("instrumentos_parcerias")
	if !ok {
		t.Fatal("instrument contract not found")
	}
	contract.KeyFields[0] = "mutated"
	contract.CandidateFields[0] = "mutated"
	contract.RelationshipFields[0] = "mutated"
	contract.CandidateTypes["instrument_id"] = "number"
	second, _ := ContractFor("instrumentos_parcerias")
	if second.KeyFields[0] != "instrument_id" || second.CandidateFields[0] != "instrument_id" || second.RelationshipFields[0] != "program_id" || second.CandidateTypes["instrument_id"] != "string" {
		t.Fatalf("ContractFor exposed shared contract state: %#v", second)
	}
}

func TestImportCSVRejectsUnmanifestedFED03Format(t *testing.T) {
	emitted := false
	_, err := ImportCSV(context.Background(), "instrumentos_parcerias", strings.NewReader("instrument_id,program_id,municipality_ibge_code,total_value_brl\n1,p,4207304,1\n"), transferegov_candidates.Options{Encoding: "utf8", Delimiter: ','}, func(transferegov_candidates.Record) error {
		emitted = true
		return nil
	})
	if !errors.Is(err, transferegov_candidates.ErrInvalidInput) || emitted {
		t.Fatalf("FED-03 CSV without a format manifest must be rejected: err=%v emitted=%v", err, emitted)
	}
}
