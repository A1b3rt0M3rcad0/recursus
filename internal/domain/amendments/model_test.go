package amendments

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

const testUUID = "11111111-1111-4111-8111-111111111111"

func validAmendment() Amendment {
	code := "A-77"
	return Amendment{
		ID: testUUID, OriginSphere: SphereState, OriginJurisdiction: "SC", BudgetYear: 2025,
		CodeNamespace: "alesc", OfficialCode: &code, Status: StatusAuthorized,
		ObservedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Completeness: "partial",
	}
}

func TestAmendmentRequiresOfficialOrProvisionalIdentity(t *testing.T) {
	amendment := validAmendment()
	if err := amendment.Validate(); err != nil {
		t.Fatalf("official identity should validate: %v", err)
	}
	amendment.OfficialCode = nil
	amendment.ProvisionalKey = nil
	if !errors.Is(amendment.Validate(), ErrInvalid) {
		t.Fatal("missing identity must be rejected")
	}
	provisional := "candidate-1"
	amendment.ProvisionalKey = &provisional
	if err := amendment.Validate(); err != nil {
		t.Fatalf("provisional identity should validate: %v", err)
	}
	amendment.OfficialCode = validAmendment().OfficialCode
	if !errors.Is(amendment.Validate(), ErrInvalid) {
		t.Fatal("official and provisional identities must be mutually exclusive")
	}
}

func TestAmendmentPreservesUnknownAmountsAndRejectsInvalidMoney(t *testing.T) {
	amendment := validAmendment()
	if err := amendment.Validate(); err != nil {
		t.Fatalf("unknown amount should remain valid: %v", err)
	}
	amount := "500000.00"
	amendment.AuthorizedAmount = &amount
	if err := amendment.Validate(); err != nil {
		t.Fatalf("NUMERIC(20,2) amount should validate: %v", err)
	}
	for _, invalid := range []string{"-1.00", "1.001", "1000000000000000000.00", "NaN", ""} {
		amendment.AuthorizedAmount = &invalid
		if !errors.Is(amendment.Validate(), ErrInvalid) {
			t.Errorf("invalid amount %q was accepted", invalid)
		}
	}
}

func TestAuthorMandateKeepsHistoricalPartyAndValidatesYears(t *testing.T) {
	party := "PSD"
	mandate := AuthorMandate{ID: testUUID, AuthorID: "22222222-2222-4222-8222-222222222222", Jurisdiction: "SC", StartYear: 2023, EndYear: intPointer(2026), PartyLabel: &party}
	if err := mandate.Validate(); err != nil {
		t.Fatalf("valid mandate should validate: %v", err)
	}
	mandate.EndYear = intPointer(2022)
	if !errors.Is(mandate.Validate(), ErrInvalid) {
		t.Fatal("mandate ending before its start must be rejected")
	}
}

func TestInstrumentProposalAndNullableFieldsRemainDistinct(t *testing.T) {
	proposal := "proposal-17"
	instrument := Instrument{ID: testUUID, Namespace: "transferegov", Code: "instrument-17", Kind: "convenio", ProposalCode: &proposal, Status: "active"}
	if err := instrument.Validate(); err != nil {
		t.Fatalf("instrument with unknown optional values should validate: %v", err)
	}
	badDate := "2025-02-30"
	instrument.ValidFrom = &badDate
	if !errors.Is(instrument.Validate(), ErrInvalid) {
		t.Fatal("invalid calendar date must be rejected")
	}
}

func TestAllocationClassificationMustBeJSONObject(t *testing.T) {
	allocation := Allocation{
		ID: testUUID, AmendmentID: "22222222-2222-4222-8222-222222222222", IdentityNamespace: "source",
		ExternalKey: "allocation-1", TerritoryRole: "unknown", Status: "unknown",
	}
	if err := allocation.Validate(); err != nil {
		t.Fatalf("unknown destination values should validate: %v", err)
	}
	allocation.Classification = json.RawMessage(`[]`)
	if !errors.Is(allocation.Validate(), ErrInvalid) {
		t.Fatal("array classification must be rejected")
	}
}

func TestDocumentRequiresOneStableOriginIdentifier(t *testing.T) {
	officialID := "D-77"
	publicURL := "https://diario.example.gov/portaria/D-77"
	document := Document{ID: testUUID, OriginNamespace: "diario-oficial", OfficialID: &officialID, Title: "Portaria", Type: "official-act", URL: &publicURL, Visibility: "public"}
	if err := document.Validate(); err != nil {
		t.Fatalf("document with official identity should validate: %v", err)
	}
	credentialURL := "https://service-account:secret@diario.example.gov/portaria/D-77"
	document.URL = &credentialURL
	if !errors.Is(document.Validate(), ErrInvalid) {
		t.Fatal("public documents must not expose credential-bearing URLs")
	}
	document.URL = &publicURL
	digest := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	document.OfficialID, document.ContentSHA256 = nil, &digest
	if err := document.Validate(); err != nil {
		t.Fatalf("document with content identity should validate: %v", err)
	}
	document.Visibility = "private"
	if !errors.Is(document.Validate(), ErrInvalid) {
		t.Fatal("private documents are not accepted by this public core")
	}
}

func TestDocumentLinksSupportTransferAndFinancialEventEvidence(t *testing.T) {
	for _, entityType := range []string{"transfer", "financial_event"} {
		link := DocumentLink{ID: testUUID, EntityType: entityType, EntityID: testUUID, DocumentID: testUUID, Role: "evidence", Version: 1}
		if err := link.Validate(); err != nil {
			t.Errorf("%s evidence link should validate: %v", entityType, err)
		}
	}
}

func intPointer(value int) *int { return &value }
