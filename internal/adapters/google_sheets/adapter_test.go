package google_sheets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

type fakeTokenSource struct{}

func (fakeTokenSource) AccessToken(context.Context) (string, error) { return "test-access-token", nil }
func (fakeTokenSource) BindingReference() string {
	return "secret://tenant-synthetic/google-sheets-readonly"
}

type mismatchedTokenSource struct{ fakeTokenSource }

func (mismatchedTokenSource) BindingReference() string { return "secret://other-tenant/wrong-scope" }

type fakeSnapshotReader struct {
	revisions []string
	values    map[string][][]string
	revision  int
	calls     []string
}

func (reader *fakeSnapshotReader) GetRevision(context.Context, string) (string, error) {
	if len(reader.revisions) == 0 {
		return "1", nil
	}
	index := reader.revision
	if index >= len(reader.revisions) {
		index = len(reader.revisions) - 1
	}
	reader.revision++
	return reader.revisions[index], nil
}

func (reader *fakeSnapshotReader) GetValues(_ context.Context, _ string, configuredRange string) ([][]string, error) {
	reader.calls = append(reader.calls, configuredRange)
	values, exists := reader.values[configuredRange]
	if !exists {
		return nil, ErrReadFailed
	}
	return values, nil
}

func TestCaptureReadsAllSixRangesPrivatelyAndRedactsSensitiveValues(t *testing.T) {
	config := testConfig()
	reader := testReader(config)
	for _, dataset := range layouts {
		rows := reader.values[config.Ranges[dataset.DatasetID]]
		bankIndex := firstExcludedPosition(dataset)
		if bankIndex >= 0 {
			for row := range rows {
				if len(rows[row]) <= bankIndex {
					rows[row] = append(rows[row], make([]string, bankIndex-len(rows[row])+1)...)
				}
				rows[row][bankIndex] = "conta 001234 e agência 0098"
			}
		}
		for _, field := range dataset.Fields {
			if field.Name == "object_description" {
				dataRow := dataset.HeaderRow
				rows[dataRow][field.Position] = "Objeto CPF 123.456.789-00 contato pessoa@example.invalid (48) 99999-1234"
				reader.values[config.Ranges[dataset.DatasetID]] = rows
				break
			}
		}
	}

	snapshot, err := Capture(context.Background(), reader, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Datasets) != 6 || len(reader.calls) != 6 || !snapshot.ReadOnly || snapshot.Visibility != "PRIVATE" ||
		snapshot.SourceSchemaVerified || snapshot.Complete || snapshot.Completeness != "unknown" ||
		snapshot.LayoutVersion != LayoutVersion || !strings.HasPrefix(snapshot.SnapshotSHA256, "sha256:") ||
		!strings.HasPrefix(snapshot.RevisionFingerprint, "sha256:") {
		t.Fatalf("unexpected snapshot envelope: %#v; calls=%v", snapshot, reader.calls)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, sensitive := range []string{config.SpreadsheetID, config.CredentialReference, "conta 001234", "123.456.789-00", "pessoa@example.invalid", "99999-1234"} {
		if strings.Contains(string(encoded), sensitive) {
			t.Fatalf("private value %q escaped into snapshot JSON: %s", sensitive, encoded)
		}
	}
	if !strings.Contains(string(encoded), "[REDACTED]") {
		t.Fatalf("sensitive text was not redacted: %s", encoded)
	}
	for _, candidate := range snapshot.Datasets[0].Candidates {
		if candidate.Fields["object_description"] == "" || len(candidate.RedactedFields) == 0 {
			t.Fatalf("candidate did not record redaction: %#v", candidate)
		}
	}
}

func TestCaptureRetriesWhenSpreadsheetChangesDuringSnapshot(t *testing.T) {
	config := testConfig()
	reader := testReader(config)
	reader.revisions = []string{"7", "8", "9", "9"}
	snapshot, err := Capture(context.Background(), reader, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.calls) != 12 || snapshot.RevisionFingerprint == "9" {
		t.Fatalf("snapshot was not retried or leaked revision token: calls=%d fingerprint=%q", len(reader.calls), snapshot.RevisionFingerprint)
	}

	reader = testReader(config)
	reader.revisions = []string{"1", "2", "3", "4"}
	if _, err := Capture(context.Background(), reader, config); !errors.Is(err, ErrSnapshotChanged) || len(reader.calls) != 12 {
		t.Fatalf("unstable source did not fail after bounded retry: calls=%d error=%v", len(reader.calls), err)
	}
}

func TestCaptureKeepsMultipleIdentifiersGroupedWithoutRepeatingAmount(t *testing.T) {
	config := testConfig()
	reader := testReader(config)
	layout := layoutFor("sheet_uniao")
	rows := reader.values[config.Ranges[layout.DatasetID]]
	dataRow := layout.HeaderRow
	rows[dataRow][layout.Fields[0].Position] = "Objeto União"
	for _, field := range layout.Fields {
		switch field.Name {
		case "proposal_or_agreement_code":
			rows[dataRow][field.Position] = "000123 e 000456"
		case "amount_brl":
			rows[dataRow][field.Position] = "R$ 1.000,00"
		case "ordinance_or_operation_reference":
			rows[dataRow][field.Position] = ""
		}
	}
	reader.values[config.Ranges[layout.DatasetID]] = rows

	snapshot, err := Capture(context.Background(), reader, config)
	if err != nil {
		t.Fatal(err)
	}
	var candidate RowCandidate
	for _, dataset := range snapshot.Datasets {
		if dataset.DatasetID == layout.DatasetID {
			candidate = dataset.Candidates[0]
		}
	}
	if len(candidate.IdentifierCandidates) != 2 || candidate.IdentifierCandidates[0].Value != "000123" ||
		candidate.IdentifierCandidates[1].Value != "000456" || candidate.IdentifierCandidates[0].GroupKey != candidate.ExternalKey ||
		candidate.IdentifierCandidates[1].GroupKey != candidate.ExternalKey || candidate.Fields["amount_brl"] != "R$ 1.000,00" ||
		candidate.NormalizedAmounts["amount_brl"] != "1000.00" || candidate.AmountAttribution != "ROW_TOTAL_NOT_ALLOCATED_TO_IDENTIFIERS" {
		t.Fatalf("multiple references or row total were changed: %#v", candidate)
	}
	for _, reference := range candidate.IdentifierCandidates {
		encoded, _ := json.Marshal(reference)
		if strings.Contains(string(encoded), "1000.00") || strings.Contains(string(encoded), "amount_brl") {
			t.Fatalf("row total was repeated on identifier candidate: %s", encoded)
		}
	}
}

func TestVereadorHeaderRowSkipsMetadata(t *testing.T) {
	config := testConfig()
	reader := testReader(config)
	layout := layoutFor("sheet_emendas_vereadores_2025_2026")
	rows := reader.values[config.Ranges[layout.DatasetID]]
	if rows[0][0] != "metadado sintético da aba" {
		t.Fatalf("fixture did not start with the reported metadata row: %#v", rows[0])
	}
	if rows[layout.HeaderRow-1][0] != "objeto" {
		t.Fatalf("header row was not read at row 2: %#v", rows[layout.HeaderRow-1])
	}
	reader.values[config.Ranges[layout.DatasetID]] = rows
	snapshot, err := Capture(context.Background(), reader, config)
	if err != nil {
		t.Fatal(err)
	}
	var dataset DatasetSnapshot
	for _, candidateDataset := range snapshot.Datasets {
		if candidateDataset.DatasetID == layout.DatasetID {
			dataset = candidateDataset
		}
	}
	if dataset.RowsRead != 1 || len(dataset.Candidates) != 1 {
		t.Fatalf("metadata row was imported as data: %#v", dataset)
	}
}

func TestPaidColumnDateStaysUnverifiedClaim(t *testing.T) {
	config := testConfig()
	reader := testReader(config)
	layout := layoutFor("sheet_emendas_estaduais")
	rows := reader.values[config.Ranges[layout.DatasetID]]
	field := fieldFor(layout, "payment_column_date_candidate")
	rows[1][field.Position] = "2025-11-14"
	reader.values[config.Ranges[layout.DatasetID]] = rows
	snapshot, err := Capture(context.Background(), reader, config)
	if err != nil {
		t.Fatal(err)
	}
	candidate := datasetFor(snapshot, layout.DatasetID).Candidates[0]
	if candidate.Fields["payment_column_date_candidate"] != "2025-11-14" ||
		candidate.NormalizedAmounts["amount_brl"] == "" ||
		!hasClaim(candidate.Claims, "payment_column_date_candidate", "NOT_PAYMENT_AMOUNT") {
		t.Fatalf("reported paid date was promoted to payment evidence: %#v", candidate)
	}
	if _, exists := candidate.Fields["paid_amount_brl"]; exists {
		t.Fatal("adapter invented a paid amount")
	}
}

func TestCaptureUsesExpectedPositionToResolveDuplicateUnionAmountHeader(t *testing.T) {
	config := testConfig()
	reader := testReader(config)
	layout := layoutFor("sheet_uniao")
	rows := reader.values[config.Ranges[layout.DatasetID]]
	amount := fieldFor(layout, "amount_brl")
	rows[0][amount.Position] = "VALOR UNIÃO"
	rows[0][amount.Position+1] = "VALOR UNIÃO"
	rows[1][amount.Position] = "R$ 70.000,00"
	rows[1][amount.Position+1] = "relatório interno que não deve ser importado"
	reader.values[config.Ranges[layout.DatasetID]] = rows

	snapshot, err := Capture(context.Background(), reader, config)
	if err != nil {
		t.Fatal(err)
	}
	candidate := datasetFor(snapshot, layout.DatasetID).Candidates[0]
	if candidate.Fields["amount_brl"] != "R$ 70.000,00" || candidate.NormalizedAmounts["amount_brl"] != "70000.00" ||
		strings.Contains(fmt.Sprint(candidate.Fields), "relatório interno") {
		t.Fatalf("duplicate header was not disambiguated by reported position: %#v", candidate)
	}
}

func TestConfigRejectsMissingRangesWriteScopesAndPublicResourceIDs(t *testing.T) {
	config := testConfig()
	config.ReadOnly = false
	if !errors.Is(config.Validate(), ErrInvalidConfig) {
		t.Fatal("write-enabled config was accepted")
	}
	config = testConfig()
	delete(config.Ranges, "sheet_uniao")
	if !errors.Is(config.Validate(), ErrInvalidConfig) {
		t.Fatal("config without all six ranges was accepted")
	}
	config = testConfig()
	config.Scopes = []string{"https://www.googleapis.com/auth/spreadsheets"}
	if !errors.Is(config.Validate(), ErrInvalidConfig) {
		t.Fatal("spreadsheet write scope was accepted")
	}
	config = testConfig()
	config.CredentialReference = "secret://another-tenant/google-sheets-readonly"
	if !errors.Is(config.Validate(), ErrInvalidConfig) {
		t.Fatal("credential binding for another tenant was accepted")
	}
	config = testConfig()
	config.CredentialReference = "secret://tenant-synthetic/../another-tenant/read-only"
	if !errors.Is(config.Validate(), ErrInvalidConfig) {
		t.Fatal("credential binding with path traversal was accepted")
	}
	config = testConfig()
	config.Ranges["sheet_uniao"] = "'UNIÃO'!A1:Q"
	if !errors.Is(config.Validate(), ErrInvalidConfig) {
		t.Fatal("unbounded sheet range was accepted")
	}
	config = testConfig()
	config.SpreadsheetID = "https://docs.google.com/spreadsheets/d/public-id/edit"
	if !errors.Is(config.Validate(), ErrInvalidConfig) {
		t.Fatal("spreadsheet URL was accepted in place of private resource ID")
	}
	if _, err := Capture(context.Background(), nil, testConfig()); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("nil reader error=%v", err)
	}
	config = testConfig()
	reader, err := NewAuthorizedReader(config, fakeTokenSource{}, nil)
	if err != nil {
		t.Fatalf("matching read-only binding rejected: %v", err)
	}
	if reader.sheetsBaseURL != "https://sheets.googleapis.com" || reader.driveBaseURL != "https://www.googleapis.com" {
		t.Fatalf("Google API endpoints changed: sheets=%q drive=%q", reader.sheetsBaseURL, reader.driveBaseURL)
	}
	if _, err := NewAuthorizedReader(testConfig(), mismatchedTokenSource{}, nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("token binding for another resource was accepted: %v", err)
	}
	if _, err := reader.GetRevision(context.Background(), "other-private-sheet-id-001"); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("reader accessed another spreadsheet: %v", err)
	}
	if _, err := reader.GetValues(context.Background(), config.SpreadsheetID, "'OTHER TAB'!A1:Q100"); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("reader accessed an unconfigured range: %v", err)
	}
	encodedConfig, err := json.Marshal(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{testConfig().SpreadsheetID, testConfig().CredentialReference, "'UNIÃO'!A1:Q100"} {
		if strings.Contains(string(encodedConfig), secret) {
			t.Fatalf("private config was serialized: %s", encodedConfig)
		}
	}
}

func TestCandidateFingerprintUsesUnambiguousStructuredEncoding(t *testing.T) {
	layout := SheetLayout{DatasetID: "test", KeyFields: []string{"verified_id"}}
	one, oneKind := candidateKey(layout, map[string]string{"a": "x\nb=y"})
	two, twoKind := candidateKey(layout, map[string]string{"a": "x", "b": "y"})
	if one == two || oneKind != "CONTENT_FINGERPRINT" || twoKind != "CONTENT_FINGERPRINT" {
		t.Fatalf("different candidate contents collided: one=%q (%s), two=%q (%s)", one, oneKind, two, twoKind)
	}
}

func TestLayoutsMatchTheSixDocumentedMUN03Datasets(t *testing.T) {
	content, err := os.ReadFile("../../../docs/sources/MUN-03/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Datasets []struct {
			DatasetID string `json:"dataset_id"`
		} `json:"datasets"`
	}
	if err := json.Unmarshal(content, &manifest); err != nil {
		t.Fatal(err)
	}
	got := DatasetIDs()
	want := make([]string, 0, len(manifest.Datasets))
	for _, dataset := range manifest.Datasets {
		want = append(want, dataset.DatasetID)
	}
	sort.Strings(got)
	sort.Strings(want)
	if len(want) != 6 || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("adapter layouts and manifest candidates differ: layouts=%v manifest=%v", got, want)
	}
}

func TestGoogleSheetsReaderUsesGETOnlyAndRejectsRedirects(t *testing.T) {
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		methods = append(methods, request.Method)
		if request.Header.Get("Authorization") != "Bearer test-access-token" {
			t.Errorf("missing access token: %q", request.Header.Get("Authorization"))
		}
		switch {
		case strings.HasPrefix(request.URL.Path, "/drive/v3/files/"):
			_, _ = writer.Write([]byte(`{"version":17}`))
		case strings.HasPrefix(request.URL.Path, "/v4/spreadsheets/"):
			_, _ = writer.Write([]byte(`{"majorDimension":"ROWS","values":[["coluna","valor"]]}`))
		case request.URL.Path == "/redirect":
			http.Redirect(writer, request, "/must-not-follow", http.StatusFound)
		case request.URL.Path == "/must-not-follow":
			t.Error("Google API client followed a redirect")
			writer.WriteHeader(http.StatusOK)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	reader, err := newGoogleSheetsReader(fakeTokenSource{}, nil, server.URL, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := reader.GetRevision(context.Background(), "private-sheet-id-001")
	if err != nil || revision != "17" {
		t.Fatalf("revision=%q error=%v", revision, err)
	}
	values, err := reader.GetValues(context.Background(), "private-sheet-id-001", "'UNIÃO'!A1:Q100")
	if err != nil || len(values) != 1 || len(values[0]) != 2 {
		t.Fatalf("values=%#v error=%v", values, err)
	}
	if _, err := reader.get(context.Background(), server.URL+"/redirect", "test-access-token"); err == nil {
		t.Fatal("redirect response should be rejected without following it")
	}
	for _, method := range methods {
		if method != http.MethodGet {
			t.Fatalf("non-read-only method used: %v", methods)
		}
	}
}

func testConfig() Config {
	config := Config{
		TenantID: "tenant-synthetic", SpreadsheetID: "private-sheet-id-synthetic-only",
		CredentialReference: "secret://tenant-synthetic/google-sheets-readonly", ReadOnly: true,
		Scopes: []string{SheetsReadOnlyScope, DriveMetadataReadOnlyScope}, Ranges: make(map[string]string),
	}
	for _, layout := range layouts {
		config.Ranges[layout.DatasetID] = fmt.Sprintf("'%s'!A1:%s100", layout.TabName, columnName(layout.EndColumn))
	}
	return config
}

func testReader(config Config) *fakeSnapshotReader {
	reader := &fakeSnapshotReader{revisions: []string{"1", "1"}, values: make(map[string][][]string)}
	for _, layout := range layouts {
		header := make([]string, layout.EndColumn)
		for _, field := range layout.Fields {
			if field.Position >= 0 && field.Position < len(header) {
				header[field.Position] = field.Aliases[0]
			}
		}
		rows := make([][]string, layout.HeaderRow+1)
		if layout.HeaderRow == 2 {
			rows[0] = []string{"metadado sintético da aba"}
		}
		rows[layout.HeaderRow-1] = header
		data := make([]string, layout.EndColumn)
		for _, field := range layout.Fields {
			if field.Position < 0 || field.Position >= len(data) {
				continue
			}
			if field.Kind == KindMoney {
				data[field.Position] = "R$ 1.000,00"
			} else if field.Kind == KindExercise {
				data[field.Position] = "2025"
			} else {
				data[field.Position] = "valor sintético " + field.Name
			}
		}
		rows[layout.HeaderRow] = data
		reader.values[config.Ranges[layout.DatasetID]] = rows
	}
	return reader
}

func firstExcludedPosition(layout SheetLayout) int {
	for position := 0; position < layout.EndColumn; position++ {
		if isExcluded(layout, position) {
			return position
		}
	}
	return -1
}

func layoutFor(datasetID string) SheetLayout {
	for _, layout := range layouts {
		if layout.DatasetID == datasetID {
			return layout
		}
	}
	return SheetLayout{}
}

func fieldFor(layout SheetLayout, name string) FieldSpec {
	for _, field := range layout.Fields {
		if field.Name == name {
			return field
		}
	}
	return FieldSpec{Position: -1}
}

func datasetFor(snapshot Snapshot, datasetID string) DatasetSnapshot {
	for _, dataset := range snapshot.Datasets {
		if dataset.DatasetID == datasetID {
			return dataset
		}
	}
	return DatasetSnapshot{}
}

func hasClaim(claims []AdministrativeClaim, field, meaning string) bool {
	for _, claim := range claims {
		if claim.Field == field && claim.Meaning == meaning && !claim.Verified {
			return true
		}
	}
	return false
}

func TestSnapshotMetadataUsesCaptureTimeNotSheetDate(t *testing.T) {
	snapshot, err := Capture(context.Background(), testReader(testConfig()), testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ObservedAt.IsZero() || snapshot.ObservedAt.Location() != time.UTC {
		t.Fatalf("observation timestamp is not captured in UTC: %v", snapshot.ObservedAt)
	}
}
