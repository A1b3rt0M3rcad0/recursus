package identity

import "strings"

type Candidate struct {
	ID            string   `json:"id,omitempty"`
	EntityType    string   `json:"entity_type"`
	LeftEntityID  string   `json:"left_entity_id"`
	RightEntityID string   `json:"right_entity_id"`
	ReasonCode    string   `json:"reason_code"`
	Signals       []string `json:"signals"`
	CreatedBy     string   `json:"created_by"`
}

func (candidate Candidate) Validate() error {
	if !identityEntityType(candidate.EntityType) || !resolutionUUIDPattern.MatchString(candidate.LeftEntityID) ||
		!resolutionUUIDPattern.MatchString(candidate.RightEntityID) || candidate.LeftEntityID == candidate.RightEntityID ||
		candidate.LeftEntityID > candidate.RightEntityID ||
		!resolutionFieldPattern.MatchString(candidate.ReasonCode) || len(candidate.Signals) == 0 ||
		!validIdentityText(candidate.CreatedBy, 255) {
		return ErrInvalidIdentityRecord
	}
	for _, signal := range candidate.Signals {
		if !resolutionFieldPattern.MatchString(signal) {
			return ErrInvalidIdentityRecord
		}
	}
	return nil
}

type CandidateDecision struct {
	CandidateID string `json:"candidate_id"`
	Decision    string `json:"decision"`
	Rationale   string `json:"rationale"`
	Actor       string `json:"actor"`
	RequestID   string `json:"request_id"`
}

func (decision CandidateDecision) Validate() error {
	if !resolutionUUIDPattern.MatchString(decision.CandidateID) ||
		(decision.Decision != "accepted" && decision.Decision != "rejected") ||
		!validIdentityText(decision.Rationale, 1024) || !validIdentityText(decision.Actor, 255) ||
		!validRequestID(decision.RequestID) {
		return ErrInvalidIdentityRecord
	}
	return nil
}

type Alias struct {
	ID                    string `json:"id,omitempty"`
	EntityType            string `json:"entity_type"`
	EntityID              string `json:"entity_id"`
	IdentityNamespace     string `json:"identity_namespace"`
	ExternalKey           string `json:"external_key"`
	Jurisdiction          string `json:"jurisdiction,omitempty"`
	BudgetYear            int    `json:"budget_year,omitempty"`
	EvidenceObservationID string `json:"evidence_observation_id"`
	Rationale             string `json:"rationale"`
	CreatedBy             string `json:"created_by"`
}

func (alias Alias) Validate() error {
	if !identityEntityType(alias.EntityType) || !resolutionUUIDPattern.MatchString(alias.EntityID) ||
		!validIdentityText(alias.IdentityNamespace, 128) || !validIdentityText(alias.ExternalKey, 512) ||
		!resolutionUUIDPattern.MatchString(alias.EvidenceObservationID) || !validIdentityText(alias.Rationale, 1024) ||
		!validIdentityText(alias.CreatedBy, 255) ||
		(alias.Jurisdiction != "" && !validIdentityText(alias.Jurisdiction, 128)) ||
		(alias.BudgetYear != 0 && (alias.BudgetYear < 1800 || alias.BudgetYear > 9999)) ||
		(alias.EntityType == "amendment" && ((alias.Jurisdiction == "") != (alias.BudgetYear == 0))) {
		return ErrInvalidIdentityRecord
	}
	return nil
}

type MergeRequest struct {
	EntityType            string `json:"entity_type"`
	KeepEntityID          string `json:"keep_entity_id"`
	MergeEntityID         string `json:"merge_entity_id"`
	EvidenceObservationID string `json:"evidence_observation_id"`
	Rationale             string `json:"rationale"`
	Actor                 string `json:"actor"`
	RequestID             string `json:"request_id"`
}

func (request MergeRequest) Validate() error {
	if !identityEntityType(request.EntityType) || !resolutionUUIDPattern.MatchString(request.KeepEntityID) ||
		!resolutionUUIDPattern.MatchString(request.MergeEntityID) || request.KeepEntityID == request.MergeEntityID ||
		!resolutionUUIDPattern.MatchString(request.EvidenceObservationID) || !validIdentityText(request.Rationale, 1024) ||
		!validIdentityText(request.Actor, 255) || !validRequestID(request.RequestID) {
		return ErrInvalidIdentityRecord
	}
	return nil
}

type SplitRequest struct {
	EntityType                string `json:"entity_type"`
	EntityID                  string `json:"entity_id"`
	NewRepresentativeEntityID string `json:"new_representative_entity_id,omitempty"`
	EvidenceObservationID     string `json:"evidence_observation_id"`
	Rationale                 string `json:"rationale"`
	Actor                     string `json:"actor"`
	RequestID                 string `json:"request_id"`
}

func (request SplitRequest) Validate() error {
	if !identityEntityType(request.EntityType) || !resolutionUUIDPattern.MatchString(request.EntityID) ||
		(request.NewRepresentativeEntityID != "" && !resolutionUUIDPattern.MatchString(request.NewRepresentativeEntityID)) ||
		request.NewRepresentativeEntityID == request.EntityID ||
		!resolutionUUIDPattern.MatchString(request.EvidenceObservationID) || !validIdentityText(request.Rationale, 1024) ||
		!validIdentityText(request.Actor, 255) || !validRequestID(request.RequestID) {
		return ErrInvalidIdentityRecord
	}
	return nil
}

type Group struct {
	ID                     string `json:"identity_group_id"`
	EntityType             string `json:"entity_type"`
	RepresentativeEntityID string `json:"representative_entity_id"`
	Version                int64  `json:"version"`
	MemberCount            int    `json:"member_count"`
}

func validRequestID(value string) bool {
	if len(value) != 32 || strings.Trim(value, "0123456789abcdef") != "" {
		return false
	}
	return true
}
