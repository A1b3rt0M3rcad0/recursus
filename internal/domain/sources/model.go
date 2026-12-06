package sources

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

type Visibility string

const (
	VisibilityPublic  Visibility = "public"
	VisibilityPrivate Visibility = "private"
)

type DataSource struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Scope           string          `json:"scope"`
	DiscoveryStatus string          `json:"discovery_status"`
	OfficialURL     string          `json:"official_url"`
	ProposedMethod  string          `json:"proposed_method"`
	License         string          `json:"license,omitempty"`
	AdapterVerified bool            `json:"adapter_verified"`
	Metadata        json.RawMessage `json:"metadata,omitempty"`
	CreatedAt       time.Time       `json:"created_at,omitempty"`
}

type Dataset struct {
	DatasetManifest
	Name      string          `json:"name"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
	CreatedAt time.Time       `json:"created_at,omitempty"`
}

type DatasetManifest struct {
	SourceID       string          `json:"source_id"`
	DatasetID      string          `json:"dataset_id"`
	AdapterVersion string          `json:"adapter_version"`
	SchemaVersion  string          `json:"schema_version"`
	AuthRef        string          `json:"auth_ref"`
	Coverage       json.RawMessage `json:"coverage"`
	PaginationType string          `json:"pagination_type"`
	Cadence        string          `json:"cadence"`
	Keys           []string        `json:"keys"`
	SourceTimezone string          `json:"source_timezone"`
	License        string          `json:"license"`
	Visibility     Visibility      `json:"visibility"`
}

type UploadInput struct {
	ExternalKey      string          `json:"external_key"`
	ObservedAt       time.Time       `json:"observed_at"`
	MappingVersion   string          `json:"mapping_version"`
	EntityType       string          `json:"entity_type"`
	Metadata         json.RawMessage `json:"metadata,omitempty"`
	Coverage         json.RawMessage `json:"coverage,omitempty"`
	Fields           json.RawMessage `json:"fields"`
	Locator          json.RawMessage `json:"locator,omitempty"`
	SourceURL        string          `json:"source_url,omitempty"`
	SourceVersion    string          `json:"source_version,omitempty"`
	ResponseMetadata json.RawMessage `json:"response_metadata,omitempty"`
}

type ReprocessInput struct {
	MappingVersion string            `json:"mapping_version"`
	ColumnMap      map[string]string `json:"column_map"`
}

type StoredBlob struct {
	SHA256     string
	StorageKey string
	SizeBytes  int64
}

type RawArtifact struct {
	ID               string          `json:"id"`
	SourceID         string          `json:"source_id"`
	DatasetID        string          `json:"dataset_id"`
	TenantID         string          `json:"tenant_id,omitempty"`
	Visibility       Visibility      `json:"visibility"`
	MunicipalityIBGE string          `json:"municipality_ibge,omitempty"`
	ExternalKey      string          `json:"external_key"`
	ContentSHA256    string          `json:"content_sha256"`
	StorageKey       string          `json:"-"`
	ContentType      string          `json:"content_type"`
	SizeBytes        int64           `json:"size_bytes"`
	SourceURL        string          `json:"source_url,omitempty"`
	SourceVersion    string          `json:"source_version,omitempty"`
	Metadata         json.RawMessage `json:"metadata,omitempty"`
	Version          int             `json:"version"`
	FetchedAt        time.Time       `json:"fetched_at"`
	CreatedAt        time.Time       `json:"created_at,omitempty"`
}

type Observation struct {
	ID               string          `json:"id"`
	ArtifactID       string          `json:"artifact_id"`
	SourceID         string          `json:"source_id"`
	DatasetID        string          `json:"dataset_id"`
	TenantID         string          `json:"tenant_id,omitempty"`
	Visibility       Visibility      `json:"visibility"`
	MunicipalityIBGE string          `json:"municipality_ibge,omitempty"`
	ExternalKey      string          `json:"external_key"`
	ObservedAt       time.Time       `json:"observed_at"`
	ContentSHA256    string          `json:"content_sha256"`
	SchemaVersion    string          `json:"schema_version"`
	MappingVersion   string          `json:"mapping_version"`
	EntityType       string          `json:"entity_type"`
	Metadata         json.RawMessage `json:"metadata,omitempty"`
	Coverage         json.RawMessage `json:"coverage,omitempty"`
	Fields           json.RawMessage `json:"fields"`
	Locator          json.RawMessage `json:"locator,omitempty"`
	Version          int             `json:"version"`
	CreatedAt        time.Time       `json:"created_at,omitempty"`
}

type IngestResult struct {
	Artifact    RawArtifact `json:"artifact"`
	Observation Observation `json:"observation"`
	Duplicate   bool        `json:"duplicate"`
}

var (
	ErrInvalid              = errors.New("invalid source artifact data")
	ErrNotFound             = errors.New("source artifact not found")
	ErrConflict             = errors.New("source catalog conflict")
	ErrTooLarge             = errors.New("source artifact exceeds configured size limit")
	ErrEmptyArtifact        = errors.New("source artifact is empty")
	ErrCorruptArtifact      = errors.New("source artifact failed checksum verification")
	ErrReprocessUnsupported = errors.New("source artifact format is not supported for reprocessing")

	sourceIDPattern     = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)
	datasetIDPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	sha256Pattern       = regexp.MustCompile(`^[a-f0-9]{64}$`)
	municipalityPattern = regexp.MustCompile(`^[0-9]{7}$`)
	fieldNamePattern    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)
	authRefPattern      = regexp.MustCompile(`^(none|ref:[A-Za-z0-9][A-Za-z0-9._/-]{0,200})$`)
	entityTypes         = map[string]struct{}{
		"amendment": {}, "allocation": {}, "instrument": {}, "transfer": {},
		"financial_event": {}, "accountability": {}, "document": {},
		"administrative_observation": {},
	}
)

func (source DataSource) Validate() error {
	if !sourceIDPattern.MatchString(source.ID) || !validText(source.Name, 200) ||
		!oneOf(source.Scope, "reference", "federal", "state", "municipal", "all_sc") ||
		!validDiscoveryStatus(source.DiscoveryStatus) || !validText(source.ProposedMethod, 80) ||
		!validOptionalText(source.License, 200) || !validMetadataObject(source.Metadata, 64<<10) || !validOfficialURL(source.OfficialURL) {
		return ErrInvalid
	}
	return nil
}

func (dataset Dataset) Validate() error {
	if dataset.Manifest().Validate() != nil || !validText(dataset.Name, 200) ||
		!validMetadataObject(dataset.Metadata, 64<<10) {
		return ErrInvalid
	}
	return nil
}

func (manifest DatasetManifest) Validate() error {
	if !sourceIDPattern.MatchString(manifest.SourceID) || !datasetIDPattern.MatchString(manifest.DatasetID) ||
		!validText(manifest.AdapterVersion, 80) || !validText(manifest.SchemaVersion, 80) ||
		!authRefPattern.MatchString(manifest.AuthRef) || len(manifest.Coverage) == 0 ||
		!validMetadataObject(manifest.Coverage, 64<<10) ||
		!oneOf(manifest.PaginationType, "none", "offset", "page", "cursor", "link", "manual", "unknown") ||
		!oneOf(manifest.Cadence, "manual", "daily", "weekly", "monthly", "on_publication", "unknown") ||
		manifest.Keys == nil || !validText(manifest.SourceTimezone, 64) || !validText(manifest.License, 200) ||
		(manifest.Visibility != VisibilityPublic && manifest.Visibility != VisibilityPrivate) {
		return ErrInvalid
	}
	for _, key := range manifest.Keys {
		if !validText(key, 128) {
			return ErrInvalid
		}
	}
	return nil
}

func (dataset Dataset) Manifest() DatasetManifest {
	return dataset.DatasetManifest
}

func (input UploadInput) Validate(tenantID string) error {
	municipality, municipalityErr := ExtractMunicipalityIBGE(input.Fields)
	if !validText(input.ExternalKey, 512) || input.ObservedAt.IsZero() ||
		!validText(input.MappingVersion, 80) || !validEntityType(input.EntityType) ||
		!validMetadataObject(input.Metadata, 64<<10) || !validMetadataObject(input.Coverage, 64<<10) ||
		!validObject(input.Fields, 1<<20) || !validOptionalObject(input.Locator, 64<<10) ||
		!validOptionalText(input.SourceVersion, 200) || !validOptionalSourceURL(input.SourceURL) ||
		!validResponseMetadataObject(input.ResponseMetadata, 64<<10) || municipalityErr != nil || !validOptionalMunicipality(municipality) {
		return ErrInvalid
	}
	if tenantID == "" {
		return ErrInvalid
	}
	return nil
}

func (input ReprocessInput) Validate() error {
	if !validText(input.MappingVersion, 80) || len(input.ColumnMap) == 0 || len(input.ColumnMap) > 64 {
		return ErrInvalid
	}
	targets := make(map[string]struct{}, len(input.ColumnMap))
	for source, target := range input.ColumnMap {
		if !validText(source, 128) || !fieldNamePattern.MatchString(target) {
			return ErrInvalid
		}
		if _, exists := targets[target]; exists {
			return ErrInvalid
		}
		targets[target] = struct{}{}
	}
	return nil
}

func (artifact RawArtifact) Validate() error {
	if !validUUID(artifact.ID) || !sourceIDPattern.MatchString(artifact.SourceID) ||
		!datasetIDPattern.MatchString(artifact.DatasetID) || !validTenantVisibility(artifact.TenantID, artifact.Visibility) ||
		!validText(artifact.ExternalKey, 512) || !sha256Pattern.MatchString(artifact.ContentSHA256) ||
		artifact.StorageKey != StorageKey(artifact.ContentSHA256) || artifact.SizeBytes < 1 ||
		!validMediaType(artifact.ContentType) || artifact.Version < 1 || artifact.FetchedAt.IsZero() ||
		!validOptionalSourceURL(artifact.SourceURL) || !validOptionalText(artifact.SourceVersion, 200) ||
		!validOptionalMunicipality(artifact.MunicipalityIBGE) || !validResponseMetadataObject(artifact.Metadata, 64<<10) {
		return ErrInvalid
	}
	return nil
}

func (observation Observation) Validate() error {
	if !validUUID(observation.ID) || !validUUID(observation.ArtifactID) ||
		!sourceIDPattern.MatchString(observation.SourceID) || !datasetIDPattern.MatchString(observation.DatasetID) ||
		!validTenantVisibility(observation.TenantID, observation.Visibility) ||
		!validText(observation.ExternalKey, 512) || observation.ObservedAt.IsZero() ||
		!sha256Pattern.MatchString(observation.ContentSHA256) || !validText(observation.SchemaVersion, 80) ||
		!validText(observation.MappingVersion, 80) || !validEntityType(observation.EntityType) ||
		!validMetadataObject(observation.Metadata, 64<<10) || !validMetadataObject(observation.Coverage, 64<<10) ||
		!validObject(observation.Fields, 1<<20) || !validOptionalObject(observation.Locator, 64<<10) ||
		!validOptionalMunicipality(observation.MunicipalityIBGE) || observation.Version < 1 {
		return ErrInvalid
	}
	municipality, err := ExtractMunicipalityIBGE(observation.Fields)
	if err != nil || municipality != observation.MunicipalityIBGE {
		return ErrInvalid
	}
	return nil
}

// ExtractMunicipalityIBGE returns a normalized record's municipality, when present.
// A missing value stays unscoped and is hidden from municipality-restricted principals.
func ExtractMunicipalityIBGE(fields json.RawMessage) (string, error) {
	if len(fields) == 0 {
		return "", nil
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(fields, &object) != nil || object == nil {
		return "", ErrInvalid
	}
	var municipality string
	for _, key := range []string{"municipality_ibge", "municipality_ibge_code"} {
		raw, exists := object[key]
		if !exists {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil || !municipalityPattern.MatchString(value) {
			return "", ErrInvalid
		}
		if municipality != "" && municipality != value {
			return "", ErrInvalid
		}
		municipality = value
	}
	return municipality, nil
}

func StorageKey(sha256 string) string {
	if !sha256Pattern.MatchString(sha256) {
		return ""
	}
	return fmt.Sprintf("sha256/%s/%s/%s", sha256[:2], sha256[2:4], sha256)
}

func validEntityType(value string) bool {
	_, exists := entityTypes[value]
	return exists
}

func validDiscoveryStatus(value string) bool {
	if value == "" {
		return false
	}
	for _, status := range strings.Split(value, "/") {
		if status != "D" && status != "P" && status != "I" {
			return false
		}
	}
	return true
}

func validOfficialURL(value string) bool {
	parsed, err := url.ParseRequestURI(value)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" &&
		parsed.User == nil && parsed.RawQuery == "" && !parsed.ForceQuery && !strings.Contains(value, "#")
}

// SafeEvidenceURL accepts public HTTP(S) evidence URLs but rejects query keys
// commonly used to carry credentials or signed URL material.
func SafeEvidenceURL(value string) bool {
	parsed, err := url.ParseRequestURI(value)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" ||
		parsed.User != nil || parsed.Fragment != "" || strings.Contains(value, "#") || len(value) > 2048 {
		return false
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return false
	}
	for key := range query {
		normalized := strings.ToLower(strings.NewReplacer("-", "", "_", "", ".", "").Replace(key))
		if HasSensitiveCredentialKey(key) || normalized == "auth" || strings.HasSuffix(normalized, "auth") ||
			normalized == "key" || normalized == "sig" || normalized == "code" ||
			strings.Contains(normalized, "signature") || strings.Contains(normalized, "signedheaders") {
			return false
		}
	}
	return true
}

// HasSensitiveCredentialKey detects key names that commonly carry secrets.
func HasSensitiveCredentialKey(value string) bool {
	normalized := strings.ToLower(strings.NewReplacer("-", "", "_", "", ".", "").Replace(strings.TrimSpace(value)))
	if normalized == "auth" || strings.HasSuffix(normalized, "auth") || normalized == "key" || normalized == "chave" ||
		normalized == "sig" || normalized == "code" || normalized == "sid" {
		return true
	}
	for _, marker := range []string{"password", "passwd", "passphrase", "secret", "token", "authorization", "credential", "apikey", "chaveapi", "accesskey", "privatekey", "signingkey", "subscriptionkey", "clientkey", "consumerkey", "appkey", "cookie", "session", "sessid", "bearer", "jwt", "oauth", "authcode", "oauthcode", "authorizationcode", "signature", "signedheaders"} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func validOptionalSourceURL(value string) bool {
	return value == "" || validOfficialURL(value)
}

func validObject(value json.RawMessage, maxBytes int) bool {
	if len(value) == 0 {
		return true
	}
	if len(value) > maxBytes || !json.Valid(value) {
		return false
	}
	var object map[string]json.RawMessage
	return json.Unmarshal(value, &object) == nil && object != nil
}

func validOptionalObject(value json.RawMessage, maxBytes int) bool {
	return len(value) == 0 || validObject(value, maxBytes)
}

func validMetadataObject(value json.RawMessage, maxBytes int) bool {
	if !validObject(value, maxBytes) {
		return false
	}
	if len(value) == 0 {
		return true
	}
	var object map[string]any
	if json.Unmarshal(value, &object) != nil {
		return false
	}
	return safeMetadataValues(object)
}

func validResponseMetadataObject(value json.RawMessage, maxBytes int) bool {
	if !validObject(value, maxBytes) || len(value) == 0 {
		return len(value) == 0 || validObject(value, maxBytes)
	}
	var object map[string]any
	if json.Unmarshal(value, &object) != nil || object == nil {
		return false
	}
	allowed := map[string]struct{}{
		"etag": {}, "lastmodified": {}, "contenttype": {}, "contentlength": {}, "date": {},
		"cachecontrol": {}, "expires": {}, "xrequestid": {}, "xcorrelationid": {}, "statuscode": {},
	}
	for key, entry := range object {
		normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key))
		if _, ok := allowed[normalized]; !ok || !safeMetadataValue(entry) {
			return false
		}
		switch entry.(type) {
		case string, float64, bool:
		default:
			return false
		}
	}
	return true
}

func safeMetadataValues(object map[string]any) bool {
	for key, value := range object {
		if HasSensitiveCredentialKey(key) {
			return false
		}
		if !safeMetadataValue(value) {
			return false
		}
	}
	return true
}

func safeMetadataValue(value any) bool {
	switch nested := value.(type) {
	case map[string]any:
		return safeMetadataValues(nested)
	case []any:
		for _, entry := range nested {
			if !safeMetadataValue(entry) {
				return false
			}
		}
	case string:
		return !sensitiveMetadataValue(nested)
	}
	return true
}

func sensitiveMetadataValue(value string) bool {
	lower := strings.ToLower(value)
	return strings.Contains(lower, "bearer ") || strings.Contains(lower, "basic ") || strings.Contains(lower, "set-cookie") ||
		strings.Contains(lower, "cookie=") || strings.Contains(lower, "password=") ||
		strings.Contains(lower, "token=") || strings.Contains(lower, "api_key=") || strings.Contains(lower, "secret=") ||
		strings.Contains(lower, "session=") || strings.Contains(lower, "sessionid=")
}

func validOptionalMunicipality(value string) bool {
	return value == "" || municipalityPattern.MatchString(value)
}

func validMediaType(value string) bool {
	return validText(value, 127) && !strings.ContainsAny(value, "\r\n")
}

func validText(value string, maxBytes int) bool {
	if value == "" || strings.TrimSpace(value) != value || len(value) > maxBytes {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func validOptionalText(value string, maxBytes int) bool {
	return value == "" || validText(value, maxBytes)
}

func validTenantVisibility(tenantID string, visibility Visibility) bool {
	switch visibility {
	case VisibilityPublic:
		return tenantID == ""
	case VisibilityPrivate:
		return validUUID(tenantID)
	default:
		return false
	}
}

func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}

func validUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for index, character := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if character != '-' {
				return false
			}
			continue
		}
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}
