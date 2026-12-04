package httpapi

import (
	"context"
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
	GetRun(context.Context, string) (domainsync.Run, error)
}

func registerSyncRunRoutes(router *gin.Engine, verifier TokenVerifier, reader SyncRunReader, auditSink audit.Sink) {
	router.GET("/v1/sync/runs/:runID", authenticatedRequest(verifier, auditSink, "sync.run.read", "sync-run"), func(c *gin.Context) {
		principal := principalFromContext(c)
		if !canReadAnySyncRun(principal) {
			writeSyncRunAuditError(c, auditSink, "", "", audit.OutcomeDenied, "policy_denied", http.StatusForbidden, "forbidden")
			return
		}
		runID := strings.ToLower(c.Param("runID"))
		if !syncRunIDPattern.MatchString(runID) {
			writeSyncRunAuditError(c, auditSink, "", "", audit.OutcomeDenied, "invalid_run_id", http.StatusBadRequest, "invalid_request")
			return
		}
		run, err := reader.GetRun(c.Request.Context(), runID)
		if errors.Is(err, domainsync.ErrNotFound) {
			writeSyncRunAuditError(c, auditSink, "", runID, audit.OutcomeDenied, "not_found", http.StatusNotFound, "not_found")
			return
		}
		if err != nil {
			writeSyncRunAuditError(c, auditSink, "", runID, audit.OutcomeError, "internal_error", http.StatusInternalServerError, "internal_error")
			return
		}
		if !canReadSyncRun(principal, run.TenantID) {
			// Conceal whether an out-of-scope tenant run exists.
			writeSyncRunAuditError(c, auditSink, run.TenantID, runID, audit.OutcomeDenied, "policy_denied", http.StatusNotFound, "not_found")
			return
		}
		if !recordResourceEvent(c, auditSink, "sync.run.read", "sync-run", run.TenantID, run.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, run)
	})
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

func writeSyncRunAuditError(c *gin.Context, sink audit.Sink, tenantID, runID string, outcome audit.Outcome,
	reason string, status int, code string) {
	if !recordResourceEvent(c, sink, "sync.run.read", "sync-run", tenantID, runID, outcome, reason) {
		writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
		return
	}
	writeAPIError(c, status, code, "Request failed")
}
