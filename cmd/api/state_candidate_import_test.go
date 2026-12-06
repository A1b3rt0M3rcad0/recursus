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

type stateCandidateTestRepository struct {
	datasets map[string]domainsources.Dataset
	imports  map[string]domainsources.ManualImport
	rows     map[string][]domainsources.ManualImportRow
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

func (*stateCandidateTestRepository) StoreArtifact(context.Context, domainsources.RawArtifact, domainsources.Observation, authorization.TenantAccess, audit.Event) (domainsources.IngestResult, error) {
	return domainsources.IngestResult{}, nil
}

func (*stateCandidateTestRepository) StoreObservation(context.Context, string, domainsources.Observation, authorization.TenantAccess, audit.Event) (domainsources.Observation, bool, error) {
	return domainsources.Observation{}, false, nil
}

func (*stateCandidateTestRepository) GetArtifact(context.Context, string, authorization.TenantAccess) (domainsources.IngestResult, error) {
	return domainsources.IngestResult{}, nil
}

func (repository *stateCandidateTestRepository) StoreManualImport(_ context.Context, _ domainsources.RawArtifact, manualImport domainsources.ManualImport, rows []domainsources.ManualImportRow, _ authorization.TenantAccess, _ audit.Event) (domainsources.ManualImport, bool, error) {
	repository.imports[manualImport.ID] = manualImport
	repository.rows[manualImport.ID] = append([]domainsources.ManualImportRow(nil), rows...)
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
