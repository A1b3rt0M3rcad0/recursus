package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	applicationidentity "github.com/A1b3rt0M3rcad0/recursus/internal/application/identity"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	identitydomain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/identity"
	"github.com/gin-gonic/gin"
)

type IdentityResolutionService interface {
	Compare(context.Context, string, string, string, string) (identitydomain.MatchResult, *identitydomain.Candidate, error)
	RejectCandidate(context.Context, identitydomain.CandidateDecision) error
	AddAlias(context.Context, identitydomain.Alias, string) (identitydomain.Alias, error)
	AddAssertion(context.Context, identitydomain.FieldAssertion) (identitydomain.FieldAssertion, error)
	AddPrecedenceRule(context.Context, identitydomain.PrecedenceRule, string) error
	SelectAssertion(context.Context, string, string, string, int64, time.Time, string, string, string, string) (identitydomain.AssertionSelection, []identitydomain.AssertionConflict, error)
	Merge(context.Context, identitydomain.MergeRequest) (identitydomain.Group, error)
	Split(context.Context, identitydomain.SplitRequest) (identitydomain.Group, error)
}

func registerIdentityRoutes(router *gin.Engine, verifier TokenVerifier, service IdentityResolutionService, auditSink audit.Sink) {
	router.POST("/v1/identity/candidates/compare", authenticatedRequest(verifier, auditSink, "identity.candidate.propose", "identity_candidate"), func(c *gin.Context) {
		var input struct {
			EntityType    string `json:"entity_type"`
			LeftEntityID  string `json:"left_entity_id"`
			RightEntityID string `json:"right_entity_id"`
		}
		if err := decodeJSON(c, &input, maxMetadataBytes); err != nil {
			writeIdentityError(c, auditSink, "identity.candidate.propose", "identity_candidate", identitydomain.ErrInvalidIdentityRecord)
			return
		}
		if !authorizeIdentityProposal(c, auditSink, "identity.candidate.propose", "identity_candidate") {
			return
		}
		match, candidate, err := service.Compare(c.Request.Context(), input.EntityType, input.LeftEntityID, input.RightEntityID, principalFromContext(c).Subject)
		if err != nil {
			writeIdentityError(c, auditSink, "identity.candidate.propose", "identity_candidate", err)
			return
		}
		resourceID := ""
		if candidate != nil {
			resourceID = candidate.ID
		}
		if !recordResourceEvent(c, auditSink, "identity.candidate.propose", "identity_candidate", "", resourceID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, gin.H{"match": match, "candidate": candidate})
	})

	router.POST("/v1/identity/candidates/:candidateID/reject", authenticatedRequest(verifier, auditSink, "identity.candidate.reject", "identity_candidate"), func(c *gin.Context) {
		var input struct {
			Rationale string `json:"rationale"`
		}
		if err := decodeJSON(c, &input, maxMetadataBytes); err != nil {
			writeIdentityError(c, auditSink, "identity.candidate.reject", "identity_candidate", identitydomain.ErrInvalidIdentityRecord)
			return
		}
		if !authorizeIdentityAdmin(c, auditSink, "identity.candidate.reject", "identity_candidate") {
			return
		}
		idempotencyID, ok := requireIdentityIdempotencyKey(c, auditSink, "identity.candidate.reject", "identity_candidate")
		if !ok {
			return
		}
		decision := identitydomain.CandidateDecision{
			CandidateID: c.Param("candidateID"), Decision: "rejected", Rationale: input.Rationale,
			Actor: principalFromContext(c).Subject, RequestID: idempotencyID,
		}
		if err := service.RejectCandidate(c.Request.Context(), decision); err != nil {
			writeIdentityError(c, auditSink, "identity.candidate.reject", "identity_candidate", err)
			return
		}
		if !recordResourceEvent(c, auditSink, "identity.candidate.reject", "identity_candidate", "", decision.CandidateID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusCreated, decision)
	})

	router.POST("/v1/identity/aliases", authenticatedRequest(verifier, auditSink, "identity.alias.add", "identity_alias"), func(c *gin.Context) {
		var input struct {
			EntityType            string `json:"entity_type"`
			EntityID              string `json:"entity_id"`
			IdentityNamespace     string `json:"identity_namespace"`
			ExternalKey           string `json:"external_key"`
			Jurisdiction          string `json:"jurisdiction,omitempty"`
			BudgetYear            int    `json:"budget_year,omitempty"`
			EvidenceObservationID string `json:"evidence_observation_id"`
			Rationale             string `json:"rationale"`
		}
		if err := decodeJSON(c, &input, maxMetadataBytes); err != nil {
			writeIdentityError(c, auditSink, "identity.alias.add", "identity_alias", identitydomain.ErrInvalidIdentityRecord)
			return
		}
		if !authorizeIdentityAdmin(c, auditSink, "identity.alias.add", "identity_alias") {
			return
		}
		principal := principalFromContext(c)
		alias, err := service.AddAlias(c.Request.Context(), identitydomain.Alias{
			EntityType: input.EntityType, EntityID: input.EntityID, IdentityNamespace: input.IdentityNamespace,
			ExternalKey: input.ExternalKey, Jurisdiction: input.Jurisdiction, BudgetYear: input.BudgetYear,
			EvidenceObservationID: input.EvidenceObservationID, Rationale: input.Rationale, CreatedBy: principal.Subject,
		}, requestID(c))
		if err != nil {
			writeIdentityError(c, auditSink, "identity.alias.add", "identity_alias", err)
			return
		}
		if !recordResourceEvent(c, auditSink, "identity.alias.add", "identity_alias", "", alias.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusCreated, alias)
	})

	router.POST("/v1/identity/assertions", authenticatedRequest(verifier, auditSink, "identity.assertion.add", "assertion"), func(c *gin.Context) {
		var assertion identitydomain.FieldAssertion
		if err := decodeJSON(c, &assertion, maxMetadataBytes); err != nil {
			writeIdentityError(c, auditSink, "identity.assertion.add", "assertion", identitydomain.ErrInvalidAssertion)
			return
		}
		if !authorizeIdentityAssertion(c, auditSink, "identity.assertion.add", "assertion") {
			return
		}
		assertion, err := service.AddAssertion(c.Request.Context(), assertion)
		if err != nil {
			writeIdentityError(c, auditSink, "identity.assertion.add", "assertion", err)
			return
		}
		if !recordResourceEvent(c, auditSink, "identity.assertion.add", "assertion", "", assertion.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusCreated, assertion)
	})

	router.POST("/v1/identity/precedence", authenticatedRequest(verifier, auditSink, "identity.precedence.publish", "identity_precedence_policy"), func(c *gin.Context) {
		var rule identitydomain.PrecedenceRule
		if err := decodeJSON(c, &rule, maxMetadataBytes); err != nil {
			writeIdentityError(c, auditSink, "identity.precedence.publish", "identity_precedence_policy", identitydomain.ErrInvalidPrecedenceRule)
			return
		}
		if !authorizeIdentityAdmin(c, auditSink, "identity.precedence.publish", "identity_precedence_policy") {
			return
		}
		if err := service.AddPrecedenceRule(c.Request.Context(), rule, principalFromContext(c).Subject); err != nil {
			writeIdentityError(c, auditSink, "identity.precedence.publish", "identity_precedence_policy", err)
			return
		}
		if !recordResourceEvent(c, auditSink, "identity.precedence.publish", "identity_precedence_policy", "", "", audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"status": "published", "policy_version": rule.Version})
	})

	router.POST("/v1/identity/selections", authenticatedRequest(verifier, auditSink, "identity.assertion.select", "assertion_selection"), func(c *gin.Context) {
		var input struct {
			EntityType    string    `json:"entity_type"`
			EntityID      string    `json:"entity_id"`
			Field         string    `json:"field"`
			PolicyVersion int64     `json:"policy_version"`
			AsOf          time.Time `json:"as_of"`
			AssertionID   string    `json:"assertion_id,omitempty"`
			Reason        string    `json:"reason,omitempty"`
		}
		if err := decodeJSON(c, &input, maxMetadataBytes); err != nil {
			writeIdentityError(c, auditSink, "identity.assertion.select", "assertion_selection", identitydomain.ErrInvalidAssertion)
			return
		}
		if !authorizeIdentityAdmin(c, auditSink, "identity.assertion.select", "assertion_selection") {
			return
		}
		idempotencyID, ok := requireIdentityIdempotencyKey(c, auditSink, "identity.assertion.select", "assertion_selection")
		if !ok {
			return
		}
		selection, conflicts, err := service.SelectAssertion(c.Request.Context(), input.EntityType, input.EntityID, input.Field,
			input.PolicyVersion, input.AsOf, input.AssertionID, input.Reason, principalFromContext(c).Subject, idempotencyID)
		if err != nil {
			writeIdentityError(c, auditSink, "identity.assertion.select", "assertion_selection", err)
			return
		}
		if !recordResourceEvent(c, auditSink, "identity.assertion.select", "assertion_selection", "", selection.Assertion.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"selection": selection, "conflicts": conflicts})
	})

	router.POST("/v1/identity/merges", authenticatedRequest(verifier, auditSink, "identity.merge", "identity_group"), func(c *gin.Context) {
		var input struct {
			EntityType            string `json:"entity_type"`
			KeepEntityID          string `json:"keep_entity_id"`
			MergeEntityID         string `json:"merge_entity_id"`
			EvidenceObservationID string `json:"evidence_observation_id"`
			Rationale             string `json:"rationale"`
		}
		if err := decodeJSON(c, &input, maxMetadataBytes); err != nil {
			writeIdentityError(c, auditSink, "identity.merge", "identity_group", identitydomain.ErrInvalidIdentityRecord)
			return
		}
		if !authorizeIdentityAdmin(c, auditSink, "identity.merge", "identity_group") {
			return
		}
		idempotencyID, ok := requireIdentityIdempotencyKey(c, auditSink, "identity.merge", "identity_group")
		if !ok {
			return
		}
		principal := principalFromContext(c)
		group, err := service.Merge(c.Request.Context(), identitydomain.MergeRequest{
			EntityType: input.EntityType, KeepEntityID: input.KeepEntityID, MergeEntityID: input.MergeEntityID,
			EvidenceObservationID: input.EvidenceObservationID, Rationale: input.Rationale,
			Actor: principal.Subject, RequestID: idempotencyID,
		})
		if err != nil {
			writeIdentityError(c, auditSink, "identity.merge", "identity_group", err)
			return
		}
		if !recordResourceEvent(c, auditSink, "identity.merge", "identity_group", "", group.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, group)
	})

	router.POST("/v1/identity/splits", authenticatedRequest(verifier, auditSink, "identity.split", "identity_group"), func(c *gin.Context) {
		var input struct {
			EntityType                string `json:"entity_type"`
			EntityID                  string `json:"entity_id"`
			NewRepresentativeEntityID string `json:"new_representative_entity_id,omitempty"`
			EvidenceObservationID     string `json:"evidence_observation_id"`
			Rationale                 string `json:"rationale"`
		}
		if err := decodeJSON(c, &input, maxMetadataBytes); err != nil {
			writeIdentityError(c, auditSink, "identity.split", "identity_group", identitydomain.ErrInvalidIdentityRecord)
			return
		}
		if !authorizeIdentityAdmin(c, auditSink, "identity.split", "identity_group") {
			return
		}
		idempotencyID, ok := requireIdentityIdempotencyKey(c, auditSink, "identity.split", "identity_group")
		if !ok {
			return
		}
		principal := principalFromContext(c)
		group, err := service.Split(c.Request.Context(), identitydomain.SplitRequest{
			EntityType: input.EntityType, EntityID: input.EntityID, NewRepresentativeEntityID: input.NewRepresentativeEntityID,
			EvidenceObservationID: input.EvidenceObservationID, Rationale: input.Rationale,
			Actor: principal.Subject, RequestID: idempotencyID,
		})
		if err != nil {
			writeIdentityError(c, auditSink, "identity.split", "identity_group", err)
			return
		}
		if !recordResourceEvent(c, auditSink, "identity.split", "identity_group", "", group.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, group)
	})
}

func authorizeIdentityAdmin(c *gin.Context, sink audit.Sink, action, resourceType string) bool {
	principal := principalFromContext(c)
	if principal.ActorType == authorization.ActorUser && principal.HasRole(authorization.RolePlatformAdmin) &&
		principal.HasScope(authorization.ScopeReconciliationApprove) && principal.Subject != "" {
		return true
	}
	denyIdentityPolicy(c, sink, action, resourceType)
	return false
}

func authorizeIdentityProposal(c *gin.Context, sink audit.Sink, action, resourceType string) bool {
	principal := principalFromContext(c)
	if principal.ActorType == authorization.ActorUser && principal.HasRole(authorization.RolePlatformAdmin) &&
		principal.HasScope(authorization.ScopeReconciliationPropose) && principal.Subject != "" {
		return true
	}
	if len(principal.TenantIDs) > 0 && (authorization.Policy{}).Authorize(principal,
		authorization.Permission{Scope: authorization.ScopeReconciliationPropose, TenantID: principal.TenantIDs[0]}) == nil {
		return true
	}
	denyIdentityPolicy(c, sink, action, resourceType)
	return false
}

func authorizeIdentityAssertion(c *gin.Context, sink audit.Sink, action, resourceType string) bool {
	principal := principalFromContext(c)
	if principal.ActorType == authorization.ActorUser && principal.HasRole(authorization.RolePlatformAdmin) &&
		principal.HasScope(authorization.ScopeSourceSync) && principal.Subject != "" {
		return true
	}
	denyIdentityPolicy(c, sink, action, resourceType)
	return false
}

func requireIdentityIdempotencyKey(c *gin.Context, sink audit.Sink, action, resourceType string) (string, bool) {
	keys := c.Request.Header.Values("Idempotency-Key")
	if len(keys) != 1 || len(keys[0]) < 16 || len(keys[0]) > 128 || strings.TrimSpace(keys[0]) != keys[0] {
		if !recordResourceEvent(c, sink, action, resourceType, "", "", audit.OutcomeDenied, "invalid_idempotency_key") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return "", false
		}
		writeAPIError(c, http.StatusBadRequest, "invalid_request", "A valid Idempotency-Key is required")
		return "", false
	}
	digest := sha256.Sum256([]byte(keys[0]))
	return hex.EncodeToString(digest[:16]), true
}

func denyIdentityPolicy(c *gin.Context, sink audit.Sink, action, resourceType string) {
	if !recordResourceEvent(c, sink, action, resourceType, "", "", audit.OutcomeDenied, "policy_denied") {
		writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
		return
	}
	writeAPIError(c, http.StatusForbidden, "forbidden", "Access denied")
}

func writeIdentityError(c *gin.Context, sink audit.Sink, action, resourceType string, err error) {
	status, outcome, code, reason := http.StatusInternalServerError, audit.OutcomeError, "internal_error", "internal_error"
	switch {
	case errors.Is(err, identitydomain.ErrInvalidIdentityRecord), errors.Is(err, identitydomain.ErrInvalidAssertion),
		errors.Is(err, identitydomain.ErrInvalidPrecedenceRule), errors.Is(err, identitydomain.ErrSelectionReasonRequired):
		status, outcome, code, reason = http.StatusBadRequest, audit.OutcomeDenied, "invalid_request", "invalid_request"
	case errors.Is(err, identitydomain.ErrIdentityNotFound):
		status, outcome, code, reason = http.StatusNotFound, audit.OutcomeDenied, "not_found", "not_found"
	case errors.Is(err, identitydomain.ErrNoSelection), errors.Is(err, identitydomain.ErrPrecedenceConflict),
		errors.Is(err, identitydomain.ErrIdentityScopeMismatch), errors.Is(err, identitydomain.ErrIdentityAlreadyResolved),
		errors.Is(err, identitydomain.ErrIdentityInsufficientProof), errors.Is(err, identitydomain.ErrIdentityConflict),
		errors.Is(err, identitydomain.ErrIdentitySplitInvalid):
		status, outcome, code, reason = http.StatusConflict, audit.OutcomeDenied, "identity_conflict", "identity_conflict"
	case errors.Is(err, identitydomain.ErrEvidenceUnavailable):
		status, outcome, code, reason = http.StatusUnprocessableEntity, audit.OutcomeDenied, "evidence_unavailable", "evidence_unavailable"
	}
	if !recordResourceEvent(c, sink, action, resourceType, "", "", outcome, reason) {
		writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
		return
	}
	message := "Identity request failed"
	if status == http.StatusBadRequest {
		message = "Invalid identity request"
	} else if status == http.StatusForbidden {
		message = "Access denied"
	}
	writeAPIError(c, status, code, message)
}

var _ IdentityResolutionService = applicationidentity.Service{}
