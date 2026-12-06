package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	applicationsync "github.com/A1b3rt0M3rcad0/recursus/internal/application/syncjobs"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		// Do not log connection strings, upstream response data or credentials.
		slog.Error("worker stopped", "reason", "scheduler_failure")
		os.Exit(1)
	}
}

func run() error {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		return errors.New("create worker database pool")
	}
	defer pool.Close()

	leaseDuration, err := durationEnv("WORKER_LEASE_DURATION", 30*time.Second, 5*time.Second, 15*time.Minute)
	if err != nil {
		return err
	}
	pollInterval, err := durationEnv("WORKER_POLL_INTERVAL", time.Second, 100*time.Millisecond, time.Minute)
	if err != nil {
		return err
	}
	maxPerSource, err := intEnv("WORKER_MAX_PER_SOURCE", 4, 0, 1000)
	if err != nil {
		return err
	}
	maxPerTenant, err := intEnv("WORKER_MAX_PER_TENANT", 2, 0, 1000)
	if err != nil {
		return err
	}
	maxQueuedPerSource, err := intEnv("SYNC_MAX_ACTIVE_PARTITIONS_PER_SOURCE", syncjobs.DefaultMaxActivePartitionsPerSource, 1, 1_000_000)
	if err != nil {
		return err
	}
	maxQueuedPerTenant, err := intEnv("SYNC_MAX_ACTIVE_PARTITIONS_PER_TENANT", syncjobs.DefaultMaxActivePartitionsPerTenant, 1, 1_000_000)
	if err != nil {
		return err
	}
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "worker"
	}
	registry := applicationsync.NewRegistry()
	if err := registerFED01Worker(context.Background(), pool, registry); err != nil {
		return err
	}
	if err := registerFED02Worker(context.Background(), pool, registry); err != nil {
		return err
	}
	worker := applicationsync.Worker{
		Store: postgres.NewSyncStoreWithAdmissionLimits(pool, syncjobs.AdmissionLimits{
			MaxActivePartitionsPerSource: maxQueuedPerSource,
			MaxActivePartitionsPerTenant: maxQueuedPerTenant,
		}), Registry: registry,
		ID: fmt.Sprintf("%s-%d", hostname, os.Getpid()), LeaseDuration: leaseDuration,
		PollInterval: pollInterval,
		Limits:       syncjobs.ClaimLimits{MaxPerSource: maxPerSource, MaxPerTenant: maxPerTenant},
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	slog.Info("scheduler worker started", "poll_interval", pollInterval.String(), "lease_duration", leaseDuration.String())
	return worker.Run(ctx)
}

func durationEnv(name string, fallback, minimum, maximum time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed < minimum || parsed > maximum {
		return 0, fmt.Errorf("%s is outside its allowed range", name)
	}
	return parsed, nil
}

func intEnv(name string, fallback, minimum, maximum int) (int, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < minimum || parsed > maximum {
		return 0, fmt.Errorf("%s is outside its allowed range", name)
	}
	return parsed, nil
}
