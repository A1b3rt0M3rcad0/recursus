package oidc

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/geography"
)

const (
	maxTokenBytes        = 16 * 1024
	maxJWKSBytes         = 1 << 20
	maxJWKSCacheAge      = 5 * time.Minute
	minUnknownKeyRefresh = 5 * time.Second
	maxUserTokenLifetime = 24 * time.Hour
	maxServiceAccountTTL = 15 * time.Minute
	clockSkew            = 30 * time.Second
	minimumRSAKeySize    = 2048
	maximumRSAKeySize    = 8192
)

var ErrInvalidToken = errors.New("invalid bearer token")

type Config struct {
	Issuer     string
	Audience   string
	JWKSURL    string
	HTTPClient *http.Client
}

type Verifier struct {
	issuer   string
	audience string
	jwksURL  string
	client   *http.Client
	now      func() time.Time

	mu                    sync.Mutex
	keys                  map[string]*rsa.PublicKey
	keysUntil             time.Time
	lastUnknownKeyRefresh time.Time
}

func NewVerifier(config Config) (*Verifier, error) {
	if strings.TrimSpace(config.Issuer) == "" || strings.TrimSpace(config.Issuer) != config.Issuer ||
		strings.TrimSpace(config.Audience) == "" || strings.TrimSpace(config.Audience) != config.Audience {
		return nil, errors.New("OIDC issuer and audience are required without surrounding whitespace")
	}
	if err := validateURL(config.Issuer); err != nil {
		return nil, fmt.Errorf("invalid OIDC issuer URL: %w", err)
	}
	if err := validateURL(config.JWKSURL); err != nil {
		return nil, fmt.Errorf("invalid OIDC JWKS URL: %w", err)
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return &Verifier{
		issuer: config.Issuer, audience: config.Audience, jwksURL: config.JWKSURL,
		client: client, now: time.Now,
	}, nil
}

func validateURL(raw string) error {
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return errors.New("must be an absolute HTTPS URL")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme != "http" {
		return errors.New("must use HTTPS")
	}
	host := parsed.Hostname()
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return errors.New("plain HTTP is allowed only for loopback test issuers")
}

func (verifier *Verifier) Verify(ctx context.Context, rawToken string) (authorization.Principal, error) {
	if len(rawToken) == 0 || len(rawToken) > maxTokenBytes {
		return authorization.Principal{}, ErrInvalidToken
	}
	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 {
		return authorization.Principal{}, ErrInvalidToken
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || validateUniqueJSON(headerBytes) != nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	var header map[string]json.RawMessage
	if err := json.Unmarshal(headerBytes, &header); err != nil || header == nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	var algorithm, keyID string
	if readString(header["alg"], &algorithm) != nil || algorithm != "RS256" ||
		readString(header["kid"], &keyID) != nil || keyID == "" || len(keyID) > 128 {
		return authorization.Principal{}, ErrInvalidToken
	}
	if _, exists := header["crit"]; exists {
		return authorization.Principal{}, ErrInvalidToken
	}
	if rawB64, exists := header["b64"]; exists {
		var encoded bool
		if json.Unmarshal(rawB64, &encoded) != nil || !encoded {
			return authorization.Principal{}, ErrInvalidToken
		}
	}

	key, err := verifier.signingKey(ctx, keyID)
	if err != nil {
		if errors.Is(err, authorization.ErrIdentityProviderUnavailable) {
			return authorization.Principal{}, err
		}
		return authorization.Principal{}, ErrInvalidToken
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return authorization.Principal{}, ErrInvalidToken
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || validateUniqueJSON(claimsBytes) != nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	var claims map[string]json.RawMessage
	if err := json.Unmarshal(claimsBytes, &claims); err != nil || claims == nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	principal, err := verifier.principal(claims)
	if err != nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	return principal, nil
}

func (verifier *Verifier) principal(claims map[string]json.RawMessage) (authorization.Principal, error) {
	var issuer, subject, actorType string
	if readString(claims["iss"], &issuer) != nil || issuer != verifier.issuer ||
		readString(claims["sub"], &subject) != nil || !validText(subject, 255) ||
		readString(claims["actor_type"], &actorType) != nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	if actorType != string(authorization.ActorUser) && actorType != string(authorization.ActorServiceAccount) {
		return authorization.Principal{}, ErrInvalidToken
	}
	if !validAudience(claims["aud"], verifier.audience) {
		return authorization.Principal{}, ErrInvalidToken
	}
	now := verifier.now()
	iat, err := dateClaim(claims["iat"])
	if err != nil || iat.After(now.Add(clockSkew)) {
		return authorization.Principal{}, ErrInvalidToken
	}
	exp, err := dateClaim(claims["exp"])
	if err != nil || !exp.After(now) || !exp.After(iat) || exp.Sub(iat) > maxUserTokenLifetime {
		return authorization.Principal{}, ErrInvalidToken
	}
	if rawNBF, exists := claims["nbf"]; exists {
		nbf, err := dateClaim(rawNBF)
		if err != nil || nbf.After(now.Add(clockSkew)) {
			return authorization.Principal{}, ErrInvalidToken
		}
	}

	roles, err := stringArray(claims["roles"], 32)
	if err != nil || len(roles) == 0 {
		return authorization.Principal{}, ErrInvalidToken
	}
	parsedRoles := make([]authorization.Role, 0, len(roles))
	seenRoles := make(map[authorization.Role]struct{}, len(roles))
	for _, role := range roles {
		parsedRole := authorization.Role(role)
		if !validRole(parsedRole) {
			return authorization.Principal{}, ErrInvalidToken
		}
		if _, duplicate := seenRoles[parsedRole]; duplicate {
			return authorization.Principal{}, ErrInvalidToken
		}
		seenRoles[parsedRole] = struct{}{}
		parsedRoles = append(parsedRoles, parsedRole)
	}
	scope, err := readRequiredString(claims, "scope", 1024)
	if err != nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	scopes := strings.Fields(scope)
	if len(scopes) == 0 || len(scopes) > 64 {
		return authorization.Principal{}, ErrInvalidToken
	}
	seenScopes := make(map[string]struct{}, len(scopes))
	for _, candidate := range scopes {
		if !validScope(candidate) {
			return authorization.Principal{}, ErrInvalidToken
		}
		if _, duplicate := seenScopes[candidate]; duplicate {
			return authorization.Principal{}, ErrInvalidToken
		}
		seenScopes[candidate] = struct{}{}
	}

	tenantIDs, err := stringArray(claims["tenant_ids"], 256)
	if err != nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	seenTenants := make(map[string]struct{}, len(tenantIDs))
	for _, tenantID := range tenantIDs {
		if !validUUID(tenantID) {
			return authorization.Principal{}, ErrInvalidToken
		}
		tenantID = strings.ToLower(tenantID)
		if _, duplicate := seenTenants[tenantID]; duplicate {
			return authorization.Principal{}, ErrInvalidToken
		}
		seenTenants[tenantID] = struct{}{}
	}
	for index := range tenantIDs {
		tenantIDs[index] = strings.ToLower(tenantIDs[index])
	}

	municipality, err := optionalString(claims, "municipality_ibge", 7)
	if err != nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	if municipality != "" {
		if _, err := geography.ParseIBGECode(municipality); err != nil {
			return authorization.Principal{}, ErrInvalidToken
		}
	}
	clientID, err := optionalString(claims, "client_id", 255)
	if err != nil {
		return authorization.Principal{}, ErrInvalidToken
	}
	if actorType == string(authorization.ActorServiceAccount) {
		if clientID == "" || exp.Sub(iat) > maxServiceAccountTTL {
			return authorization.Principal{}, ErrInvalidToken
		}
	}
	globalFundingReader := actorType == string(authorization.ActorUser) &&
		containsRole(parsedRoles, authorization.RolePublicReader) && containsScope(scopes, authorization.ScopeFundingRead)
	if len(tenantIDs) == 0 && !containsRole(parsedRoles, authorization.RolePlatformAdmin) && !globalFundingReader {
		return authorization.Principal{}, ErrInvalidToken
	}

	return authorization.Principal{
		Subject: subject, ClientID: clientID, ActorType: authorization.ActorType(actorType),
		TenantIDs: tenantIDs, MunicipalityIBGE: municipality, Roles: parsedRoles, Scopes: scopes,
	}, nil
}

func containsScope(scopes []string, expected string) bool {
	for _, scope := range scopes {
		if scope == expected {
			return true
		}
	}
	return false
}

func (verifier *Verifier) signingKey(ctx context.Context, keyID string) (*rsa.PublicKey, error) {
	now := verifier.now()
	verifier.mu.Lock()
	defer verifier.mu.Unlock()
	if now.Before(verifier.keysUntil) {
		if key, exists := verifier.keys[keyID]; exists {
			return key, nil
		}
		if now.Sub(verifier.lastUnknownKeyRefresh) < minUnknownKeyRefresh {
			return nil, ErrInvalidToken
		}
		verifier.lastUnknownKeyRefresh = now
	}
	keys, err := verifier.fetchKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", authorization.ErrIdentityProviderUnavailable, err)
	}
	verifier.keys = keys
	verifier.keysUntil = verifier.now().Add(maxJWKSCacheAge)
	key, exists := keys[keyID]
	if !exists {
		return nil, ErrInvalidToken
	}
	return key, nil
}

func (verifier *Verifier) fetchKeys(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, verifier.jwksURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := verifier.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("OIDC JWKS endpoint returned a non-success status")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxJWKSBytes+1))
	if err != nil || len(body) > maxJWKSBytes || validateUniqueJSON(body) != nil {
		return nil, errors.New("invalid OIDC JWKS response")
	}
	var document struct {
		Keys []struct {
			KeyType  string   `json:"kty"`
			Use      string   `json:"use"`
			Alg      string   `json:"alg"`
			KeyOps   []string `json:"key_ops"`
			KeyID    string   `json:"kid"`
			Modulus  string   `json:"n"`
			Exponent string   `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(body, &document); err != nil || len(document.Keys) == 0 || len(document.Keys) > 128 {
		return nil, errors.New("invalid OIDC JWKS response")
	}
	keys := make(map[string]*rsa.PublicKey, len(document.Keys))
	seenIDs := make(map[string]struct{}, len(document.Keys))
	for _, key := range document.Keys {
		if key.KeyID == "" || len(key.KeyID) > 128 {
			return nil, errors.New("invalid OIDC signing key identifier")
		}
		if _, duplicate := seenIDs[key.KeyID]; duplicate {
			return nil, errors.New("duplicate OIDC signing key identifier")
		}
		seenIDs[key.KeyID] = struct{}{}
		if key.KeyType != "RSA" || (key.Use != "" && key.Use != "sig") || (key.Alg != "" && key.Alg != "RS256") || !keyAllowsVerification(key.KeyOps) {
			continue
		}
		modulus, errN := base64.RawURLEncoding.DecodeString(key.Modulus)
		exponentBytes, errE := base64.RawURLEncoding.DecodeString(key.Exponent)
		if errN != nil || errE != nil || len(modulus) == 0 || len(exponentBytes) == 0 || len(exponentBytes) > 4 {
			return nil, errors.New("invalid OIDC RSA key")
		}
		exponent := 0
		for _, b := range exponentBytes {
			exponent = exponent<<8 | int(b)
		}
		publicKey := &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: exponent}
		if exponent < 3 || exponent%2 == 0 || publicKey.N.BitLen() < minimumRSAKeySize || publicKey.N.BitLen() > maximumRSAKeySize {
			return nil, errors.New("OIDC RSA key is outside supported bounds")
		}
		keys[key.KeyID] = publicKey
	}
	if len(keys) == 0 {
		return nil, errors.New("OIDC JWKS has no supported signing keys")
	}
	return keys, nil
}

func validAudience(raw json.RawMessage, expected string) bool {
	if len(raw) == 0 {
		return false
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return single == expected
	}
	var multiple []string
	if json.Unmarshal(raw, &multiple) != nil {
		return false
	}
	for _, audience := range multiple {
		if audience == expected {
			return true
		}
	}
	return false
}

func dateClaim(raw json.RawMessage) (time.Time, error) {
	if len(raw) == 0 {
		return time.Time{}, ErrInvalidToken
	}
	var number json.Number
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&number); err != nil {
		return time.Time{}, err
	}
	seconds, err := number.Float64()
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || math.Abs(seconds) > 253402300799 {
		return time.Time{}, ErrInvalidToken
	}
	whole, fraction := math.Modf(seconds)
	return time.Unix(int64(whole), int64(fraction*float64(time.Second))).UTC(), nil
}

func readString(raw json.RawMessage, target *string) error {
	if len(raw) == 0 || json.Unmarshal(raw, target) != nil {
		return ErrInvalidToken
	}
	return nil
}

func readRequiredString(claims map[string]json.RawMessage, name string, maxLength int) (string, error) {
	var value string
	if readString(claims[name], &value) != nil || !validText(value, maxLength) {
		return "", ErrInvalidToken
	}
	return value, nil
}

func optionalString(claims map[string]json.RawMessage, name string, maxLength int) (string, error) {
	raw, exists := claims[name]
	if !exists || string(raw) == "null" {
		return "", nil
	}
	var value string
	if readString(raw, &value) != nil || (value != "" && !validText(value, maxLength)) {
		return "", ErrInvalidToken
	}
	return value, nil
}

func stringArray(raw json.RawMessage, max int) ([]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, ErrInvalidToken
	}
	var values []string
	if json.Unmarshal(raw, &values) != nil || len(values) > max {
		return nil, ErrInvalidToken
	}
	return values, nil
}

func keyAllowsVerification(operations []string) bool {
	if operations == nil {
		return true
	}
	for _, operation := range operations {
		if operation == "verify" {
			return true
		}
	}
	return false
}

func validText(value string, max int) bool {
	if value == "" || len(value) > max || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validScope(scope string) bool {
	if scope == "" {
		return false
	}
	for _, r := range scope {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != ':' && r != '_' && r != '-' && r != '.' {
			return false
		}
	}
	return true
}

func validRole(role authorization.Role) bool {
	switch role {
	case authorization.RolePublicReader, authorization.RoleTenantReader, authorization.RoleAnalyst,
		authorization.RoleApprover, authorization.RoleSourceOperator, authorization.RoleAuditor,
		authorization.RoleTenantAdmin, authorization.RolePlatformAdmin:
		return true
	default:
		return false
	}
}

func containsRole(roles []authorization.Role, want authorization.Role) bool {
	for _, role := range roles {
		if role == want {
			return true
		}
	}
	return false
}

func validUUID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	for index, char := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			continue
		}
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
			return false
		}
	}
	return true
}

func validateUniqueJSON(input []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber()
	if err := consumeJSONValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}

func consumeJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, isDelimiter := token.(json.Delim)
	if !isDelimiter {
		return nil
	}
	switch delimiter {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("invalid JSON object key")
			}
			if _, duplicate := seen[key]; duplicate {
				return errors.New("duplicate JSON object key")
			}
			seen[key] = struct{}{}
			if err := consumeJSONValue(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return errors.New("invalid JSON object")
		}
	case '[':
		for decoder.More() {
			if err := consumeJSONValue(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return errors.New("invalid JSON array")
		}
	default:
		return errors.New("invalid JSON delimiter")
	}
	return nil
}
