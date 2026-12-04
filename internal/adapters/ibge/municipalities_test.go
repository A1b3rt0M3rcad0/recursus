package ibge

import (
	"os"
	"strings"
	"testing"
)

func TestDecodeMunicipalitiesKeepsIBGEIdentityAndHomonyms(t *testing.T) {
	// This fixture is synthetic; the live IBGE endpoint was not reachable in this environment.
	payload, err := os.ReadFile("testdata/municipalities.synthetic.json")
	if err != nil {
		t.Fatalf("read synthetic fixture: %v", err)
	}

	municipalities, err := DecodeMunicipalities(strings.NewReader(string(payload)))
	if err != nil {
		t.Fatalf("DecodeMunicipalities returned error: %v", err)
	}
	if len(municipalities) != 3 {
		t.Fatalf("len(municipalities) = %d, want 3", len(municipalities))
	}
	if municipalities[0].IBGECode != "4207304" || municipalities[0].Name != "Imbituba" || municipalities[0].UF != "SC" {
		t.Fatalf("pilot municipality = %#v, want 4207304 / Imbituba / SC", municipalities[0])
	}
	if municipalities[1].Name != municipalities[2].Name || municipalities[1].IBGECode == municipalities[2].IBGECode {
		t.Fatalf("homonyms must remain separate by IBGE code: %#v, %#v", municipalities[1], municipalities[2])
	}
}

func TestDecodeMunicipalitiesRejectsInvalidAndAmbiguousResponses(t *testing.T) {
	tests := []struct {
		name    string
		payload string
	}{
		{name: "invalid IBGE code", payload: `[{"id":42,"nome":"Cidade","microrregiao":{"mesorregiao":{"UF":{"sigla":"SC"}}}}]`},
		{name: "missing state", payload: `[{"id":4207304,"nome":"Cidade"}]`},
		{name: "duplicate IBGE code", payload: `[{"id":4207304,"nome":"Cidade A","microrregiao":{"mesorregiao":{"UF":{"sigla":"SC"}}}},{"id":4207304,"nome":"Cidade B","microrregiao":{"mesorregiao":{"UF":{"sigla":"SC"}}}}]`},
		{name: "empty source response", payload: `[]`},
		{name: "trailing JSON value", payload: `[] []`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := DecodeMunicipalities(strings.NewReader(test.payload)); err == nil {
				t.Fatal("DecodeMunicipalities accepted invalid or ambiguous response")
			}
		})
	}
}
