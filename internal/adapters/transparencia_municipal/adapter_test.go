package transparencia_municipal_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/municipal_candidate"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transparencia_municipal"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/financial"
)

func TestExpenseStagesAndReversalsStaySeparateAndUnattributed(t *testing.T) {
	content := "municipality_ibge_code;exercise;budget_unit_label;expense_document_id;execution_stage;beneficiary_label;event_date;amount_brl;reversal_amount_brl;amendment_link_status\n" +
		"4207304;2024;Unidade A;000042;empenho;Org A;2024-02-12;1.000,00;0,00;sem_vinculo_verificado\n" +
		"4207304;2025;Unidade A;000042;liquidação;Org A;2025-03-12;800,00;0,00;sem_vinculo_verificado\n" +
		"4207304;2026;Unidade A;000042;estorno;Org A;2026-04-12;200,00;50,00;marcado_vinculado_sem_chave\n"
	var candidates []transparencia_municipal.ExpenseCandidate
	summary, err := transparencia_municipal.ImportExpensesCSV(context.Background(), options(), strings.NewReader(content), func(candidate transparencia_municipal.ExpenseCandidate) error {
		candidates = append(candidates, candidate)
		return nil
	})
	if err != nil || summary.Rows != 3 || len(candidates) != 3 {
		t.Fatalf("expense import = %#v, candidates=%#v, error=%v", summary, candidates, err)
	}
	wantStages := []financial.Stage{financial.StageCommitted, financial.StageLiquidated, financial.StageReversed}
	for index, candidate := range candidates {
		if candidate.Phase != financial.PhaseLocal || candidate.Stage != wantStages[index] ||
			candidate.AttributionStatus != transparencia_municipal.AttributionUnattributed ||
			candidate.Record.ObservedAt != options().ObservedAt || candidate.Record.ReferenceDates["event_date"] == "" {
			t.Fatalf("expense event stage, phase, attribution or date changed: %#v", candidate)
		}
	}
	if candidates[0].AmountBRL != "1000.00" || candidates[0].ReversalAmountBRL != "0.00" ||
		candidates[2].AmountBRL != "200.00" || candidates[2].ReversalAmountBRL != "50.00" ||
		candidates[2].ReversalLinkStatus != transparencia_municipal.ReversalUnlinked ||
		candidates[2].AttributionReason != "NO_EXPLICIT_VERIFIED_AMENDMENT_IDENTIFIER" {
		t.Fatalf("expense/reversal values were netted, lost, or linked without an identifier: %#v", candidates)
	}
}

func TestExpenseExternalKeyCanonicalizesStageAliasesAndDateLayouts(t *testing.T) {
	importedOptions := options()
	importedOptions.DateLayouts = []string{"2006-01-02", "02/01/2006"}
	readKey := func(stage, date string) string {
		t.Helper()
		content := "municipality_ibge_code;exercise;budget_unit_label;expense_document_id;execution_stage;beneficiary_label;event_date;amount_brl;reversal_amount_brl;amendment_link_status\n" +
			"4207304;2025;Unidade A;000042;" + stage + ";Org A;" + date + ";800,00;0,00;sem_vinculo_verificado\n"
		var key string
		_, err := transparencia_municipal.ImportExpensesCSV(context.Background(), importedOptions, strings.NewReader(content), func(candidate transparencia_municipal.ExpenseCandidate) error {
			key = candidate.Record.ExternalKey
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	canonical := readKey("liquidação", "2025-06-30")
	alias := readKey("LIQUIDACAO", "30/06/2025")
	if canonical != alias {
		t.Fatalf("equivalent execution stage/date produced different keys: %q != %q", canonical, alias)
	}

	duplicate := "municipality_ibge_code;exercise;budget_unit_label;expense_document_id;execution_stage;beneficiary_label;event_date;amount_brl;reversal_amount_brl;amendment_link_status\n" +
		"4207304;2025;Unidade A;000042;liquidação;Org A;2025-06-30;800,00;0,00;sem_vinculo_verificado\n" +
		"4207304;2025;Unidade A;000042;LIQUIDACAO;Org A;30/06/2025;800,00;0,00;sem_vinculo_verificado\n"
	var emitted int
	if _, err := transparencia_municipal.ImportExpensesCSV(context.Background(), importedOptions, strings.NewReader(duplicate), func(transparencia_municipal.ExpenseCandidate) error {
		emitted++
		return nil
	}); err != municipal_candidate.ErrDuplicateKey || emitted != 0 {
		t.Fatalf("equivalent expense duplicate emitted=%d, error=%v", emitted, err)
	}
}

func TestExpenseRejectsUnknownStageAndWrongMunicipalityBeforeEmission(t *testing.T) {
	base := "municipality_ibge_code;exercise;budget_unit_label;expense_document_id;execution_stage;beneficiary_label;event_date;amount_brl;reversal_amount_brl;amendment_link_status\n"
	for name, row := range map[string]string{
		"unknown stage":      "4207304;2025;Unit;doc;transferencia;Org;2025-01-01;10,00;0,00;unlinked\n",
		"other municipality": "4210001;2025;Unit;doc;pagamento;Org;2025-01-01;10,00;0,00;unlinked\n",
	} {
		t.Run(name, func(t *testing.T) {
			var emitted int
			_, err := transparencia_municipal.ImportExpensesCSV(context.Background(), options(), strings.NewReader(base+row), func(transparencia_municipal.ExpenseCandidate) error {
				emitted++
				return nil
			})
			if err == nil || emitted != 0 {
				t.Fatalf("invalid candidate emitted=%d, error=%v", emitted, err)
			}
		})
	}
}

func TestMUN01RejectsInvalidOrNoncanonicalExerciseWithoutEmission(t *testing.T) {
	expensesHeader := "municipality_ibge_code;exercise;budget_unit_label;expense_document_id;execution_stage;beneficiary_label;event_date;amount_brl;reversal_amount_brl;amendment_link_status\n"
	revenueHeader := "municipality_ibge_code;exercise;budget_unit_label;revenue_code;funding_source_label;revenue_document_id;event_date;amount_brl;adjustment_amount_brl\n"
	tests := []struct {
		name      string
		header    string
		row       string
		importCSV func(string, func() error) error
	}{
		{
			name:   "expense five digit year",
			header: expensesHeader,
			row:    "4207304;02025;Unit;doc;pagamento;Org;2025-01-01;10,00;0,00;unlinked\n",
			importCSV: func(content string, emit func() error) error {
				_, err := transparencia_municipal.ImportExpensesCSV(context.Background(), options(), strings.NewReader(content), func(transparencia_municipal.ExpenseCandidate) error {
					return emit()
				})
				return err
			},
		},
		{
			name:   "revenue nonnumeric year",
			header: revenueHeader,
			row:    "4207304;20x5;Unit;R1;Fonte;doc;2025-01-01;10,00;0,00\n",
			importCSV: func(content string, emit func() error) error {
				_, err := transparencia_municipal.ImportRevenuesCSV(context.Background(), options(), strings.NewReader(content), func(transparencia_municipal.RevenueCandidate) error {
					return emit()
				})
				return err
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			emitted := false
			err := test.importCSV(test.header+test.row, func() error { emitted = true; return nil })
			if err != municipal_candidate.ErrInvalidRecord || emitted {
				t.Fatalf("invalid exercise emitted=%t, error=%v", emitted, err)
			}
		})
	}
}

func TestMUN01AdapterRejectsDifferentPilotMunicipalityConfiguration(t *testing.T) {
	wrongScope := options()
	wrongScope.ExpectedMunicipalityCode = "4210001"
	if _, err := transparencia_municipal.ImportExpensesCSV(context.Background(), wrongScope, strings.NewReader(""), func(transparencia_municipal.ExpenseCandidate) error { return nil }); err == nil {
		t.Fatal("MUN-01 Imbituba adapter accepted a different municipality scope")
	}
}

func TestRevenueAdjustmentDoesNotBecomeTransferReceipt(t *testing.T) {
	content := "municipality_ibge_code;exercise;budget_unit_label;revenue_code;funding_source_label;revenue_document_id;event_date;amount_brl;adjustment_amount_brl\n" +
		"4207304;2025;Unidade A;SYN-REC-001;Fonte A;000091;2025-06-30;42.000,00;-2.000,00\n"
	var candidate transparencia_municipal.RevenueCandidate
	_, err := transparencia_municipal.ImportRevenuesCSV(context.Background(), options(), strings.NewReader(content), func(got transparencia_municipal.RevenueCandidate) error {
		candidate = got
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if candidate.AmountBRL != "42000.00" || candidate.AdjustmentAmountBRL != "-2000.00" ||
		candidate.Stage != financial.StageUnknown || candidate.ReceiptClassification != transparencia_municipal.ReceiptNotTransfer ||
		candidate.AttributionStatus != transparencia_municipal.AttributionUnattributed || candidate.Record.ReferenceDates["event_date"] != "2025-06-30" {
		t.Fatalf("municipal revenue was misclassified or adjustment lost: %#v", candidate)
	}
	invalidSign := strings.Replace(content, "-2.000,00", "2.000,00", 1)
	if _, err := transparencia_municipal.ImportRevenuesCSV(context.Background(), options(), strings.NewReader(invalidSign), func(transparencia_municipal.RevenueCandidate) error { return nil }); err != nil {
		t.Fatalf("positive adjustment value should remain valid candidate data: %v", err)
	}
}

func options() municipal_candidate.Options {
	return municipal_candidate.Options{
		LayoutVersion: municipal_candidate.CandidateLayoutV1, Encoding: "utf-8", Delimiter: ';', HeaderRow: 1,
		DecimalSeparator: ',', ThousandsSeparator: '.', DateLayouts: []string{"2006-01-02"},
		ExpectedMunicipalityCode: "4207304", ObservedAt: time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC),
		Provenance: municipal_candidate.Provenance{
			SourceURL: "https://imbituba.atende.net/transparencia/", ExportedAt: time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC),
			Filters: map[string]string{"exercise": "2025"},
		},
	}
}
