package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log"
	"math/big"
	"net/http"
	"strings"
	"time"
)

const (
	issuer        = "https://synthetic.identity.example/tenant"
	tenA          = "11111111-1111-4111-8111-111111111111"
	tenB          = "22222222-2222-4222-8222-222222222222"
	kid           = "r007-synthetic"
	listenAddress = "0.0.0.0:19081"
)

var key *rsa.PrivateKey

func main() {
	var err error
	key, err = rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		log.Fatal("failed to create ephemeral test signing key")
	}
	http.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	http.HandleFunc("/jwks", serveJWKS)
	http.HandleFunc("/token/", serveToken)
	log.Fatal(http.ListenAndServe(listenAddress, nil))
}

func serveJWKS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	key := map[string]string{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": kid,
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{key}})
}

func serveToken(w http.ResponseWriter, request *http.Request) {
	var subject string
	var tenants, roles []string
	var scopes []string
	switch strings.TrimPrefix(request.URL.Path, "/token/") {
	case "platform-admin":
		subject, tenants, roles, scopes = "r007-smoke-admin", []string{tenA}, []string{"platform_admin"}, []string{"source:sync", "tenant:read"}
	case "source-operator":
		subject, tenants, roles, scopes = "r007-smoke-operator", []string{tenA}, []string{"source_operator"}, []string{"source:sync", "tenant:read"}
	case "source-operator-b":
		subject, tenants, roles, scopes = "r011-smoke-operator-b", []string{tenB}, []string{"source_operator"}, []string{"source:sync", "tenant:read"}
	case "reader-a":
		subject, tenants, roles, scopes = "r007-smoke-reader-a", []string{tenA}, []string{"tenant_reader"}, []string{"tenant:read"}
	case "reader-b":
		subject, tenants, roles, scopes = "r007-smoke-reader-b", []string{tenB}, []string{"tenant_reader"}, []string{"tenant:read"}
	default:
		http.NotFound(w, request)
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	claims := map[string]any{
		"iss": issuer, "aud": "recursus-api", "sub": subject, "actor_type": "user",
		"tenant_ids": tenants, "roles": roles, "scope": strings.Join(scopes, " "),
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	}
	token, err := sign(claims)
	if err != nil {
		http.Error(w, "token unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"access_token": token})
}

func sign(claims map[string]any) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": kid, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}
