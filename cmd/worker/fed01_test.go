package main

import (
	"context"
	"path/filepath"
	"testing"

	applicationsync "github.com/A1b3rt0M3rcad0/recursus/internal/application/syncjobs"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFED01WorkerIsDisabledByDefault(t *testing.T) {
	t.Setenv("FED01_AUTOMATION_ENABLED", "")
	registry := applicationsync.NewRegistry()
	if err := registerFED01Worker(context.Background(), nil, registry); err != nil {
		t.Fatalf("registerFED01Worker() with no opt-in error = %v", err)
	}
	if keys := registry.Keys(); len(keys) != 0 {
		t.Fatalf("FED-01 handlers registered without opt-in: %#v", keys)
	}
}

func TestFED01WorkerRequiresVerifiedSourcePrerequisites(t *testing.T) {
	t.Setenv("FED01_AUTOMATION_ENABLED", "true")
	t.Setenv("FED01_SOURCE_AUTHORIZED", "true")
	t.Setenv("FED01_SCHEMA_VERIFIED", "false")
	registry := applicationsync.NewRegistry()
	if err := registerFED01Worker(context.Background(), nil, registry); err == nil {
		t.Fatal("registerFED01Worker() accepted unverified schema")
	}
	if keys := registry.Keys(); len(keys) != 0 {
		t.Fatalf("FED-01 handlers registered before verification: %#v", keys)
	}
}

func TestFED01WorkerRegistersAllDatasetsOnlyWithExplicitConfiguration(t *testing.T) {
	for _, name := range []string{
		"FED01_AUTOMATION_ENABLED", "FED01_SOURCE_AUTHORIZED", "FED01_SCHEMA_VERIFIED",
		"FED01_LICENSE_VERIFIED", "FED01_COVERAGE_VERIFIED",
	} {
		t.Setenv(name, "true")
	}
	t.Setenv("FED01_API_KEY_HEADER", "X-Api-Key")
	t.Setenv("FED01_API_KEY", "test-secret")
	t.Setenv("FED01_API_EXERCISE_PARAMETER", "year")
	t.Setenv("FED01_AUTOMATION_TENANT_ID", "00000000-0000-4000-8000-000000000001")
	t.Setenv("FED01_API_PATH_AMENDMENTS", "/confirmed/amendments")
	t.Setenv("FED01_API_PATH_BENEFICIARIES", "/confirmed/beneficiaries")
	t.Setenv("FED01_API_PATH_DOCUMENTS", "/confirmed/documents")
	t.Setenv("RAW_STORAGE_PATH", filepath.Join(t.TempDir(), "raw"))

	pool, err := pgxpool.New(context.Background(), "postgres://recursos:dev@localhost:5432/recursos?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	registry := applicationsync.NewRegistry()
	if err := registerFED01Worker(context.Background(), pool, registry); err != nil {
		t.Fatalf("registerFED01Worker() error = %v", err)
	}
	keys := registry.Keys()
	if len(keys) != 3 {
		t.Fatalf("registered FED-01 dataset handlers = %#v, want 3", keys)
	}
}

func TestFED01ExerciseQueryHandlesSchedulerAllPartition(t *testing.T) {
	query, err := fed01ExerciseQuery("year", "all")
	if err != nil || len(query) != 0 {
		t.Fatalf("all partition query=%v err=%v; want no exercise filter", query, err)
	}
	query, err = fed01ExerciseQuery("year", "2025")
	if err != nil || query.Get("year") != "2025" {
		t.Fatalf("year partition query=%v err=%v", query, err)
	}
	if _, err := fed01ExerciseQuery("year", "bad"); err == nil {
		t.Fatal("invalid partition accepted")
	}
}

func TestFED01TenantFallbackForPublicSchedulerClaims(t *testing.T) {
	const fallback = "00000000-0000-4000-8000-000000000001"
	if got := fed01TenantID("", fallback); got != fallback {
		t.Fatalf("empty claim tenant fallback=%q", got)
	}
	if got := fed01TenantID("00000000-0000-4000-8000-000000000002", fallback); got != "00000000-0000-4000-8000-000000000002" {
		t.Fatalf("claim tenant=%q", got)
	}
	if got := fed01TenantID("invalid", "invalid"); got != "" {
		t.Fatalf("invalid tenant fallback=%q", got)
	}
}
