package google_sheets

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type ValueKind string

const (
	KindText     ValueKind = "text"
	KindExercise ValueKind = "exercise"
	KindMoney    ValueKind = "money"
	KindDate     ValueKind = "date"
)

type FieldSpec struct {
	Name      string
	Position  int // Zero-based column reported by the project spec; -1 means header-only lookup.
	Aliases   []string
	Kind      ValueKind
	Required  bool
	Reference bool
}

type SheetLayout struct {
	DatasetID      string
	TabName        string
	HeaderRow      int // One-based row within the explicit range.
	EndColumn      int // One-based column count of the bounded read range.
	Fields         []FieldSpec
	KeyFields      []string
	Excluded       []int // Zero-based positions that must never be copied to a candidate.
	Interpretation string
}

var layouts = []SheetLayout{
	{
		DatasetID: "sheet_convenio_estado", TabName: "CONVÊNIO ESTADO", HeaderRow: 1, EndColumn: 15,
		Fields: []FieldSpec{
			field("exercise", -1, KindExercise, false, false, "exercício", "exercicio", "ano"),
			field("object_description", 0, KindText, true, false, "objeto", "descrição do objeto", "descricao do objeto"),
			field("status_label", 1, KindText, true, false, "situação", "situacao", "coluna 2", "status"),
			field("ordinance_reference", 2, KindText, true, true, "portaria", "número da portaria", "numero da portaria"),
			field("gazette_reference", 3, KindText, true, true, "doe", "diário oficial", "diario oficial"),
			field("secretariat_label", 4, KindText, true, false, "secretaria"),
			field("agreement_code", 5, KindText, true, true, "convênio", "convenio", "código do convênio", "codigo do convenio"),
			field("validity_period", 6, KindText, true, false, "vigência", "vigencia", "validade"),
			field("priority_label", 7, KindText, true, false, "prioridade"),
			field("sgpe_reference", 8, KindText, true, true, "sgp-e", "sgpe"),
			field("state_amount_brl", 11, KindMoney, true, false, "valor estado", "valor do estado", "valor"),
			field("sgpe_status_label", 13, KindText, true, false, "situação sgpe", "situacao sgpe", "status sgpe"),
		},
		KeyFields: []string{"exercise", "agreement_code"}, Excluded: []int{9, 10, 12, 14},
		Interpretation: "ADMINISTRATIVE_CLAIMS_NOT_PROOF_OF_TRANSFER_OR_PAYMENT",
	},
	{
		DatasetID: "sheet_uniao", TabName: "UNIÃO", HeaderRow: 1, EndColumn: 17,
		Fields: []FieldSpec{
			field("object_description", 0, KindText, true, false, "objeto", "descrição do objeto", "descricao do objeto"),
			field("status_label", 1, KindText, true, false, "situação", "situacao", "status"),
			field("proposal_or_agreement_code", 3, KindText, true, true, "código proposta/convênio", "codigo proposta/convenio", "código proposta", "codigo proposta", "proposta/convênio", "proposta/convenio"),
			field("exercise", 4, KindExercise, true, false, "ano", "exercício", "exercicio"),
			field("ordinance_or_operation_reference", 5, KindText, true, true, "portaria/operação", "portaria/operacao", "operação", "operacao", "portaria"),
			field("validity_period", 7, KindText, true, false, "vigência", "vigencia", "validade"),
			field("priority_label", 8, KindText, true, false, "prioridade"),
			field("amendment_or_program_label", 9, KindText, true, false, "emenda/programa", "emenda", "programa"),
			field("agency_label", 10, KindText, true, false, "órgão", "orgao"),
			field("ministry_label", 11, KindText, true, false, "secretaria/ministério", "secretaria/ministerio", "ministério", "ministerio", "secretaria"),
			field("amount_brl", 15, KindMoney, true, false, "valor união", "valor uniao", "valor união rs", "valor"),
		},
		KeyFields: []string{"exercise", "proposal_or_agreement_code"}, Excluded: []int{2, 6, 12, 13, 14, 16},
		Interpretation: "ADMINISTRATIVE_CLAIMS_NOT_PROOF_OF_TRANSFER_OR_PAYMENT",
	},
	{
		DatasetID: "sheet_emendas_estaduais", TabName: "EMENDAS ESTADUAIS", HeaderRow: 1, EndColumn: 16,
		Fields: []FieldSpec{
			field("loa_reference", 0, KindText, true, true, "loa", "lei orçamentária", "lei orcamentaria"),
			field("loa_exercise", 1, KindExercise, true, false, "ano loa", "exercício loa", "exercicio loa"),
			field("ordinance_number", 2, KindText, true, true, "portaria", "número portaria", "numero portaria"),
			field("ordinance_date", 3, KindDate, true, false, "data", "data portaria"),
			field("amendment_code", 4, KindText, true, true, "emenda", "número emenda", "numero emenda"),
			field("exercise", 5, KindExercise, true, false, "ano", "exercício", "exercicio"),
			field("object_description", 6, KindText, true, false, "objeto", "descrição do objeto", "descricao do objeto"),
			field("status_label", 7, KindText, true, false, "situação", "situacao", "status"),
			field("amount_brl", 8, KindMoney, true, false, "valor", "valor da emenda"),
			field("payment_column_date_candidate", 9, KindDate, false, false, "pago", "data pago", "data de pagamento"),
			field("author_label", 11, KindText, true, false, "deputado", "autor", "autoria"),
		},
		KeyFields: []string{"exercise", "amendment_code", "loa_reference"}, Excluded: []int{10, 12, 13, 14, 15},
		Interpretation: "AMENDMENT_STATUS_AND_DATE_ARE_UNVERIFIED_SOURCE_CLAIMS",
	},
	{
		DatasetID: "sheet_emendas_vereadores_2025_2026", TabName: "EMENDAS VEREADORES 2025-2026", HeaderRow: 2, EndColumn: 15,
		Fields: []FieldSpec{
			field("exercise", -1, KindExercise, false, false, "exercício", "exercicio", "ano"),
			field("object_description", 0, KindText, true, false, "objeto", "descrição do objeto", "descricao do objeto"),
			field("status_label", 1, KindText, true, false, "situação", "situacao", "status"),
			field("amendment_code", 2, KindText, true, true, "emenda", "número emenda", "numero emenda"),
			field("author_label", 3, KindText, true, false, "vereador", "autoria"),
			field("beneficiary_label", 4, KindText, true, false, "beneficiário", "beneficiario"),
			field("secretariat_label", 5, KindText, true, false, "secretaria"),
			field("budget_unit_label", 6, KindText, true, false, "unidade orçamentária", "unidade orcamentaria"),
			field("priority_label", 7, KindText, true, false, "prioridade"),
			field("expense_nature_label", 8, KindText, true, false, "natureza despesa", "natureza da despesa"),
			field("entry_date", 11, KindDate, true, false, "data", "data de entrada"),
			field("amount_brl", 12, KindMoney, true, false, "valor", "valor emenda"),
		},
		KeyFields: []string{"exercise", "amendment_code"}, Excluded: []int{9, 10, 13, 14},
		Interpretation: "MUNICIPAL_AMENDMENT_CANDIDATE_EXERCISE_REQUIRES_DOCUMENT_CONFIRMATION",
	},
	{
		DatasetID: "sheet_emendas_vereadores_2024_2025", TabName: "EMENDAS VEREADORES 2024-2025", HeaderRow: 2, EndColumn: 15,
		Fields: []FieldSpec{
			field("exercise", -1, KindExercise, false, false, "exercício", "exercicio", "ano"),
			field("object_description", 0, KindText, true, false, "objeto", "descrição do objeto", "descricao do objeto"),
			field("status_label", 1, KindText, true, false, "situação", "situacao", "status"),
			field("amendment_code", 2, KindText, true, true, "emenda", "número emenda", "numero emenda"),
			field("author_label", 3, KindText, true, false, "vereador", "autoria"),
			field("beneficiary_label", 4, KindText, true, false, "beneficiário", "beneficiario"),
			field("secretariat_label", 5, KindText, true, false, "secretaria"),
			field("budget_unit_label", 6, KindText, true, false, "unidade orçamentária", "unidade orcamentaria"),
			field("priority_label", 7, KindText, true, false, "prioridade"),
			field("expense_nature_label", 8, KindText, true, false, "natureza despesa", "natureza da despesa"),
			field("entry_date", 11, KindDate, true, false, "data", "data de entrada"),
			field("amount_brl", 12, KindMoney, true, false, "valor", "valor emenda"),
		},
		KeyFields: []string{"exercise", "amendment_code"}, Excluded: []int{9, 10, 13, 14},
		Interpretation: "MUNICIPAL_AMENDMENT_CANDIDATE_EXERCISE_REQUIRES_DOCUMENT_CONFIRMATION",
	},
	{
		DatasetID: "sheet_convenio_portaria_pendente", TabName: "CONVÊNIO ESTADO-PORTARIA NÃO PUBLICADA AINDA", HeaderRow: 1, EndColumn: 15,
		Fields: []FieldSpec{
			field("exercise", -1, KindExercise, false, false, "exercício", "exercicio", "ano"),
			field("object_description", 0, KindText, true, false, "objeto", "descrição do objeto", "descricao do objeto"),
			field("status_label", 1, KindText, true, false, "situação", "situacao", "status"),
			field("ordinance_reference", 2, KindText, true, true, "portaria", "número da portaria", "numero da portaria"),
			field("gazette_reference", 3, KindText, true, true, "doe", "diário oficial", "diario oficial"),
			field("secretariat_label", 4, KindText, true, false, "secretaria"),
			field("proposal_reference", 5, KindText, true, true, "convênio", "convenio", "proposta", "referência proposta", "referencia proposta"),
			field("validity_period", 6, KindText, true, false, "vigência", "vigencia", "validade"),
			field("priority_label", 7, KindText, true, false, "prioridade"),
			field("sgpe_reference", 8, KindText, true, true, "sgp-e", "sgpe"),
			field("amount_brl", 11, KindMoney, true, false, "valor", "valor estado"),
			field("sgpe_status_label", 13, KindText, true, false, "situação sgpe", "situacao sgpe", "status sgpe"),
		},
		KeyFields: []string{"exercise", "proposal_reference", "sgpe_reference"}, Excluded: []int{9, 10, 12, 14},
		Interpretation: "UNPUBLISHED_INSTRUMENT_NOT_ESTABLISHED_BY_SHEET_LABEL",
	},
}

var sensitiveTextPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\b\d{3}[.]?\d{3}[.]?\d{3}[-]?\d{2}\b`),
	regexp.MustCompile(`(?i)(?:\+?55\s*)?(?:\(?\d{2}\)?\s*)?9?\d{4}[-.\s]?\d{4}\b`),
	regexp.MustCompile(`(?i)\b[A-Z0-9._%+\-]+@[A-Z0-9.\-]+\.[A-Z]{2,}\b`),
}

var sensitiveAccountPattern = regexp.MustCompile(`(?i)\b(?:ag[eê]ncia|conta|banco|pix|chave pix)\b`)

func field(name string, position int, kind ValueKind, required, reference bool, aliases ...string) FieldSpec {
	return FieldSpec{Name: name, Position: position, Kind: kind, Required: required, Reference: reference, Aliases: aliases}
}

func Layouts() []SheetLayout {
	result := make([]SheetLayout, len(layouts))
	for index, layout := range layouts {
		result[index] = layout
		result[index].Fields = append([]FieldSpec(nil), layout.Fields...)
		for fieldIndex := range result[index].Fields {
			result[index].Fields[fieldIndex].Aliases = append([]string(nil), layout.Fields[fieldIndex].Aliases...)
		}
		result[index].KeyFields = append([]string(nil), layout.KeyFields...)
		result[index].Excluded = append([]int(nil), layout.Excluded...)
	}
	return result
}

func DatasetIDs() []string {
	ids := make([]string, 0, len(layouts))
	for _, layout := range layouts {
		ids = append(ids, layout.DatasetID)
	}
	return ids
}

func layoutForID(datasetID string) (SheetLayout, bool) {
	for _, layout := range layouts {
		if layout.DatasetID == datasetID {
			return layout, true
		}
	}
	return SheetLayout{}, false
}

func mapHeaders(layout SheetLayout, header []string) (map[string]int, []string, error) {
	if len(header) == 0 || len(header) > MaxColumns {
		return nil, nil, ErrSchemaDrift
	}
	resolved := make(map[string]int, len(layout.Fields))
	warnings := make([]string, 0)
	for _, field := range layout.Fields {
		if field.Position < -1 || field.Position >= layout.EndColumn {
			return nil, nil, ErrInvalidLayout
		}
		aliases := make(map[string]struct{}, len(field.Aliases))
		for _, alias := range field.Aliases {
			aliases[normalizeHeader(alias)] = struct{}{}
		}
		matches := make([]int, 0, 2)
		for position, value := range header {
			if isExcluded(layout, position) {
				continue
			}
			if _, ok := aliases[normalizeHeader(value)]; ok && normalizeHeader(value) != "" {
				matches = append(matches, position)
			}
		}
		if len(matches) == 1 {
			if isExcluded(layout, matches[0]) {
				return nil, nil, ErrSchemaDrift
			}
			resolved[field.Name] = matches[0]
			if field.Position >= 0 && matches[0] != field.Position {
				warnings = append(warnings, "HEADER_ALIAS_RELOCATED:"+field.Name)
			}
			continue
		}
		if len(matches) > 1 {
			if field.Position >= 0 && hasPosition(matches, field.Position) {
				if isExcluded(layout, field.Position) {
					return nil, nil, ErrSchemaDrift
				}
				resolved[field.Name] = field.Position
				warnings = append(warnings, "DUPLICATE_HEADER_DISAMBIGUATED_BY_LAYOUT:"+field.Name)
				continue
			}
			return nil, nil, ErrAmbiguousHeader
		}
		if field.Position >= 0 {
			if field.Position >= len(header) {
				if field.Required {
					return nil, nil, ErrSchemaDrift
				}
				continue
			}
			if isExcluded(layout, field.Position) {
				return nil, nil, ErrSchemaDrift
			}
			resolved[field.Name] = field.Position
			warnings = append(warnings, "POSITION_FALLBACK:"+field.Name)
			continue
		}
		if field.Required {
			return nil, nil, ErrSchemaDrift
		}
	}
	sort.Strings(warnings)
	return resolved, warnings, nil
}

func hasPosition(positions []int, expected int) bool {
	for _, position := range positions {
		if position == expected {
			return true
		}
	}
	return false
}

func normalizeHeader(value string) string {
	var normalized strings.Builder
	for _, character := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			normalized.WriteRune(character)
		}
	}
	return normalized.String()
}

func isExcluded(layout SheetLayout, position int) bool {
	for _, excluded := range layout.Excluded {
		if position == excluded {
			return true
		}
	}
	return false
}

func columnName(column int) string {
	if column < 1 {
		return ""
	}
	var result strings.Builder
	for column > 0 {
		column--
		result.WriteByte(byte('A' + column%26))
		column /= 26
	}
	characters := []rune(result.String())
	for left, right := 0, len(characters)-1; left < right; left, right = left+1, right-1 {
		characters[left], characters[right] = characters[right], characters[left]
	}
	return string(characters)
}

func parseConfiguredRange(layout SheetLayout, configured string) bool {
	prefix := "'" + strings.ReplaceAll(layout.TabName, "'", "''") + "'!A1:"
	if !strings.HasPrefix(configured, prefix) {
		return false
	}
	end := strings.TrimPrefix(configured, prefix)
	columnEnd := 0
	for _, character := range end {
		if character < 'A' || character > 'Z' {
			break
		}
		columnEnd = columnEnd*26 + int(character-'A'+1)
	}
	if columnEnd != layout.EndColumn {
		return false
	}
	rowEnd := strings.TrimPrefix(end, columnName(columnEnd))
	if rowEnd == "" {
		return false
	}
	for _, character := range rowEnd {
		if character < '0' || character > '9' {
			return false
		}
	}
	var row int
	if _, err := fmt.Sscanf(rowEnd, "%d", &row); err != nil || row < layout.HeaderRow || row > MaxRows {
		return false
	}
	return true
}
