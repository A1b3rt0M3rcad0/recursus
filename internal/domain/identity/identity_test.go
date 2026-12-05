package identity

import (
	"testing"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/geography"
)

func TestExternalIdentityIsScopedByNamespace(t *testing.T) {
	state, err := NewExternalIdentity("sc:public-entity", "prefeitura-1")
	if err != nil {
		t.Fatalf("NewExternalIdentity returned error: %v", err)
	}
	federal, err := NewExternalIdentity("federal:public-entity", "prefeitura-1")
	if err != nil {
		t.Fatalf("NewExternalIdentity returned error: %v", err)
	}
	if state == federal {
		t.Fatal("identities in different namespaces must remain distinct")
	}
	duplicate, err := NewExternalIdentity("sc:public-entity", "prefeitura-1")
	if err != nil {
		t.Fatalf("NewExternalIdentity returned error: %v", err)
	}
	if state != duplicate {
		t.Fatalf("same namespace/key identity changed: got %#v, want %#v", duplicate, state)
	}
}

func TestNewExternalIdentityRejectsBlankComponents(t *testing.T) {
	for _, test := range []struct {
		name      string
		namespace string
		key       string
	}{
		{name: "blank namespace", namespace: "  ", key: "1"},
		{name: "blank external key", namespace: "municipal:entity", key: "\t"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewExternalIdentity(test.namespace, test.key); err == nil {
				t.Fatal("NewExternalIdentity accepted a blank identity component")
			}
		})
	}
}

func TestExternalIdentityPreservesOriginalExternalKeyCharacters(t *testing.T) {
	spaced, err := NewExternalIdentity("sc:public-entity", " 42 ")
	if err != nil {
		t.Fatalf("NewExternalIdentity returned error: %v", err)
	}
	if spaced.ExternalKey != " 42 " {
		t.Fatalf("ExternalKey = %q, want exact source value %q", spaced.ExternalKey, " 42 ")
	}
	plain, err := NewExternalIdentity("sc:public-entity", "42")
	if err != nil {
		t.Fatalf("NewExternalIdentity returned error: %v", err)
	}
	if spaced == plain {
		t.Fatal("distinct source key strings were collapsed")
	}
}

func TestNewPublicEntityValidatesStableReferencesAndAliases(t *testing.T) {
	entity, err := NewPublicEntity(
		"sc:public-entity", "prefeitura-1", "12345678000195", "Prefeitura de Imbituba", "4207304",
		[]string{"Prefeitura Municipal", "Paço Municipal"},
	)
	if err != nil {
		t.Fatalf("NewPublicEntity returned error: %v", err)
	}
	if entity.Identity.Namespace != "sc:public-entity" || entity.Identity.ExternalKey != "prefeitura-1" {
		t.Fatalf("entity identity = %#v", entity.Identity)
	}
	if entity.MunicipalityIBGE != geography.IBGECode("4207304") {
		t.Fatalf("MunicipalityIBGE = %q, want 4207304", entity.MunicipalityIBGE)
	}
	if len(entity.Aliases) != 2 {
		t.Fatalf("len(Aliases) = %d, want 2", len(entity.Aliases))
	}
}

func TestNewPublicEntityRejectsInvalidCNPJAndDuplicateAliases(t *testing.T) {
	for _, test := range []struct {
		name    string
		cnpj    string
		aliases []string
	}{
		{name: "invalid CNPJ format", cnpj: "123", aliases: []string{"Prefeitura"}},
		{name: "invalid CNPJ check digits", cnpj: "12345678901234", aliases: []string{"Prefeitura"}},
		{name: "normalized alias duplicate", cnpj: "", aliases: []string{"Prefeitura", " PREFEITURA "}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewPublicEntity("sc:entity", "1", test.cnpj, "Prefeitura", "", test.aliases); err == nil {
				t.Fatal("NewPublicEntity accepted invalid data")
			}
		})
	}
}

func TestNewAuthorUsesNamespaceAndAllowsDistinctAliasesPerIdentity(t *testing.T) {
	author, err := NewAuthor("sc:author:2024", "17", "person", "João Silva", []string{"João Silva", "Joao Silva"})
	if err != nil {
		t.Fatalf("NewAuthor returned error: %v", err)
	}
	if author.Identity.Namespace != "sc:author:2024" || author.Identity.ExternalKey != "17" {
		t.Fatalf("author identity = %#v", author.Identity)
	}
	if _, err := NewAuthor("federal:author:2024", "17", "person", "João Silva", []string{"João Silva"}); err != nil {
		t.Fatalf("same source key in another namespace should be valid: %v", err)
	}
	if _, err := NewAuthor("sc:author:2024", "18", "person", "João Silva", []string{"João Silva"}); err != nil {
		t.Fatalf("same alias on another identity should be valid: %v", err)
	}
}
