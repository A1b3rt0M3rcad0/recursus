package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	applicationSources "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/application/tenants"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/filesystem"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/oidc"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/A1b3rt0M3rcad0/recursus/internal/transport/httpapi"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		// Startup errors can contain connection strings; do not log their raw values.
		slog.Error("api stopped", "reason", "startup_or_shutdown_failure")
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
		return fmt.Errorf("create database pool: %w", err)
	}
	defer pool.Close()

	gin.SetMode(gin.ReleaseMode)
	verifier, err := configuredOIDCVerifier()
	if err != nil {
		return err
	}
	readiness := postgres.NewReadiness(pool)
	tenantStore := postgres.NewTenantStore(pool)
	auditStore := postgres.NewAuditStore(pool)
	sourceStore := postgres.NewSourceStore(pool)
	syncStore := postgres.NewSyncStore(pool)
	storagePath := os.Getenv("RAW_STORAGE_PATH")
	if storagePath == "" {
		storagePath = "/data/raw"
	}
	maxArtifactBytes := int64(10 << 20)
	if configuredLimit := os.Getenv("RAW_ARTIFACT_MAX_BYTES"); configuredLimit != "" {
		parsedLimit, parseErr := strconv.ParseInt(configuredLimit, 10, 64)
		if parseErr != nil || parsedLimit < 1 || parsedLimit > 1<<30 {
			return errors.New("RAW_ARTIFACT_MAX_BYTES must be between 1 and 1073741824")
		}
		maxArtifactBytes = parsedLimit
	}
	artifactStore, err := filesystem.NewArtifactStore(storagePath, maxArtifactBytes)
	if err != nil {
		return errors.New("configure raw artifact storage")
	}
	sourceService := applicationSources.NewService(sourceStore, artifactStore)
	server := newAPIServer(httpapi.NewSecureRouterWithSyncRuns(readiness, verifier, tenants.NewService(tenantStore), auditStore, sourceService, syncStore, syncStore))

	serverErrors := make(chan error, 1)
	go func() { serverErrors <- server.ListenAndServe() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve api: %w", err)
		}
		return nil
	case <-ctx.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownContext); err != nil {
			return fmt.Errorf("shut down api: %w", err)
		}
		return nil
	}
}

func newAPIServer(handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              ":8080",
		Handler:           handler,
		ReadTimeout:       15 * time.Minute,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func configuredOIDCVerifier() (httpapi.TokenVerifier, error) {
	issuer, audience, jwksURL := os.Getenv("OIDC_ISSUER"), os.Getenv("OIDC_AUDIENCE"), os.Getenv("OIDC_JWKS_URL")
	if issuer == "" && audience == "" && jwksURL == "" {
		return nil, nil
	}
	if issuer == "" || audience == "" || jwksURL == "" {
		return nil, errors.New("OIDC_ISSUER, OIDC_AUDIENCE and OIDC_JWKS_URL must be configured together")
	}
	verifier, err := oidc.NewVerifier(oidc.Config{Issuer: issuer, Audience: audience, JWKSURL: jwksURL})
	if err != nil {
		return nil, fmt.Errorf("configure OIDC verifier: %w", err)
	}
	return verifier, nil
}
