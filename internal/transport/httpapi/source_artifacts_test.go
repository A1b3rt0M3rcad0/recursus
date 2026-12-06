package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/tenants"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/gin-gonic/gin"
)

const httpArtifactID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

func TestAcquireBoundedWorkSlotTimesOutAndReleases(t *testing.T) {
	slots := make(chan struct{}, 1)
	slots <- struct{}{}
	if _, err := acquireBoundedWorkSlot(context.Background(), slots, time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("acquireBoundedWorkSlot() at capacity error = %v, want deadline exceeded", err)
	}
	if len(slots) != 1 {
		t.Fatalf("timed out acquisition changed slot occupancy to %d, want 1", len(slots))
	}
	<-slots

	release, err := acquireBoundedWorkSlot(context.Background(), slots, time.Second)
	if err != nil {
		t.Fatalf("acquireBoundedWorkSlot() after capacity freed error = %v", err)
	}
	if len(slots) != 1 {
		t.Fatalf("acquired slot occupancy = %d, want 1", len(slots))
	}
	release()
	if len(slots) != 0 {
		t.Fatalf("released slot occupancy = %d, want 0", len(slots))
	}
}

func TestAcquireBoundedWorkSlotHonorsRequestCancellation(t *testing.T) {
	slots := make(chan struct{}, 1)
	slots <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := acquireBoundedWorkSlot(ctx, slots, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("acquireBoundedWorkSlot() error = %v, want context canceled", err)
	}
}

func TestArtifactOperationSlotTimeoutReturns503AndIsAudited(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/sources/SYNTHETIC/datasets/DEMO/artifacts", nil)
	slots := make(chan struct{}, 1)
	slots <- struct{}{}
	auditLog := &memoryAudit{}

	if _, acquired := acquireArtifactOperationSlot(ctx, auditLog, "artifact.write", "raw_artifact", httpTenantA, "", slots, time.Millisecond); acquired {
		t.Fatal("acquireArtifactOperationSlot() succeeded at capacity")
	}
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("capacity timeout status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
	if len(auditLog.events) != 1 {
		t.Fatalf("capacity timeout audit events = %d, want 1", len(auditLog.events))
	}
	event := auditLog.events[0]
	if event.Action != "artifact.write" || event.ResourceType != "raw_artifact" || event.TenantID != httpTenantA ||
		event.Outcome != audit.OutcomeError || event.ReasonCode != "artifact_capacity" {
		t.Fatalf("capacity timeout audit event = %+v", event)
	}
}

type sourceServiceStub struct {
	maxBytes       int64
	mutationErr    error
	sources        map[string]domainsources.DataSource
	datasets       map[string]domainsources.Dataset
	artifacts      map[string]domainsources.IngestResult
	contents       map[string][]byte
	mutationEvents []audit.Event
}

func newSourceServiceStub(maxBytes int64) *sourceServiceStub {
	return &sourceServiceStub{
		maxBytes: maxBytes, sources: make(map[string]domainsources.DataSource),
		datasets: make(map[string]domainsources.Dataset), artifacts: make(map[string]domainsources.IngestResult),
		contents: make(map[string][]byte),
	}
}

func (service *sourceServiceStub) MaxUploadBytes() int64 { return service.maxBytes }

func (service *sourceServiceStub) RegisterSource(_ context.Context, principal authorization.Principal, _ string, source domainsources.DataSource, event audit.Event) error {
	if !principal.HasRole(authorization.RolePlatformAdmin) {
		return authorization.ErrDenied
	}
	service.sources[source.ID] = source
	service.mutationEvents = append(service.mutationEvents, event)
	return nil
}

func (service *sourceServiceStub) RegisterDataset(_ context.Context, principal authorization.Principal, _ string, dataset domainsources.Dataset, event audit.Event) error {
	if !principal.HasRole(authorization.RolePlatformAdmin) {
		return authorization.ErrDenied
	}
	if _, exists := service.sources[dataset.SourceID]; !exists {
		return domainsources.ErrNotFound
	}
	service.datasets[dataset.SourceID+":"+dataset.DatasetID] = dataset
	service.mutationEvents = append(service.mutationEvents, event)
	return nil
}

func (service *sourceServiceStub) AuthorizeIngest(_ context.Context, principal authorization.Principal, tenantID, sourceID, datasetID string) error {
	if !authorizedTenant(principal, authorization.ScopeSourceSync, tenantID) {
		return authorization.ErrDenied
	}
	dataset, exists := service.datasets[sourceID+":"+datasetID]
	if !exists {
		return domainsources.ErrNotFound
	}
	if dataset.Visibility == domainsources.VisibilityPublic && !principal.HasRole(authorization.RolePlatformAdmin) {
		return authorization.ErrDenied
	}
	return nil
}

func (service *sourceServiceStub) GetSource(_ context.Context, principal authorization.Principal, tenantID, sourceID string) (domainsources.DataSource, error) {
	if !authorizedTenant(principal, authorization.ScopeTenantRead, tenantID) {
		return domainsources.DataSource{}, authorization.ErrDenied
	}
	source, exists := service.sources[sourceID]
	if !exists {
		return domainsources.DataSource{}, domainsources.ErrNotFound
	}
	return source, nil
}

func (service *sourceServiceStub) GetDataset(_ context.Context, principal authorization.Principal, tenantID, sourceID, datasetID string) (domainsources.Dataset, error) {
	if !authorizedTenant(principal, authorization.ScopeTenantRead, tenantID) {
		return domainsources.Dataset{}, authorization.ErrDenied
	}
	dataset, exists := service.datasets[sourceID+":"+datasetID]
	if !exists {
		return domainsources.Dataset{}, domainsources.ErrNotFound
	}
	return dataset, nil
}

func (service *sourceServiceStub) Ingest(_ context.Context, principal authorization.Principal, tenantID, sourceID, datasetID string, input domainsources.UploadInput, contentType string, reader io.Reader, event audit.Event) (domainsources.IngestResult, error) {
	if !authorizedTenant(principal, authorization.ScopeSourceSync, tenantID) {
		return domainsources.IngestResult{}, authorization.ErrDenied
	}
	dataset, exists := service.datasets[sourceID+":"+datasetID]
	if !exists {
		return domainsources.IngestResult{}, domainsources.ErrNotFound
	}
	if dataset.Visibility == domainsources.VisibilityPublic && !principal.HasRole(authorization.RolePlatformAdmin) {
		return domainsources.IngestResult{}, authorization.ErrDenied
	}
	content, err := io.ReadAll(io.LimitReader(reader, service.maxBytes+1))
	if err != nil {
		return domainsources.IngestResult{}, err
	}
	if int64(len(content)) > service.maxBytes {
		return domainsources.IngestResult{}, domainsources.ErrTooLarge
	}
	if service.mutationErr != nil {
		return domainsources.IngestResult{}, service.mutationErr
	}
	digest := sha256.Sum256(content)
	sha := hex.EncodeToString(digest[:])
	artifact := domainsources.RawArtifact{
		ID: httpArtifactID, SourceID: sourceID, DatasetID: datasetID, TenantID: tenantID,
		Visibility: dataset.Visibility, ExternalKey: input.ExternalKey, MunicipalityIBGE: "4207304", ContentSHA256: sha,
		ContentType: contentType, SizeBytes: int64(len(content)), Version: 1, FetchedAt: time.Now().UTC(),
	}
	observation := domainsources.Observation{
		ID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", ArtifactID: artifact.ID,
		SourceID: sourceID, DatasetID: datasetID, TenantID: tenantID,
		Visibility: dataset.Visibility, ExternalKey: input.ExternalKey, MunicipalityIBGE: "4207304", ObservedAt: input.ObservedAt,
		ContentSHA256: sha, SchemaVersion: dataset.SchemaVersion, MappingVersion: input.MappingVersion,
		EntityType: input.EntityType, Metadata: input.Metadata, Coverage: input.Coverage,
		Fields: input.Fields, Locator: input.Locator, Version: 1,
	}
	service.contents[artifact.ID] = content
	result := domainsources.IngestResult{Artifact: artifact, Observation: observation}
	service.artifacts[artifact.ID] = result
	service.mutationEvents = append(service.mutationEvents, event)
	return result, nil
}

func (service *sourceServiceStub) Reprocess(_ context.Context, principal authorization.Principal, tenantID, artifactID string, input domainsources.ReprocessInput, event audit.Event) (domainsources.IngestResult, error) {
	if !authorizedTenant(principal, authorization.ScopeSourceSync, tenantID) {
		return domainsources.IngestResult{}, authorization.ErrDenied
	}
	result, exists := service.artifacts[artifactID]
	if !exists || (result.Artifact.Visibility == domainsources.VisibilityPrivate &&
		result.Artifact.TenantID != tenantID && !principal.HasRole(authorization.RolePlatformAdmin)) {
		return domainsources.IngestResult{}, domainsources.ErrNotFound
	}
	if result.Artifact.Visibility == domainsources.VisibilityPublic && !principal.HasRole(authorization.RolePlatformAdmin) {
		return domainsources.IngestResult{}, authorization.ErrDenied
	}
	if err := input.Validate(); err != nil {
		return domainsources.IngestResult{}, err
	}
	if result.Observation.MappingVersion == input.MappingVersion {
		result.Duplicate = true
		return result, nil
	}
	csvReader := csv.NewReader(bytes.NewReader(service.contents[artifactID]))
	header, err := csvReader.Read()
	if err != nil {
		return domainsources.IngestResult{}, domainsources.ErrInvalid
	}
	row, err := csvReader.Read()
	if err != nil {
		return domainsources.IngestResult{}, domainsources.ErrInvalid
	}
	fields := make(map[string]string, len(input.ColumnMap))
	for source, target := range input.ColumnMap {
		index := -1
		for position, name := range header {
			if name == source {
				index = position
				break
			}
		}
		if index < 0 || index >= len(row) {
			return domainsources.IngestResult{}, domainsources.ErrInvalid
		}
		fields[target] = row[index]
	}
	encodedFields, err := json.Marshal(fields)
	if err != nil {
		return domainsources.IngestResult{}, domainsources.ErrInvalid
	}
	result.Observation.ID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	result.Observation.MappingVersion = input.MappingVersion
	result.Observation.Fields = encodedFields
	result.Observation.Version++
	service.artifacts[artifactID] = result
	service.mutationEvents = append(service.mutationEvents, event)
	return result, nil
}

func (service *sourceServiceStub) GetArtifact(_ context.Context, principal authorization.Principal, id string) (domainsources.IngestResult, error) {
	result, exists := service.artifacts[id]
	if !exists || (result.Artifact.Visibility == domainsources.VisibilityPrivate &&
		!authorizedTenant(principal, authorization.ScopeTenantRead, result.Artifact.TenantID)) {
		return domainsources.IngestResult{}, domainsources.ErrNotFound
	}
	return result, nil
}

func (service *sourceServiceStub) OpenArtifact(ctx context.Context, principal authorization.Principal, id string) (domainsources.RawArtifact, io.ReadCloser, error) {
	result, err := service.GetArtifact(ctx, principal, id)
	if err != nil {
		return domainsources.RawArtifact{}, nil, err
	}
	return result.Artifact, io.NopCloser(bytes.NewReader(service.contents[id])), nil
}

func TestSourceArtifactRoutesRegisterImportAndRespectPrivateVisibility(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, issuer, verifier := httpTestVerifier(t)
	defer issuer.Close()
	now := time.Now().UTC().Truncate(time.Second)
	adminToken := httpSignedToken(t, key, sourceClaims(now, []string{httpTenantA}, []string{"platform_admin"}, "source:sync tenant:read"))
	readerAToken := httpSignedToken(t, key, sourceClaims(now, []string{httpTenantA}, []string{"tenant_reader"}, "tenant:read"))
	readerBToken := httpSignedToken(t, key, sourceClaims(now, []string{httpTenantB}, []string{"tenant_reader"}, "tenant:read"))
	operatorToken := httpSignedToken(t, key, sourceClaims(now, []string{httpTenantA}, []string{"source_operator"}, "source:sync"))
	auditLog := &memoryAudit{}
	service := newSourceServiceStub(1024)
	router := NewSecureRouter(fakeReadinessChecker{}, verifier, tenants.NewService(&fakeTenantReader{}), auditLog, service)

	createSource := `{"id":"SYNTHETIC","name":"Synthetic source","scope":"municipal","discovery_status":"P","official_url":"https://example.invalid/source","proposed_method":"manual","metadata":{"internal_marker":"source-secret-marker"}}`
	response := performJSONRequest(router, http.MethodPost, "/v1/sources", createSource, adminToken, httpTenantA)
	if response.Code != http.StatusCreated {
		t.Fatalf("create source = %d %q", response.Code, response.Body.String())
	}
	response = performJSONRequest(router, http.MethodGet, "/v1/sources/SYNTHETIC", "", readerAToken, httpTenantA)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":"SYNTHETIC"`) || strings.Contains(response.Body.String(), "source-secret-marker") {
		t.Fatalf("get source = %d %q", response.Code, response.Body.String())
	}
	createDataset := `{"dataset_id":"municipalities","name":"Municipality fixture","adapter_version":"manual-v1","schema_version":"v1","auth_ref":"none","coverage":{"status":"not_verified"},"pagination_type":"manual","cadence":"manual","keys":["external_key"],"source_timezone":"UTC","license":"synthetic-only","visibility":"private","metadata":{"internal":"dataset-secret-marker"}}`
	response = performJSONRequest(router, http.MethodPost, "/v1/sources/SYNTHETIC/datasets", createDataset, adminToken, httpTenantA)
	if response.Code != http.StatusCreated {
		t.Fatalf("create dataset = %d %q", response.Code, response.Body.String())
	}
	response = performJSONRequest(router, http.MethodPost, "/v1/sources/SYNTHETIC/datasets", createDataset, operatorToken, httpTenantA)
	if response.Code != http.StatusForbidden {
		t.Fatalf("source operator catalog write = %d, want 403", response.Code)
	}
	response = performJSONRequest(router, http.MethodGet, "/v1/sources/SYNTHETIC/datasets/municipalities", "", readerAToken, httpTenantA)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"visibility":"private"`) || strings.Contains(response.Body.String(), "dataset-secret-marker") {
		t.Fatalf("get dataset = %d %q", response.Code, response.Body.String())
	}

	metadata := `{"external_key":"row-1","observed_at":"2026-12-04T12:00:00Z","mapping_version":"mapping-v1","entity_type":"document","fields":{"municipality_ibge":"4207304"},"locator":{"row":2},"metadata":{"record_kind":"export_row"},"coverage":{"period":"2026","complete":false}}`
	content := "municipality_ibge,name\n4207304,Imbituba\n"
	requestBody, contentType := multipartUpload(t, metadata, "../../private/fixture.csv", content)
	request := httptest.NewRequest(http.MethodPost, "/v1/sources/SYNTHETIC/datasets/municipalities/artifacts", requestBody)
	request.Header.Set("Authorization", "Bearer "+operatorToken)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Content-Type", contentType)
	responseRecorder := httptest.NewRecorder()
	router.ServeHTTP(responseRecorder, request)
	if responseRecorder.Code != http.StatusCreated {
		t.Fatalf("artifact upload = %d %q", responseRecorder.Code, responseRecorder.Body.String())
	}
	var result domainsources.IngestResult
	if err := json.Unmarshal(responseRecorder.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Artifact.ContentSHA256 == "" || result.Artifact.TenantID != httpTenantA || result.Observation.SourceID != "SYNTHETIC" ||
		string(result.Observation.Metadata) != `{"record_kind":"export_row"}` || string(result.Observation.Coverage) != `{"period":"2026","complete":false}` {
		t.Fatalf("artifact response lacks provenance: %#v", result)
	}
	reprocess := `{"mapping_version":"mapping-v2","column_map":{"municipality_ibge":"municipality_ibge","name":"name"}}`
	response = performJSONRequest(router, http.MethodPost, "/v1/artifacts/"+result.Artifact.ID+"/observations", reprocess, operatorToken, httpTenantA)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"mapping_version":"mapping-v2"`) ||
		!strings.Contains(response.Body.String(), `"version":2`) || !strings.Contains(response.Body.String(), `"name":"Imbituba"`) {
		t.Fatalf("stored raw reprocess = %d %q", response.Code, response.Body.String())
	}
	response = performJSONRequest(router, http.MethodPost, "/v1/artifacts/"+result.Artifact.ID+"/observations",
		`{"mapping_version":"mapping-v3","column_map":{"name":"name"},"fields":{"name":"forged"}}`, operatorToken, httpTenantA)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("reprocess accepted client-supplied transformed fields: %d %q", response.Code, response.Body.String())
	}
	response = performJSONRequest(router, http.MethodPost, "/v1/artifacts/"+result.Artifact.ID+"/observations", reprocess, readerAToken, httpTenantA)
	if response.Code != http.StatusForbidden {
		t.Fatalf("tenant reader reprocess = %d, want 403", response.Code)
	}

	response = performJSONRequest(router, http.MethodGet, "/v1/artifacts/"+result.Artifact.ID, "", readerAToken, httpTenantA)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), result.Artifact.ContentSHA256) ||
		!strings.Contains(response.Body.String(), `"source_id":"SYNTHETIC"`) ||
		!strings.Contains(response.Body.String(), `"mapping_version":"mapping-v2"`) {
		t.Fatalf("authorized artifact metadata = %d %q", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/v1/artifacts/"+result.Artifact.ID+"/content", nil)
	request.Header.Set("Authorization", "Bearer "+readerAToken)
	responseRecorder = httptest.NewRecorder()
	router.ServeHTTP(responseRecorder, request)
	if responseRecorder.Code != http.StatusOK || responseRecorder.Body.String() != content || responseRecorder.Header().Get("X-Content-SHA256") != result.Artifact.ContentSHA256 {
		t.Fatalf("authorized artifact content = %d %q headers=%v", responseRecorder.Code, responseRecorder.Body.String(), responseRecorder.Header())
	}
	request = httptest.NewRequest(http.MethodGet, "/v1/artifacts/"+result.Artifact.ID+"/content", nil)
	request.Header.Set("Authorization", "Bearer "+readerBToken)
	responseRecorder = httptest.NewRecorder()
	router.ServeHTTP(responseRecorder, request)
	if responseRecorder.Code != http.StatusNotFound || strings.Contains(responseRecorder.Body.String(), content) {
		t.Fatalf("cross-tenant artifact content = %d %q", responseRecorder.Code, responseRecorder.Body.String())
	}
	if len(auditLog.events) < 5 || len(service.mutationEvents) != 4 {
		t.Fatalf("catalog and artifact operations were not audited: %#v", auditLog.events)
	}
	for _, event := range auditLog.events {
		if event.ActorSubject == "" {
			t.Fatalf("source operation audit event lost authenticated actor: %#v", event)
		}
	}
	for _, event := range service.mutationEvents {
		if event.ActorSubject != "r007-http-user" || event.Outcome != audit.OutcomeAllowed || event.ReasonCode != "success" {
			t.Fatalf("mutation did not receive an auditable success event: %#v", event)
		}
	}
}

func TestSourceArtifactUploadEnforcesSizeAndAuditFailureFailsClosed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, issuer, verifier := httpTestVerifier(t)
	defer issuer.Close()
	now := time.Now().UTC().Truncate(time.Second)
	operatorToken := httpSignedToken(t, key, sourceClaims(now, []string{httpTenantA}, []string{"source_operator"}, "source:sync tenant:read"))
	service := newSourceServiceStub(4)
	service.sources["SYNTHETIC"] = domainsources.DataSource{ID: "SYNTHETIC"}
	service.datasets["SYNTHETIC:private"] = domainsources.Dataset{
		DatasetManifest: domainsources.DatasetManifest{
			SourceID: "SYNTHETIC", DatasetID: "private", AdapterVersion: "manual-v1", SchemaVersion: "v1",
			AuthRef: "none", Coverage: []byte(`{"status":"not_verified"}`), PaginationType: "manual",
			Cadence: "manual", Keys: []string{"external_key"}, SourceTimezone: "UTC",
			License: "synthetic-only", Visibility: domainsources.VisibilityPrivate,
		}, Name: "Private fixture",
	}
	auditLog := &memoryAudit{}
	router := NewSecureRouter(fakeReadinessChecker{}, verifier, tenants.NewService(&fakeTenantReader{}), auditLog, service)
	metadata := `{"external_key":"row-1","observed_at":"2026-12-04T12:00:00Z","mapping_version":"m1","entity_type":"document","fields":{}}`
	body, contentType := multipartUpload(t, metadata, "../../outside.csv", "12345")
	request := httptest.NewRequest(http.MethodPost, "/v1/sources/SYNTHETIC/datasets/private/artifacts", body)
	request.Header.Set("Authorization", "Bearer "+operatorToken)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Content-Type", contentType)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize upload status = %d %q, want 413", response.Code, response.Body.String())
	}
	readerToken := httpSignedToken(t, key, sourceClaims(now, []string{httpTenantA}, []string{"tenant_reader"}, "tenant:read"))
	bodyReader := strings.NewReader("body-must-not-be-read")
	request = httptest.NewRequest(http.MethodPost, "/v1/sources/SYNTHETIC/datasets/private/artifacts", nil)
	request.Body = io.NopCloser(bodyReader)
	request.Header.Set("Authorization", "Bearer "+readerToken)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Content-Type", "multipart/form-data; boundary=blocked")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || bodyReader.Len() == 0 {
		t.Fatalf("unauthorized upload was parsed before source:sync denial: status=%d unread=%d", response.Code, bodyReader.Len())
	}

	service.mutationErr = errors.New("audit transaction unavailable")
	body, contentType = multipartUpload(t, metadata, "fixture.csv", "123")
	request = httptest.NewRequest(http.MethodPost, "/v1/sources/SYNTHETIC/datasets/private/artifacts", body)
	request.Header.Set("Authorization", "Bearer "+operatorToken)
	request.Header.Set("X-Tenant-ID", httpTenantA)
	request.Header.Set("Content-Type", contentType)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "audit transaction unavailable") || len(service.artifacts) != 0 {
		t.Fatalf("audit failure did not fail closed: %d %q", response.Code, response.Body.String())
	}
}

func sourceClaims(now time.Time, tenants, roles []string, scopes string) map[string]any {
	return map[string]any{
		"iss": "https://identity.example/tenant", "aud": "recursus-api", "sub": "r007-http-user", "actor_type": "user",
		"tenant_ids": tenants, "roles": roles, "scope": scopes,
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	}
}

func performJSONRequest(router http.Handler, method, path, body, token, tenantID string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if tenantID != "" {
		request.Header.Set("X-Tenant-ID", tenantID)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func multipartUpload(t *testing.T, metadata, filename, content string) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("metadata", metadata); err != nil {
		t.Fatal(err)
	}
	file, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(file, content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, writer.FormDataContentType()
}

func authorizedTenant(principal authorization.Principal, scope, tenantID string) bool {
	return authorization.Policy{}.Authorize(principal, authorization.Permission{Scope: scope, TenantID: tenantID}) == nil
}
