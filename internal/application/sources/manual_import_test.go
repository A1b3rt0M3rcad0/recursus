package sources

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/ingest"
)

func TestManualImportPreviewCommitAndReimportAreIdempotent(t *testing.T) {
	repository := newFakeRepository()
	service := newService(repository)
	operator := principal(authorization.RoleSourceOperator, tenantA)
	input := manualImportInput()
	content := "id,date,amount,note\n00123,2025-02-03,0,\n00124,2025-02-04,\"1.234,56\",memo\n"

	first, err := service.PreviewManualImport(context.Background(), operator, tenantA, "SYNTHETIC", "private",
		input, "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil {
		t.Fatalf("PreviewManualImport() error = %v", err)
	}
	if first.Duplicate || first.Status != "previewed" || first.InputCount != 2 || first.AcceptedCount != 2 ||
		first.Artifact.ContentSHA256 == "" || first.SchemaVersion != "v1" {
		t.Fatalf("unexpected preview: %#v", first)
	}
	if repository.manualImportCalls != 1 || repository.access.TenantIDs[0] != tenantA {
		t.Fatalf("preview was not stored with tenant scope: calls=%d access=%#v", repository.manualImportCalls, repository.access)
	}
	rows := repository.manualImportRows[first.ID]
	if len(rows) != 2 || rows[0].ExternalKey != "00123" {
		t.Fatalf("preview did not preserve input row IDs: %#v", rows)
	}

	second, err := service.PreviewManualImport(context.Background(), operator, tenantA, "SYNTHETIC", "private",
		input, "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil || !second.Duplicate || second.ID != first.ID {
		t.Fatalf("reimport preview = %#v, error = %v", second, err)
	}
	if repository.manualImportCalls != 2 {
		t.Fatalf("reimport should check idempotency in the repository, calls=%d", repository.manualImportCalls)
	}
	inputV2 := manualImportInput()
	inputV2.MappingVersion = "mapping-v2"
	reprocessed, err := service.ReprocessManualImport(context.Background(), operator, tenantA, first.ID, inputV2, audit.Event{})
	if err != nil || reprocessed.ID == first.ID || reprocessed.MappingVersion != "mapping-v2" ||
		reprocessed.Artifact.ContentSHA256 != first.Artifact.ContentSHA256 {
		t.Fatalf("reprocessing the stored raw artifact = %#v, error = %v", reprocessed, err)
	}

	committed, err := service.CommitManualImport(context.Background(), operator, tenantA, first.ID, audit.Event{})
	if err != nil || committed.Status != "committed" || committed.PublishedCount != 2 || committed.CommittedAt == nil {
		t.Fatalf("CommitManualImport() = %#v, error = %v", committed, err)
	}
	repeated, err := service.CommitManualImport(context.Background(), operator, tenantA, first.ID, audit.Event{})
	if err != nil || !repeated.Duplicate || repeated.Status != "committed" {
		t.Fatalf("repeated commit = %#v, error = %v", repeated, err)
	}
	readBack, err := service.GetManualImport(context.Background(), operator, tenantA, first.ID)
	if err != nil || readBack.Status != "committed" || readBack.PublishedCount != 2 {
		t.Fatalf("GetManualImport() = %#v, error = %v", readBack, err)
	}
}

func TestSC01ManualSnapshotImportUsesAuditAndPreservesInstrumentCode(t *testing.T) {
	repository := newFakeRepository()
	dataset := domainsources.Dataset{
		DatasetManifest: syntheticManifest("SC-01", "transferencias_instrumentos", domainsources.VisibilityPrivate),
		Name:            "SC-01 synthetic manual candidate",
	}
	repository.datasets["SC-01:transferencias_instrumentos"] = dataset
	service := newService(repository)
	validator := &fakeStateCandidateValidator{}
	service.stateCandidateValidator = validator
	operator := principal(authorization.RoleSourceOperator, tenantA)
	observedAt := time.Date(2026, 12, 5, 13, 0, 0, 0, time.UTC)
	input := ManualImportInput{
		MappingVersion: "sc01-candidate-v1", EntityType: "instrument",
		StateCandidate: &StateCandidateImportOptions{
			Exercise: 2023, LayoutVersion: "candidate-v1", Encoding: "utf-8", Delimiter: ";",
			DecimalSeparator: ",", ThousandsSeparator: ".", ObservedAt: observedAt,
		},
		Parser: ingest.Options{
			Encoding: "utf-8", Delimiter: ";", HeaderRow: 1, ExternalKeyColumn: "instrument_code", ObservedAt: observedAt,
			Columns: map[string]ingest.FieldMapping{
				"instrument_code":    {Target: "instrument_code", Type: "identifier", Required: true},
				"planned_amount_brl": {Target: "planned_amount_brl", Type: "money", Required: true},
			},
		},
		Metadata:         []byte(`{"layout_version":"candidate-v1","exercise":2023,"sample_kind":"synthetic","decimal_separator":",","thousands_separator":"."}`),
		Coverage:         []byte(`{"exercise":2023,"verified":false}`),
		SourceURL:        "https://consultas.sctransferencias.cge.sc.gov.br/dados-abertos",
		SourceVersion:    "synthetic-candidate-v1",
		ResponseMetadata: []byte(`{"contenttype":"text/csv","statuscode":200}`),
	}
	preview, err := service.PreviewManualImport(context.Background(), operator, tenantA, "SC-01", "transferencias_instrumentos",
		input, "text/csv", strings.NewReader("instrument_code;planned_amount_brl\n2023TE000123;1.234,50\n"), audit.Event{})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Status != "previewed" || preview.AcceptedCount != 1 || preview.Artifact.ContentSHA256 == "" ||
		preview.Artifact.SourceURL != input.SourceURL || preview.Artifact.SourceVersion != input.SourceVersion ||
		repository.manualImportCalls != 1 || validator.calls != 1 || validator.sourceID != "SC-01" || validator.datasetID != "transferencias_instrumentos" {
		t.Fatalf("manual source preview was not audited: preview=%#v calls=%d", preview, repository.manualImportCalls)
	}
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal(preview.Metadata, &metadata); err != nil {
		t.Fatal(err)
	}
	var evidence StateCandidateImportEvidence
	if err := json.Unmarshal(metadata["state_candidate_preflight"], &evidence); err != nil || evidence.Options.Exercise != 2023 ||
		evidence.Preflight.Rows != 1 || evidence.Preflight.SourceSchemaVerified || evidence.Preflight.SchemaFingerprint == "" {
		t.Fatalf("candidate preflight evidence was not retained: evidence=%#v error=%v", evidence, err)
	}
	rows := repository.manualImportRows[preview.ID]
	if len(rows) != 1 || rows[0].ExternalKey != "2023:2023TE000123" || !rows[0].ObservedAt.Equal(observedAt) {
		t.Fatalf("manual preview changed source ID or snapshot time: %#v", rows)
	}
	var fields map[string]any
	if err := json.Unmarshal(rows[0].Fields, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["instrument_code"] != "2023TE000123" || fields["planned_amount_brl"] != "1234.50" {
		t.Fatalf("manual preview changed identifier or exact amount: %#v", fields)
	}
	committed, err := service.CommitManualImport(context.Background(), operator, tenantA, preview.ID, audit.Event{})
	if err != nil || committed.Status != "committed" || committed.PublishedCount != 1 {
		t.Fatalf("manual SC-01 snapshot commit = %#v, error = %v", committed, err)
	}
}

func TestSCManualImportRequiresCandidatePreflight(t *testing.T) {
	repository := newFakeRepository()
	repository.datasets["SC-01:transferencias_instrumentos"] = domainsources.Dataset{
		DatasetManifest: syntheticManifest("SC-01", "transferencias_instrumentos", domainsources.VisibilityPrivate),
		Name:            "SC-01 synthetic manual candidate",
	}
	service := newService(repository)
	operator := principal(authorization.RoleSourceOperator, tenantA)
	_, err := service.PreviewManualImport(context.Background(), operator, tenantA, "SC-01", "transferencias_instrumentos",
		manualImportInput(), "text/csv", strings.NewReader("synthetic"), audit.Event{})
	if !errors.Is(err, domainsources.ErrInvalid) || repository.manualImportCalls != 0 {
		t.Fatalf("SC import without candidate preflight = %v, calls=%d", err, repository.manualImportCalls)
	}
}

func TestSC01ManualRepassesUseCompoundKeysBeforeDuplicateDetection(t *testing.T) {
	repository := newFakeRepository()
	repository.datasets["SC-01:repasses_eventos"] = domainsources.Dataset{
		DatasetManifest: syntheticManifest("SC-01", "repasses_eventos", domainsources.VisibilityPrivate),
		Name:            "SC-01 synthetic repasse candidate",
	}
	validator := &fakeStateCandidateValidator{keys: []StateCandidateImportKey{
		{RowNumber: 2, ExternalKey: "2023:2023TE000123:EVENT1"},
		{RowNumber: 3, ExternalKey: "2023:2023TE000123:EVENT2"},
	}}
	service := newService(repository)
	service.stateCandidateValidator = validator
	operator := principal(authorization.RoleSourceOperator, tenantA)
	observedAt := time.Date(2026, 12, 5, 13, 0, 0, 0, time.UTC)
	input := ManualImportInput{
		MappingVersion: "sc01-repasse-candidate-v1", EntityType: "financial_event",
		StateCandidate: &StateCandidateImportOptions{
			Exercise: 2023, LayoutVersion: "candidate-v1", Encoding: "utf-8", Delimiter: ";", HeaderRow: 1,
			DecimalSeparator: ",", ThousandsSeparator: ".", DateLayouts: []string{"2006-01-02"}, ObservedAt: observedAt,
		},
		Parser: ingest.Options{
			Encoding: "utf-8", Delimiter: ";", HeaderRow: 1, ExternalKeyColumn: "instrument_code",
			ObservedAt: observedAt,
			Columns: map[string]ingest.FieldMapping{
				"instrument_code": {Target: "instrument_code", Type: "identifier", Required: true},
				"event_id":        {Target: "event_id", Type: "identifier", Required: true},
				"event_type":      {Target: "event_type", Type: "string", Required: true},
				"event_date":      {Target: "event_date", Type: "date", Required: true, DateLayouts: []string{"2006-01-02"}},
				"amount_brl":      {Target: "amount_brl", Type: "money", Required: true},
				"event_status":    {Target: "event_status", Type: "string", Required: true},
			},
		},
		Metadata: []byte(`{"sample_kind":"synthetic"}`),
	}
	content := "instrument_code;event_id;event_type;event_date;amount_brl;event_status\n" +
		"2023TE000123;EVENT1;repasse;2023-02-01;100,00;pago\n" +
		"2023TE000123;EVENT2;devolucao;2023-02-02;10,00;estornado\n"
	preview, err := service.PreviewManualImport(context.Background(), operator, tenantA, "SC-01", "repasses_eventos",
		input, "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil {
		t.Fatal(err)
	}
	if preview.AcceptedCount != 2 || preview.DuplicateCount != 0 {
		t.Fatalf("events sharing an instrument were collapsed: %#v", preview)
	}
	rows := repository.manualImportRows[preview.ID]
	if len(rows) != 2 || rows[0].ExternalKey == rows[1].ExternalKey || rows[0].Status != "accepted" || rows[1].Status != "accepted" {
		t.Fatalf("compound event keys were not retained: %#v", rows)
	}
	for index, expectedEventDate := range []string{"2023-02-01", "2023-02-02"} {
		var fields map[string]any
		if err := json.Unmarshal(rows[index].Fields, &fields); err != nil {
			t.Fatal(err)
		}
		if !rows[index].ObservedAt.Equal(observedAt) || fields["event_date"] != expectedEventDate {
			t.Fatalf("event date must remain a field while observed_at records capture time: row=%#v fields=%#v", rows[index], fields)
		}
	}
}

func TestSC02ManualExecutionPreviewKeepsStagesAndCaptureTime(t *testing.T) {
	repository := newFakeRepository()
	repository.datasets["SC-02:execucao_orcamentaria"] = domainsources.Dataset{
		DatasetManifest: syntheticManifest("SC-02", "execucao_orcamentaria", domainsources.VisibilityPrivate),
		Name:            "SC-02 synthetic execution candidate",
	}
	validator := &fakeStateCandidateValidator{keys: []StateCandidateImportKey{
		{RowNumber: 2, ExternalKey: "2025:000042:000007:empenho"},
		{RowNumber: 3, ExternalKey: "2025:000042:000007:liquidacao"},
		{RowNumber: 4, ExternalKey: "2025:000042:000007:pagamento"},
	}}
	service := newService(repository)
	service.stateCandidateValidator = validator
	operator := principal(authorization.RoleSourceOperator, tenantA)
	observedAt := time.Date(2026, 12, 5, 13, 30, 0, 0, time.UTC)
	input := ManualImportInput{
		MappingVersion: "sc02-execution-candidate-v1", EntityType: "financial_event",
		StateCandidate: &StateCandidateImportOptions{
			Exercise: 2025, LayoutVersion: "candidate-v1", Encoding: "utf-8", Delimiter: ";", HeaderRow: 1,
			DecimalSeparator: ",", ThousandsSeparator: ".", DateLayouts: []string{"2006-01-02"}, ObservedAt: observedAt,
		},
		Parser: ingest.Options{
			Encoding: "utf-8", Delimiter: ";", HeaderRow: 1, ExternalKeyColumn: "execution_document_id", ObservedAt: observedAt,
			Columns: map[string]ingest.FieldMapping{
				"execution_document_id": {Target: "execution_document_id", Type: "identifier", Required: true},
				"amendment_code":        {Target: "amendment_code", Type: "identifier", Required: true},
				"execution_stage":       {Target: "execution_stage", Type: "string", Required: true},
				"event_date":            {Target: "event_date", Type: "date", Required: true, DateLayouts: []string{"2006-01-02"}},
				"amount_brl":            {Target: "amount_brl", Type: "money", Required: true},
			},
		},
		Metadata: []byte(`{"sample_kind":"synthetic"}`),
	}
	content := "exercise;execution_document_id;amendment_code;execution_stage;event_date;amount_brl\n" +
		"2025;000042;000007;empenho;2025-02-01;100,00\n" +
		"2025;000042;000007;liquidação;2025-03-01;90,00\n" +
		"2025;000042;000007;pagamento;2025-04-01;80,00\n"
	preview, err := service.PreviewManualImport(context.Background(), operator, tenantA, "SC-02", "execucao_orcamentaria",
		input, "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil {
		t.Fatal(err)
	}
	rows := repository.manualImportRows[preview.ID]
	if preview.AcceptedCount != 3 || preview.DuplicateCount != 0 || len(rows) != 3 {
		t.Fatalf("SC-02 execution stages collapsed or failed preflight: preview=%#v rows=%#v", preview, rows)
	}
	for index, stage := range []string{"empenho", "liquidação", "pagamento"} {
		var fields map[string]any
		if err := json.Unmarshal(rows[index].Fields, &fields); err != nil {
			t.Fatal(err)
		}
		if rows[index].Status != "accepted" || rows[index].ExternalKey != validator.keys[index].ExternalKey ||
			fields["execution_stage"] != stage || fields["event_date"] == "" || !rows[index].ObservedAt.Equal(observedAt) {
			t.Fatalf("SC-02 stage %q lost its key, event date, or capture timestamp: %#v", stage, rows[index])
		}
	}
	committed, err := service.CommitManualImport(context.Background(), operator, tenantA, preview.ID, audit.Event{})
	if err != nil || committed.Status != "committed" || committed.PublishedCount != 3 {
		t.Fatalf("SC-02 execution preview commit = %#v, error = %v", committed, err)
	}
}

type fakeStateCandidateValidator struct {
	calls     int
	sourceID  string
	datasetID string
	keys      []StateCandidateImportKey
}

func (validator *fakeStateCandidateValidator) Validate(_ context.Context, sourceID, datasetID string, options StateCandidateImportOptions, content io.Reader, emitKey func(StateCandidateImportKey) error) (StateCandidatePreflight, error) {
	validator.calls++
	validator.sourceID = sourceID
	validator.datasetID = datasetID
	payload, err := io.ReadAll(content)
	if err != nil {
		return StateCandidatePreflight{}, err
	}
	if len(payload) == 0 {
		return StateCandidatePreflight{}, domainsources.ErrInvalid
	}
	keys := validator.keys
	if len(keys) == 0 {
		keys = []StateCandidateImportKey{{RowNumber: 2, ExternalKey: "2023:2023TE000123"}}
	}
	for _, key := range keys {
		if err := emitKey(key); err != nil {
			return StateCandidatePreflight{}, err
		}
	}
	return StateCandidatePreflight{
		SourceID: sourceID, DatasetID: datasetID, Exercise: options.Exercise, LayoutVersion: options.LayoutVersion,
		Rows: len(keys), SchemaFingerprint: strings.Repeat("a", 64), Completeness: "unknown",
	}, nil
}

func TestManualImportQuarantinesRowsAndRejectsMunicipalityMismatch(t *testing.T) {
	operator := principal(authorization.RoleSourceOperator, tenantA)
	input := manualImportInput()
	input.Parser.ObservedAtLayouts = []string{"02/01/2006", "01/02/2006"}
	content := "id,date,amount,note\n00123,02/03/2025,0,\n"
	repository := newFakeRepository()
	service := newService(repository)
	preview, err := service.PreviewManualImport(context.Background(), operator, tenantA, "SYNTHETIC", "private",
		input, "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil {
		t.Fatal(err)
	}
	if preview.AcceptedCount != 0 || preview.RejectedCount != 1 {
		t.Fatalf("ambiguous row was not quarantined: %#v", preview)
	}
	if _, err := service.CommitManualImport(context.Background(), operator, tenantA, preview.ID, audit.Event{}); !errors.Is(err, domainsources.ErrManualImportNotReady) {
		t.Fatalf("empty accepted batch commit error = %v, want not ready", err)
	}

	restricted := operator
	restricted.MunicipalityIBGE = "4305108"
	repository = newFakeRepository()
	service = newService(repository)
	municipalityCSV := "municipality_ibge,id,date,amount,note\n4207304,00123,2025-02-03,0,\n"
	_, err = service.PreviewManualImport(context.Background(), restricted, tenantA, "SYNTHETIC", "private",
		manualImportInput(), "text/csv", strings.NewReader(municipalityCSV), audit.Event{})
	if !errors.Is(err, authorization.ErrDenied) || repository.manualImportCalls != 0 {
		t.Fatalf("municipality mismatch should be denied before persistence: err=%v calls=%d", err, repository.manualImportCalls)
	}
}

func TestManualImportRejectsInvalidFileBeforePersistence(t *testing.T) {
	repository := newFakeRepository()
	service := newService(repository)
	_, err := service.PreviewManualImport(context.Background(), principal(authorization.RoleSourceOperator, tenantA),
		tenantA, "SYNTHETIC", "private", manualImportInput(), "text/csv",
		strings.NewReader("id,ID,date,amount,note\n00123,x,2025-01-01,1.00,n\n"), audit.Event{})
	if !errors.Is(err, domainsources.ErrInvalid) || repository.manualImportCalls != 0 {
		t.Fatalf("invalid schema should not be persisted: err=%v calls=%d", err, repository.manualImportCalls)
	}
}

func TestManualImportCommitAuthorizesBeforePublishingPublicRows(t *testing.T) {
	repository := newFakeRepository()
	service := newService(repository)
	admin := principal(authorization.RolePlatformAdmin, tenantA)
	preview, err := service.PreviewManualImport(context.Background(), admin, tenantA, "SYNTHETIC", "public",
		manualImportInput(), "text/csv", strings.NewReader("id,date,amount,note\n00123,2025-02-03,0,memo\n"), audit.Event{})
	if err != nil {
		t.Fatal(err)
	}
	operator := principal(authorization.RoleSourceOperator, tenantA)
	if _, err := service.CommitManualImport(context.Background(), operator, tenantA, preview.ID, audit.Event{}); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("non-admin public import commit error = %v, want denied", err)
	}
	stored, err := service.GetManualImport(context.Background(), admin, tenantA, preview.ID)
	if err != nil || stored.Status != "previewed" || stored.PublishedCount != 0 {
		t.Fatalf("unauthorized commit changed public import: import=%#v error=%v", stored, err)
	}
}

func manualImportInput() ManualImportInput {
	return ManualImportInput{
		MappingVersion: "mapping-v1",
		EntityType:     "financial_event",
		Parser: ingest.Options{
			Encoding:          "auto",
			Delimiter:         ",",
			HeaderRow:         1,
			ExternalKeyColumn: "id",
			ObservedAtColumn:  "date",
			ObservedAtLayouts: []string{"2006-01-02"},
			Columns: map[string]ingest.FieldMapping{
				"id":     {Target: "official_id", Type: "identifier", Required: true},
				"amount": {Target: "amount", Type: "money"},
				"note":   {Target: "note", Type: "string"},
			},
		},
	}
}
