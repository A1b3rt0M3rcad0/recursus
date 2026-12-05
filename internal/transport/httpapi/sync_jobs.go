package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsync "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
	"github.com/gin-gonic/gin"
)

var syncRunIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type SyncRunReader interface {
	GetRun(context.Context, string, string) (domainsync.Run, error)
}

type SyncRunEnqueuer interface {
	EnqueueManualRunAudited(context.Context, domainsync.EnqueueRequest, audit.Event) (domainsync.Run, bool, error)
}

type enqueueSyncRunRequest struct {
	SourceID    string          `json:"source_id"`
	DatasetID   string          `json:"dataset_id"`
	Partitions  []string        `json:"partitions,omitempty"`
	Priority    int             `json:"priority,omitempty"`
	MaxAttempts int             `json:"max_attempts,omitempty"`
	Coverage    json.RawMessage `json:"coverage,omitempty"`
}

func registerSyncRunRoutes(router *gin.Engine, verifier TokenVerifier, reader SyncRunReader, enqueuer SyncRunEnqueuer, auditSink audit.Sink) {
	if enqueuer != nil {
		router.POST("/v1/source-syncs", authenticatedRequest(verifier, auditSink, "sync.run.enqueue", "sync-run"), func(c *gin.Context) {
			principal := principalFromContext(c)
			tenantID := strings.ToLower(requestTenantID(c))
			if tenantID != "" && !authorization.ValidTenantID(tenantID) {
				writeSyncRunAuditError(c, auditSink, "sync.run.enqueue", tenantID, "", audit.OutcomeDenied, "invalid_tenant_id", http.StatusBadRequest, "invalid_request")
				return
			}
			if !canEnqueueSyncRun(principal, tenantID) {
				writeSyncRunAuditError(c, auditSink, "sync.run.enqueue", tenantID, "", audit.OutcomeDenied, "policy_denied", http.StatusForbidden, "forbidden")
				return
			}
			keys := c.Request.Header.Values("Idempotency-Key")
			if len(keys) != 1 || len(keys[0]) < 16 || len(keys[0]) > 128 || strings.TrimSpace(keys[0]) != keys[0] {
				writeSyncRunAuditError(c, auditSink, "sync.run.enqueue", tenantID, "", audit.OutcomeDenied, "invalid_idempotency_key", http.StatusBadRequest, "invalid_request")
				return
			}
			var body enqueueSyncRunRequest
			if err := decodeJSON(c, &body, maxMetadataBytes); err != nil {
				writeSyncRunAuditError(c, auditSink, "sync.run.enqueue", tenantID, "", audit.OutcomeDenied, "invalid_request", http.StatusBadRequest, "invalid_request")
				return
			}
			if len(body.Partitions) == 0 {
				body.Partitions = []string{"all"}
			}
			request := domainsync.EnqueueRequest{
				SourceID: body.SourceID, DatasetID: body.DatasetID, TenantID: tenantID,
				RunKey: keys[0], Partitions: body.Partitions, Priority: body.Priority,
				MaxAttempts: body.MaxAttempts, Coverage: body.Coverage,
			}
			if request.MaxAttempts == 0 {
				request.MaxAttempts = domainsync.MaxSyncAttempts
			}
			if err := request.Validate(); err != nil {
				writeSyncRunAuditError(c, auditSink, "sync.run.enqueue", tenantID, "", audit.OutcomeDenied, "invalid_request", http.StatusBadRequest, "invalid_request")
				return
			}
			event := resourceAuditEvent(c, "sync.run.enqueue", "sync-run", tenantID, "", audit.OutcomeAllowed, "success")
			run, _, err := enqueuer.EnqueueManualRunAudited(c.Request.Context(), request, event)
			if err != nil {
				writeSyncRunError(c, auditSink, "sync.run.enqueue", tenantID, "", err)
				return
			}
			c.JSON(http.StatusAccepted, struct {
				ID        string `json:"id"`
				Version   int    `json:"version"`
				State     string `json:"state"`
				RequestID string `json:"request_id"`
			}{ID: run.ID, Version: 1, State: string(run.Status), RequestID: requestID(c)})
		})
	}
	router.GET("/v1/sync/runs/:runID", authenticatedRequest(verifier, auditSink, "sync.run.read", "sync-run"), func(c *gin.Context) {
		principal := principalFromContext(c)
		if !canReadAnySyncRun(principal) {
			writeSyncRunAuditError(c, auditSink, "sync.run.read", "", "", audit.OutcomeDenied, "policy_denied", http.StatusForbidden, "forbidden")
			return
		}
		tenantID := strings.ToLower(c.Query("tenant_id"))
		if tenantID != "" && !authorization.ValidTenantID(tenantID) {
			writeSyncRunAuditError(c, auditSink, "sync.run.read", tenantID, "", audit.OutcomeDenied, "invalid_tenant_id", http.StatusBadRequest, "invalid_request")
			return
		}
		if !canReadSyncRun(principal, tenantID) {
			writeSyncRunAuditError(c, auditSink, "sync.run.read", tenantID, "", audit.OutcomeDenied, "policy_denied", http.StatusForbidden, "forbidden")
			return
		}
		runID := strings.ToLower(c.Param("runID"))
		if !syncRunIDPattern.MatchString(runID) {
			writeSyncRunAuditError(c, auditSink, "sync.run.read", tenantID, "", audit.OutcomeDenied, "invalid_run_id", http.StatusBadRequest, "invalid_request")
			return
		}
		run, err := reader.GetRun(c.Request.Context(), runID, tenantID)
		if errors.Is(err, domainsync.ErrNotFound) {
			writeSyncRunAuditError(c, auditSink, "sync.run.read", tenantID, runID, audit.OutcomeDenied, "not_found", http.StatusNotFound, "not_found")
			return
		}
		if err != nil {
			writeSyncRunAuditError(c, auditSink, "sync.run.read", tenantID, runID, audit.OutcomeError, "internal_error", http.StatusInternalServerError, "internal_error")
			return
		}
		if run.TenantID != tenantID {
			writeSyncRunAuditError(c, auditSink, "sync.run.read", tenantID, runID, audit.OutcomeDenied, "not_found", http.StatusNotFound, "not_found")
			return
		}
		if !recordResourceEvent(c, auditSink, "sync.run.read", "sync-run", tenantID, run.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, run)
	})
}

func canEnqueueSyncRun(principal authorization.Principal, tenantID string) bool {
	if !canReadAnySyncRun(principal) {
		return false
	}
	if tenantID == "" {
		return principal.ActorType == authorization.ActorUser && principal.HasRole(authorization.RolePlatformAdmin)
	}
	return (authorization.Policy{}).Authorize(principal, authorization.Permission{Scope: authorization.ScopeSourceSync, TenantID: tenantID}) == nil
}

func canReadAnySyncRun(principal authorization.Principal) bool {
	if principal.Subject == "" || !principal.HasScope(authorization.ScopeSourceSync) ||
		(principal.ActorType != authorization.ActorUser && principal.ActorType != authorization.ActorServiceAccount) {
		return false
	}
	return principal.HasRole(authorization.RoleSourceOperator) || principal.HasRole(authorization.RolePlatformAdmin)
}

func canReadSyncRun(principal authorization.Principal, tenantID string) bool {
	if !canReadAnySyncRun(principal) {
		return false
	}
	if tenantID == "" {
		return principal.ActorType == authorization.ActorUser && principal.HasRole(authorization.RolePlatformAdmin)
	}
	return (authorization.Policy{}).Authorize(principal, authorization.Permission{Scope: authorization.ScopeSourceSync, TenantID: tenantID}) == nil
}

func writeSyncRunAuditError(c *gin.Context, sink audit.Sink, action, tenantID, runID string, outcome audit.Outcome,
	reason string, status int, code string) {
	if !recordResourceEvent(c, sink, action, "sync-run", tenantID, runID, outcome, reason) {
		writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
		return
	}
	writeAPIError(c, status, code, "Request failed")
}

func writeSyncRunError(c *gin.Context, sink audit.Sink, action, tenantID, runID string, err error) {
	status, outcome, reason, code := http.StatusInternalServerError, audit.OutcomeError, "internal_error", "internal_error"
	switch {
	case errors.Is(err, domainsync.ErrInvalid):
		status, outcome, reason, code = http.StatusBadRequest, audit.OutcomeDenied, "invalid_request", "invalid_request"
	case errors.Is(err, domainsync.ErrNotFound):
		status, outcome, reason, code = http.StatusNotFound, audit.OutcomeDenied, "not_found", "not_found"
	case errors.Is(err, domainsync.ErrIdempotencyConflict):
		status, outcome, reason, code = http.StatusConflict, audit.OutcomeDenied, "idempotency_conflict", "conflict"
	case errors.Is(err, domainsync.ErrQueueFull):
		status, outcome, reason, code = http.StatusTooManyRequests, audit.OutcomeDenied, "queue_full", "queue_full"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		status, outcome, reason, code = http.StatusServiceUnavailable, audit.OutcomeError, "service_unavailable", "service_unavailable"
	}
	writeSyncRunAuditError(c, sink, action, tenantID, runID, outcome, reason, status, code)
}
