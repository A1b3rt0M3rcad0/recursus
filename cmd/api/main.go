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

	applicationIdentity "github.com/A1b3rt0M3rcad0/recursus/internal/application/identity"
	applicationQueries "github.com/A1b3rt0M3rcad0/recursus/internal/application/queries"
	applicationReconciliation "github.com/A1b3rt0M3rcad0/recursus/internal/application/reconciliation"
	applicationSources "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/application/tenants"
	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/filesystem"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/oidc"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/A1b3rt0M3rcad0/recursus/internal/transport/httpapi"
	mcpread "github.com/A1b3rt0M3rcad0/recursus/internal/transport/mcp/read"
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
	admissionLimits, err := configuredSyncAdmissionLimits()
	if err != nil {
		return err
	}
	syncStore := postgres.NewSyncStoreWithAdmissionLimits(pool, admissionLimits)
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
	sourceService := applicationSources.NewServiceWithStateCandidateValidator(sourceStore, artifactStore, stateCandidateImportValidator{})
	identityService := applicationIdentity.NewService(postgres.NewIdentityStore(pool))
	reconciliationService := applicationReconciliation.NewService(postgres.NewReconciliationStore(pool))
	amendmentQuery := applicationQueries.NewService(postgres.NewCanonicalQueryStore(pool))
	router := httpapi.NewSecureRouterWithReadAPI(readiness, verifier, tenants.NewService(tenantStore), auditStore,
		sourceService, syncStore, syncStore, identityService, amendmentQuery, sourceService, reconciliationService)
	router.Any("/mcp", gin.WrapH(mcpread.NewHandlerWithCommands(verifier, amendmentQuery, sourceService,
		auditStore, syncStore, reconciliationService)))
	server := newAPIServer(router)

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

func configuredSyncAdmissionLimits() (domainsync.AdmissionLimits, error) {
	perSource, err := intEnv("SYNC_MAX_ACTIVE_PARTITIONS_PER_SOURCE", domainsync.DefaultMaxActivePartitionsPerSource, 1, 1_000_000)
	if err != nil {
		return domainsync.AdmissionLimits{}, err
	}
	perTenant, err := intEnv("SYNC_MAX_ACTIVE_PARTITIONS_PER_TENANT", domainsync.DefaultMaxActivePartitionsPerTenant, 1, 1_000_000)
	if err != nil {
		return domainsync.AdmissionLimits{}, err
	}
	return domainsync.AdmissionLimits{
		MaxActivePartitionsPerSource: perSource,
		MaxActivePartitionsPerTenant: perTenant,
	}, nil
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
