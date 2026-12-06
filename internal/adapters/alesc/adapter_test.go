package alesc_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/alesc"
	"github.com/A1b3rt0M3rcad0/recursus/internal/adapters/sc_evidence"
)

func TestEmendasAndPlansKeepAuthorLocationAndRelationshipCandidates(t *testing.T) {
	options := candidateOptions()
	emendas := "exercise;amendment_code;author_label;group_label;recipient_label;recipient_municipality_code;amount_brl;amendment_status\n" +
		"2025;000007;Parlamentar sintético;Individual;Entidade sintética;4207304;1.234,50;indicada\n"
	var amendment sc_evidence.Record
	summary, err := alesc.ImportCSV(context.Background(), "emendas_alesc", options, strings.NewReader(emendas), func(record sc_evidence.Record) error {
		amendment = record
		return nil
	})
	if err != nil || summary.Rows != 1 || summary.SourceSchemaVerified || summary.Completeness != "unknown" {
		t.Fatalf("ALESC candidate import = %#v, error = %v", summary, err)
	}
	if amendment.ExternalKey != "2025:000007" || amendment.Fields["author_label"] != "Parlamentar sintético" ||
		amendment.LocationValue != "4207304" || amendment.LocationRole != "recipient_location_candidate" ||
		amendment.NormalizedAmounts["amount_brl"] != "1234.50" || amendment.ObservedAt != options.ObservedAt {
		t.Fatalf("candidate author, location, money or capture time changed: %#v", amendment)
	}

	plans := "plan_code;amendment_code;recipient_label;object_description;plan_status;approved_amount_brl\n" +
		"000099;000007;Entidade sintética;Objeto candidato;em_analise;1.234,50\n"
	var plan sc_evidence.Record
	if _, err := alesc.ImportCSV(context.Background(), "planos_trabalho", options, strings.NewReader(plans), func(record sc_evidence.Record) error {
		plan = record
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if plan.ExternalKey != "000099" || plan.Relationships["amendment_code"] != "000007" || plan.NormalizedAmounts["approved_amount_brl"] != "1234.50" {
		t.Fatalf("explicit plan-to-amendment relationship was lost: %#v", plan)
	}
}

func TestALESCRejectsHeaderDriftAndAmbiguousAmount(t *testing.T) {
	options := candidateOptions()
	content := "exercise;amendment_code;author_label;group_label;recipient_label;recipient_municipality_code;amount_brl;amendment_status\n" +
		"2025;000007;Author;Individual;Recipient;4207304;1,2.3;indicada\n"
	_, err := alesc.ImportCSV(context.Background(), "emendas_alesc", options, strings.NewReader(content), func(sc_evidence.Record) error { return nil })
	if !errors.Is(err, sc_evidence.ErrInvalidRecord) {
		t.Fatalf("ambiguous numeric separators error = %v", err)
	}
	_, err = alesc.ImportCSV(context.Background(), "emendas_alesc", options, strings.NewReader("wrong;header\n"), func(sc_evidence.Record) error { return nil })
	if !errors.Is(err, sc_evidence.ErrSchemaDrift) {
		t.Fatalf("header drift error = %v", err)
	}
}

func candidateOptions() sc_evidence.Options {
	return sc_evidence.Options{
		LayoutVersion: sc_evidence.CandidateLayoutV1, Encoding: "utf-8", Delimiter: ';', HeaderRow: 1,
		DecimalSeparator: ',', ThousandsSeparator: '.', DateLayouts: []string{"2006-01-02"},
		ObservedAt: time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC),
		Provenance: sc_evidence.Provenance{
			SourceURL: "https://emendas.alesc.sc.gov.br/inicio", ExportedAt: time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC),
			Filters: map[string]string{"exercise": "2025", "municipality": "4207304"}, License: "unknown",
		},
	}
}
