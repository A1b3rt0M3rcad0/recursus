package sc_transferencias

import (
	"encoding/json"
	"os"
	"testing"
)

func TestCandidateContractsMatchManifestFieldsAndTypes(t *testing.T) {
	data, err := os.ReadFile("../../../docs/sources/SC-01/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		SourceID string `json:"source_id"`
		Datasets []struct {
			DatasetID       string `json:"dataset_id"`
			CandidateSchema []struct {
				Name string `json:"name"`
				Type string `json:"type"`
			} `json:"candidate_schema"`
		} `json:"datasets"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.SourceID != SourceID || len(manifest.Datasets) != len(contracts) {
		t.Fatalf("manifest identity/datasets do not match package: %#v", manifest)
	}
	for _, dataset := range manifest.Datasets {
		contract, ok := ContractFor(dataset.DatasetID)
		if !ok || contract.SourceID != SourceID || len(contract.CandidateFields) != len(dataset.CandidateSchema) {
			t.Fatalf("contract missing or field count differs for %s", dataset.DatasetID)
		}
		for _, field := range dataset.CandidateSchema {
			if contract.CandidateTypes[field.Name] != field.Type || !containsField(contract.CandidateFields, field.Name) {
				t.Fatalf("manifest field %s:%s differs from contract %#v", field.Name, field.Type, contract)
			}
		}
	}
}

func TestDatasetIDsReturnsAllSC01Datasets(t *testing.T) {
	if len(DatasetIDs()) != 3 {
		t.Fatalf("SC-01 datasets=%v", DatasetIDs())
	}
}

func TestContractForVersionRejectsUnknownLayout(t *testing.T) {
	if _, ok := ContractForVersion("transferencias_instrumentos", "official-2023"); ok {
		t.Fatal("unobserved source layout must not be advertised as supported")
	}
}

func containsField(fields []string, target string) bool {
	for _, field := range fields {
		if field == target {
			return true
		}
	}
	return false
}
