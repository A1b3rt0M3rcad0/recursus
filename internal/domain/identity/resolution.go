package identity

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

var (
	ErrInvalidIdentityRecord     = errors.New("invalid canonical identity record")
	ErrInvalidAssertion          = errors.New("invalid field assertion")
	ErrInvalidPrecedenceRule     = errors.New("invalid precedence rule")
	ErrNoSelection               = errors.New("no assertion can be selected")
	ErrPrecedenceConflict        = errors.New("precedence policy has conflicting top-ranked assertions")
	ErrSelectionReasonRequired   = errors.New("manual assertion selection requires a reason")
	ErrIdentityNotFound          = errors.New("canonical identity not found")
	ErrIdentityScopeMismatch     = errors.New("canonical identities belong to different jurisdictions or years")
	ErrIdentityAlreadyResolved   = errors.New("canonical identities are already in the same group")
	ErrIdentityInsufficientProof = errors.New("merge requires a proven identifier alias")
	ErrIdentityConflict          = errors.New("identity resolution conflicts with existing evidence")
	ErrIdentitySplitInvalid      = errors.New("identity split is not valid for the current group")
	ErrEvidenceUnavailable       = errors.New("public evidence observation is unavailable")

	resolutionUUIDPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	resolutionSourcePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	resolutionFieldPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,127}$`)
)

type MatchKind string

const (
	MatchExact     MatchKind = "exact"
	MatchCandidate MatchKind = "candidate"
	MatchDistinct  MatchKind = "distinct"
)

// IdentityRecord contains only identifiers and comparison fields. Object text is
// retained as supplied and normalized only for candidate discovery.
type IdentityRecord struct {
	ID                string `json:"id"`
	EntityType        string `json:"entity_type"`
	IdentityNamespace string `json:"identity_namespace,omitempty"`
	ExternalKey       string `json:"external_key,omitempty"`
	Jurisdiction      string `json:"jurisdiction,omitempty"`
	BudgetYear        int    `json:"budget_year,omitempty"`
	CNPJ              string `json:"cnpj,omitempty"`
	ObjectOriginal    string `json:"object_original,omitempty"`
}

type MatchResult struct {
	Kind         MatchKind `json:"kind"`
	ReasonCode   string    `json:"reason_code"`
	Signals      []string  `json:"signals"`
	MergeAllowed bool      `json:"merge_allowed"`
}

func (record IdentityRecord) Validate() error {
	if !resolutionUUIDPattern.MatchString(record.ID) || !identityEntityType(record.EntityType) ||
		(len(record.IdentityNamespace) > 0 && !validIdentityText(record.IdentityNamespace, 128)) ||
		(len(record.ExternalKey) > 0 && !validIdentityText(record.ExternalKey, 512)) ||
		((record.IdentityNamespace == "") != (record.ExternalKey == "")) ||
		(len(record.Jurisdiction) > 0 && !validIdentityText(record.Jurisdiction, 128)) ||
		(record.BudgetYear != 0 && (record.BudgetYear < 1800 || record.BudgetYear > 9999)) ||
		(record.CNPJ != "" && !isDigits(record.CNPJ, 14)) || len(record.ObjectOriginal) > 4096 {
		return ErrInvalidIdentityRecord
	}
	if record.EntityType == "amendment" && (record.BudgetYear != 0 || record.Jurisdiction != "") &&
		((record.BudgetYear == 0) != (record.Jurisdiction == "")) {
		return ErrInvalidIdentityRecord
	}
	return nil
}

func identityEntityType(value string) bool {
	switch value {
	case "public_entity", "author", "amendment", "allocation", "instrument", "financial_event":
		return true
	default:
		return false
	}
}

func CompareRecords(left, right IdentityRecord) (MatchResult, error) {
	if left.Validate() != nil || right.Validate() != nil || left.EntityType != right.EntityType {
		return MatchResult{}, ErrInvalidIdentityRecord
	}
	if left.ID == right.ID {
		return exactMatch("same_record", "same_record_id"), nil
	}
	if left.Jurisdiction != "" && right.Jurisdiction != "" && left.Jurisdiction != right.Jurisdiction {
		return distinctMatch("jurisdiction_mismatch"), nil
	}
	if left.BudgetYear != 0 && right.BudgetYear != 0 && left.BudgetYear != right.BudgetYear {
		return distinctMatch("budget_year_mismatch"), nil
	}

	if left.EntityType == "public_entity" && left.CNPJ != "" && left.CNPJ == right.CNPJ {
		if validCNPJ(left.CNPJ) {
			return exactMatch("same_cnpj", "cnpj"), nil
		}
	}
	if left.IdentityNamespace != "" && left.IdentityNamespace == right.IdentityNamespace && left.ExternalKey == right.ExternalKey {
		if left.EntityType == "amendment" && (!completeAmendmentScope(left) || !completeAmendmentScope(right)) {
			return candidateMatch("incomplete_amendment_scope", "namespace_external_key"), nil
		}
		return exactMatch("same_namespaced_identity", "namespace_external_key"), nil
	}
	if left.ExternalKey != "" && left.ExternalKey == right.ExternalKey && left.IdentityNamespace != right.IdentityNamespace {
		return candidateMatch("same_key_different_namespace", "external_key"), nil
	}
	if objectScore(left.ObjectOriginal, right.ObjectOriginal) >= 80 {
		return MatchResult{Kind: MatchCandidate, ReasonCode: "similar_object_text", Signals: []string{"normalized_object"}, MergeAllowed: false}, nil
	}
	return distinctMatch("insufficient_identity_evidence"), nil
}

func completeAmendmentScope(record IdentityRecord) bool {
	return record.Jurisdiction != "" && record.BudgetYear != 0
}

func validCNPJ(value string) bool {
	if !isDigits(value, 14) {
		return false
	}
	allSame := true
	for index := 1; index < len(value); index++ {
		if value[index] != value[0] {
			allSame = false
			break
		}
	}
	if allSame {
		return false
	}
	digits := make([]int, len(value))
	for index := range value {
		digits[index] = int(value[index] - '0')
	}
	firstWeights := [...]int{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	secondWeights := [...]int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	return cnpjCheckDigit(digits[:12], firstWeights[:]) == digits[12] &&
		cnpjCheckDigit(digits[:13], secondWeights[:]) == digits[13]
}

func cnpjCheckDigit(digits, weights []int) int {
	sum := 0
	for index, digit := range digits {
		sum += digit * weights[index]
	}
	remainder := sum % 11
	if remainder < 2 {
		return 0
	}
	return 11 - remainder
}

func exactMatch(reason, signal string) MatchResult {
	return MatchResult{Kind: MatchExact, ReasonCode: reason, Signals: []string{signal}, MergeAllowed: false}
}

func candidateMatch(reason, signal string) MatchResult {
	return MatchResult{Kind: MatchCandidate, ReasonCode: reason, Signals: []string{signal}, MergeAllowed: false}
}

func distinctMatch(reason string) MatchResult {
	return MatchResult{Kind: MatchDistinct, ReasonCode: reason, Signals: []string{}, MergeAllowed: false}
}

func objectScore(left, right string) int {
	leftTokens := comparisonTokens(left)
	rightTokens := comparisonTokens(right)
	if len(leftTokens) < 2 || len(rightTokens) < 2 {
		return 0
	}
	leftSet := make(map[string]struct{}, len(leftTokens))
	rightSet := make(map[string]struct{}, len(rightTokens))
	for _, token := range leftTokens {
		leftSet[token] = struct{}{}
	}
	for _, token := range rightTokens {
		rightSet[token] = struct{}{}
	}
	intersection := 0
	for token := range leftSet {
		if _, exists := rightSet[token]; exists {
			intersection++
		}
	}
	union := len(leftSet) + len(rightSet) - intersection
	if union == 0 {
		return 0
	}
	return intersection * 100 / union
}

func comparisonTokens(value string) []string {
	var builder strings.Builder
	for _, character := range strings.ToLower(value) {
		folded, ok := foldPortugueseRune(character)
		if !ok {
			continue
		}
		if unicode.IsLetter(folded) || unicode.IsNumber(folded) {
			builder.WriteRune(folded)
		} else {
			builder.WriteByte(' ')
		}
	}
	return strings.Fields(builder.String())
}

func foldPortugueseRune(character rune) (rune, bool) {
	switch character {
	case 'á', 'à', 'â', 'ã', 'ä', 'Á', 'À', 'Â', 'Ã', 'Ä':
		return 'a', true
	case 'é', 'è', 'ê', 'ë', 'É', 'È', 'Ê', 'Ë':
		return 'e', true
	case 'í', 'ì', 'î', 'ï', 'Í', 'Ì', 'Î', 'Ï':
		return 'i', true
	case 'ó', 'ò', 'ô', 'õ', 'ö', 'Ó', 'Ò', 'Ô', 'Õ', 'Ö':
		return 'o', true
	case 'ú', 'ù', 'û', 'ü', 'Ú', 'Ù', 'Û', 'Ü':
		return 'u', true
	case 'ç', 'Ç':
		return 'c', true
	case 'ñ', 'Ñ':
		return 'n', true
	default:
		if unicode.IsControl(character) {
			return 0, false
		}
		return unicode.ToLower(character), true
	}
}

type FieldAssertion struct {
	ID              string          `json:"id"`
	EntityType      string          `json:"entity_type"`
	EntityID        string          `json:"entity_id"`
	Field           string          `json:"field"`
	SourceID        string          `json:"source_id"`
	SourceRecordKey string          `json:"source_record_key"`
	ObservationID   string          `json:"observation_id"`
	SupersedesID    string          `json:"supersedes_id,omitempty"`
	Value           json.RawMessage `json:"value"`
	ObservedAt      time.Time       `json:"observed_at"`
}

func (assertion FieldAssertion) Validate() error {
	if !resolutionUUIDPattern.MatchString(assertion.ID) || !identityEntityType(assertion.EntityType) ||
		!resolutionUUIDPattern.MatchString(assertion.EntityID) || !resolutionFieldPattern.MatchString(assertion.Field) ||
		!resolutionSourcePattern.MatchString(assertion.SourceID) || !validIdentityText(assertion.SourceRecordKey, 512) ||
		!resolutionUUIDPattern.MatchString(assertion.ObservationID) ||
		(assertion.SupersedesID != "" && !resolutionUUIDPattern.MatchString(assertion.SupersedesID)) ||
		!json.Valid(assertion.Value) || assertion.ObservedAt.IsZero() {
		return ErrInvalidAssertion
	}
	return nil
}

type PrecedenceRule struct {
	EntityType     string     `json:"entity_type"`
	Field          string     `json:"field"`
	SourceID       string     `json:"source_id"`
	Priority       int        `json:"priority"`
	Version        int64      `json:"version"`
	EffectiveFrom  time.Time  `json:"effective_from"`
	EffectiveUntil *time.Time `json:"effective_until,omitempty"`
	Rationale      string     `json:"rationale"`
}

func (rule PrecedenceRule) Validate() error {
	if !identityEntityType(rule.EntityType) || !resolutionFieldPattern.MatchString(rule.Field) ||
		!resolutionSourcePattern.MatchString(rule.SourceID) || rule.Priority < 1 || rule.Priority > 1_000_000 ||
		rule.Version < 1 || rule.EffectiveFrom.IsZero() ||
		(rule.EffectiveUntil != nil && !rule.EffectiveUntil.After(rule.EffectiveFrom)) ||
		!validIdentityText(rule.Rationale, 1024) {
		return ErrInvalidPrecedenceRule
	}
	return nil
}

type AssertionConflict struct {
	LeftAssertionID  string `json:"left_assertion_id"`
	RightAssertionID string `json:"right_assertion_id"`
	Field            string `json:"field"`
}

type AssertionSelection struct {
	EntityType     string         `json:"entity_type"`
	EntityID       string         `json:"entity_id"`
	Field          string         `json:"field"`
	AsOf           time.Time      `json:"as_of"`
	Assertion      FieldAssertion `json:"assertion"`
	PolicyVersion  int64          `json:"policy_version"`
	ManualOverride bool           `json:"manual_override"`
	Reason         string         `json:"reason"`
}

func SelectAssertion(assertions []FieldAssertion, rules []PrecedenceRule, entityType, entityID, field string,
	policyVersion int64, asOf time.Time, explicitAssertionID, reason string) (AssertionSelection, []AssertionConflict, error) {
	if !identityEntityType(entityType) || !resolutionUUIDPattern.MatchString(entityID) ||
		!resolutionFieldPattern.MatchString(field) || policyVersion < 1 || asOf.IsZero() {
		return AssertionSelection{}, nil, ErrInvalidAssertion
	}
	for _, assertion := range assertions {
		if err := assertion.Validate(); err != nil || assertion.EntityType != entityType || assertion.Field != field {
			return AssertionSelection{}, nil, ErrInvalidAssertion
		}
	}
	eligible := make([]FieldAssertion, 0, len(assertions))
	for _, assertion := range assertions {
		if !assertion.ObservedAt.After(asOf) {
			eligible = append(eligible, assertion)
		}
	}
	current := currentAssertions(eligible)
	conflicts := findAssertionConflicts(current)
	selectable := make([]FieldAssertion, 0, len(current))
	for _, assertion := range current {
		if !isJSONNull(assertion.Value) {
			selectable = append(selectable, assertion)
		}
	}
	if explicitAssertionID != "" {
		if strings.TrimSpace(reason) == "" {
			return AssertionSelection{}, conflicts, ErrSelectionReasonRequired
		}
		for _, assertion := range selectable {
			if assertion.ID == explicitAssertionID {
				return AssertionSelection{EntityType: entityType, EntityID: entityID, Field: field, AsOf: asOf.UTC(), Assertion: assertion,
					PolicyVersion: policyVersion, ManualOverride: true, Reason: strings.TrimSpace(reason)}, conflicts, nil
			}
		}
		return AssertionSelection{}, conflicts, ErrNoSelection
	}

	for _, rule := range rules {
		if err := rule.Validate(); err != nil {
			return AssertionSelection{}, conflicts, ErrInvalidPrecedenceRule
		}
		if rule.EntityType != entityType || rule.Field != field || rule.Version != policyVersion ||
			asOf.Before(rule.EffectiveFrom) || (rule.EffectiveUntil != nil && !asOf.Before(*rule.EffectiveUntil)) {
			continue
		}
	}
	priorities := make(map[string]int)
	for _, rule := range rules {
		if rule.EntityType == entityType && rule.Field == field && rule.Version == policyVersion &&
			!asOf.Before(rule.EffectiveFrom) && (rule.EffectiveUntil == nil || asOf.Before(*rule.EffectiveUntil)) {
			if prior, exists := priorities[rule.SourceID]; !exists || rule.Priority < prior {
				priorities[rule.SourceID] = rule.Priority
			}
		}
	}
	if len(priorities) == 0 {
		return AssertionSelection{}, conflicts, ErrNoSelection
	}
	bestPriority := 1_000_001
	best := make([]FieldAssertion, 0, len(selectable))
	for _, assertion := range selectable {
		priority, exists := priorities[assertion.SourceID]
		if !exists {
			continue
		}
		if priority < bestPriority {
			bestPriority = priority
			best = best[:0]
		}
		if priority == bestPriority {
			best = append(best, assertion)
		}
	}
	if len(best) == 0 {
		return AssertionSelection{}, conflicts, ErrNoSelection
	}
	canonicalValue, err := canonicalJSON(best[0].Value)
	if err != nil {
		return AssertionSelection{}, conflicts, ErrInvalidAssertion
	}
	for _, assertion := range best[1:] {
		candidate, candidateErr := canonicalJSON(assertion.Value)
		if candidateErr != nil {
			return AssertionSelection{}, conflicts, ErrInvalidAssertion
		}
		if !bytes.Equal(canonicalValue, candidate) {
			return AssertionSelection{}, conflicts, ErrPrecedenceConflict
		}
	}
	sort.Slice(best, func(i, j int) bool {
		if best[i].SourceID != best[j].SourceID {
			return best[i].SourceID < best[j].SourceID
		}
		if best[i].SourceRecordKey != best[j].SourceRecordKey {
			return best[i].SourceRecordKey < best[j].SourceRecordKey
		}
		return best[i].ID < best[j].ID
	})
	return AssertionSelection{EntityType: entityType, EntityID: entityID, Field: field, AsOf: asOf.UTC(), Assertion: best[0],
		PolicyVersion: policyVersion, Reason: "selected by precedence policy"}, conflicts, nil
}

func currentAssertions(assertions []FieldAssertion) []FieldAssertion {
	superseded := make(map[string]struct{}, len(assertions))
	for _, assertion := range assertions {
		if assertion.SupersedesID != "" {
			superseded[assertion.SupersedesID] = struct{}{}
		}
	}
	latest := make(map[string]FieldAssertion, len(assertions))
	for _, assertion := range assertions {
		if _, replaced := superseded[assertion.ID]; replaced {
			continue
		}
		key := assertion.SourceID + "\x00" + assertion.SourceRecordKey
		previous, exists := latest[key]
		if !exists || assertion.ObservedAt.After(previous.ObservedAt) ||
			(assertion.ObservedAt.Equal(previous.ObservedAt) && assertion.ID > previous.ID) {
			latest[key] = assertion
		}
	}
	result := make([]FieldAssertion, 0, len(latest))
	for _, assertion := range latest {
		result = append(result, assertion)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].SourceID != result[j].SourceID {
			return result[i].SourceID < result[j].SourceID
		}
		if result[i].SourceRecordKey != result[j].SourceRecordKey {
			return result[i].SourceRecordKey < result[j].SourceRecordKey
		}
		return result[i].ID < result[j].ID
	})
	return result
}

func findAssertionConflicts(assertions []FieldAssertion) []AssertionConflict {
	conflicts := make([]AssertionConflict, 0)
	for i := 0; i < len(assertions); i++ {
		if isJSONNull(assertions[i].Value) {
			continue
		}
		leftValue, err := canonicalJSON(assertions[i].Value)
		if err != nil {
			continue
		}
		for j := i + 1; j < len(assertions); j++ {
			if isJSONNull(assertions[j].Value) {
				continue
			}
			rightValue, err := canonicalJSON(assertions[j].Value)
			if err != nil || bytes.Equal(leftValue, rightValue) {
				continue
			}
			leftID, rightID := assertions[i].ID, assertions[j].ID
			if rightID < leftID {
				leftID, rightID = rightID, leftID
			}
			conflicts = append(conflicts, AssertionConflict{LeftAssertionID: leftID, RightAssertionID: rightID, Field: assertions[i].Field})
		}
	}
	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].LeftAssertionID != conflicts[j].LeftAssertionID {
			return conflicts[i].LeftAssertionID < conflicts[j].LeftAssertionID
		}
		return conflicts[i].RightAssertionID < conflicts[j].RightAssertionID
	})
	return conflicts
}

func canonicalJSON(value json.RawMessage) ([]byte, error) {
	var decoded any
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return nil, err
	}
	return json.Marshal(decoded)
}

func isJSONNull(value json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(value), []byte("null"))
}

func validIdentityText(value string, maxLength int) bool {
	return len(value) > 0 && len(value) <= maxLength && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\r\n\x00")
}
