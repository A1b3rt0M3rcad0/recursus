package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/tenants"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domaintenant "github.com/A1b3rt0M3rcad0/recursus/internal/domain/tenant"
	"github.com/gin-gonic/gin"
)

const (
	requestIDKey = "recursus.request_id"
	principalKey = "recursus.principal"
	auditAction  = "tenant.read"
)

type TokenVerifier interface {
	Verify(context.Context, string) (authorization.Principal, error)
}

type TenantQuery interface {
	Get(context.Context, authorization.Principal, string) (domaintenant.Tenant, error)
}

func NewSecureRouter(database ReadinessChecker, verifier TokenVerifier, tenantQuery TenantQuery, auditSink audit.Sink, sourceServices ...SourceArtifactService) *gin.Engine {
	var sourceService SourceArtifactService
	if len(sourceServices) > 0 {
		sourceService = sourceServices[0]
	}
	return newSecureRouter(database, verifier, tenantQuery, auditSink, sourceService, nil, nil, nil)
}

func NewSecureRouterWithSyncRuns(database ReadinessChecker, verifier TokenVerifier, tenantQuery TenantQuery, auditSink audit.Sink,
	sourceService SourceArtifactService, syncRunReader SyncRunReader, syncRunEnqueuers ...SyncRunEnqueuer) *gin.Engine {
	var syncRunEnqueuer SyncRunEnqueuer
	if len(syncRunEnqueuers) > 0 {
		syncRunEnqueuer = syncRunEnqueuers[0]
	}
	return newSecureRouter(database, verifier, tenantQuery, auditSink, sourceService, syncRunReader, syncRunEnqueuer, nil)
}

func NewSecureRouterWithIdentityAndSyncRuns(database ReadinessChecker, verifier TokenVerifier, tenantQuery TenantQuery, auditSink audit.Sink,
	sourceService SourceArtifactService, syncRunReader SyncRunReader, syncRunEnqueuer SyncRunEnqueuer,
	identityService IdentityResolutionService) *gin.Engine {
	return newSecureRouter(database, verifier, tenantQuery, auditSink, sourceService, syncRunReader, syncRunEnqueuer, identityService)
}

func newSecureRouter(database ReadinessChecker, verifier TokenVerifier, tenantQuery TenantQuery, auditSink audit.Sink,
	sourceService SourceArtifactService, syncRunReader SyncRunReader, syncRunEnqueuer SyncRunEnqueuer,
	identityService IdentityResolutionService, reconciliationServices ...ReconciliationService) *gin.Engine {
	router := newBaseRouter(database)
	router.GET("/v1/tenants/:tenantID", tenantAuthentication(verifier, auditSink), func(c *gin.Context) {
		tenantID := strings.ToLower(c.Param("tenantID"))
		if !authorization.ValidTenantID(tenantID) {
			if !recordTenantEvent(c, auditSink, audit.OutcomeDenied, "invalid_tenant_id", "") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			writeAPIError(c, http.StatusBadRequest, "invalid_request", "Invalid tenant identifier")
			return
		}
		if tenantQuery == nil {
			if !recordTenantEvent(c, auditSink, audit.OutcomeError, "service_unavailable", tenantID) {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			writeAPIError(c, http.StatusServiceUnavailable, "service_unavailable", "Request unavailable")
			return
		}
		principal := principalFromContext(c)
		record, err := tenantQuery.Get(c.Request.Context(), principal, tenantID)
		if errors.Is(err, authorization.ErrDenied) {
			if !recordTenantEvent(c, auditSink, audit.OutcomeDenied, "policy_denied", tenantID) {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			writeAPIError(c, http.StatusForbidden, "forbidden", "Access denied")
			return
		}
		if errors.Is(err, tenants.ErrNotFound) {
			if !recordTenantEvent(c, auditSink, audit.OutcomeDenied, "not_found", tenantID) {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			writeAPIError(c, http.StatusNotFound, "not_found", "Tenant not found")
			return
		}
		if err != nil {
			if !recordTenantEvent(c, auditSink, audit.OutcomeError, "internal_error", tenantID) {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			writeAPIError(c, http.StatusInternalServerError, "internal_error", "Request failed")
			return
		}
		if !recordTenantEvent(c, auditSink, audit.OutcomeAllowed, "success", tenantID) {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, struct {
			ID               string  `json:"id"`
			Name             string  `json:"name"`
			MunicipalityIBGE *string `json:"municipality_ibge"`
		}{ID: record.ID, Name: record.Name, MunicipalityIBGE: record.MunicipalityIBGE})
	})
	if sourceService != nil {
		registerSourceRoutes(router, verifier, sourceService, auditSink)
	}
	if syncRunReader != nil {
		registerSyncRunRoutes(router, verifier, syncRunReader, syncRunEnqueuer, auditSink)
	}
	if identityService != nil {
		registerIdentityRoutes(router, verifier, identityService, auditSink)
	}
	if len(reconciliationServices) > 0 && reconciliationServices[0] != nil {
		registerReconciliationRoutes(router, verifier, reconciliationServices[0], auditSink)
	}
	return router
}

func tenantAuthentication(verifier TokenVerifier, auditSink audit.Sink) gin.HandlerFunc {
	return authenticatedRequest(verifier, auditSink, auditAction, "tenant")
}

func authenticatedRequest(verifier TokenVerifier, auditSink audit.Sink, action, resourceType string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if verifier == nil {
			if !recordResourceEvent(c, auditSink, action, resourceType, "", "", audit.OutcomeError, "auth_not_configured") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				c.Abort()
				return
			}
			writeAPIError(c, http.StatusServiceUnavailable, "auth_unavailable", "Authentication is not configured")
			c.Abort()
			return
		}
		values := c.Request.Header.Values("Authorization")
		if len(values) != 1 {
			denyAuthenticationFor(c, auditSink, action, resourceType, "missing_token")
			return
		}
		parts := strings.Fields(values[0])
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
			denyAuthenticationFor(c, auditSink, action, resourceType, "invalid_authorization_header")
			return
		}
		principal, err := verifier.Verify(c.Request.Context(), parts[1])
		if err != nil {
			if errors.Is(err, authorization.ErrIdentityProviderUnavailable) {
				if !recordResourceEvent(c, auditSink, action, resourceType, "", "", audit.OutcomeError, "identity_provider_unavailable") {
					writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
					c.Abort()
					return
				}
				writeAPIError(c, http.StatusServiceUnavailable, "auth_unavailable", "Authentication is temporarily unavailable")
				c.Abort()
				return
			}
			denyAuthenticationFor(c, auditSink, action, resourceType, "invalid_token")
			return
		}
		c.Set(principalKey, principal)
		c.Next()
	}
}

func denyAuthentication(c *gin.Context, sink audit.Sink, reason string) {
	denyAuthenticationFor(c, sink, auditAction, "tenant", reason)
}

func denyAuthenticationFor(c *gin.Context, sink audit.Sink, action, resourceType, reason string) {
	if !recordResourceEvent(c, sink, action, resourceType, "", "", audit.OutcomeDenied, reason) {
		writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
		c.Abort()
		return
	}
	writeAPIError(c, http.StatusUnauthorized, "unauthorized", "Authentication required")
	c.Abort()
}

func recordTenantEvent(c *gin.Context, sink audit.Sink, outcome audit.Outcome, reason, tenantID string) bool {
	return recordResourceEvent(c, sink, auditAction, "tenant", tenantID, tenantID, outcome, reason)
}

func recordResourceEvent(c *gin.Context, sink audit.Sink, action, resourceType, tenantID, resourceID string, outcome audit.Outcome, reason string) bool {
	return recordAudit(c, sink, resourceAuditEvent(c, action, resourceType, tenantID, resourceID, outcome, reason))
}

func resourceAuditEvent(c *gin.Context, action, resourceType, tenantID, resourceID string, outcome audit.Outcome, reason string) audit.Event {
	principal := principalFromContext(c)
	if !authorization.ValidTenantID(tenantID) {
		tenantID = ""
	}
	if !authorization.ValidTenantID(resourceID) {
		resourceID = ""
	}
	return audit.Event{
		RequestID: requestID(c), Transport: "rest", ActorSubject: principal.Subject,
		ActorType: string(principal.ActorType), TenantID: tenantID, Action: action,
		ResourceType: resourceType, ResourceID: resourceID, Outcome: outcome, ReasonCode: reason,
	}
}

func recordAudit(c *gin.Context, sink audit.Sink, event audit.Event) bool {
	if sink == nil {
		return false
	}
	event.RequestID = requestID(c)
	return sink.Record(c.Request.Context(), event) == nil
}

func principalFromContext(c *gin.Context) authorization.Principal {
	value, exists := c.Get(principalKey)
	if !exists {
		return authorization.Principal{}
	}
	principal, ok := value.(authorization.Principal)
	if !ok {
		return authorization.Principal{}
	}
	return principal
}

func requestID(c *gin.Context) string {
	value, exists := c.Get(requestIDKey)
	if !exists {
		return ""
	}
	requestID, ok := value.(string)
	if !ok {
		return ""
	}
	return requestID
}

func requestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		var value [16]byte
		if _, err := rand.Read(value[:]); err != nil {
			writeAPIError(c, http.StatusServiceUnavailable, "request_unavailable", "Request unavailable")
			c.Abort()
			return
		}
		id := hex.EncodeToString(value[:])
		c.Set(requestIDKey, id)
		c.Header("X-Request-ID", id)
		c.Next()
	}
}

func writeAPIError(c *gin.Context, status int, code, message string) {
	c.JSON(status, struct {
		Code      string         `json:"code"`
		Message   string         `json:"message"`
		RequestID string         `json:"request_id"`
		Details   map[string]any `json:"details"`
	}{Code: code, Message: message, RequestID: requestID(c), Details: map[string]any{}})
}
