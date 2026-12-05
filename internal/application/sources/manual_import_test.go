package sources

import (
	"context"
	"errors"
	"strings"
	"testing"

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
