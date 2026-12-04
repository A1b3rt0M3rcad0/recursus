package geography

import (
	"errors"
	"strings"
)

var (
	ErrInvalidIBGECode = errors.New("IBGE municipality code must contain seven digits")
	ErrInvalidUF       = errors.New("UF must be a Brazilian state abbreviation")
	ErrEmptyName       = errors.New("municipality name is required")
	ErrEmptyAlias      = errors.New("municipality alias is required")
	ErrDuplicateAlias  = errors.New("municipality aliases must be unique")
)

type IBGECode string

func ParseIBGECode(value string) (IBGECode, error) {
	if len(value) != 7 {
		return "", ErrInvalidIBGECode
	}
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return "", ErrInvalidIBGECode
		}
	}
	return IBGECode(value), nil
}

type Municipality struct {
	IBGECode IBGECode
	UF       string
	Name     string
	Aliases  []string
}

var brazilianUFs = map[string]struct{}{
	"AC": {}, "AL": {}, "AP": {}, "AM": {}, "BA": {}, "CE": {}, "DF": {},
	"ES": {}, "GO": {}, "MA": {}, "MT": {}, "MS": {}, "MG": {}, "PA": {},
	"PB": {}, "PR": {}, "PE": {}, "PI": {}, "RJ": {}, "RN": {}, "RS": {},
	"RO": {}, "RR": {}, "SC": {}, "SP": {}, "SE": {}, "TO": {},
}

func NewMunicipality(ibgeCode, uf, name string) (Municipality, error) {
	return NewMunicipalityWithAliases(ibgeCode, uf, name, nil)
}

func NewMunicipalityWithAliases(ibgeCode, uf, name string, aliases []string) (Municipality, error) {
	code, err := ParseIBGECode(ibgeCode)
	if err != nil {
		return Municipality{}, err
	}
	if _, ok := brazilianUFs[uf]; !ok {
		return Municipality{}, ErrInvalidUF
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Municipality{}, ErrEmptyName
	}
	validatedAliases := make([]string, 0, len(aliases))
	seenAliases := make(map[string]struct{}, len(aliases))
	for _, alias := range aliases {
		alias = strings.TrimSpace(alias)
		if alias == "" {
			return Municipality{}, ErrEmptyAlias
		}
		normalized := strings.ToLower(alias)
		if _, exists := seenAliases[normalized]; exists {
			return Municipality{}, ErrDuplicateAlias
		}
		seenAliases[normalized] = struct{}{}
		validatedAliases = append(validatedAliases, alias)
	}
	return Municipality{IBGECode: code, UF: uf, Name: name, Aliases: validatedAliases}, nil
}
