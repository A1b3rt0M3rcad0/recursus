package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	applicationreconciliation "github.com/A1b3rt0M3rcad0/recursus/internal/application/reconciliation"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/reconciliation"
	"github.com/gin-gonic/gin"
)

type ReconciliationService interface {
	Create(context.Context, authorization.Principal, string, string, domain.CreateRequest) (domain.CommandResult, error)
	RefreshExternalSnapshot(context.Context, authorization.Principal, string, string, domain.RefreshExternalSnapshotRequest) (domain.CommandResult, error)
	AddEvidence(context.Context, authorization.Principal, string, string, domain.AddEvidenceRequest) (domain.CommandResult, error)
	Propose(context.Context, authorization.Principal, string, string, domain.ProposeRequest) (domain.CommandResult, error)
	Decide(context.Context, authorization.Principal, string, string, domain.DecideRequest) (domain.CommandResult, error)
	CreateExternalLink(context.Context, authorization.Principal, string, string, domain.CreateExternalLinkRequest) (domain.CommandResult, error)
	RecordExternalResult(context.Context, authorization.Principal, string, string, domain.RecordExternalResultRequest) (domain.CommandResult, error)
	RevokeExternalLink(context.Context, authorization.Principal, string, string, domain.RevokeExternalLinkRequest) (domain.CommandResult, error)
	Get(context.Context, authorization.Principal, string, string) (domain.Reconciliation, error)
	GetExternalLink(context.Context, authorization.Principal, string, string) (domain.ExternalLink, error)
}

func registerReconciliationRoutes(router *gin.Engine, verifier TokenVerifier, service ReconciliationService, auditSink audit.Sink) {
	router.POST("/v1/reconciliations", authenticatedRequest(verifier, auditSink, "reconciliation.create", "reconciliation"), func(c *gin.Context) {
		action := "reconciliation.create"
		tenantID, ok := requireReconciliationTenant(c, auditSink, action)
		if !ok {
			return
		}
		key, ok := requireReconciliationIdempotencyKey(c, auditSink, action, tenantID)
		if !ok {
			return
		}
		var input struct {
			AllocationID         string `json:"allocation_id"`
			ExternalSystem       string `json:"external_system"`
			ExternalEntityID     string `json:"external_entity_id"`
			ExternalSnapshotHash string `json:"external_snapshot_hash"`
			Rationale            string `json:"rationale"`
		}
		if decodeJSON(c, &input, maxMetadataBytes) != nil {
			writeReconciliationError(c, auditSink, action, "", tenantID, domain.ErrInvalid)
			return
		}
		result, err := service.Create(c.Request.Context(), principalFromContext(c), tenantID, key, domain.CreateRequest{
			AllocationID: input.AllocationID, ExternalSystem: input.ExternalSystem,
			ExternalEntityID: input.ExternalEntityID, ExternalSnapshotHash: input.ExternalSnapshotHash, Rationale: input.Rationale,
		})
		if err != nil {
			writeReconciliationError(c, auditSink, action, "", tenantID, err)
			return
		}
		if !recordResourceEvent(c, auditSink, action, "reconciliation", tenantID, result.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusCreated, result)
	})

	router.POST("/v1/reconciliations/:reconciliationID/external-snapshot", authenticatedRequest(verifier, auditSink, "reconciliation.snapshot.refresh", "reconciliation"), func(c *gin.Context) {
		action, reconciliationID := "reconciliation.snapshot.refresh", c.Param("reconciliationID")
		tenantID, ok := requireReconciliationTenant(c, auditSink, action)
		if !ok {
			return
		}
		key, ok := requireReconciliationIdempotencyKey(c, auditSink, action, tenantID)
		if !ok {
			return
		}
		var input struct {
			ExpectedVersion             int64  `json:"expected_version"`
			ExpectedCurrentSnapshotHash string `json:"expected_current_snapshot_hash"`
			SnapshotHash                string `json:"snapshot_hash"`
			Rationale                   string `json:"rationale"`
		}
		if decodeJSON(c, &input, maxMetadataBytes) != nil {
			writeReconciliationError(c, auditSink, action, reconciliationID, tenantID, domain.ErrInvalid)
			return
		}
		result, err := service.RefreshExternalSnapshot(c.Request.Context(), principalFromContext(c), tenantID, key, domain.RefreshExternalSnapshotRequest{
			ReconciliationID: reconciliationID, ExpectedVersion: input.ExpectedVersion,
			ExpectedCurrentSnapshotHash: input.ExpectedCurrentSnapshotHash,
			SnapshotHash:                input.SnapshotHash, Rationale: input.Rationale,
		})
		if err != nil {
			writeReconciliationError(c, auditSink, action, reconciliationID, tenantID, err)
			return
		}
		if !recordResourceEvent(c, auditSink, action, "reconciliation", tenantID, reconciliationID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, result)
	})

	router.POST("/v1/reconciliations/:reconciliationID/evidence", authenticatedRequest(verifier, auditSink, "reconciliation.evidence.add", "reconciliation"), func(c *gin.Context) {
		action, reconciliationID := "reconciliation.evidence.add", c.Param("reconciliationID")
		tenantID, ok := requireReconciliationTenant(c, auditSink, action)
		if !ok {
			return
		}
		key, ok := requireReconciliationIdempotencyKey(c, auditSink, action, tenantID)
		if !ok {
			return
		}
		var input struct {
			ExpectedVersion             int64           `json:"expected_version"`
			ExpectedCurrentSnapshotHash string          `json:"expected_current_snapshot_hash"`
			ObservationID               string          `json:"observation_id"`
			ExternalLocator             json.RawMessage `json:"external_locator"`
			Rationale                   string          `json:"rationale"`
		}
		if decodeJSON(c, &input, maxMetadataBytes) != nil {
			writeReconciliationError(c, auditSink, action, reconciliationID, tenantID, domain.ErrInvalid)
			return
		}
		result, err := service.AddEvidence(c.Request.Context(), principalFromContext(c), tenantID, key, domain.AddEvidenceRequest{
			ReconciliationID: reconciliationID, ExpectedVersion: input.ExpectedVersion,
			ExpectedCurrentSnapshotHash: input.ExpectedCurrentSnapshotHash,
			ObservationID:               input.ObservationID, ExternalLocator: input.ExternalLocator, Rationale: input.Rationale,
		})
		if err != nil {
			writeReconciliationError(c, auditSink, action, reconciliationID, tenantID, err)
			return
		}
		if !recordResourceEvent(c, auditSink, action, "reconciliation", tenantID, reconciliationID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, result)
	})

	router.POST("/v1/reconciliations/:reconciliationID/proposals", authenticatedRequest(verifier, auditSink, "reconciliation.propose", "reconciliation"), func(c *gin.Context) {
		action, reconciliationID := "reconciliation.propose", c.Param("reconciliationID")
		tenantID, ok := requireReconciliationTenant(c, auditSink, action)
		if !ok {
			return
		}
		key, ok := requireReconciliationIdempotencyKey(c, auditSink, action, tenantID)
		if !ok {
			return
		}
		var input struct {
			ExpectedVersion int64               `json:"expected_version"`
			Amount          string              `json:"amount,omitempty"`
			Rationale       string              `json:"rationale"`
			EvidenceIDs     []string            `json:"evidence_ids"`
			Divergences     []domain.Divergence `json:"divergences,omitempty"`
		}
		if decodeJSON(c, &input, maxMetadataBytes) != nil {
			writeReconciliationError(c, auditSink, action, reconciliationID, tenantID, domain.ErrInvalid)
			return
		}
		result, err := service.Propose(c.Request.Context(), principalFromContext(c), tenantID, key, domain.ProposeRequest{
			ReconciliationID: reconciliationID, ExpectedVersion: input.ExpectedVersion, Amount: input.Amount,
			Rationale: input.Rationale, EvidenceIDs: input.EvidenceIDs, Divergences: input.Divergences,
		})
		if err != nil {
			writeReconciliationError(c, auditSink, action, reconciliationID, tenantID, err)
			return
		}
		if !recordResourceEvent(c, auditSink, action, "reconciliation", tenantID, reconciliationID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, result)
	})

	router.POST("/v1/reconciliations/:reconciliationID/decisions", authenticatedRequest(verifier, auditSink, "reconciliation.decide", "reconciliation"), func(c *gin.Context) {
		action, reconciliationID := "reconciliation.decide", c.Param("reconciliationID")
		tenantID, ok := requireReconciliationTenant(c, auditSink, action)
		if !ok {
			return
		}
		key, ok := requireReconciliationIdempotencyKey(c, auditSink, action, tenantID)
		if !ok {
			return
		}
		var input struct {
			ExpectedVersion int64  `json:"expected_version"`
			Decision        string `json:"decision"`
			Rationale       string `json:"rationale"`
		}
		if decodeJSON(c, &input, maxMetadataBytes) != nil {
			writeReconciliationError(c, auditSink, action, reconciliationID, tenantID, domain.ErrInvalid)
			return
		}
		result, err := service.Decide(c.Request.Context(), principalFromContext(c), tenantID, key, domain.DecideRequest{
			ReconciliationID: reconciliationID, ExpectedVersion: input.ExpectedVersion,
			Decision: input.Decision, Rationale: input.Rationale,
		})
		if err != nil {
			writeReconciliationError(c, auditSink, action, reconciliationID, tenantID, err)
			return
		}
		if !recordResourceEvent(c, auditSink, action, "reconciliation", tenantID, reconciliationID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, result)
	})

	router.POST("/v1/external-links", authenticatedRequest(verifier, auditSink, "external_link.create", "external_link"), func(c *gin.Context) {
		action := "external_link.create"
		tenantID, ok := requireReconciliationTenant(c, auditSink, action)
		if !ok {
			return
		}
		key, ok := requireReconciliationIdempotencyKey(c, auditSink, action, tenantID)
		if !ok {
			return
		}
		var input struct {
			ReconciliationID     string `json:"reconciliation_id"`
			ExpectedVersion      int64  `json:"expected_version"`
			Amount               string `json:"amount"`
			ExpectedSnapshotHash string `json:"expected_snapshot_hash"`
		}
		if decodeJSON(c, &input, maxMetadataBytes) != nil {
			writeReconciliationError(c, auditSink, action, input.ReconciliationID, tenantID, domain.ErrInvalid)
			return
		}
		result, err := service.CreateExternalLink(c.Request.Context(), principalFromContext(c), tenantID, key, domain.CreateExternalLinkRequest{
			ReconciliationID: input.ReconciliationID, ExpectedVersion: input.ExpectedVersion,
			Amount: input.Amount, ExpectedSnapshotHash: input.ExpectedSnapshotHash,
		})
		if err != nil {
			writeReconciliationError(c, auditSink, action, input.ReconciliationID, tenantID, err)
			return
		}
		if !recordResourceEvent(c, auditSink, action, "external_link", tenantID, result.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusCreated, result)
	})

	router.POST("/v1/external-links/:linkID/results", authenticatedRequest(verifier, auditSink, "external_link.result", "external_link"), func(c *gin.Context) {
		action, linkID := "external_link.result", c.Param("linkID")
		tenantID, ok := requireReconciliationTenant(c, auditSink, action)
		if !ok {
			return
		}
		key, ok := requireReconciliationIdempotencyKey(c, auditSink, action, tenantID)
		if !ok {
			return
		}
		var input struct {
			ExpectedVersion             int64  `json:"expected_version"`
			Outcome                     string `json:"outcome"`
			ExpectedCurrentSnapshotHash string `json:"expected_current_snapshot_hash,omitempty"`
			SnapshotHash                string `json:"snapshot_hash,omitempty"`
			ReadbackAmount              string `json:"readback_amount,omitempty"`
			NoEffectConfirmed           *bool  `json:"no_effect_confirmed"`
			Rationale                   string `json:"rationale"`
		}
		if decodeJSON(c, &input, maxMetadataBytes) != nil || input.NoEffectConfirmed == nil {
			writeReconciliationError(c, auditSink, action, linkID, tenantID, domain.ErrInvalid)
			return
		}
		result, err := service.RecordExternalResult(c.Request.Context(), principalFromContext(c), tenantID, key, domain.RecordExternalResultRequest{
			LinkID: linkID, ExpectedVersion: input.ExpectedVersion, Outcome: input.Outcome,
			ExpectedCurrentSnapshotHash: input.ExpectedCurrentSnapshotHash,
			SnapshotHash:                input.SnapshotHash, ReadbackAmount: input.ReadbackAmount,
			NoEffectConfirmed: *input.NoEffectConfirmed, Rationale: input.Rationale,
		})
		if err != nil {
			writeReconciliationError(c, auditSink, action, linkID, tenantID, err)
			return
		}
		if !recordResourceEvent(c, auditSink, action, "external_link", tenantID, result.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, result)
	})

	router.POST("/v1/external-links/:linkID/revocations", authenticatedRequest(verifier, auditSink, "external_link.revoke", "external_link"), func(c *gin.Context) {
		action, linkID := "external_link.revoke", c.Param("linkID")
		tenantID, ok := requireReconciliationTenant(c, auditSink, action)
		if !ok {
			return
		}
		key, ok := requireReconciliationIdempotencyKey(c, auditSink, action, tenantID)
		if !ok {
			return
		}
		var input struct {
			ExpectedVersion int64  `json:"expected_version"`
			Rationale       string `json:"rationale"`
		}
		if decodeJSON(c, &input, maxMetadataBytes) != nil {
			writeReconciliationError(c, auditSink, action, linkID, tenantID, domain.ErrInvalid)
			return
		}
		result, err := service.RevokeExternalLink(c.Request.Context(), principalFromContext(c), tenantID, key, domain.RevokeExternalLinkRequest{
			LinkID: linkID, ExpectedVersion: input.ExpectedVersion, Rationale: input.Rationale,
		})
		if err != nil {
			writeReconciliationError(c, auditSink, action, linkID, tenantID, err)
			return
		}
		if !recordResourceEvent(c, auditSink, action, "external_link", tenantID, result.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, result)
	})

	router.GET("/v1/reconciliations/:reconciliationID", authenticatedRequest(verifier, auditSink, "reconciliation.read", "reconciliation"), func(c *gin.Context) {
		action, id := "reconciliation.read", c.Param("reconciliationID")
		tenantID, ok := requireReconciliationTenant(c, auditSink, action)
		if !ok {
			return
		}
		result, err := service.Get(c.Request.Context(), principalFromContext(c), tenantID, id)
		if err != nil {
			writeReconciliationError(c, auditSink, action, id, tenantID, err)
			return
		}
		if !recordResourceEvent(c, auditSink, action, "reconciliation", tenantID, result.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, result)
	})

	router.GET("/v1/external-links/:linkID", authenticatedRequest(verifier, auditSink, "external_link.read", "external_link"), func(c *gin.Context) {
		action, id := "external_link.read", c.Param("linkID")
		tenantID, ok := requireReconciliationTenant(c, auditSink, action)
		if !ok {
			return
		}
		result, err := service.GetExternalLink(c.Request.Context(), principalFromContext(c), tenantID, id)
		if err != nil {
			writeReconciliationError(c, auditSink, action, id, tenantID, err)
			return
		}
		if !recordResourceEvent(c, auditSink, action, "external_link", tenantID, result.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, result)
	})
}

func requireReconciliationTenant(c *gin.Context, sink audit.Sink, action string) (string, bool) {
	values := c.Request.Header.Values("X-Tenant-ID")
	if len(values) != 1 || values[0] != strings.TrimSpace(values[0]) || !authorization.ValidTenantID(values[0]) {
		writeReconciliationError(c, sink, action, "", "", domain.ErrInvalid)
		return "", false
	}
	return strings.ToLower(values[0]), true
}

func requireReconciliationIdempotencyKey(c *gin.Context, sink audit.Sink, action, tenantID string) (string, bool) {
	values := c.Request.Header.Values("Idempotency-Key")
	if len(values) != 1 || values[0] != strings.TrimSpace(values[0]) || len(values[0]) < 16 || len(values[0]) > 128 {
		writeReconciliationError(c, sink, action, "", tenantID, domain.ErrInvalid)
		return "", false
	}
	return values[0], true
}

func writeReconciliationError(c *gin.Context, sink audit.Sink, action, resourceID, tenantID string, err error) {
	status, outcome, code, reason := http.StatusInternalServerError, audit.OutcomeError, "internal_error", "internal_error"
	switch {
	case errors.Is(err, authorization.ErrDenied):
		status, outcome, code, reason = http.StatusForbidden, audit.OutcomeDenied, "forbidden", "policy_denied"
	case errors.Is(err, domain.ErrInvalid):
		status, outcome, code, reason = http.StatusBadRequest, audit.OutcomeDenied, "invalid_request", "invalid_request"
	case errors.Is(err, domain.ErrNotFound):
		status, outcome, code, reason = http.StatusNotFound, audit.OutcomeDenied, "not_found", "not_found"
	case errors.Is(err, domain.ErrEvidenceNotFound):
		status, outcome, code, reason = http.StatusUnprocessableEntity, audit.OutcomeDenied, "evidence_unavailable", "evidence_unavailable"
	case errors.Is(err, domain.ErrStale):
		status, outcome, code, reason = http.StatusPreconditionFailed, audit.OutcomeDenied, "stale_version", "stale_version"
	case errors.Is(err, domain.ErrCeilingExceeded), errors.Is(err, domain.ErrCeilingUnavailable):
		status, outcome, code, reason = http.StatusUnprocessableEntity, audit.OutcomeDenied, "allocation_ceiling", "allocation_ceiling"
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrIdempotencyConflict), errors.Is(err, domain.ErrExternalReferenceExists):
		status, outcome, code, reason = http.StatusConflict, audit.OutcomeDenied, "reconciliation_conflict", "reconciliation_conflict"
	}
	resourceType := "reconciliation"
	if strings.HasPrefix(action, "external_link.") {
		resourceType = "external_link"
	}
	if !recordResourceEvent(c, sink, action, resourceType, tenantID, resourceID, outcome, reason) {
		writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
		return
	}
	message := "Reconciliation request failed"
	if status == http.StatusForbidden {
		message = "Access denied"
	} else if status == http.StatusBadRequest {
		message = "Invalid reconciliation request"
	} else if status == http.StatusNotFound {
		message = "Reconciliation not found"
	} else if status == http.StatusPreconditionFailed {
		message = "The resource version is stale"
	} else if status == http.StatusConflict {
		message = "The reconciliation conflicts with current state"
	} else if status == http.StatusUnprocessableEntity {
		message = "The reconciliation violates a business rule"
	}
	writeAPIError(c, status, code, message)
}

var _ ReconciliationService = applicationreconciliation.Service{}
