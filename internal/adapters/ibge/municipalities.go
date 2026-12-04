package ibge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/geography"
)

const maxMunicipalityResponseBytes = 16 << 20

var (
	ErrEmptyResponse    = errors.New("IBGE returned no municipality records")
	ErrResponseTooLarge = errors.New("IBGE municipality response exceeds 16 MiB")
)

type municipalityRecord struct {
	ID          json.Number `json:"id"`
	Name        string      `json:"nome"`
	Microregion *struct {
		Mesoregion *struct {
			UF *struct {
				Acronym string `json:"sigla"`
			} `json:"UF"`
		} `json:"mesorregiao"`
	} `json:"microrregiao"`
}

// DecodeMunicipalities maps the candidate IBGE Localidades response shape to the geography domain.
// The live response schema remains unverified in the current environment.
func DecodeMunicipalities(reader io.Reader) ([]geography.Municipality, error) {
	if reader == nil {
		return nil, errors.New("IBGE response reader is required")
	}
	payload, err := io.ReadAll(io.LimitReader(reader, maxMunicipalityResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read IBGE municipality response: %w", err)
	}
	if len(payload) > maxMunicipalityResponseBytes {
		return nil, ErrResponseTooLarge
	}

	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var records []municipalityRecord
	if err := decoder.Decode(&records); err != nil {
		return nil, fmt.Errorf("decode IBGE municipality response: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return nil, errors.New("IBGE municipality response contains multiple JSON values")
		}
		return nil, fmt.Errorf("decode trailing IBGE response data: %w", err)
	}
	if len(records) == 0 {
		return nil, ErrEmptyResponse
	}

	municipalities := make([]geography.Municipality, 0, len(records))
	seen := make(map[geography.IBGECode]struct{}, len(records))
	for index, record := range records {
		uf := ""
		if record.Microregion != nil && record.Microregion.Mesoregion != nil && record.Microregion.Mesoregion.UF != nil {
			uf = record.Microregion.Mesoregion.UF.Acronym
		}
		municipality, err := geography.NewMunicipality(record.ID.String(), uf, record.Name)
		if err != nil {
			return nil, fmt.Errorf("IBGE municipality record %d: %w", index+1, err)
		}
		if _, exists := seen[municipality.IBGECode]; exists {
			return nil, fmt.Errorf("duplicate IBGE municipality code %s", municipality.IBGECode)
		}
		seen[municipality.IBGECode] = struct{}{}
		municipalities = append(municipalities, municipality)
	}
	return municipalities, nil
}
