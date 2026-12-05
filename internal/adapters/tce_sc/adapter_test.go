package tce_sc_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_evidence"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/tce_sc"
)

func TestPanelRecordsRemainSecondaryMirrorsAndOnlyReportPotentialOverlap(t *testing.T) {
	content := "exercise;source_sphere;origin_source_label;amendment_code;municipality_code;beneficiary_label;amount_brl;aggregation_role\n" +
		"2015;federal;CGU;FED-001;4207304;Org A;10.000,00;MIRROR\n" +
		"2024;state;ALESC;ALESC-2024-002;4207304;Org B;30.000,00;MIRROR\n" +
		"2026;municipal;Portal municipal;MUN-2026-003;4207304;Org C;5.000,00;MIRROR\n"
	var records []sc_evidence.Record
	summary, err := tce_sc.ImportCSV(context.Background(), "painel_emendas_agregadas", candidateOptions(), strings.NewReader(content), func(record sc_evidence.Record) error {
		records = append(records, record)
		return nil
	})
	if err != nil || summary.Rows != 3 || summary.Complete || summary.SourceSchemaVerified || summary.Provenance.Filters["exercise"] != "2015-2026" {
		t.Fatalf("TCE candidate export = %#v, error = %v", summary, err)
	}
	for _, record := range records {
		if !record.SecondaryEvidence || !record.Mirror || record.Fields["aggregation_role"] != "MIRROR" ||
			record.LocationRole != "reported_municipality_not_execution_site" || record.NormalizedAmounts["amount_brl"] == "" {
			t.Fatalf("aggregate was promoted from secondary mirror or location meaning changed: %#v", record)
		}
	}
	primary := []sc_evidence.PrimaryReference{{SourceID: "SC-03", Exercise: "2024", AmendmentCode: "ALESC-2024-002"}}
	overlaps := tce_sc.FindPotentialPrimaryOverlaps(records, primary)
	if len(overlaps) != 1 || overlaps[0].PrimarySource != "SC-03" || overlaps[0].Disposition != "REVIEW_POSSIBLE_MIRROR_NO_AUTOMATIC_DEDUP" || len(records) != 3 {
		t.Fatalf("primary overlap should be flagged for review without dropping mirror rows: overlaps=%#v records=%d", overlaps, len(records))
	}
}

func TestTraceablePaymentKeepsDateSupplierAndLocationRoleSeparate(t *testing.T) {
	content := "payment_id;exercise;origin_source_label;amendment_code;payment_date;municipality_code;supplier_label;amount_brl\n" +
		"PAY-0007;2026;SEF;EST-0008;2026-10-30;4207304;Fornecedor sintético;12.500,00\n"
	var payment sc_evidence.Record
	_, err := tce_sc.ImportCSV(context.Background(), "pagamentos_rastreaveis", candidateOptions(), strings.NewReader(content), func(record sc_evidence.Record) error {
		payment = record
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !payment.SecondaryEvidence || !payment.Mirror || payment.Fields["supplier_label"] != "Fornecedor sintético" ||
		payment.ReferenceDates["payment_date"] != "2026-10-30" || payment.ObservedAt != candidateOptions().ObservedAt ||
		payment.LocationRole != "reported_municipality_not_execution_site" || payment.Relationships["amendment_code"] != "EST-0008" {
		t.Fatalf("payment date, supplier or reported location was conflated: %#v", payment)
	}
}

func TestEsfingeCannotBeImportedAsPrimaryPayment(t *testing.T) {
	header := "declaration_id;exercise;declaring_municipality_code;amendment_code;reported_amount_brl;reporting_status;is_secondary_evidence\n"
	valid := header + "DECL-001;2025;4207304;EST-0001;18.000,00;retificado;true\n"
	var declaration sc_evidence.Record
	if _, err := tce_sc.ImportCSV(context.Background(), "esfinge_declaracoes", candidateOptions(), strings.NewReader(valid), func(record sc_evidence.Record) error {
		declaration = record
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !declaration.SecondaryEvidence || declaration.Fields["is_secondary_evidence"] != "true" ||
		declaration.LocationRole != "declaring_municipality_not_execution_site" {
		t.Fatalf("e-Sfinge declaration was not retained as secondary evidence: %#v", declaration)
	}
	invalid := strings.Replace(valid, ";true\n", ";false\n", 1)
	if _, err := tce_sc.ImportCSV(context.Background(), "esfinge_declaracoes", candidateOptions(), strings.NewReader(invalid), func(sc_evidence.Record) error { return nil }); !errors.Is(err, sc_evidence.ErrInvalidRecord) {
		t.Fatalf("primary-evidence flag error = %v", err)
	}
}

func candidateOptions() sc_evidence.Options {
	return sc_evidence.Options{
		LayoutVersion: sc_evidence.CandidateLayoutV1, Encoding: "utf-8", Delimiter: ';', HeaderRow: 1,
		DecimalSeparator: ',', ThousandsSeparator: '.', DateLayouts: []string{"2006-01-02"},
		ObservedAt: time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC),
		Provenance: sc_evidence.Provenance{
			SourceURL: "https://paineistransparencia.tce.sc.gov.br/", ExportedAt: time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC),
			Filters: map[string]string{"exercise": "2015-2026", "municipality": "4207304"}, License: "unknown",
		},
	}
}
