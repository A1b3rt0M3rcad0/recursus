package identity

import (
	"errors"
	"fmt"
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/geography"
)

var (
	ErrInvalidIdentity     = errors.New("identity namespace and external key are required")
	ErrInvalidCNPJ         = errors.New("CNPJ must contain fourteen digits and valid check digits")
	ErrInvalidName         = errors.New("name is required")
	ErrInvalidKind         = errors.New("author kind is required")
	ErrInvalidMunicipality = errors.New("municipality IBGE code must contain seven digits")
	ErrEmptyAlias          = errors.New("alias is required")
	ErrDuplicateAlias      = errors.New("aliases must be unique within an identity")
)

// ExternalIdentity is an opaque key whose meaning is limited to its namespace.
type ExternalIdentity struct {
	Namespace   string
	ExternalKey string
}

func NewExternalIdentity(namespace, externalKey string) (ExternalIdentity, error) {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" || strings.TrimSpace(externalKey) == "" {
		return ExternalIdentity{}, ErrInvalidIdentity
	}
	return ExternalIdentity{Namespace: namespace, ExternalKey: externalKey}, nil
}

type PublicEntity struct {
	Identity         ExternalIdentity
	CNPJ             string
	Name             string
	MunicipalityIBGE geography.IBGECode
	Aliases          []string
}

// IsValidCNPJ reports whether value is a fourteen-digit CNPJ with valid check digits.
func IsValidCNPJ(value string) bool {
	return validCNPJ(strings.TrimSpace(value))
}

// NewPublicEntity validates the source identity and optional stable references.
// It does not merge entities by name or alias; alias collisions across entities are valid.
func NewPublicEntity(namespace, externalKey, cnpj, name, municipalityIBGE string, aliases []string) (PublicEntity, error) {
	identity, err := NewExternalIdentity(namespace, externalKey)
	if err != nil {
		return PublicEntity{}, err
	}

	cnpj = strings.TrimSpace(cnpj)
	if cnpj != "" && !validCNPJ(cnpj) {
		return PublicEntity{}, ErrInvalidCNPJ
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return PublicEntity{}, ErrInvalidName
	}

	municipalityCode := geography.IBGECode("")
	if strings.TrimSpace(municipalityIBGE) != "" {
		municipalityCode, err = geography.ParseIBGECode(strings.TrimSpace(municipalityIBGE))
		if err != nil {
			return PublicEntity{}, fmt.Errorf("%w: %v", ErrInvalidMunicipality, err)
		}
	}
	validatedAliases, err := validateAliases(aliases)
	if err != nil {
		return PublicEntity{}, err
	}

	return PublicEntity{
		Identity:         identity,
		CNPJ:             cnpj,
		Name:             name,
		MunicipalityIBGE: municipalityCode,
		Aliases:          validatedAliases,
	}, nil
}

type Author struct {
	Identity ExternalIdentity
	Kind     string
	Name     string
	Aliases  []string
}

func NewAuthor(namespace, externalKey, kind, name string, aliases []string) (Author, error) {
	identity, err := NewExternalIdentity(namespace, externalKey)
	if err != nil {
		return Author{}, err
	}
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return Author{}, ErrInvalidKind
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Author{}, ErrInvalidName
	}
	validatedAliases, err := validateAliases(aliases)
	if err != nil {
		return Author{}, err
	}
	return Author{Identity: identity, Kind: kind, Name: name, Aliases: validatedAliases}, nil
}

func validateAliases(aliases []string) ([]string, error) {
	validated := make([]string, 0, len(aliases))
	seen := make(map[string]struct{}, len(aliases))
	for _, alias := range aliases {
		alias = strings.TrimSpace(alias)
		if alias == "" {
			return nil, ErrEmptyAlias
		}
		normalized := strings.ToLower(alias)
		if _, exists := seen[normalized]; exists {
			return nil, ErrDuplicateAlias
		}
		seen[normalized] = struct{}{}
		validated = append(validated, alias)
	}
	return validated, nil
}

func isDigits(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}
