package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	applicationSources "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/filesystem"
	"github.com/A1b3rt0M3rcad0/recursus/internal/ingest"
)

func TestStateCandidateImportValidatorEnforcesExerciseAndLocalSchema(t *testing.T) {
	options := applicationSources.StateCandidateImportOptions{
		Exercise: 2023, LayoutVersion: "candidate-v1", Encoding: "utf-8", Delimiter: ";",
		DecimalSeparator: ",", ThousandsSeparator: ".", ObservedAt: time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC),
	}
	content := "exercise;instrument_code;instrument_type;beneficiary_label;beneficiary_municipality_code;object_description;ordinance_number;planned_amount_brl;transferred_amount_brl;status\n" +
		"2023;2023TE000123;transferencia;Prefeitura exemplo;4207304;Objeto;0007;1.234,50;900,00;vigente\n"
	validator := stateCandidateImportValidator{}
	var keys []applicationSources.StateCandidateImportKey
	emitKey := func(key applicationSources.StateCandidateImportKey) error {
		keys = append(keys, key)
		return nil
	}
	result, err := validator.Validate(context.Background(), "SC-01", "transferencias_instrumentos", options, strings.NewReader(content), emitKey)
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != 1 || result.SourceSchemaVerified || result.Complete || result.Completeness != "unknown" ||
		result.LayoutVersion != options.LayoutVersion || result.SchemaFingerprint == "" || len(keys) != 1 ||
		keys[0].RowNumber != 2 || keys[0].ExternalKey != "2023:2023TE000123" {
		t.Fatalf("state candidate result = %#v", result)
	}
	mismatch := strings.Replace(content, "2023;2023TE000123", "2022;2023TE000123", 1)
	if _, err := validator.Validate(context.Background(), "SC-01", "transferencias_instrumentos", options, strings.NewReader(mismatch), emitKey); !errors.Is(err, domainsources.ErrInvalid) {
		t.Fatalf("exercise mismatch error = %v, want %v", err, domainsources.ErrInvalid)
	}
	if _, err := validator.Validate(context.Background(), "SC-02", "transferencias_instrumentos", options, strings.NewReader(content), emitKey); !errors.Is(err, domainsources.ErrInvalid) {
		t.Fatalf("source/dataset mismatch error = %v, want %v", err, domainsources.ErrInvalid)
	}
}

func TestStateCandidateImportValidatorAcceptsDistinctBudgetStages(t *testing.T) {
	options := applicationSources.StateCandidateImportOptions{
		Exercise: 2025, LayoutVersion: "candidate-v1", Encoding: "utf-8", Delimiter: ";",
		DecimalSeparator: ",", ThousandsSeparator: ".", DateLayouts: []string{"2006-01-02"},
		ObservedAt: time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC),
	}
	content := "exercise;execution_document_id;amendment_code;execution_stage;event_date;beneficiary_label;amount_brl\n" +
		"2025;000042;000007;empenho;2025-02-01;Org;100,00\n" +
		"2025;000042;000007;liquidação;2025-03-01;Org;90,00\n" +
		"2025;000042;000007;pagamento;2025-04-01;Org;80,00\n"
	validator := stateCandidateImportValidator{}
	var keys []applicationSources.StateCandidateImportKey
	emitKey := func(key applicationSources.StateCandidateImportKey) error {
		keys = append(keys, key)
		return nil
	}
	result, err := validator.Validate(context.Background(), "SC-02", "execucao_orcamentaria", options, strings.NewReader(content), emitKey)
	if err != nil || result.Rows != 3 || result.SourceSchemaVerified || result.Completeness != "unknown" || len(keys) != 3 {
		t.Fatalf("budget stage preflight = %#v, error = %v", result, err)
	}
	seen := map[string]struct{}{}
	for _, key := range keys {
		if _, exists := seen[key.ExternalKey]; exists {
			t.Fatalf("budget stage keys collided: %#v", keys)
		}
		seen[key.ExternalKey] = struct{}{}
	}
	badStage := strings.Replace(content, "liquidação", "transferência", 1)
	if _, err := validator.Validate(context.Background(), "SC-02", "execucao_orcamentaria", options, strings.NewReader(badStage), emitKey); !errors.Is(err, domainsources.ErrInvalid) {
		t.Fatalf("unknown budget stage error = %v, want %v", err, domainsources.ErrInvalid)
	}
}

func TestSC02ActualValidatorManualImportPreviewAndCommit(t *testing.T) {
	const tenantID = "11111111-1111-4111-8111-111111111111"
	const datasetID = "execucao_orcamentaria"
	manifest := domainsources.DatasetManifest{
		SourceID: "SC-02", DatasetID: datasetID, AdapterVersion: "candidate-v1", SchemaVersion: "v1",
		AuthRef: "none", Coverage: json.RawMessage(`{"status":"not_verified"}`), PaginationType: "manual",
		Cadence: "manual", Keys: []string{"external_key"}, SourceTimezone: "UTC", License: "unknown",
		Visibility: domainsources.VisibilityPrivate,
	}
	repository := &stateCandidateTestRepository{
		datasets: map[string]domainsources.Dataset{"SC-02:" + datasetID: {DatasetManifest: manifest, Name: "SC-02 execution candidate"}},
		imports:  make(map[string]domainsources.ManualImport),
		rows:     make(map[string][]domainsources.ManualImportRow),
	}
	blobStore, err := filesystem.NewArtifactStore(filepath.Join(t.TempDir(), "raw"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	service := applicationSources.NewServiceWithStateCandidateValidator(repository, blobStore, stateCandidateImportValidator{})
	operator := authorization.Principal{
		Subject: "r016-state-candidate-test", ActorType: authorization.ActorUser, TenantIDs: []string{tenantID},
		Roles: []authorization.Role{authorization.RoleSourceOperator}, Scopes: []string{authorization.ScopeSourceSync},
	}
	observedAt := time.Date(2026, 12, 5, 15, 30, 0, 0, time.UTC)
	input := applicationSources.ManualImportInput{
		MappingVersion: "sc02-execution-candidate-v1", EntityType: "financial_event",
		StateCandidate: &applicationSources.StateCandidateImportOptions{
			Exercise: 2025, LayoutVersion: "candidate-v1", Encoding: "utf-8", Delimiter: ";", HeaderRow: 1,
			DecimalSeparator: ",", ThousandsSeparator: ".", DateLayouts: []string{"02/01/2006"}, ObservedAt: observedAt,
		},
		Parser: ingest.Options{
			Encoding: "utf-8", Delimiter: ";", HeaderRow: 1, ExternalKeyColumn: "execution_document_id", ObservedAt: observedAt,
			Columns: map[string]ingest.FieldMapping{
				"execution_document_id": {Target: "execution_document_id", Type: "identifier", Required: true},
				"execution_stage":       {Target: "execution_stage", Type: "string", Required: true},
				"event_date":            {Target: "event_date", Type: "date", Required: true, DateLayouts: []string{"02/01/2006"}},
				"amount_brl":            {Target: "amount_brl", Type: "money", Required: true},
			},
		},
		Metadata:         json.RawMessage(`{"sample_kind":"synthetic"}`),
		Coverage:         json.RawMessage(`{"exercise":2025,"verified":false}`),
		ResponseMetadata: json.RawMessage(`{}`),
	}
	content := "exercise;execution_document_id;amendment_code;execution_stage;event_date;beneficiary_label;amount_brl\n" +
		"2025;000042;000007;empenho;03/04/2025;Org;100,00\n" +
		"2025;000042;000007;liquidação;04/05/2025;Org;90,00\n" +
		"2025;000042;000007;pagamento;05/06/2025;Org;80,00\n"
	preview, err := service.PreviewManualImport(context.Background(), operator, tenantID, "SC-02", datasetID,
		input, "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil {
		t.Fatal(err)
	}
	rows := repository.rows[preview.ID]
	if preview.AcceptedCount != 3 || preview.DuplicateCount != 0 || len(rows) != 3 {
		t.Fatalf("real candidate preflight was not carried through manual preview: preview=%#v rows=%#v", preview, rows)
	}
	keys := make(map[string]struct{}, len(rows))
	for index, stage := range []string{"empenho", "liquidação", "pagamento"} {
		var fields map[string]any
		if err := json.Unmarshal(rows[index].Fields, &fields); err != nil {
			t.Fatal(err)
		}
		wantDate := []string{"2025-04-03", "2025-05-04", "2025-06-05"}[index]
		if rows[index].Status != "accepted" || !rows[index].ObservedAt.Equal(observedAt) ||
			!strings.HasPrefix(rows[index].ExternalKey, "2025:000042:") || fields["execution_stage"] != stage || fields["event_date"] != wantDate {
			t.Fatalf("actual SC-02 adapter output did not survive preview: row=%#v fields=%#v", rows[index], fields)
		}
		if _, exists := keys[rows[index].ExternalKey]; exists {
			t.Fatalf("distinct execution stages collided: %#v", rows)
		}
		keys[rows[index].ExternalKey] = struct{}{}
	}
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal(preview.Metadata, &metadata); err != nil {
		t.Fatal(err)
	}
	var evidence applicationSources.StateCandidateImportEvidence
	if err := json.Unmarshal(metadata["state_candidate_preflight"], &evidence); err != nil || evidence.Preflight.Rows != 3 || evidence.Preflight.SourceSchemaVerified {
		t.Fatalf("actual adapter preflight evidence missing: evidence=%#v error=%v", evidence, err)
	}
	committed, err := service.CommitManualImport(context.Background(), operator, tenantID, preview.ID, audit.Event{})
	if err != nil || committed.Status != "committed" || committed.PublishedCount != 3 {
		t.Fatalf("actual SC-02 candidate preview commit = %#v, error = %v", committed, err)
	}
}

func TestSC02ActualValidatorRejectsConflictingDateLayouts(t *testing.T) {
	const tenantID = "11111111-1111-4111-8111-111111111111"
	const datasetID = "execucao_orcamentaria"
	manifest := domainsources.DatasetManifest{
		SourceID: "SC-02", DatasetID: datasetID, AdapterVersion: "candidate-v1", SchemaVersion: "v1",
		AuthRef: "none", Coverage: json.RawMessage(`{"status":"not_verified"}`), PaginationType: "manual",
		Cadence: "manual", Keys: []string{"external_key"}, SourceTimezone: "UTC", License: "unknown",
		Visibility: domainsources.VisibilityPrivate,
	}
	repository := &stateCandidateTestRepository{
		datasets: map[string]domainsources.Dataset{"SC-02:" + datasetID: {DatasetManifest: manifest, Name: "SC-02 execution candidate"}},
		imports:  make(map[string]domainsources.ManualImport),
		rows:     make(map[string][]domainsources.ManualImportRow),
	}
	blobStore, err := filesystem.NewArtifactStore(filepath.Join(t.TempDir(), "raw"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	service := applicationSources.NewServiceWithStateCandidateValidator(repository, blobStore, stateCandidateImportValidator{})
	operator := authorization.Principal{
		Subject: "r016-date-layout-mismatch-test", ActorType: authorization.ActorUser, TenantIDs: []string{tenantID},
		Roles: []authorization.Role{authorization.RoleSourceOperator}, Scopes: []string{authorization.ScopeSourceSync},
	}
	observedAt := time.Date(2026, 12, 5, 15, 30, 0, 0, time.UTC)
	input := applicationSources.ManualImportInput{
		MappingVersion: "sc02-execution-candidate-v1", EntityType: "financial_event",
		StateCandidate: &applicationSources.StateCandidateImportOptions{
			Exercise: 2025, LayoutVersion: "candidate-v1", Encoding: "utf-8", Delimiter: ";", HeaderRow: 1,
			DecimalSeparator: ",", ThousandsSeparator: ".", DateLayouts: []string{"02/01/2006"}, ObservedAt: observedAt,
		},
		Parser: ingest.Options{
			Encoding: "utf-8", Delimiter: ";", HeaderRow: 1, ExternalKeyColumn: "execution_document_id", ObservedAt: observedAt,
			Columns: map[string]ingest.FieldMapping{
				"execution_document_id": {Target: "execution_document_id", Type: "identifier", Required: true},
				"event_date":            {Target: "event_date", Type: "date", Required: true, DateLayouts: []string{"01/02/2006"}},
				"amount_brl":            {Target: "amount_brl", Type: "money", Required: true},
			},
		},
		Metadata:         json.RawMessage(`{"sample_kind":"synthetic"}`),
		Coverage:         json.RawMessage(`{"exercise":2025,"verified":false}`),
		ResponseMetadata: json.RawMessage(`{}`),
	}
	content := "exercise;execution_document_id;amendment_code;execution_stage;event_date;beneficiary_label;amount_brl\n" +
		"2025;000042;000007;empenho;03/04/2025;Org;100,00\n"
	_, err = service.PreviewManualImport(context.Background(), operator, tenantID, "SC-02", datasetID,
		input, "text/csv", strings.NewReader(content), audit.Event{})
	if !errors.Is(err, domainsources.ErrInvalid) || len(repository.imports) != 0 {
		t.Fatalf("conflicting preflight and parser date layouts error=%v stored imports=%d", err, len(repository.imports))
	}
}

func TestSC03ALESCCandidateManualImportPreviewAndCommit(t *testing.T) {
	const tenantID = "11111111-1111-4111-8111-111111111111"
	const datasetID = "emendas_alesc"
	observedAt := time.Date(2026, 12, 5, 15, 30, 0, 0, time.UTC)
	repository := newStateCandidateTestRepository("SC-03", datasetID)
	service := newStateCandidateTestService(t, repository)
	operator := stateCandidateOperator("r017-alesc-test", tenantID)
	assertStateCandidateDirectIngestRejected(t, service, repository, operator, tenantID, "SC-03", datasetID)
	columns := []string{"exercise", "amendment_code", "author_label", "group_label", "recipient_label", "recipient_municipality_code", "amount_brl", "amendment_status"}
	input := stateEvidenceManualInput(observedAt, columns, "amendment_code", "sc03-alesc-candidate-v1")
	input.StateCandidate.Exercise = 0
	input.StateCandidate.Provenance.Filters = map[string]string{"exercise": "2024"}
	content := "exercise;amendment_code;author_label;group_label;recipient_label;recipient_municipality_code;amount_brl;amendment_status\n" +
		"2024;A-2024-001;Parlamentar;Bancada;Entidade;4207304;1.234,50;indicated\n"

	preview, err := service.PreviewManualImport(context.Background(), operator, tenantID, "SC-03", datasetID,
		input, "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil {
		t.Fatal(err)
	}
	rows := repository.rows[preview.ID]
	if preview.AcceptedCount != 1 || len(rows) != 1 || rows[0].Status != "accepted" ||
		rows[0].ExternalKey != "2024:A-2024-001" || preview.EntityType != "administrative_observation" {
		t.Fatalf("ALESC candidate preview = %#v, rows = %#v", preview, rows)
	}
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal(preview.Metadata, &metadata); err != nil {
		t.Fatal(err)
	}
	var evidence applicationSources.StateCandidateImportEvidence
	if err := json.Unmarshal(metadata["state_candidate_preflight"], &evidence); err != nil ||
		evidence.Preflight.CandidateType != "state_amendment_candidate" || evidence.Preflight.LocationRole != "recipient_location_candidate" ||
		evidence.Preflight.SourceSchemaVerified || evidence.Preflight.Completeness != "unknown" {
		t.Fatalf("ALESC candidate semantics missing: evidence=%#v error=%v", evidence, err)
	}
	committed, err := service.CommitManualImport(context.Background(), operator, tenantID, preview.ID, audit.Event{})
	if err != nil || committed.Status != "committed" || committed.PublishedCount != 1 {
		t.Fatalf("ALESC candidate commit = %#v, error = %v", committed, err)
	}
	if committed.EntityType != "administrative_observation" {
		t.Fatalf("ALESC candidate was promoted to canonical entity type: %q", committed.EntityType)
	}
	assertStateCandidateGenericReprocessRejected(t, service, operator, tenantID, committed.Artifact.ID)
	badRepository := newStateCandidateTestRepository("SC-03", datasetID)
	badService := newStateCandidateTestService(t, badRepository)
	badInput := stateEvidenceManualInput(observedAt, columns, "amendment_code", "sc03-alesc-candidate-v1")
	delete(badInput.Parser.Columns, "amount_brl")
	if _, err := badService.PreviewManualImport(context.Background(), operator, tenantID, "SC-03", datasetID,
		badInput, "text/csv", strings.NewReader(content), audit.Event{}); !errors.Is(err, domainsources.ErrInvalid) || len(badRepository.imports) != 0 {
		t.Fatalf("incomplete ALESC parser mapping error=%v stored imports=%d, want rejection", err, len(badRepository.imports))
	}
	for _, filterKey := range []string{"oauth_code", "code", "key", "sig", "auth", "client_auth", "signature", "session", "sessionid", "sid", "PHPSESSID", "access_key", "bearer", "jwt", "chave", "chave-api-dados", "oauth", "subscription_key", "client_key", "consumer_key", "app_key", "signing_key", "passphrase", " api_key "} {
		unsafeFiltersInput := stateEvidenceManualInput(observedAt, columns, "amendment_code", "sc03-alesc-candidate-v1")
		unsafeFiltersInput.StateCandidate.Provenance.Filters = map[string]string{filterKey: "synthetic"}
		if _, err := badService.PreviewManualImport(context.Background(), operator, tenantID, "SC-03", datasetID,
			unsafeFiltersInput, "text/csv", strings.NewReader(content), audit.Event{}); !errors.Is(err, domainsources.ErrInvalid) || len(badRepository.imports) != 0 {
			t.Errorf("credential-shaped ALESC filter key %q error=%v stored imports=%d, want rejection", filterKey, err, len(badRepository.imports))
		}
	}
}

func TestSC05TCESfingeCandidateManualImportPreviewAndCommit(t *testing.T) {
	const tenantID = "11111111-1111-4111-8111-111111111111"
	const datasetID = "esfinge_declaracoes"
	observedAt := time.Date(2026, 12, 5, 16, 30, 0, 0, time.UTC)
	repository := newStateCandidateTestRepository("SC-05", datasetID)
	service := newStateCandidateTestService(t, repository)
	operator := stateCandidateOperator("r017-tce-test", tenantID)
	assertStateCandidateDirectIngestRejected(t, service, repository, operator, tenantID, "SC-05", datasetID)
	columns := []string{"declaration_id", "exercise", "declaring_municipality_code", "amendment_code", "reported_amount_brl", "reporting_status", "is_secondary_evidence"}
	input := stateEvidenceManualInput(observedAt, columns, "declaration_id", "sc05-esfinge-candidate-v1")
	input.StateCandidate.Provenance.Filters = map[string]string{}
	content := "declaration_id;exercise;declaring_municipality_code;amendment_code;reported_amount_brl;reporting_status;is_secondary_evidence\n" +
		"DECL-2024-001;2024;4207304;A-2024-001;250,00;declared;true\n"

	preview, err := service.PreviewManualImport(context.Background(), operator, tenantID, "SC-05", datasetID,
		input, "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil {
		t.Fatal(err)
	}
	rows := repository.rows[preview.ID]
	if preview.AcceptedCount != 1 || len(rows) != 1 || rows[0].Status != "accepted" ||
		rows[0].ExternalKey != "DECL-2024-001" || preview.EntityType != "administrative_observation" {
		t.Fatalf("TCE/SC candidate preview = %#v, rows = %#v", preview, rows)
	}
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal(preview.Metadata, &metadata); err != nil {
		t.Fatal(err)
	}
	var evidence applicationSources.StateCandidateImportEvidence
	if err := json.Unmarshal(metadata["state_candidate_preflight"], &evidence); err != nil ||
		evidence.Preflight.CandidateType != "municipal_declaration_candidate" || !evidence.Preflight.SecondaryEvidence ||
		evidence.Preflight.Mirror || evidence.Preflight.LocationRole != "declaring_municipality_not_execution_site" {
		t.Fatalf("e-Sfinge candidate semantics missing: evidence=%#v error=%v", evidence, err)
	}
	committed, err := service.CommitManualImport(context.Background(), operator, tenantID, preview.ID, audit.Event{})
	if err != nil || committed.Status != "committed" || committed.PublishedCount != 1 || committed.EntityType != "administrative_observation" {
		t.Fatalf("TCE/SC candidate commit = %#v, error = %v", committed, err)
	}
	assertStateCandidateGenericReprocessRejected(t, service, operator, tenantID, committed.Artifact.ID)
}

func TestSC04DOEManualPDFIngestStoresHashAndUnverifiedCandidate(t *testing.T) {
	const tenantID = "11111111-1111-4111-8111-111111111111"
	observedAt := time.Date(2026, 12, 5, 17, 30, 0, 0, time.UTC)
	repository := newStateCandidateTestRepository("SC-04", "atos_portarias")
	service := newStateCandidateTestService(t, repository)
	operator := stateCandidateOperator("r017-doe-test", tenantID)
	if _, err := service.PreviewManualImport(context.Background(), operator, tenantID, "SC-04", "atos_portarias",
		applicationSources.ManualImportInput{}, "text/csv", strings.NewReader("unverified,doe,csv\n"), audit.Event{}); !errors.Is(err, domainsources.ErrInvalid) || len(repository.imports) != 0 {
		t.Fatalf("unbound DOE CSV error=%v stored imports=%d, want rejection", err, len(repository.imports))
	}
	fields, err := json.Marshal(map[string]string{
		"act_id": "ACT-2025-001", "act_type": "portaria", "instrument_code": "TE-2025-001",
		"document_url": "https://synthetic.example/ato.pdf", "edition": "1234", "page_number": "7",
		"publication_date": "2025-06-01",
	})
	if err != nil {
		t.Fatal(err)
	}
	input := domainsources.UploadInput{
		ExternalKey: "operator-key-is-replaced", ObservedAt: observedAt, MappingVersion: "doe-pdf-candidate-v1",
		EntityType: "document", Metadata: json.RawMessage(`{"sample_kind":"synthetic"}`),
		Coverage: json.RawMessage(`{"verified":false,"completeness":"unknown"}`), Fields: fields,
		SourceURL: "https://synthetic.example/manual-capture", SourceVersion: "candidate-v1",
	}
	pdf := "%PDF-1.7\nsynthetic test bytes\n%%EOF\n"
	result, err := service.Ingest(context.Background(), operator, tenantID, "SC-04", "atos_portarias", input,
		"application/pdf", strings.NewReader(pdf), audit.Event{})
	if err != nil {
		t.Fatal(err)
	}
	if len(repository.artifacts) != 1 || len(repository.observations) != 1 ||
		result.Artifact.ContentType != "application/pdf" || result.Artifact.SizeBytes != int64(len(pdf)) ||
		result.Artifact.ContentSHA256 == "" || result.Artifact.StorageKey != domainsources.StorageKey(result.Artifact.ContentSHA256) ||
		result.Observation.EntityType != "document" || result.Observation.MappingVersion != "doe-pdf-candidate-v1" ||
		!strings.HasPrefix(result.Observation.ExternalKey, "SC-04:pdf:") || result.Observation.ExternalKey != result.Artifact.ExternalKey {
		t.Fatalf("DOE PDF candidate was not stored consistently: result=%#v", result)
	}
	var candidateFields map[string]any
	if err := json.Unmarshal(result.Observation.Fields, &candidateFields); err != nil {
		t.Fatal(err)
	}
	var referenceDates map[string]string
	if err := json.Unmarshal(mustRawJSON(t, candidateFields["reference_dates"]), &referenceDates); err != nil {
		t.Fatal(err)
	}
	if candidateFields["pdf_sha256"] != result.Artifact.ContentSHA256 || candidateFields["extraction_status"] != "TEXT_UNAVAILABLE" ||
		candidateFields["automated_extraction_validated"] != false || candidateFields["value_attribution_status"] != "UNATTRIBUTED" ||
		candidateFields["act_id"] != "ACT-2025-001" || candidateFields["act_type"] != "portaria" ||
		candidateFields["instrument_code"] != "TE-2025-001" || referenceDates["publication_date"] != "2025-06-01" {
		t.Fatalf("DOE candidate metadata = %#v reference_dates = %#v", candidateFields, referenceDates)
	}
	secondPDF := "%PDF-1.7\nsynthetic revised test bytes\n%%EOF\n"
	secondResult, err := service.Ingest(context.Background(), operator, tenantID, "SC-04", "atos_portarias", input,
		"application/pdf", strings.NewReader(secondPDF), audit.Event{})
	if err != nil || secondResult.Artifact.ExternalKey != result.Artifact.ExternalKey || secondResult.Artifact.ContentSHA256 == result.Artifact.ContentSHA256 {
		t.Fatalf("DOE revision identity was not stable: first=%#v second=%#v error=%v", result.Artifact, secondResult.Artifact, err)
	}
	for _, contentType := range []string{"application/json", "text/csv"} {
		if _, err := service.Ingest(context.Background(), operator, tenantID, "SC-04", "atos_portarias", input,
			contentType, strings.NewReader("unvalidated candidate bytes"), audit.Event{}); !errors.Is(err, domainsources.ErrInvalid) || len(repository.artifacts) != 2 {
			t.Fatalf("DOE content type %q error=%v stored=%d, want rejection", contentType, err, len(repository.artifacts))
		}
	}
	var signedURLFields map[string]string
	if err := json.Unmarshal(input.Fields, &signedURLFields); err != nil {
		t.Fatal(err)
	}
	signedURLFields["document_url"] = "https://synthetic.example/ato.pdf?access_token=synthetic"
	signedFields, err := json.Marshal(signedURLFields)
	if err != nil {
		t.Fatal(err)
	}
	signedInput := input
	signedInput.Fields = signedFields
	if _, err := service.Ingest(context.Background(), operator, tenantID, "SC-04", "atos_portarias", signedInput,
		"application/pdf", strings.NewReader(pdf), audit.Event{}); !errors.Is(err, domainsources.ErrInvalid) || len(repository.artifacts) != 2 {
		t.Fatalf("credentialed DOE document URL error=%v stored=%d, want rejection", err, len(repository.artifacts))
	}
	if _, err := service.Ingest(context.Background(), operator, tenantID, "SC-04", "atos_portarias", input,
		"application/pdf", strings.NewReader("not a PDF"), audit.Event{}); !errors.Is(err, domainsources.ErrInvalid) || len(repository.artifacts) != 2 {
		t.Fatalf("invalid PDF error=%v stored=%d, want invalid without storing", err, len(repository.artifacts))
	}
	restricted := stateCandidateOperator("r017-doe-municipal-test", tenantID)
	restricted.MunicipalityIBGE = "4207304"
	if _, err := service.Ingest(context.Background(), restricted, tenantID, "SC-04", "atos_portarias", input,
		"application/pdf", strings.NewReader(pdf), audit.Event{}); !errors.Is(err, authorization.ErrDenied) || len(repository.artifacts) != 2 {
		t.Fatalf("municipal operator PDF upload error=%v, want authorization denial", err)
	}
}

func newStateCandidateTestRepository(sourceID, datasetID string) *stateCandidateTestRepository {
	manifest := domainsources.DatasetManifest{
		SourceID: sourceID, DatasetID: datasetID, AdapterVersion: "candidate-v1", SchemaVersion: "v1",
		AuthRef: "none", Coverage: json.RawMessage(`{"status":"not_verified"}`), PaginationType: "manual",
		Cadence: "manual", Keys: []string{"external_key"}, SourceTimezone: "UTC", License: "unknown",
		Visibility: domainsources.VisibilityPrivate,
	}
	return &stateCandidateTestRepository{
		datasets:           map[string]domainsources.Dataset{sourceID + ":" + datasetID: {DatasetManifest: manifest, Name: sourceID + " candidate"}},
		imports:            make(map[string]domainsources.ManualImport),
		rows:               make(map[string][]domainsources.ManualImportRow),
		storedArtifacts:    make(map[string]domainsources.RawArtifact),
		storedObservations: make(map[string]domainsources.Observation),
	}
}

func newStateCandidateTestService(t *testing.T, repository *stateCandidateTestRepository) applicationSources.Service {
	t.Helper()
	blobStore, err := filesystem.NewArtifactStore(filepath.Join(t.TempDir(), "raw"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return applicationSources.NewServiceWithStateCandidateValidator(repository, blobStore, stateCandidateImportValidator{})
}

func stateCandidateOperator(subject, tenantID string) authorization.Principal {
	return authorization.Principal{
		Subject: subject, ActorType: authorization.ActorUser, TenantIDs: []string{tenantID},
		Roles: []authorization.Role{authorization.RoleSourceOperator}, Scopes: []string{authorization.ScopeSourceSync},
	}
}

func stateEvidenceManualInput(observedAt time.Time, columns []string, keyColumn, mappingVersion string) applicationSources.ManualImportInput {
	fieldMappings := make(map[string]ingest.FieldMapping, len(columns))
	for _, column := range columns {
		kind := "string"
		if strings.Contains(column, "amount_brl") {
			kind = "money"
		} else if column == "exercise" {
			kind = "integer"
		} else if strings.HasPrefix(column, "is_") {
			kind = "boolean"
		} else if strings.HasSuffix(column, "_date") {
			kind = "date"
		}
		fieldMappings[column] = ingest.FieldMapping{Target: column, Type: kind, Required: true}
	}
	return applicationSources.ManualImportInput{
		MappingVersion: mappingVersion, EntityType: "administrative_observation",
		StateCandidate: &applicationSources.StateCandidateImportOptions{
			Exercise: 0, LayoutVersion: "candidate-v1", Encoding: "utf-8", Delimiter: ";", HeaderRow: 1,
			DecimalSeparator: ",", ThousandsSeparator: ".", ObservedAt: observedAt,
			Provenance: applicationSources.StateCandidateProvenance{
				SourceURL: "https://synthetic.example/export.csv", SourceVersion: "synthetic-export-v1",
				ExportedAt: observedAt.Add(-time.Hour), Filters: map[string]string{}, License: "unknown",
			},
		},
		Parser: ingest.Options{
			Encoding: "utf-8", Delimiter: ";", HeaderRow: 1, ExternalKeyColumn: keyColumn,
			ObservedAt: observedAt, Columns: fieldMappings,
		},
		Metadata: json.RawMessage(`{"sample_kind":"synthetic"}`), Coverage: json.RawMessage(`{"verified":false}`),
		SourceURL: "https://synthetic.example/manual-import", SourceVersion: "candidate-v1", ResponseMetadata: json.RawMessage(`{}`),
	}
}

func mustRawJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func assertStateCandidateDirectIngestRejected(t *testing.T, service applicationSources.Service, repository *stateCandidateTestRepository,
	principal authorization.Principal, tenantID, sourceID, datasetID string) {
	t.Helper()
	input := domainsources.UploadInput{
		ExternalKey: "direct-ingest-bypass", ObservedAt: time.Now().UTC(), MappingVersion: "candidate-bypass-v1",
		EntityType: "financial_event", Metadata: json.RawMessage(`{}`), Coverage: json.RawMessage(`{}`), Fields: json.RawMessage(`{}`),
	}
	if _, err := service.Ingest(context.Background(), principal, tenantID, sourceID, datasetID, input,
		"application/json", strings.NewReader(`{"candidate":"synthetic"}`), audit.Event{}); !errors.Is(err, domainsources.ErrInvalid) || len(repository.artifacts) != 0 {
		t.Fatalf("%s generic direct ingest error=%v stored artifacts=%d, want rejection", sourceID, err, len(repository.artifacts))
	}
}

func assertStateCandidateGenericReprocessRejected(t *testing.T, service applicationSources.Service, principal authorization.Principal,
	tenantID, artifactID string) {
	t.Helper()
	_, err := service.Reprocess(context.Background(), principal, tenantID, artifactID, domainsources.ReprocessInput{
		MappingVersion: "generic-bypass-v1", ColumnMap: map[string]string{"exercise": "exercise"},
	}, audit.Event{})
	if !errors.Is(err, domainsources.ErrReprocessUnsupported) {
		t.Fatalf("candidate generic reprocess error=%v, want %v", err, domainsources.ErrReprocessUnsupported)
	}
}

type stateCandidateTestRepository struct {
	datasets           map[string]domainsources.Dataset
	imports            map[string]domainsources.ManualImport
	rows               map[string][]domainsources.ManualImportRow
	artifacts          []domainsources.RawArtifact
	observations       []domainsources.Observation
	storedArtifacts    map[string]domainsources.RawArtifact
	storedObservations map[string]domainsources.Observation
}

func (repository *stateCandidateTestRepository) RegisterSource(context.Context, domainsources.DataSource, audit.Event) error {
	return nil
}

func (repository *stateCandidateTestRepository) RegisterDataset(context.Context, domainsources.Dataset, audit.Event) error {
	return nil
}

func (repository *stateCandidateTestRepository) GetSource(context.Context, string) (domainsources.DataSource, error) {
	return domainsources.DataSource{}, domainsources.ErrNotFound
}

func (*stateCandidateTestRepository) ListSources(context.Context, string, int) ([]domainsources.DataSource, time.Time, applicationSources.SourceCatalogCoverage, error) {
	return nil, time.Time{}, applicationSources.SourceCatalogCoverage{}, nil
}

func (repository *stateCandidateTestRepository) GetDataset(_ context.Context, sourceID, datasetID string) (domainsources.Dataset, error) {
	dataset, ok := repository.datasets[sourceID+":"+datasetID]
	if !ok {
		return domainsources.Dataset{}, domainsources.ErrNotFound
	}
	return dataset, nil
}

func (repository *stateCandidateTestRepository) StoreArtifact(_ context.Context, artifact domainsources.RawArtifact, observation domainsources.Observation, _ authorization.TenantAccess, _ audit.Event) (domainsources.IngestResult, error) {
	if err := artifact.Validate(); err != nil {
		return domainsources.IngestResult{}, err
	}
	if err := observation.Validate(); err != nil {
		return domainsources.IngestResult{}, err
	}
	repository.artifacts = append(repository.artifacts, artifact)
	repository.observations = append(repository.observations, observation)
	if repository.storedArtifacts == nil {
		repository.storedArtifacts = make(map[string]domainsources.RawArtifact)
		repository.storedObservations = make(map[string]domainsources.Observation)
	}
	repository.storedArtifacts[artifact.ID] = artifact
	repository.storedObservations[artifact.ID] = observation
	return domainsources.IngestResult{Artifact: artifact, Observation: observation}, nil
}

func (*stateCandidateTestRepository) StoreObservation(context.Context, string, domainsources.Observation, authorization.TenantAccess, audit.Event) (domainsources.Observation, bool, error) {
	return domainsources.Observation{}, false, nil
}

func (repository *stateCandidateTestRepository) GetArtifact(_ context.Context, artifactID string, _ authorization.TenantAccess) (domainsources.IngestResult, error) {
	artifact, exists := repository.storedArtifacts[artifactID]
	if !exists {
		return domainsources.IngestResult{}, domainsources.ErrNotFound
	}
	return domainsources.IngestResult{Artifact: artifact, Observation: repository.storedObservations[artifactID]}, nil
}

func (repository *stateCandidateTestRepository) StoreManualImport(_ context.Context, artifact domainsources.RawArtifact, manualImport domainsources.ManualImport, rows []domainsources.ManualImportRow, _ authorization.TenantAccess, _ audit.Event) (domainsources.ManualImport, bool, error) {
	repository.imports[manualImport.ID] = manualImport
	repository.rows[manualImport.ID] = append([]domainsources.ManualImportRow(nil), rows...)
	if repository.storedArtifacts == nil {
		repository.storedArtifacts = make(map[string]domainsources.RawArtifact)
		repository.storedObservations = make(map[string]domainsources.Observation)
	}
	repository.storedArtifacts[artifact.ID] = artifact
	repository.storedObservations[artifact.ID] = domainsources.Observation{
		ArtifactID: artifact.ID, SourceID: artifact.SourceID, DatasetID: artifact.DatasetID, TenantID: artifact.TenantID,
		Visibility: artifact.Visibility, ExternalKey: artifact.ExternalKey, ObservedAt: time.Now().UTC(),
		ContentSHA256: artifact.ContentSHA256, SchemaVersion: manualImport.SchemaVersion,
		MappingVersion: manualImport.MappingVersion, EntityType: manualImport.EntityType,
		Metadata: manualImport.Metadata, Coverage: manualImport.Coverage, Fields: json.RawMessage(`{}`), Version: 1,
	}
	return manualImport, false, nil
}

func (repository *stateCandidateTestRepository) GetManualImport(_ context.Context, importID string, _ authorization.TenantAccess) (domainsources.ManualImport, error) {
	manualImport, ok := repository.imports[importID]
	if !ok {
		return domainsources.ManualImport{}, domainsources.ErrNotFound
	}
	return manualImport, nil
}

func (repository *stateCandidateTestRepository) CommitManualImport(_ context.Context, importID string, _ authorization.TenantAccess, _ audit.Event) (domainsources.ManualImport, error) {
	manualImport, ok := repository.imports[importID]
	if !ok {
		return domainsources.ManualImport{}, domainsources.ErrNotFound
	}
	committedAt := time.Now().UTC()
	manualImport.Status = "committed"
	manualImport.PublishedCount = manualImport.AcceptedCount
	manualImport.CommittedAt = &committedAt
	repository.imports[importID] = manualImport
	return manualImport, nil
}
