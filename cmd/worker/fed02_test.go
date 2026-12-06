package main

import (
	"context"
	"path/filepath"
	"testing"

	transferegov "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transferegov_especiais"
	applicationsync "github.com/A1b3rt0M3rcad0/recursus/internal/application/syncjobs"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFED02WorkerIsDisabledByDefault(t *testing.T) {
	t.Setenv("FED02_AUTOMATION_ENABLED", "")
	registry := applicationsync.NewRegistry()
	if err := registerFED02Worker(context.Background(), nil, registry); err != nil {
		t.Fatalf("registerFED02Worker() with no opt-in error = %v", err)
	}
	if keys := registry.Keys(); len(keys) != 0 {
		t.Fatalf("FED-02 handlers registered without opt-in: %#v", keys)
	}
}

func TestFED02WorkerRequiresAllSourceVerificationGates(t *testing.T) {
	for _, name := range []string{
		"FED02_AUTOMATION_ENABLED", "FED02_SOURCE_AUTHORIZED", "FED02_SCHEMA_VERIFIED",
		"FED02_LICENSE_VERIFIED", "FED02_COVERAGE_VERIFIED",
	} {
		t.Setenv(name, "true")
	}
	t.Setenv("FED02_SCHEMA_VERIFIED", "false")
	registry := applicationsync.NewRegistry()
	if err := registerFED02Worker(context.Background(), nil, registry); err == nil {
		t.Fatal("registerFED02Worker() accepted an unverified source schema")
	}
	if keys := registry.Keys(); len(keys) != 0 {
		t.Fatalf("FED-02 handlers registered before all verification gates passed: %#v", keys)
	}
}

func TestFED02WorkerRegistersAllFiveDatasetsOnlyWithExplicitConfiguration(t *testing.T) {
	for _, name := range []string{
		"FED02_AUTOMATION_ENABLED", "FED02_SOURCE_AUTHORIZED", "FED02_SCHEMA_VERIFIED",
		"FED02_LICENSE_VERIFIED", "FED02_COVERAGE_VERIFIED",
	} {
		t.Setenv(name, "true")
	}
	t.Setenv("FED02_API_KEY_HEADER", "X-Api-Token")
	t.Setenv("FED02_API_KEY", "x")
	t.Setenv("FED02_AUTOMATION_TENANT_ID", "00000000-0000-4000-8000-000000000001")
	t.Setenv("FED02_API_EXERCISE_PARAMETER", "exercise")
	t.Setenv("FED02_API_PATH_AMENDMENTS", "/confirmed/amendments")
	t.Setenv("FED02_API_PATH_ACTION_PLANS", "/confirmed/action-plans")
	t.Setenv("FED02_API_PATH_INSTALLMENTS", "/confirmed/installments")
	t.Setenv("FED02_API_PATH_BENEFICIARIES", "/confirmed/beneficiaries")
	t.Setenv("FED02_API_PATH_DOCUMENTS", "/confirmed/documents")
	t.Setenv("RAW_STORAGE_PATH", filepath.Join(t.TempDir(), "raw"))

	pool, err := pgxpool.New(context.Background(), "postgres://recursos:dev@localhost:5432/recursos?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	registry := applicationsync.NewRegistry()
	if err := registerFED02Worker(context.Background(), pool, registry); err != nil {
		t.Fatalf("registerFED02Worker() error = %v", err)
	}
	keys := registry.Keys()
	if len(keys) != 5 {
		t.Fatalf("registered FED-02 dataset handlers = %#v, want 5", keys)
	}
	want := map[string]bool{
		transferegov.DatasetAmendments:         true,
		transferegov.DatasetActionPlans:        true,
		transferegov.DatasetInstallments:       true,
		transferegov.DatasetBeneficiaries:      true,
		transferegov.DatasetExecutionDocuments: true,
	}
	for _, key := range keys {
		if key.SourceID != transferegov.SourceID || !want[key.DatasetID] {
			t.Fatalf("unexpected worker registration: %#v", key)
		}
		delete(want, key.DatasetID)
	}
	if len(want) != 0 {
		t.Fatalf("missing FED-02 worker registrations: %#v", want)
	}
}

func TestFED02WorkerRejectsUnsafePathAndFilterName(t *testing.T) {
	for _, path := range []string{"", "https://attacker.invalid/data", "//attacker.invalid/data", "/api/../private", "/api/data?token=x"} {
		if validFED02Path(path) {
			t.Errorf("validFED02Path(%q) = true", path)
		}
	}
	for _, name := range []string{"", "api_key", "exercise&filter", "year=2025"} {
		if validFED02QueryParameter(name) {
			t.Errorf("validFED02QueryParameter(%q) = true", name)
		}
	}
}

func TestFED02ExerciseQueryHandlesSchedulerAllPartition(t *testing.T) {
	query, err := fed02ExerciseQuery("exercise", "all")
	if err != nil || len(query) != 0 {
		t.Fatalf("all partition query=%v err=%v; want no exercise filter", query, err)
	}
	query, err = fed02ExerciseQuery("exercise", "2025")
	if err != nil || query.Get("exercise") != "2025" {
		t.Fatalf("year partition query=%v err=%v", query, err)
	}
	for _, partition := range []string{"bad", "2abc", "20/5", "20a5", "+025", "٢٠٢٥"} {
		if query, err := fed02ExerciseQuery("exercise", partition); err == nil {
			t.Errorf("invalid partition %q accepted with query %v", partition, query)
		}
	}
}
