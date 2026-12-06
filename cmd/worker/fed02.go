package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	transferegov "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/transferegov_especiais"
	applicationfed02 "github.com/A1b3rt0M3rcad0/recursus/internal/application/fed02"
	applicationsources "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	applicationsync "github.com/A1b3rt0M3rcad0/recursus/internal/application/syncjobs"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/filesystem"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

const fed02DefaultRawArtifactMaxBytes = int64(10 << 20)

func registerFED02Worker(ctx context.Context, pool *pgxpool.Pool, registry *applicationsync.Registry) error {
	if os.Getenv("FED02_AUTOMATION_ENABLED") != "true" {
		return nil
	}
	if ctx == nil || pool == nil || registry == nil ||
		os.Getenv("FED02_SOURCE_AUTHORIZED") != "true" ||
		os.Getenv("FED02_SCHEMA_VERIFIED") != "true" ||
		os.Getenv("FED02_LICENSE_VERIFIED") != "true" ||
		os.Getenv("FED02_COVERAGE_VERIFIED") != "true" {
		return errors.New("FED-02 automation prerequisites are not satisfied")
	}
	serviceTenantID := strings.ToLower(strings.TrimSpace(os.Getenv("FED02_AUTOMATION_TENANT_ID")))
	if !authorization.ValidTenantID(serviceTenantID) {
		return errors.New("FED-02 automation tenant is invalid")
	}
	apiKeyHeader := os.Getenv("FED02_API_KEY_HEADER")
	apiKey := os.Getenv("FED02_API_KEY")
	queryParameter := os.Getenv("FED02_API_EXERCISE_PARAMETER")
	paths := map[string]string{
		transferegov.DatasetAmendments:         os.Getenv("FED02_API_PATH_AMENDMENTS"),
		transferegov.DatasetActionPlans:        os.Getenv("FED02_API_PATH_ACTION_PLANS"),
		transferegov.DatasetInstallments:       os.Getenv("FED02_API_PATH_INSTALLMENTS"),
		transferegov.DatasetBeneficiaries:      os.Getenv("FED02_API_PATH_BENEFICIARIES"),
		transferegov.DatasetExecutionDocuments: os.Getenv("FED02_API_PATH_DOCUMENTS"),
	}
	if apiKeyHeader == "" || apiKey == "" || !validFED02QueryParameter(queryParameter) {
		return errors.New("FED-02 API configuration is incomplete")
	}
	for datasetID, path := range paths {
		if !isFED02Dataset(datasetID) || !validFED02Path(path) {
			return errors.New("FED-02 API dataset paths are incomplete")
		}
	}
	storagePath := os.Getenv("RAW_STORAGE_PATH")
	if storagePath == "" {
		storagePath = "/data/raw"
	}
	maxArtifactBytes := fed02DefaultRawArtifactMaxBytes
	if configuredLimit := os.Getenv("RAW_ARTIFACT_MAX_BYTES"); configuredLimit != "" {
		parsed, err := strconv.ParseInt(configuredLimit, 10, 64)
		if err != nil || parsed < 1 || parsed > 1<<30 {
			return errors.New("RAW_ARTIFACT_MAX_BYTES is outside its allowed range")
		}
		maxArtifactBytes = parsed
	}
	artifactStore, err := filesystem.NewArtifactStore(storagePath, maxArtifactBytes)
	if err != nil {
		return errors.New("FED-02 raw storage is unavailable")
	}
	sourceService := applicationsources.NewService(postgres.NewSourceStore(pool), artifactStore)
	maxResponseBytes := min(maxArtifactBytes, applicationfed02.MaxStagedBytes)
	client, err := transferegov.NewAPIClient(transferegov.APIConfig{
		Headers: http.Header{apiKeyHeader: []string{apiKey}}, MaxResponseBytes: maxResponseBytes,
	})
	if err != nil {
		return errors.New("FED-02 API client configuration is invalid")
	}

	principalForClaim := func(claim domainsync.Claim) authorization.Principal {
		tenantID := strings.ToLower(strings.TrimSpace(claim.TenantID))
		if tenantID == "" {
			tenantID = serviceTenantID
		}
		return authorization.Principal{
			Subject: "recursus-fed02-worker", ClientID: "recursus-worker", ActorType: authorization.ActorServiceAccount,
			TenantIDs: []string{tenantID}, Roles: []authorization.Role{authorization.RoleSourceOperator},
			Scopes: []string{authorization.ScopeSourceSync, authorization.ScopeTenantRead},
		}
	}
	handler := applicationfed02.SyncHandler{
		Client: client,
		ImporterForJob: func(_ context.Context, claim domainsync.Claim) (applicationfed02.Importer, error) {
			tenantID := strings.ToLower(strings.TrimSpace(claim.TenantID))
			if tenantID == "" {
				tenantID = serviceTenantID
			}
			if !authorization.ValidTenantID(tenantID) {
				return applicationfed02.Importer{}, authorization.ErrDenied
			}
			var requestID [16]byte
			if _, err := rand.Read(requestID[:]); err != nil {
				return applicationfed02.Importer{}, err
			}
			principal := principalForClaim(claim)
			return applicationfed02.Importer{
				Source: sourceService, Principal: principal, TenantID: tenantID,
				Event: audit.Event{
					RequestID: hex.EncodeToString(requestID[:]), Transport: "worker",
					ActorSubject: principal.Subject, ActorType: string(principal.ActorType),
					TenantID: tenantID, Action: "source.fed02_import", ResourceType: "raw_artifact",
				},
			}, nil
		},
		Request: func(requestContext context.Context, claim domainsync.Claim) (applicationfed02.APIRequest, error) {
			principal := principalForClaim(claim)
			tenantID := principal.TenantIDs[0]
			source, err := sourceService.GetSource(requestContext, principal, tenantID, transferegov.SourceID)
			if err != nil || !source.AdapterVerified {
				return applicationfed02.APIRequest{}, errors.New("FED-02 source is not verified")
			}
			dataset, err := sourceService.GetDataset(requestContext, principal, tenantID, transferegov.SourceID, claim.DatasetID)
			if err != nil || dataset.Visibility != "public" || dataset.AdapterVersion != transferegov.CandidateMappingVersion {
				return applicationfed02.APIRequest{}, errors.New("FED-02 dataset is not verified for the candidate mapper")
			}
			query, err := fed02ExerciseQuery(queryParameter, claim.PartitionKey)
			if err != nil {
				return applicationfed02.APIRequest{}, err
			}
			return applicationfed02.APIRequest{
				DatasetID: claim.DatasetID, Path: paths[claim.DatasetID],
				Query:      query,
				Collection: transferegov.APICollectionOptions{MaxTotalBytes: applicationfed02.MaxStagedBytes},
			}, nil
		},
	}
	for datasetID := range paths {
		if err := registry.Register(transferegov.SourceID, datasetID, handler); err != nil {
			return errors.New("FED-02 worker registry configuration failed")
		}
	}
	return nil
}

func fed02ExerciseQuery(parameter, partition string) (url.Values, error) {
	if !validFED02QueryParameter(parameter) {
		return nil, errors.New("FED-02 API query parameter is invalid")
	}
	if partition == "all" {
		return url.Values{}, nil
	}
	if len(partition) != 4 {
		return nil, errors.New("FED-02 partition must be all or a four-digit exercise")
	}
	for _, digit := range partition {
		if digit < '0' || digit > '9' {
			return nil, errors.New("FED-02 partition must be all or a four-digit exercise")
		}
	}
	if partition < "1800" || partition > "9999" {
		return nil, errors.New("FED-02 partition must be all or a four-digit exercise")
	}
	return url.Values{parameter: []string{partition}}, nil
}

func isFED02Dataset(datasetID string) bool {
	switch datasetID {
	case transferegov.DatasetAmendments, transferegov.DatasetActionPlans, transferegov.DatasetInstallments,
		transferegov.DatasetBeneficiaries, transferegov.DatasetExecutionDocuments:
		return true
	default:
		return false
	}
}

func validFED02Path(path string) bool {
	if path == "" || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "?#\\\r\n") {
		return false
	}
	parsed, err := url.Parse(path)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" {
		return false
	}
	for _, segment := range strings.Split(parsed.Path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func validFED02QueryParameter(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for _, character := range value {
		if !((character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') || character == '_' || character == '-') {
			return false
		}
	}
	normalized := strings.NewReplacer("-", "", "_", "", ".", "").Replace(strings.ToLower(value))
	for _, marker := range []string{"key", "auth", "token", "secret", "signature", "credential", "password", "session", "cookie", "oauth"} {
		if strings.Contains(normalized, marker) {
			return false
		}
	}
	return true
}
