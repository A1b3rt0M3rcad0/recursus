package geography

import "testing"

func TestNewMunicipalityUsesSevenDigitIBGECodeAsIdentity(t *testing.T) {
	municipality, err := NewMunicipality("4207304", "SC", "Imbituba")
	if err != nil {
		t.Fatalf("NewMunicipality returned error: %v", err)
	}
	if municipality.IBGECode != "4207304" {
		t.Fatalf("IBGECode = %q, want %q", municipality.IBGECode, "4207304")
	}
	if municipality.Name != "Imbituba" || municipality.UF != "SC" {
		t.Fatalf("municipality = %#v, want Imbituba/SC", municipality)
	}
}

func TestNewMunicipalityRejectsInvalidIdentityAndGeography(t *testing.T) {
	tests := []struct {
		name string
		code string
		uf   string
		city string
	}{
		{name: "short IBGE code", code: "420730", uf: "SC", city: "Imbituba"},
		{name: "non-numeric IBGE code", code: "42A7304", uf: "SC", city: "Imbituba"},
		{name: "unknown UF", code: "4207304", uf: "ZZ", city: "Imbituba"},
		{name: "missing municipality name", code: "4207304", uf: "SC", city: "  "},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewMunicipality(test.code, test.uf, test.city); err == nil {
				t.Fatal("NewMunicipality accepted invalid data")
			}
		})
	}
}

func TestMunicipalityAliasesAreScopedToStableIdentity(t *testing.T) {
	first, err := NewMunicipalityWithAliases("9999991", "SC", "Santa Clara", []string{"Santa Clara do Sul"})
	if err != nil {
		t.Fatalf("NewMunicipalityWithAliases returned error: %v", err)
	}
	second, err := NewMunicipalityWithAliases("9999992", "RS", "Santa Clara", []string{"Santa Clara do Sul"})
	if err != nil {
		t.Fatalf("homonymous municipality alias should be allowed: %v", err)
	}
	if first.IBGECode == second.IBGECode || first.Name != second.Name || first.Aliases[0] != second.Aliases[0] {
		t.Fatalf("homonymous municipalities were conflated: first=%#v second=%#v", first, second)
	}
	if _, err := NewMunicipalityWithAliases("9999991", "SC", "Santa Clara", []string{"Alias", " alias "}); err != ErrDuplicateAlias {
		t.Fatalf("duplicate aliases error = %v, want %v", err, ErrDuplicateAlias)
	}
}
