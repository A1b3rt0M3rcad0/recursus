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

func NewSecureRouter(database ReadinessChecker, verifier TokenVerifier, tenantQuery TenantQuery, auditSink audit.Sink) *gin.Engine {
	router := newBaseRouter(database)
	router.GET("/v1/tenants/:tenantID", tenantAuthentication(verifier, auditSink), func(c *gin.Context) {
		tenantID := strings.ToLower(c.Param("tenantID"))
		if !authorization.ValidTenantID(tenantID) {
			if !recordAudit(c, auditSink, audit.Event{
				Transport: "rest", Action: auditAction, Outcome: audit.OutcomeDenied, ReasonCode: "invalid_tenant_id",
			}) {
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
	return router
}

func tenantAuthentication(verifier TokenVerifier, auditSink audit.Sink) gin.HandlerFunc {
	return func(c *gin.Context) {
		if verifier == nil {
			if !recordTenantEvent(c, auditSink, audit.OutcomeError, "auth_not_configured", "") {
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
			denyAuthentication(c, auditSink, "missing_token")
			return
		}
		parts := strings.Fields(values[0])
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
			denyAuthentication(c, auditSink, "invalid_authorization_header")
			return
		}
		principal, err := verifier.Verify(c.Request.Context(), parts[1])
		if err != nil {
			if errors.Is(err, authorization.ErrIdentityProviderUnavailable) {
				if !recordTenantEvent(c, auditSink, audit.OutcomeError, "identity_provider_unavailable", "") {
					writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
					c.Abort()
					return
				}
				writeAPIError(c, http.StatusServiceUnavailable, "auth_unavailable", "Authentication is temporarily unavailable")
				c.Abort()
				return
			}
			denyAuthentication(c, auditSink, "invalid_token")
			return
		}
		c.Set(principalKey, principal)
		c.Next()
	}
}

func denyAuthentication(c *gin.Context, sink audit.Sink, reason string) {
	if !recordTenantEvent(c, sink, audit.OutcomeDenied, reason, "") {
		writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
		c.Abort()
		return
	}
	writeAPIError(c, http.StatusUnauthorized, "unauthorized", "Authentication required")
	c.Abort()
}

func recordTenantEvent(c *gin.Context, sink audit.Sink, outcome audit.Outcome, reason, tenantID string) bool {
	principal := principalFromContext(c)
	event := audit.Event{
		RequestID: requestID(c), Transport: "rest", ActorSubject: principal.Subject,
		ActorType: string(principal.ActorType), TenantID: tenantID, Action: auditAction,
		ResourceType: "tenant", ResourceID: tenantID, Outcome: outcome, ReasonCode: reason,
	}
	if tenantID == "" {
		event.ResourceID = ""
	}
	return recordAudit(c, sink, event)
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
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
	}{Code: code, Message: message, RequestID: requestID(c)})
}
