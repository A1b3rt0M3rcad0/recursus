// Package write registers the authenticated command tools exposed over MCP.
// The tools call application services only; they never mutate a remote system.
package write

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	reconciliation "github.com/A1b3rt0M3rcad0/recursus/internal/domain/reconciliation"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	syncjobs "github.com/A1b3rt0M3rcad0/recursus/internal/domain/syncjobs"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	errInvalidRequest = errors.New("invalid request")
	errNotFound       = errors.New("record not found")
	errConflict       = errors.New("request conflicts with current state")
	errStale          = errors.New("record version is stale")
	errUnavailable    = errors.New("operation unavailable")
)

type SyncRunEnqueuer interface {
	EnqueueManualRunAudited(context.Context, syncjobs.EnqueueRequest, audit.Event) (syncjobs.Run, bool, error)
}

// ReconciliationCommands deliberately excludes Decide. Human approval stays
// on the authenticated REST/dashboard surface and cannot be called by an agent.
type ReconciliationCommands interface {
	Create(context.Context, authorization.Principal, string, string, reconciliation.CreateRequest) (reconciliation.CommandResult, error)
	AddEvidence(context.Context, authorization.Principal, string, string, reconciliation.AddEvidenceRequest) (reconciliation.CommandResult, error)
	Propose(context.Context, authorization.Principal, string, string, reconciliation.ProposeRequest) (reconciliation.CommandResult, error)
	CreateExternalLink(context.Context, authorization.Principal, string, string, reconciliation.CreateExternalLinkRequest) (reconciliation.CommandResult, error)
	RecordExternalResult(context.Context, authorization.Principal, string, string, reconciliation.RecordExternalResultRequest) (reconciliation.CommandResult, error)
	RevokeExternalLink(context.Context, authorization.Principal, string, string, reconciliation.RevokeExternalLinkRequest) (reconciliation.CommandResult, error)
}

type PrincipalLookup func(context.Context) (authorization.Principal, error)
type RequestIDLookup func(context.Context) string

type Dependencies struct {
	SyncRuns        SyncRunEnqueuer
	Reconciliations ReconciliationCommands
	Principal       PrincipalLookup
	RequestID       RequestIDLookup
}

type SyncSourceInput struct {
	SourceID       string   `json:"source_id"`
	DatasetID      string   `json:"dataset_id"`
	TenantID       string   `json:"tenant_id,omitempty"`
	PublicDataset  bool     `json:"public_dataset,omitempty"`
	Partitions     []string `json:"partitions,omitempty"`
	IdempotencyKey string   `json:"idempotency_key"`
}

type CreateReconciliationInput struct {
	TenantID             string `json:"tenant_id,omitempty"`
	AllocationID         string `json:"allocation_id"`
	ExternalSystem       string `json:"external_system"`
	ExternalEntityID     string `json:"external_entity_id"`
	ExternalSnapshotHash string `json:"external_snapshot_hash"`
	Rationale            string `json:"rationale"`
	IdempotencyKey       string `json:"idempotency_key"`
}

type AddEvidenceInput struct {
	TenantID                    string         `json:"tenant_id,omitempty"`
	ID                          string         `json:"id"`
	ExpectedVersion             int64          `json:"expected_version"`
	ExpectedCurrentSnapshotHash string         `json:"expected_current_snapshot_hash"`
	IdempotencyKey              string         `json:"idempotency_key"`
	ObservationID               string         `json:"observation_id,omitempty"`
	ExternalLocator             map[string]any `json:"external_locator,omitempty"`
	Rationale                   string         `json:"rationale"`
}

type ProposeReconciliationInput struct {
	TenantID        string   `json:"tenant_id,omitempty"`
	ID              string   `json:"id"`
	ExpectedVersion int64    `json:"expected_version"`
	IdempotencyKey  string   `json:"idempotency_key"`
	Amount          string   `json:"amount,omitempty"`
	Rationale       string   `json:"rationale"`
	EvidenceIDs     []string `json:"evidence_ids"`
}

type CreateExternalLinkInput struct {
	TenantID             string `json:"tenant_id,omitempty"`
	ID                   string `json:"id"`
	ExpectedVersion      int64  `json:"expected_version"`
	IdempotencyKey       string `json:"idempotency_key"`
	Amount               string `json:"amount"`
	ExternalSnapshotHash string `json:"external_snapshot_hash"`
}

type RecordExternalResultInput struct {
	TenantID          string `json:"tenant_id,omitempty"`
	ID                string `json:"id"`
	ExpectedVersion   int64  `json:"expected_version"`
	IdempotencyKey    string `json:"idempotency_key"`
	ExternalResult    string `json:"external_result"`
	BeforeHash        string `json:"before_hash"`
	AfterHash         string `json:"after_hash,omitempty"`
	ReadbackAmount    string `json:"readback_amount,omitempty"`
	NoEffectConfirmed bool   `json:"no_effect_confirmed"`
	Rationale         string `json:"rationale"`
}

type RevokeExternalLinkInput struct {
	TenantID        string `json:"tenant_id,omitempty"`
	ID              string `json:"id"`
	ExpectedVersion int64  `json:"expected_version"`
	IdempotencyKey  string `json:"idempotency_key"`
	Rationale       string `json:"rationale"`
}

var (
	syncSourceSchema            = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"source_id":{"type":"string","pattern":"^[A-Z0-9][A-Z0-9._-]{0,63}$"},"dataset_id":{"type":"string","pattern":"^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$"},"tenant_id":{"type":"string","format":"uuid"},"public_dataset":{"type":"boolean","default":false},"partitions":{"type":"array","items":{"type":"string","minLength":1,"maxLength":512},"minItems":1,"maxItems":1000,"uniqueItems":true},"idempotency_key":{"type":"string","pattern":"^[A-Za-z0-9._:-]{16,128}$"}},"required":["source_id","dataset_id","idempotency_key"]}`)
	createReconciliationSchema  = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"tenant_id":{"type":"string","format":"uuid"},"allocation_id":{"type":"string","format":"uuid"},"external_system":{"type":"string","pattern":"^[a-z][a-z0-9._:-]{0,63}$"},"external_entity_id":{"type":"string","minLength":1,"maxLength":512},"external_snapshot_hash":{"type":"string","pattern":"^[a-f0-9]{64}$"},"rationale":{"type":"string","minLength":1,"maxLength":4000},"idempotency_key":{"type":"string","pattern":"^[A-Za-z0-9._:-]{16,128}$"}},"required":["allocation_id","external_system","external_entity_id","external_snapshot_hash","rationale","idempotency_key"]}`)
	addEvidenceSchema           = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"tenant_id":{"type":"string","format":"uuid"},"id":{"type":"string","format":"uuid"},"expected_version":{"type":"integer","minimum":1},"expected_current_snapshot_hash":{"type":"string","pattern":"^[a-f0-9]{64}$"},"idempotency_key":{"type":"string","pattern":"^[A-Za-z0-9._:-]{16,128}$"},"observation_id":{"type":"string","format":"uuid"},"external_locator":{"type":"object","description":"Reference fields only; rejects credential keys, URL userinfo, signed queries, and malformed URL/path strings."},"rationale":{"type":"string","minLength":1,"maxLength":4000}},"required":["id","expected_version","expected_current_snapshot_hash","idempotency_key","rationale"]}`)
	proposeReconciliationSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"tenant_id":{"type":"string","format":"uuid"},"id":{"type":"string","format":"uuid"},"expected_version":{"type":"integer","minimum":1},"idempotency_key":{"type":"string","pattern":"^[A-Za-z0-9._:-]{16,128}$"},"amount":{"type":"string","pattern":"^\\d+\\.\\d{2}$"},"rationale":{"type":"string","minLength":1,"maxLength":4000},"evidence_ids":{"type":"array","items":{"type":"string","format":"uuid"},"minItems":1,"maxItems":100}},"required":["id","expected_version","idempotency_key","rationale","evidence_ids"]}`)
	createExternalLinkSchema    = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"tenant_id":{"type":"string","format":"uuid"},"id":{"type":"string","format":"uuid"},"expected_version":{"type":"integer","minimum":1},"idempotency_key":{"type":"string","pattern":"^[A-Za-z0-9._:-]{16,128}$"},"amount":{"type":"string","pattern":"^\\d+\\.\\d{2}$"},"external_snapshot_hash":{"type":"string","pattern":"^[a-f0-9]{64}$"}},"required":["id","expected_version","idempotency_key","amount","external_snapshot_hash"]}`)
	recordExternalResultSchema  = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"tenant_id":{"type":"string","format":"uuid"},"id":{"type":"string","format":"uuid"},"expected_version":{"type":"integer","minimum":1},"idempotency_key":{"type":"string","pattern":"^[A-Za-z0-9._:-]{16,128}$"},"external_result":{"type":"string","enum":["applied","failed","reversed"]},"before_hash":{"type":"string","pattern":"^[a-f0-9]{64}$"},"after_hash":{"type":"string","pattern":"^[a-f0-9]{64}$"},"readback_amount":{"type":"string","pattern":"^\\d+\\.\\d{2}$"},"no_effect_confirmed":{"type":"boolean","description":"Deve ser true somente para failed, após confirmar que não houve efeito externo."},"rationale":{"type":"string","minLength":1,"maxLength":4000}},"required":["id","expected_version","idempotency_key","external_result","before_hash","no_effect_confirmed","rationale"]}`)
	revokeExternalLinkSchema    = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"tenant_id":{"type":"string","format":"uuid"},"id":{"type":"string","format":"uuid"},"expected_version":{"type":"integer","minimum":1},"idempotency_key":{"type":"string","pattern":"^[A-Za-z0-9._:-]{16,128}$"},"rationale":{"type":"string","minLength":1,"maxLength":4000}},"required":["id","expected_version","idempotency_key","rationale"]}`)
)

// RegisterTools adds the command tools to the same MCP server as the read
// tools. A nil dependency omits its tools, which keeps read-only deployments
// and tests possible without granting or fabricating command capabilities.
func RegisterTools(server *mcp.Server, dependencies Dependencies) {
	if server == nil {
		return
	}
	writeAnnotations := &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPointer(false), IdempotentHint: false, OpenWorldHint: boolPointer(false)}
	if dependencies.SyncRuns != nil {
		mcp.AddTool[SyncSourceInput, reconciliation.CommandResult](server, &mcp.Tool{
			Name: "sync_source", Description: "Enfileirar uma execução autorizada de adapter verificado.",
			InputSchema: syncSourceSchema, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPointer(false), IdempotentHint: false, OpenWorldHint: boolPointer(true)},
		}, func(ctx context.Context, _ *mcp.CallToolRequest, input SyncSourceInput) (*mcp.CallToolResult, reconciliation.CommandResult, error) {
			result, err := syncSource(ctx, dependencies, input)
			return nil, result, err
		})
	}
	if dependencies.Reconciliations == nil {
		return
	}

	mcp.AddTool[CreateReconciliationInput, reconciliation.CommandResult](server, &mcp.Tool{
		Name: "create_reconciliation", Description: "Abrir uma proposta de conciliação sem aprová-la.",
		InputSchema: createReconciliationSchema, Annotations: writeAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input CreateReconciliationInput) (*mcp.CallToolResult, reconciliation.CommandResult, error) {
		principal, tenantID, err := commandPrincipal(ctx, dependencies, authorization.ScopeReconciliationPropose, input.TenantID)
		if err != nil {
			return nil, reconciliation.CommandResult{}, err
		}
		result, err := dependencies.Reconciliations.Create(ctx, principal, tenantID, input.IdempotencyKey, reconciliation.CreateRequest{
			AllocationID: input.AllocationID, ExternalSystem: input.ExternalSystem, ExternalEntityID: input.ExternalEntityID,
			ExternalSnapshotHash: input.ExternalSnapshotHash, Rationale: input.Rationale,
		})
		return nil, withRequestID(ctx, result, dependencies), mapReconciliationError(err)
	})

	mcp.AddTool[AddEvidenceInput, reconciliation.CommandResult](server, &mcp.Tool{
		Name: "add_reconciliation_evidence", Description: "Adicionar evidência à conciliação no snapshot indicado.",
		InputSchema: addEvidenceSchema, Annotations: writeAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input AddEvidenceInput) (*mcp.CallToolResult, reconciliation.CommandResult, error) {
		principal, tenantID, err := commandPrincipal(ctx, dependencies, authorization.ScopeReconciliationPropose, input.TenantID)
		if err != nil {
			return nil, reconciliation.CommandResult{}, err
		}
		if !safeExternalLocator(input.ExternalLocator) {
			return nil, reconciliation.CommandResult{}, errInvalidRequest
		}
		locator, err := json.Marshal(input.ExternalLocator)
		if err != nil {
			return nil, reconciliation.CommandResult{}, errInvalidRequest
		}
		if len(input.ExternalLocator) == 0 {
			locator = nil
		}
		result, err := dependencies.Reconciliations.AddEvidence(ctx, principal, tenantID, input.IdempotencyKey, reconciliation.AddEvidenceRequest{
			ReconciliationID: input.ID, ExpectedVersion: input.ExpectedVersion,
			ExpectedCurrentSnapshotHash: input.ExpectedCurrentSnapshotHash,
			ObservationID:               input.ObservationID, ExternalLocator: locator, Rationale: input.Rationale,
		})
		return nil, withRequestID(ctx, result, dependencies), mapReconciliationError(err)
	})

	mcp.AddTool[ProposeReconciliationInput, reconciliation.CommandResult](server, &mcp.Tool{
		Name: "propose_reconciliation", Description: "Registrar proposta sujeita a decisão humana separada.",
		InputSchema: proposeReconciliationSchema, Annotations: writeAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input ProposeReconciliationInput) (*mcp.CallToolResult, reconciliation.CommandResult, error) {
		principal, tenantID, err := commandPrincipal(ctx, dependencies, authorization.ScopeReconciliationPropose, input.TenantID)
		if err != nil {
			return nil, reconciliation.CommandResult{}, err
		}
		result, err := dependencies.Reconciliations.Propose(ctx, principal, tenantID, input.IdempotencyKey, reconciliation.ProposeRequest{
			ReconciliationID: input.ID, ExpectedVersion: input.ExpectedVersion, Amount: input.Amount,
			Rationale: input.Rationale, EvidenceIDs: input.EvidenceIDs,
		})
		return nil, withRequestID(ctx, result, dependencies), mapReconciliationError(err)
	})

	mcp.AddTool[CreateExternalLinkInput, reconciliation.CommandResult](server, &mcp.Tool{
		Name: "create_external_link", Description: "Registrar um vínculo após aprovação humana já observada.",
		InputSchema: createExternalLinkSchema, Annotations: writeAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input CreateExternalLinkInput) (*mcp.CallToolResult, reconciliation.CommandResult, error) {
		principal, tenantID, err := commandPrincipal(ctx, dependencies, authorization.ScopeReconciliationApply, input.TenantID)
		if err != nil {
			return nil, reconciliation.CommandResult{}, err
		}
		result, err := dependencies.Reconciliations.CreateExternalLink(ctx, principal, tenantID, input.IdempotencyKey, reconciliation.CreateExternalLinkRequest{
			ReconciliationID: input.ID, ExpectedVersion: input.ExpectedVersion, Amount: input.Amount,
			ExpectedSnapshotHash: input.ExternalSnapshotHash,
		})
		return nil, withRequestID(ctx, result, dependencies), mapReconciliationError(err)
	})

	mcp.AddTool[RecordExternalResultInput, reconciliation.CommandResult](server, &mcp.Tool{
		Name: "record_external_result", Description: "Registrar resultado e readback já observados; não chama o sistema externo.",
		InputSchema: recordExternalResultSchema, Annotations: writeAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input RecordExternalResultInput) (*mcp.CallToolResult, reconciliation.CommandResult, error) {
		principal, tenantID, err := commandPrincipal(ctx, dependencies, authorization.ScopeReconciliationApply, input.TenantID)
		if err != nil {
			return nil, reconciliation.CommandResult{}, err
		}
		result, err := dependencies.Reconciliations.RecordExternalResult(ctx, principal, tenantID, input.IdempotencyKey, reconciliation.RecordExternalResultRequest{
			LinkID: input.ID, ExpectedVersion: input.ExpectedVersion, Outcome: input.ExternalResult,
			ExpectedCurrentSnapshotHash: input.BeforeHash, SnapshotHash: input.AfterHash,
			ReadbackAmount: input.ReadbackAmount, NoEffectConfirmed: input.NoEffectConfirmed, Rationale: input.Rationale,
		})
		return nil, withRequestID(ctx, result, dependencies), mapReconciliationError(err)
	})

	mcp.AddTool[RevokeExternalLinkInput, reconciliation.CommandResult](server, &mcp.Tool{
		Name: "revoke_external_link", Description: "Revogar um vínculo somente quando as regras de estado permitirem.",
		InputSchema: revokeExternalLinkSchema, Annotations: writeAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input RevokeExternalLinkInput) (*mcp.CallToolResult, reconciliation.CommandResult, error) {
		principal, tenantID, err := commandPrincipal(ctx, dependencies, authorization.ScopeReconciliationApply, input.TenantID)
		if err != nil {
			return nil, reconciliation.CommandResult{}, err
		}
		result, err := dependencies.Reconciliations.RevokeExternalLink(ctx, principal, tenantID, input.IdempotencyKey, reconciliation.RevokeExternalLinkRequest{
			LinkID: input.ID, ExpectedVersion: input.ExpectedVersion, Rationale: input.Rationale,
		})
		return nil, withRequestID(ctx, result, dependencies), mapReconciliationError(err)
	})
}

func syncSource(ctx context.Context, dependencies Dependencies, input SyncSourceInput) (reconciliation.CommandResult, error) {
	if dependencies.SyncRuns == nil || dependencies.Principal == nil {
		return reconciliation.CommandResult{}, errUnavailable
	}
	principal, err := dependencies.Principal(ctx)
	if err != nil {
		return reconciliation.CommandResult{}, authorization.ErrDenied
	}
	tenantID, err := syncTenant(principal, input)
	if err != nil {
		return reconciliation.CommandResult{}, err
	}
	partitions := input.Partitions
	if len(partitions) == 0 {
		partitions = []string{"all"}
	}
	request := syncjobs.EnqueueRequest{
		SourceID: input.SourceID, DatasetID: input.DatasetID, TenantID: tenantID,
		RunKey: input.IdempotencyKey, Partitions: partitions, MaxAttempts: syncjobs.MaxSyncAttempts,
	}
	if err := request.Validate(); err != nil {
		return reconciliation.CommandResult{}, errInvalidRequest
	}
	requestID := requestID(ctx, dependencies)
	event := audit.Event{
		RequestID: requestID, Transport: "mcp", ActorSubject: principal.Subject,
		ActorType: string(principal.ActorType), TenantID: tenantID, Action: "sync.run.enqueue",
		ResourceType: "sync-run", Outcome: audit.OutcomeAllowed, ReasonCode: "requested",
	}
	run, _, err := dependencies.SyncRuns.EnqueueManualRunAudited(ctx, request, event)
	if err != nil {
		return reconciliation.CommandResult{}, mapSyncError(err)
	}
	return reconciliation.CommandResult{ID: run.ID, Version: 1, State: string(run.Status), RequestID: requestID}, nil
}

func syncTenant(principal authorization.Principal, input SyncSourceInput) (string, error) {
	if input.PublicDataset {
		if input.TenantID != "" || principal.ActorType != authorization.ActorUser ||
			!principal.HasRole(authorization.RolePlatformAdmin) || !principal.HasScope(authorization.ScopeSourceSync) {
			return "", authorization.ErrDenied
		}
		return "", nil
	}
	tenantID := strings.ToLower(strings.TrimSpace(input.TenantID))
	if tenantID == "" {
		if len(principal.TenantIDs) == 1 {
			tenantID = strings.ToLower(principal.TenantIDs[0])
		} else {
			return "", authorization.ErrDenied
		}
	}
	if !tenantInClaims(principal, tenantID) ||
		(authorization.Policy{}).Authorize(principal, authorization.Permission{Scope: authorization.ScopeSourceSync, TenantID: tenantID}) != nil {
		return "", authorization.ErrDenied
	}
	return tenantID, nil
}

func commandPrincipal(ctx context.Context, dependencies Dependencies, scope, requestedTenant string) (authorization.Principal, string, error) {
	if dependencies.Principal == nil {
		return authorization.Principal{}, "", authorization.ErrDenied
	}
	principal, err := dependencies.Principal(ctx)
	if err != nil {
		return authorization.Principal{}, "", authorization.ErrDenied
	}
	tenantID := strings.ToLower(strings.TrimSpace(requestedTenant))
	if tenantID == "" {
		if len(principal.TenantIDs) != 1 {
			return authorization.Principal{}, "", authorization.ErrDenied
		}
		tenantID = strings.ToLower(principal.TenantIDs[0])
	}
	if !tenantInClaims(principal, tenantID) ||
		(authorization.Policy{}).Authorize(principal, authorization.Permission{Scope: scope, TenantID: tenantID}) != nil {
		return authorization.Principal{}, "", authorization.ErrDenied
	}
	return principal, tenantID, nil
}

func tenantInClaims(principal authorization.Principal, tenantID string) bool {
	for _, claim := range principal.TenantIDs {
		if strings.EqualFold(strings.TrimSpace(claim), tenantID) {
			return true
		}
	}
	return false
}

func withRequestID(ctx context.Context, result reconciliation.CommandResult, dependencies Dependencies) reconciliation.CommandResult {
	if result.RequestID == "" {
		result.RequestID = requestID(ctx, dependencies)
	}
	return result
}

func requestID(ctx context.Context, dependencies Dependencies) string {
	if dependencies.RequestID == nil {
		return ""
	}
	return dependencies.RequestID(ctx)
}

func safeExternalLocator(locator map[string]any) bool {
	return safeLocatorValue(locator)
}

func safeLocatorValue(value any) bool {
	switch current := value.(type) {
	case map[string]any:
		for key, nested := range current {
			if sensitiveLocatorField(key) || !safeLocatorValue(nested) {
				return false
			}
		}
	case []any:
		for _, nested := range current {
			if !safeLocatorValue(nested) {
				return false
			}
		}
	case string:
		if strings.IndexFunc(current, unicode.IsControl) >= 0 {
			return false
		}
		if strings.Contains(strings.ToLower(current), "bearer ") {
			return false
		}
		parsed, err := url.Parse(current)
		if err != nil {
			if strings.ContainsAny(current, ":/?#%") {
				return false
			}
		} else {
			if parsed.User != nil {
				return false
			}
			query, err := url.ParseQuery(parsed.RawQuery)
			if err != nil {
				return false
			}
			for key := range query {
				if sensitiveLocatorField(key) {
					return false
				}
			}
		}
	case nil, bool, float64, json.Number:
		return true
	default:
		return false
	}
	return true
}

func sensitiveLocatorField(value string) bool {
	normalized := strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, strings.TrimSpace(value))
	return normalized == "" || domainsources.HasSensitiveCredentialKey(normalized)
}

func mapReconciliationError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, authorization.ErrDenied):
		return authorization.ErrDenied
	case errors.Is(err, reconciliation.ErrInvalid):
		return errInvalidRequest
	case errors.Is(err, reconciliation.ErrStale):
		return errStale
	case errors.Is(err, reconciliation.ErrConflict), errors.Is(err, reconciliation.ErrCeilingExceeded), errors.Is(err, reconciliation.ErrCeilingUnavailable),
		errors.Is(err, reconciliation.ErrIdempotencyConflict), errors.Is(err, reconciliation.ErrExternalReferenceExists):
		return errConflict
	case errors.Is(err, reconciliation.ErrNotFound), errors.Is(err, reconciliation.ErrEvidenceNotFound):
		return errNotFound
	default:
		return errUnavailable
	}
}

func mapSyncError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, authorization.ErrDenied):
		return authorization.ErrDenied
	case errors.Is(err, syncjobs.ErrInvalid):
		return errInvalidRequest
	case errors.Is(err, syncjobs.ErrNotFound):
		return errNotFound
	case errors.Is(err, syncjobs.ErrIdempotencyConflict):
		return errConflict
	case errors.Is(err, syncjobs.ErrQueueFull):
		return errUnavailable
	default:
		return errUnavailable
	}
}

func boolPointer(value bool) *bool { return &value }
