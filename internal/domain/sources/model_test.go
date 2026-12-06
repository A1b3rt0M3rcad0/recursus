package sources

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDataSourceRejectsURLsContainingCredentialsOrQueryParameters(t *testing.T) {
	source := DataSource{
		ID: "FED-01", Name: "Example source", Scope: "federal", DiscoveryStatus: "D/P",
		OfficialURL: "https://example.gov/datasets", ProposedMethod: "csv/api",
	}
	if err := source.Validate(); err != nil {
		t.Fatalf("valid source rejected: %v", err)
	}
	for _, value := range []string{
		"https://user:" + "sample" + "@example.gov/data",
		"https://example.gov/data?" + "api_" + "key=" + "fixture",
		"https://example.gov/data?",
		"file:///etc/passwd",
		"https://example.gov/data#fragment",
		"https://example.gov/data#",
	} {
		source.OfficialURL = value
		if !errors.Is(source.Validate(), ErrInvalid) {
			t.Errorf("Validate() accepted unsafe official URL %q", value)
		}
	}
	source.OfficialURL = "https://example.gov/datasets"
	source.Metadata = []byte(`{"http":{"` + "api_" + `key":"fixture"}}`)
	if !errors.Is(source.Validate(), ErrInvalid) {
		t.Fatal("source metadata accepted a credential-shaped field")
	}
	source.Metadata = []byte(`{"source_filters":{"oauth_code":"fixture"}}`)
	if !errors.Is(source.Validate(), ErrInvalid) {
		t.Fatal("source metadata accepted an OAuth code field")
	}
	for _, key := range []string{"code", "key", "sig", "auth", "client_auth", "X-Amz-Signature", "session", "sessionid", "sid", "PHPSESSID", "access_key", "bearer", "jwt", "chave", "chave-api-dados", "oauth", "subscription_key", "client_key", "consumer_key", "app_key", "signing_key", "passphrase", " api_key "} {
		metadata, err := json.Marshal(map[string]any{"filters": map[string]string{key: "fixture"}})
		if err != nil {
			t.Fatal(err)
		}
		source.Metadata = metadata
		if !errors.Is(source.Validate(), ErrInvalid) {
			t.Errorf("source metadata accepted credential-shaped key %q", key)
		}
	}
	source.Metadata = []byte(`{"http":{"headers":[["` + "Bearer " + `","fixture"]]}}`)
	if !errors.Is(source.Validate(), ErrInvalid) {
		t.Fatal("source metadata accepted nested credential-shaped values")
	}
}

func TestSafeEvidenceURLRejectsCredentialQueryParameters(t *testing.T) {
	for _, value := range []string{
		"https://example.gov/document?access_token=fixture",
		"https://example.gov/document?X-Amz-Signature=fixture",
		"https://example.gov/document?session=fixture",
		"https://example.gov/document?sessionid=fixture",
		"https://example.gov/document?sid=fixture",
		"https://example.gov/document?access_key=fixture",
		"https://example.gov/document?bearer=fixture",
		"https://example.gov/document?jwt=fixture",
		"https://example.gov/document?chave=fixture",
		"https://example.gov/document?chave-api-dados=fixture",
		"https://example.gov/document?oauth=fixture",
		"https://example.gov/document?PHPSESSID=fixture",
		"https://example.gov/document?subscription_key=fixture",
		"https://example.gov/document?client_key=fixture",
		"https://example.gov/document?consumer_key=fixture",
		"https://example.gov/document?app_key=fixture",
		"https://example.gov/document?signing_key=fixture",
		"https://example.gov/document?passphrase=fixture",
		"https://example.gov/document?%20api_key%20=fixture",
		"https://example.gov/document?api_key=fixture",
		"https://example.gov/document?client_auth=fixture",
		"https://example.gov/document?code=fixture",
		"https://example.gov/document?auth_code=fixture",
		"https://example.gov/document?oauth_code=fixture",
		"https://user:fixture@example.gov/document",
		"https://example.gov/document#fragment",
	} {
		if SafeEvidenceURL(value) {
			t.Errorf("SafeEvidenceURL accepted credential-bearing URL %q", value)
		}
	}
	for _, value := range []string{
		"https://example.gov/document",
		"https://example.gov/document?id=public-document-123",
		"https://example.gov/search?author=deputy&year=2026",
	} {
		if !SafeEvidenceURL(value) {
			t.Errorf("SafeEvidenceURL rejected a non-credential URL %q", value)
		}
	}
}

func TestDatasetAndUploadValidateVisibilityAndProvenance(t *testing.T) {
	dataset := Dataset{
		DatasetManifest: DatasetManifest{
			SourceID: "MUN-01", DatasetID: "municipalities", AdapterVersion: "manual-v1", SchemaVersion: "v1",
			AuthRef: "none", Coverage: []byte(`{"status":"not_verified"}`), PaginationType: "manual",
			Cadence: "manual", Keys: []string{"external_key"}, SourceTimezone: "UTC",
			License: "synthetic-only", Visibility: VisibilityPrivate,
		},
		Name: "Municipality data",
	}
	if err := dataset.Validate(); err != nil {
		t.Fatalf("valid dataset rejected: %v", err)
	}
	encoded, err := json.Marshal(dataset)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(encoded, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest["dataset_id"] != "municipalities" || manifest["adapter_version"] != "manual-v1" ||
		manifest["auth_ref"] != "none" || manifest["pagination_type"] != "manual" || manifest["source_timezone"] != "UTC" {
		t.Fatalf("dataset manifest fields were not serialized at top level: %s", encoded)
	}
	dataset.Visibility = "shared"
	if !errors.Is(dataset.Validate(), ErrInvalid) {
		t.Fatal("dataset accepted unsupported visibility")
	}
	dataset.Visibility = VisibilityPrivate
	dataset.AuthRef = "raw-" + "fixture-value"
	if !errors.Is(dataset.Validate(), ErrInvalid) {
		t.Fatal("dataset manifest accepted a raw auth credential instead of a reference")
	}
	dataset.AuthRef = "none"
	dataset.Keys = nil
	if !errors.Is(dataset.Validate(), ErrInvalid) {
		t.Fatal("dataset manifest accepted missing keys array")
	}
	dataset.Keys = []string{"external_key"}
	dataset.Coverage = []byte(`[]`)
	if !errors.Is(dataset.Validate(), ErrInvalid) {
		t.Fatal("dataset manifest accepted non-object coverage")
	}
	input := UploadInput{
		ExternalKey: "row-4207304", ObservedAt: time.Now().UTC(), MappingVersion: "m1",
		EntityType: "document", Fields: []byte(`{"municipality_ibge":"4207304"}`),
		Metadata: []byte(`{"record_kind":"export_row"}`), Coverage: []byte(`{"period":"2026","complete":false}`),
	}
	if err := input.Validate("11111111-1111-4111-8111-111111111111"); err != nil {
		t.Fatalf("valid observation metadata rejected: %v", err)
	}
	input.ResponseMetadata = []byte(`{"etag":"synthetic-etag","x_request_id":"request-123"}`)
	if err := input.Validate("11111111-1111-4111-8111-111111111111"); err != nil {
		t.Fatalf("safe HTTP response metadata rejected: %v", err)
	}
	for _, responseMetadata := range []string{
		`{"` + "set-" + "cookie" + `":"session=` + "fixture" + `"}`,
		`{"headers":[["` + "Set-" + "Cookie" + `","session=` + "fixture" + `"]]}`,
		`{"` + "author" + "ization" + `":"Bearer ` + "fixture" + `"}`,
	} {
		input.ResponseMetadata = []byte(responseMetadata)
		if !errors.Is(input.Validate("11111111-1111-4111-8111-111111111111"), ErrInvalid) {
			t.Errorf("upload accepted unsafe response metadata %s", responseMetadata)
		}
	}
	input.ResponseMetadata = nil
	if !errors.Is(input.Validate(""), ErrInvalid) {
		t.Fatal("private upload accepted without tenant")
	}
	input.Metadata = []byte(`{"` + "to" + `ken":"fixture"}`)
	if !errors.Is(input.Validate("11111111-1111-4111-8111-111111111111"), ErrInvalid) {
		t.Fatal("upload metadata accepted a credential-shaped field")
	}
	input.Metadata = []byte(`{"record_kind":"export_row"}`)
	input.Coverage = []byte(`[]`)
	if !errors.Is(input.Validate("11111111-1111-4111-8111-111111111111"), ErrInvalid) {
		t.Fatal("upload accepted non-object coverage")
	}
	input.Fields = []byte(`["not","an","object"]`)
	if !errors.Is(input.Validate("11111111-1111-4111-8111-111111111111"), ErrInvalid) {
		t.Fatal("upload accepted non-object observation fields")
	}
}

func TestStorageKeyIsDerivedOnlyFromValidatedSHA256(t *testing.T) {
	digest := strings.Repeat("a", 64)
	if got, want := StorageKey(digest), "sha256/aa/aa/"+digest; got != want {
		t.Fatalf("StorageKey() = %q, want %q", got, want)
	}
	if StorageKey("../../secret") != "" {
		t.Fatal("invalid digest produced a storage path")
	}
}

func TestPublicRecordsAreGlobalAndPrivateRecordsRequireATenant(t *testing.T) {
	digest := strings.Repeat("a", 64)
	artifact := RawArtifact{
		ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", SourceID: "SYNTHETIC", DatasetID: "fixture",
		Visibility: VisibilityPublic, ExternalKey: "row-1", ContentSHA256: digest,
		StorageKey: StorageKey(digest), ContentType: "text/csv", SizeBytes: 1, Version: 1, FetchedAt: time.Now().UTC(),
	}
	if err := artifact.Validate(); err != nil {
		t.Fatalf("public artifact without tenant rejected: %v", err)
	}
	artifact.Visibility = VisibilityPrivate
	if !errors.Is(artifact.Validate(), ErrInvalid) {
		t.Fatal("private artifact without tenant was accepted")
	}
	artifact.TenantID = "11111111-1111-4111-8111-111111111111"
	if err := artifact.Validate(); err != nil {
		t.Fatalf("private artifact with tenant rejected: %v", err)
	}

	observation := Observation{
		ID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", ArtifactID: artifact.ID, SourceID: artifact.SourceID,
		DatasetID: artifact.DatasetID, Visibility: VisibilityPublic, ExternalKey: artifact.ExternalKey,
		ObservedAt: time.Now().UTC(), ContentSHA256: digest, SchemaVersion: "v1", MappingVersion: "m1",
		EntityType: "document", Fields: []byte(`{}`), Version: 1,
	}
	if err := observation.Validate(); err != nil {
		t.Fatalf("public observation without tenant rejected: %v", err)
	}
	observation.Visibility = VisibilityPrivate
	if !errors.Is(observation.Validate(), ErrInvalid) {
		t.Fatal("private observation without tenant was accepted")
	}
}
