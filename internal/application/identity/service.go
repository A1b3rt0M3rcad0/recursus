package identity

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	domain "github.com/A1b3rt0M3rcad0/recursus/internal/domain/identity"
)

var requestIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

type Repository interface {
	IdentityRecord(context.Context, string, string) (domain.IdentityRecord, error)
	SaveCandidate(context.Context, domain.Candidate) (domain.Candidate, error)
	SaveCandidateDecision(context.Context, domain.CandidateDecision) error
	SaveAlias(context.Context, domain.Alias, string) (domain.Alias, error)
	SaveAssertion(context.Context, domain.FieldAssertion) (domain.FieldAssertion, error)
	SavePrecedenceRule(context.Context, domain.PrecedenceRule, string) error
	AssertionsForGroup(context.Context, string, string, string) ([]domain.FieldAssertion, error)
	PrecedenceRules(context.Context, string, string, int64) ([]domain.PrecedenceRule, error)
	SelectionForRequest(context.Context, string) (domain.AssertionSelection, []domain.AssertionConflict, string, bool, error)
	SaveSelection(context.Context, domain.AssertionSelection, string, string) (domain.AssertionSelection, []domain.AssertionConflict, error)
	MergeIdentity(context.Context, domain.MergeRequest) (domain.Group, error)
	SplitIdentity(context.Context, domain.SplitRequest) (domain.Group, error)
}

type Service struct{ repository Repository }

func NewService(repository Repository) Service { return Service{repository: repository} }

func (service Service) Compare(ctx context.Context, entityType, leftID, rightID, actor string) (domain.MatchResult, *domain.Candidate, error) {
	if service.repository == nil || actor == "" {
		return domain.MatchResult{}, nil, domain.ErrInvalidIdentityRecord
	}
	left, err := service.repository.IdentityRecord(ctx, entityType, leftID)
	if err != nil {
		return domain.MatchResult{}, nil, err
	}
	right, err := service.repository.IdentityRecord(ctx, entityType, rightID)
	if err != nil {
		return domain.MatchResult{}, nil, err
	}
	match, err := domain.CompareRecords(left, right)
	if err != nil {
		return domain.MatchResult{}, nil, err
	}
	if match.Kind != domain.MatchCandidate {
		return match, nil, nil
	}
	leftID, rightID = canonicalPair(left.ID, right.ID)
	candidate := domain.Candidate{
		EntityType: entityType, LeftEntityID: leftID, RightEntityID: rightID,
		ReasonCode: match.ReasonCode, Signals: match.Signals, CreatedBy: actor,
	}
	if err := candidate.Validate(); err != nil {
		return domain.MatchResult{}, nil, err
	}
	saved, err := service.repository.SaveCandidate(ctx, candidate)
	if err != nil {
		return domain.MatchResult{}, nil, err
	}
	return match, &saved, nil
}

func (service Service) AddAlias(ctx context.Context, alias domain.Alias, requestID string) (domain.Alias, error) {
	if service.repository == nil || alias.Validate() != nil || !validRequestID(requestID) {
		return domain.Alias{}, domain.ErrInvalidIdentityRecord
	}
	return service.repository.SaveAlias(ctx, alias, requestID)
}

func (service Service) RejectCandidate(ctx context.Context, decision domain.CandidateDecision) error {
	if service.repository == nil {
		return domain.ErrInvalidIdentityRecord
	}
	decision.Decision = "rejected"
	if decision.Validate() != nil {
		return domain.ErrInvalidIdentityRecord
	}
	return service.repository.SaveCandidateDecision(ctx, decision)
}

func (service Service) AddAssertion(ctx context.Context, assertion domain.FieldAssertion) (domain.FieldAssertion, error) {
	if service.repository == nil {
		return domain.FieldAssertion{}, domain.ErrInvalidAssertion
	}
	if assertion.ID == "" {
		id, err := newUUID()
		if err != nil {
			return domain.FieldAssertion{}, err
		}
		assertion.ID = id
	}
	if assertion.Validate() != nil {
		return domain.FieldAssertion{}, domain.ErrInvalidAssertion
	}
	return service.repository.SaveAssertion(ctx, assertion)
}

func (service Service) AddPrecedenceRule(ctx context.Context, rule domain.PrecedenceRule, actor string) error {
	if service.repository == nil || rule.Validate() != nil || actor == "" {
		return domain.ErrInvalidPrecedenceRule
	}
	return service.repository.SavePrecedenceRule(ctx, rule, actor)
}

func (service Service) SelectAssertion(ctx context.Context, entityType, entityID, field string, policyVersion int64,
	asOf time.Time, explicitAssertionID, reason, actor, requestID string) (domain.AssertionSelection, []domain.AssertionConflict, error) {
	if service.repository == nil || actor == "" || !validRequestID(requestID) {
		return domain.AssertionSelection{}, nil, domain.ErrInvalidAssertion
	}
	stored, storedConflicts, storedActor, found, err := service.repository.SelectionForRequest(ctx, requestID)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	if found {
		manual := explicitAssertionID != ""
		if storedActor != actor || stored.EntityType != entityType || !strings.EqualFold(stored.EntityID, entityID) ||
			stored.Field != field || stored.PolicyVersion != policyVersion || !stored.AsOf.Equal(asOf) ||
			stored.ManualOverride != manual || (manual && (!strings.EqualFold(stored.Assertion.ID, explicitAssertionID) ||
			stored.Reason != strings.TrimSpace(reason))) {
			return domain.AssertionSelection{}, nil, domain.ErrIdentityConflict
		}
		return stored, storedConflicts, nil
	}
	assertions, err := service.repository.AssertionsForGroup(ctx, entityType, entityID, field)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	rules, err := service.repository.PrecedenceRules(ctx, entityType, field, policyVersion)
	if err != nil {
		return domain.AssertionSelection{}, nil, err
	}
	selection, conflicts, err := domain.SelectAssertion(assertions, rules, entityType, entityID, field,
		policyVersion, asOf, explicitAssertionID, reason)
	if err != nil {
		return domain.AssertionSelection{}, conflicts, err
	}
	saved, conflicts, err := service.repository.SaveSelection(ctx, selection, actor, requestID)
	if err != nil {
		return domain.AssertionSelection{}, conflicts, err
	}
	return saved, conflicts, nil
}

func (service Service) Merge(ctx context.Context, request domain.MergeRequest) (domain.Group, error) {
	if service.repository == nil || request.Validate() != nil {
		return domain.Group{}, domain.ErrInvalidIdentityRecord
	}
	left, err := service.repository.IdentityRecord(ctx, request.EntityType, request.KeepEntityID)
	if err != nil {
		return domain.Group{}, err
	}
	right, err := service.repository.IdentityRecord(ctx, request.EntityType, request.MergeEntityID)
	if err != nil {
		return domain.Group{}, err
	}
	match, err := domain.CompareRecords(left, right)
	if err != nil {
		return domain.Group{}, err
	}
	if match.Kind == domain.MatchDistinct {
		return domain.Group{}, domain.ErrIdentityScopeMismatch
	}
	return service.repository.MergeIdentity(ctx, request)
}

func (service Service) Split(ctx context.Context, request domain.SplitRequest) (domain.Group, error) {
	if service.repository == nil || request.Validate() != nil {
		return domain.Group{}, domain.ErrInvalidIdentityRecord
	}
	return service.repository.SplitIdentity(ctx, request)
}

func canonicalPair(left, right string) (string, string) {
	if right < left {
		return right, left
	}
	return left, right
}

func validRequestID(value string) bool { return requestIDPattern.MatchString(value) }

func newUUID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	encoded := make([]byte, 32)
	hex.Encode(encoded, bytes[:])
	return string(encoded[0:8]) + "-" + string(encoded[8:12]) + "-" + string(encoded[12:16]) + "-" + string(encoded[16:20]) + "-" + string(encoded[20:32]), nil
}
