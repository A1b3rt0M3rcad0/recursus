package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	cgu "github.com/A1b3rt0M3rcad0/recursus/internal/adapters/cgu"
	applicationfed01 "github.com/A1b3rt0M3rcad0/recursus/internal/application/fed01"
	applicationsources "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	applicationsync "github.com/A1b3rt0M3rcad0/recursus/internal/application/syncjobs"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/filesystem"
	"github.com/A1b3rt0M3rcad0/recursus/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultRawArtifactMaxBytes = int64(10 << 20)

func registerFED01Worker(ctx context.Context, pool *pgxpool.Pool, registry *applicationsync.Registry) error {
	if os.Getenv("FED01_AUTOMATION_ENABLED") != "true" {
		return nil
	}
	if ctx == nil || pool == nil || registry == nil ||
		os.Getenv("FED01_SOURCE_AUTHORIZED") != "true" ||
		os.Getenv("FED01_SCHEMA_VERIFIED") != "true" ||
		os.Getenv("FED01_LICENSE_VERIFIED") != "true" ||
		os.Getenv("FED01_COVERAGE_VERIFIED") != "true" {
		return errors.New("FED-01 automation prerequisites are not satisfied")
	}
	apiKeyHeader := os.Getenv("FED01_API_KEY_HEADER")
	apiKey := os.Getenv("FED01_API_KEY")
	queryParameter := os.Getenv("FED01_API_EXERCISE_PARAMETER")
	automationTenantID := strings.ToLower(os.Getenv("FED01_AUTOMATION_TENANT_ID"))
	paths := map[string]string{
		cgu.DatasetAmendments:       os.Getenv("FED01_API_PATH_AMENDMENTS"),
		cgu.DatasetBeneficiaries:    os.Getenv("FED01_API_PATH_BENEFICIARIES"),
		cgu.DatasetExpenseDocuments: os.Getenv("FED01_API_PATH_DOCUMENTS"),
	}
	if apiKeyHeader == "" || apiKey == "" || queryParameter == "" || !validQueryParameter(queryParameter) ||
		!authorization.ValidTenantID(automationTenantID) {
		return errors.New("FED-01 API configuration is incomplete")
	}
	for datasetID, path := range paths {
		if path == "" || !strings.HasPrefix(path, "/") || !isConfiguredFED01Dataset(datasetID) {
			return errors.New("FED-01 API dataset paths are incomplete")
		}
	}
	storagePath := os.Getenv("RAW_STORAGE_PATH")
	if storagePath == "" {
		storagePath = "/data/raw"
	}
	maxArtifactBytes := defaultRawArtifactMaxBytes
	if configuredLimit := os.Getenv("RAW_ARTIFACT_MAX_BYTES"); configuredLimit != "" {
		parsed, err := strconv.ParseInt(configuredLimit, 10, 64)
		if err != nil || parsed < 1 || parsed > 1<<30 {
			return errors.New("RAW_ARTIFACT_MAX_BYTES is outside its allowed range")
		}
		maxArtifactBytes = parsed
	}
	artifactStore, err := filesystem.NewArtifactStore(storagePath, maxArtifactBytes)
	if err != nil {
		return errors.New("FED-01 raw storage is unavailable")
	}
	sourceService := applicationsources.NewService(postgres.NewSourceStore(pool), artifactStore)
	maxResponseBytes := min(maxArtifactBytes, applicationfed01.MaxStagedBytes)
	client, err := cgu.NewAPIClient(cgu.APIConfig{
		APIKeyHeader: apiKeyHeader, APIKey: apiKey, MaxResponseBytes: maxResponseBytes,
	})
	if err != nil {
		return errors.New("FED-01 API client configuration is invalid")
	}

	principalForClaim := func(claim domainsync.Claim) authorization.Principal {
		tenantID := fed01TenantID(claim.TenantID, automationTenantID)
		return authorization.Principal{
			Subject: "recursus-fed01-worker", ClientID: "recursus-worker", ActorType: authorization.ActorServiceAccount,
			TenantIDs: []string{tenantID}, Roles: []authorization.Role{authorization.RoleSourceOperator},
			Scopes: []string{authorization.ScopeSourceSync, authorization.ScopeTenantRead},
		}
	}
	handler := applicationfed01.SyncHandler{
		Client: client,
		ImporterForJob: func(_ context.Context, claim domainsync.Claim) (applicationfed01.Importer, error) {
			tenantID := fed01TenantID(claim.TenantID, automationTenantID)
			if !authorization.ValidTenantID(tenantID) {
				return applicationfed01.Importer{}, authorization.ErrDenied
			}
			var requestID [16]byte
			if _, err := rand.Read(requestID[:]); err != nil {
				return applicationfed01.Importer{}, err
			}
			principal := principalForClaim(claim)
			return applicationfed01.Importer{
				Source: sourceService, Principal: principal, TenantID: tenantID,
				Event: audit.Event{
					RequestID: hex.EncodeToString(requestID[:]), Transport: "worker",
					ActorSubject: principal.Subject, ActorType: string(principal.ActorType),
					TenantID: tenantID, Action: "source.fed01_import", ResourceType: "raw_artifact",
				},
			}, nil
		},
		Request: func(requestContext context.Context, claim domainsync.Claim) (applicationfed01.APIRequest, error) {
			tenantID := fed01TenantID(claim.TenantID, automationTenantID)
			if !authorization.ValidTenantID(tenantID) {
				return applicationfed01.APIRequest{}, authorization.ErrDenied
			}
			principal := principalForClaim(claim)
			source, err := sourceService.GetSource(requestContext, principal, tenantID, cgu.SourceID)
			if err != nil || !source.AdapterVerified {
				return applicationfed01.APIRequest{}, errors.New("FED-01 source is not verified")
			}
			dataset, err := sourceService.GetDataset(requestContext, principal, tenantID, cgu.SourceID, claim.DatasetID)
			if err != nil || dataset.Visibility != "public" || dataset.AdapterVersion != cgu.CandidateMappingVersion {
				return applicationfed01.APIRequest{}, errors.New("FED-01 dataset is not verified for the candidate mapper")
			}
			query, err := fed01ExerciseQuery(queryParameter, claim.PartitionKey)
			if err != nil {
				return applicationfed01.APIRequest{}, err
			}
			return applicationfed01.APIRequest{
				DatasetID: claim.DatasetID, Path: paths[claim.DatasetID],
				Query:   query,
				Options: cgu.JSONOptions{ObservedAt: time.Now().UTC()},
			}, nil
		},
	}
	for datasetID := range paths {
		if err := registry.Register(cgu.SourceID, datasetID, handler); err != nil {
			return errors.New("FED-01 worker registry configuration failed")
		}
	}
	return nil
}

func fed01TenantID(claimTenantID, automationTenantID string) string {
	if authorization.ValidTenantID(strings.ToLower(claimTenantID)) {
		return strings.ToLower(claimTenantID)
	}
	if authorization.ValidTenantID(strings.ToLower(automationTenantID)) {
		return strings.ToLower(automationTenantID)
	}
	return ""
}

func fed01ExerciseQuery(parameter, partition string) (url.Values, error) {
	if !validQueryParameter(parameter) {
		return nil, errors.New("FED-01 API query parameter is invalid")
	}
	if partition == "all" {
		return url.Values{}, nil
	}
	if len(partition) != 4 || partition < "1800" || partition > "9999" {
		return nil, errors.New("FED-01 partition must be all or a four-digit exercise")
	}
	return url.Values{parameter: []string{partition}}, nil
}

func isConfiguredFED01Dataset(datasetID string) bool {
	switch datasetID {
	case cgu.DatasetAmendments, cgu.DatasetBeneficiaries, cgu.DatasetExpenseDocuments:
		return true
	default:
		return false
	}
}

func validQueryParameter(value string) bool {
	if len(value) > 128 || value == "" {
		return false
	}
	for _, character := range value {
		if !((character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') || character == '_' || character == '-') {
			return false
		}
	}
	return true
}
