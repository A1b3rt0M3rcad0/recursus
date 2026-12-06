package sources

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

const tenantA = "11111111-1111-4111-8111-111111111111"
const tenantB = "22222222-2222-4222-8222-222222222222"

type fakeRepository struct {
	sources           map[string]domainsources.DataSource
	datasets          map[string]domainsources.Dataset
	artifacts         map[string]domainsources.IngestResult
	manualImports     map[string]domainsources.ManualImport
	manualImportRows  map[string][]domainsources.ManualImportRow
	manualImportByID  map[string]string
	manualImportCalls int
	listSourceCalls   int
	access            authorization.TenantAccess
	storeCalls        int
	getCalls          int
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{
		sources: make(map[string]domainsources.DataSource),
		datasets: map[string]domainsources.Dataset{
			"SYNTHETIC:private": {DatasetManifest: syntheticManifest("SYNTHETIC", "private", domainsources.VisibilityPrivate), Name: "Private data"},
			"SYNTHETIC:public":  {DatasetManifest: syntheticManifest("SYNTHETIC", "public", domainsources.VisibilityPublic), Name: "Public data"},
		},
		artifacts:        make(map[string]domainsources.IngestResult),
		manualImports:    make(map[string]domainsources.ManualImport),
		manualImportRows: make(map[string][]domainsources.ManualImportRow),
		manualImportByID: make(map[string]string),
	}
}

func (repository *fakeRepository) RegisterSource(_ context.Context, source domainsources.DataSource, _ audit.Event) error {
	if _, exists := repository.sources[source.ID]; exists {
		return domainsources.ErrConflict
	}
	repository.sources[source.ID] = source
	return nil
}

func (repository *fakeRepository) RegisterDataset(_ context.Context, dataset domainsources.Dataset, _ audit.Event) error {
	datasetIdentity := dataset.SourceID + ":" + dataset.DatasetID
	if _, exists := repository.datasets[datasetIdentity]; exists {
		return domainsources.ErrConflict
	}
	if _, exists := repository.sources[dataset.SourceID]; !exists {
		return domainsources.ErrNotFound
	}
	repository.datasets[datasetIdentity] = dataset
	return nil
}

func (repository *fakeRepository) GetSource(_ context.Context, id string) (domainsources.DataSource, error) {
	source, exists := repository.sources[id]
	if !exists {
		return domainsources.DataSource{}, domainsources.ErrNotFound
	}
	return source, nil
}

func (repository *fakeRepository) ListSources(_ context.Context, afterID string, limit int) ([]domainsources.DataSource, time.Time, SourceCatalogCoverage, error) {
	repository.listSourceCalls++
	ids := make([]string, 0, len(repository.sources))
	for id := range repository.sources {
		if id > afterID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	items := make([]domainsources.DataSource, 0, limit)
	for _, id := range ids {
		if len(items) == limit {
			break
		}
		items = append(items, repository.sources[id])
	}
	coverage := SourceCatalogCoverage{SourceCount: int64(len(repository.sources))}
	for _, source := range repository.sources {
		if source.AdapterVerified {
			coverage.VerifiedAdapters++
		}
	}
	coverage.Unverified = coverage.SourceCount - coverage.VerifiedAdapters
	return items, time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC), coverage, nil
}

func (repository *fakeRepository) GetDataset(_ context.Context, sourceID, datasetID string) (domainsources.Dataset, error) {
	dataset, exists := repository.datasets[sourceID+":"+datasetID]
	if !exists {
		return domainsources.Dataset{}, domainsources.ErrNotFound
	}
	return dataset, nil
}

func (repository *fakeRepository) StoreArtifact(_ context.Context, artifact domainsources.RawArtifact, observation domainsources.Observation, access authorization.TenantAccess, _ audit.Event) (domainsources.IngestResult, error) {
	repository.storeCalls++
	repository.access = access
	for _, existing := range repository.artifacts {
		existingExternalID := existing.Artifact.ExternalKey
		artifactExternalID := artifact.ExternalKey
		if existing.Artifact.SourceID == artifact.SourceID && existing.Artifact.DatasetID == artifact.DatasetID &&
			existing.Artifact.TenantID == artifact.TenantID && existingExternalID == artifactExternalID &&
			existing.Artifact.ContentSHA256 == artifact.ContentSHA256 && existing.Observation.MappingVersion == observation.MappingVersion {
			existing.Duplicate = true
			return existing, nil
		}
	}
	artifact.Version = 1
	observation.Version = 1
	result := domainsources.IngestResult{Artifact: artifact, Observation: observation}
	repository.artifacts[artifact.ID] = result
	return result, nil
}

func (repository *fakeRepository) StoreObservation(_ context.Context, artifactID string, observation domainsources.Observation, access authorization.TenantAccess, _ audit.Event) (domainsources.Observation, bool, error) {
	repository.storeCalls++
	repository.access = access
	result, exists := repository.artifacts[artifactID]
	if !exists {
		return domainsources.Observation{}, false, domainsources.ErrNotFound
	}
	if result.Observation.MappingVersion == observation.MappingVersion {
		return result.Observation, true, nil
	}
	observation.ArtifactID = result.Artifact.ID
	observation.SourceID = result.Artifact.SourceID
	observation.DatasetID = result.Artifact.DatasetID
	observation.TenantID = result.Artifact.TenantID
	observation.Visibility = result.Artifact.Visibility
	observation.ExternalKey = result.Artifact.ExternalKey // gitleaks:allow (domain identifier, not a credential)
	observation.ContentSHA256 = result.Artifact.ContentSHA256
	observation.Version = result.Observation.Version + 1
	result.Observation = observation
	repository.artifacts[artifactID] = result
	return observation, false, nil
}

func (repository *fakeRepository) GetArtifact(_ context.Context, id string, access authorization.TenantAccess) (domainsources.IngestResult, error) {
	repository.getCalls++
	repository.access = access
	result, exists := repository.artifacts[id]
	if !exists || (!access.PlatformAdmin && !contains(access.TenantIDs, result.Artifact.TenantID) && result.Artifact.Visibility != domainsources.VisibilityPublic) {
		return domainsources.IngestResult{}, domainsources.ErrNotFound
	}
	return result, nil
}

func (repository *fakeRepository) StoreManualImport(
	_ context.Context,
	artifact domainsources.RawArtifact,
	manualImport domainsources.ManualImport,
	rows []domainsources.ManualImportRow,
	access authorization.TenantAccess,
	_ audit.Event,
) (domainsources.ManualImport, bool, error) {
	repository.manualImportCalls++
	repository.access = access
	key := strings.Join([]string{artifact.SourceID, artifact.DatasetID, artifact.TenantID, artifact.ContentSHA256, manualImport.MappingVersion}, ":")
	if existing, exists := repository.manualImports[key]; exists {
		if existing.ConfigSHA256 != manualImport.ConfigSHA256 {
			return domainsources.ManualImport{}, false, domainsources.ErrConflict
		}
		return existing, true, nil
	}
	manualImport.Artifact = artifact
	manualImport.ArtifactID = artifact.ID
	manualImport.CreatedAt = time.Now().UTC()
	repository.manualImports[key] = manualImport
	repository.manualImportRows[manualImport.ID] = rows
	repository.manualImportByID[manualImport.ID] = key
	return manualImport, false, nil
}

func (repository *fakeRepository) GetManualImport(_ context.Context, id string, access authorization.TenantAccess) (domainsources.ManualImport, error) {
	key, exists := repository.manualImportByID[id]
	if !exists {
		return domainsources.ManualImport{}, domainsources.ErrNotFound
	}
	result := repository.manualImports[key]
	repository.access = access
	if !access.PlatformAdmin && result.Visibility == domainsources.VisibilityPrivate &&
		!contains(access.TenantIDs, result.TenantID) {
		return domainsources.ManualImport{}, domainsources.ErrNotFound
	}
	return result, nil
}

func (repository *fakeRepository) CommitManualImport(_ context.Context, id string, access authorization.TenantAccess, _ audit.Event) (domainsources.ManualImport, error) {
	key, exists := repository.manualImportByID[id]
	if !exists {
		return domainsources.ManualImport{}, domainsources.ErrNotFound
	}
	result := repository.manualImports[key]
	repository.access = access
	if !access.PlatformAdmin && result.Visibility == domainsources.VisibilityPrivate &&
		!contains(access.TenantIDs, result.TenantID) {
		return domainsources.ManualImport{}, domainsources.ErrNotFound
	}
	if result.Status == "committed" {
		result.Duplicate = true
		return result, nil
	}
	if result.AcceptedCount == 0 {
		return domainsources.ManualImport{}, domainsources.ErrManualImportNotReady
	}
	result.Status = "committed"
	result.PublishedCount = result.AcceptedCount
	committedAt := time.Now().UTC()
	result.CommittedAt = &committedAt
	report := map[string]any{}
	if json.Unmarshal(result.Report, &report) != nil {
		return domainsources.ManualImport{}, domainsources.ErrInvalid
	}
	report["published_count"] = result.PublishedCount
	result.Report, _ = json.Marshal(report)
	repository.manualImports[key] = result
	return result, nil
}

type fakeBlobStore struct {
	maxBytes  int64
	content   map[string][]byte
	putCalls  int
	openCalls int
}

func (store *fakeBlobStore) MaxBytes() int64 { return store.maxBytes }

func (store *fakeBlobStore) Put(ctx context.Context, reader io.Reader) (domainsources.StoredBlob, error) {
	return store.PutValidated(ctx, reader, nil)
}

func (store *fakeBlobStore) PutValidated(_ context.Context, reader io.Reader, validate func(io.Reader) error) (domainsources.StoredBlob, error) {
	store.putCalls++
	content, err := io.ReadAll(io.LimitReader(reader, store.maxBytes+1))
	if err != nil {
		return domainsources.StoredBlob{}, err
	}
	if int64(len(content)) > store.maxBytes {
		return domainsources.StoredBlob{}, domainsources.ErrTooLarge
	}
	if len(content) == 0 {
		return domainsources.StoredBlob{}, domainsources.ErrEmptyArtifact
	}
	if validate != nil {
		if err := validate(bytes.NewReader(content)); err != nil {
			return domainsources.StoredBlob{}, err
		}
	}
	digest := sha256.Sum256(content)
	sha := hex.EncodeToString(digest[:])
	store.content[domainsources.StorageKey(sha)] = content
	return domainsources.StoredBlob{SHA256: sha, StorageKey: domainsources.StorageKey(sha), SizeBytes: int64(len(content))}, nil
}

func TestIngestBatchStoresSharedRawContentOnce(t *testing.T) {
	repository := newFakeRepository()
	blobs := &fakeBlobStore{maxBytes: 1024, content: make(map[string][]byte)}
	service := NewService(repository, blobs)
	serviceAccount := authorization.Principal{
		Subject: "fed01-worker", ClientID: "fed01-worker", ActorType: authorization.ActorServiceAccount,
		TenantIDs: []string{tenantA}, Roles: []authorization.Role{authorization.RoleSourceOperator},
		Scopes: []string{authorization.ScopeSourceSync, authorization.ScopeTenantRead},
	}
	first := uploadInput()
	first.ExternalKey = "batch-2025-1"
	first.Fields = []byte(`{"name":"first"}`)
	second := first
	second.ExternalKey = "batch-2025-2"
	second.Fields = []byte(`{"name":"second"}`)
	results, err := service.IngestBatch(context.Background(), serviceAccount, tenantA, "SYNTHETIC", "public",
		[]domainsources.UploadInput{first, second}, "application/json", strings.NewReader(`{"rows":[1,2]}`), audit.Event{
			Transport: "worker", ActorType: string(authorization.ActorServiceAccount),
		})
	if err != nil {
		t.Fatalf("IngestBatch() error = %v", err)
	}
	if len(results) != 2 || blobs.putCalls != 1 || repository.storeCalls != 2 {
		t.Fatalf("batch should store one raw blob and two observations: results=%d blob_writes=%d observations=%d", len(results), blobs.putCalls, repository.storeCalls)
	}
	if results[0].Artifact.StorageKey != results[1].Artifact.StorageKey || results[0].Observation.ContentSHA256 != results[1].Observation.ContentSHA256 {
		t.Fatalf("batch observations did not share raw content: %#v", results)
	}
}

func (store *fakeBlobStore) Open(_ context.Context, key string) (io.ReadCloser, error) {
	store.openCalls++
	content, exists := store.content[key]
	if !exists {
		return nil, domainsources.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(content)), nil
}

func TestRegisterSourceAndDatasetRequirePlatformAdminAndSourceSync(t *testing.T) {
	repository := newFakeRepository()
	service := newService(repository)
	operator := principal(authorization.RoleSourceOperator, tenantA)
	source := syntheticSource()
	if err := service.RegisterSource(context.Background(), operator, tenantA, source, audit.Event{}); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("source operator RegisterSource() error = %v, want denied", err)
	}
	admin := principal(authorization.RolePlatformAdmin, tenantA)
	if err := service.RegisterSource(context.Background(), admin, tenantA, source, audit.Event{}); err != nil {
		t.Fatalf("platform admin RegisterSource() error = %v", err)
	}
	dataset := domainsources.Dataset{DatasetManifest: syntheticManifest(source.ID, "registered-private", domainsources.VisibilityPrivate), Name: "Private dataset"}
	if err := service.RegisterDataset(context.Background(), admin, tenantA, dataset, audit.Event{}); err != nil {
		t.Fatalf("platform admin RegisterDataset() error = %v", err)
	}
	if _, err := service.GetDataset(context.Background(), principal(authorization.RoleTenantReader, tenantA), tenantA, source.ID, dataset.DatasetID); err != nil {
		t.Fatalf("tenant reader GetDataset() error = %v", err)
	}
}

func TestIngestRequiresSourceScopeAndTenantAuthorizationBeforeStorage(t *testing.T) {
	repository := newFakeRepository()
	service := newService(repository)
	input := uploadInput()
	operator := principal(authorization.RoleSourceOperator, tenantA)
	if _, err := service.Ingest(context.Background(), principal(authorization.RoleTenantReader, tenantA), tenantA, "SYNTHETIC", "private", input, "text/csv", strings.NewReader("key,value\n1,x\n"), audit.Event{}); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("reader Ingest() error = %v, want denied", err)
	}
	if _, err := service.Ingest(context.Background(), operator, tenantB, "SYNTHETIC", "private", input, "text/csv", strings.NewReader("key,value\n1,x\n"), audit.Event{}); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("cross-tenant Ingest() error = %v, want denied", err)
	}
	if repository.storeCalls != 0 {
		t.Fatalf("unauthorized writes reached repository %d times", repository.storeCalls)
	}
}

func TestIngestRecordsHashVersionsAndIsIdempotent(t *testing.T) {
	repository := newFakeRepository()
	service := newService(repository)
	operator := principal(authorization.RoleSourceOperator, tenantA)
	input := uploadInput()
	input.Metadata = []byte(`{"record_kind":"export_row"}`)
	input.Coverage = []byte(`{"period":"2026","complete":false}`)
	content := "municipality_ibge,amount\n4207304,12.50\n"
	first, err := service.Ingest(context.Background(), operator, tenantA, "SYNTHETIC", "private", input, "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil {
		t.Fatalf("first Ingest() error = %v", err)
	}
	if first.Artifact.ContentSHA256 == "" || first.Artifact.ContentSHA256 != first.Observation.ContentSHA256 || first.Artifact.Version != 1 || first.Observation.SchemaVersion != "v1" ||
		string(first.Observation.Metadata) != string(input.Metadata) || string(first.Observation.Coverage) != string(input.Coverage) {
		t.Fatalf("incomplete provenance result: %#v", first)
	}
	second, err := service.Ingest(context.Background(), operator, tenantA, "SYNTHETIC", "private", input, "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil || !second.Duplicate || second.Artifact.ID != first.Artifact.ID {
		t.Fatalf("duplicate Ingest() = %#v, error = %v", second, err)
	}
	if repository.access.TenantIDs[0] != tenantA {
		t.Fatalf("repository received tenant scope %#v", repository.access)
	}
	_, file, err := service.OpenArtifact(context.Background(), operator, first.Artifact.ID)
	if err != nil {
		t.Fatalf("OpenArtifact() error = %v", err)
	}
	defer file.Close()
	actual, err := io.ReadAll(file)
	if err != nil || string(actual) != content {
		t.Fatalf("OpenArtifact() = %q, error = %v", actual, err)
	}
}

func TestIngestDerivesAndVerifiesMunicipalityFromEveryCSVRow(t *testing.T) {
	operator := principal(authorization.RoleSourceOperator, tenantA)
	operator.MunicipalityIBGE = "4207304"

	t.Run("derives absent metadata from raw", func(t *testing.T) {
		repository := newFakeRepository()
		input := uploadInput()
		input.Fields = []byte(`{"name":"Imbituba"}`)
		result, err := newService(repository).Ingest(context.Background(), operator, tenantA, "SYNTHETIC", "private", input,
			"text/csv", strings.NewReader("municipality_ibge,name\n4207304,Imbituba\n"), audit.Event{})
		if err != nil {
			t.Fatalf("Ingest() error = %v", err)
		}
		if result.Artifact.MunicipalityIBGE != "4207304" || result.Observation.MunicipalityIBGE != "4207304" ||
			string(result.Observation.Fields) != `{"municipality_ibge":"4207304","name":"Imbituba"}` {
			t.Fatalf("municipality was not derived from raw CSV: artifact=%#v observation=%#v", result.Artifact, result.Observation)
		}
	})

	for _, test := range []struct {
		name    string
		content string
	}{
		{name: "metadata disagrees with raw", content: "municipality_ibge,name\n4305108,Other city\n"},
		{name: "raw mixes municipalities", content: "municipality_ibge,name\n4207304,Imbituba\n4305108,Other city\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			repository := newFakeRepository()
			_, err := newService(repository).Ingest(context.Background(), operator, tenantA, "SYNTHETIC", "private", uploadInput(),
				"text/csv", strings.NewReader(test.content), audit.Event{})
			if !errors.Is(err, domainsources.ErrInvalid) {
				t.Fatalf("Ingest() error = %v, want invalid raw classification", err)
			}
			if repository.storeCalls != 0 {
				t.Fatalf("invalid raw reached repository %d times", repository.storeCalls)
			}
		})
	}
}

func TestMunicipalityCSVRecordMemoryBound(t *testing.T) {
	validRows := strings.Repeat("4207304,Imbituba\n", 10_000)
	municipality, found, err := municipalityFromCSV(strings.NewReader("municipality_ibge,name\n" + validRows))
	if err != nil || !found || municipality != "4207304" {
		t.Fatalf("municipalityFromCSV() = %q, %v, %v; want bounded streaming parse", municipality, found, err)
	}
	multiline := "municipality_ibge,name\n4207304,\"Imbituba\nSC\"\n"
	if municipality, found, err = municipalityFromCSV(strings.NewReader(multiline)); err != nil || !found || municipality != "4207304" {
		t.Fatalf("municipalityFromCSV() multiline = %q, %v, %v; want valid bounded parse", municipality, found, err)
	}

	largeRecord := "municipality_ibge,name\n4207304," + strings.Repeat("x", maxCSVRecordBytes) + "\n"
	if _, _, err := municipalityFromCSV(strings.NewReader(largeRecord)); !errors.Is(err, domainsources.ErrInvalid) {
		t.Fatalf("municipalityFromCSV() oversized record error = %v, want invalid", err)
	}
	largeUnclassifiedRecord := "name\n" + strings.Repeat("x", maxCSVRecordBytes) + "\n"
	if _, found, err := municipalityFromCSV(strings.NewReader(largeUnclassifiedRecord)); !errors.Is(err, domainsources.ErrInvalid) || found {
		t.Fatalf("municipalityFromCSV() unclassified oversized record = found %v, error %v; want invalid", found, err)
	}
	if _, err := reprocessCSV(strings.NewReader(largeUnclassifiedRecord), map[string]string{"name": "name"}); !errors.Is(err, domainsources.ErrInvalid) {
		t.Fatalf("reprocessCSV() oversized record error = %v, want invalid", err)
	}
}

func TestIngestWaitsForBoundedSlotAndHonorsCancellation(t *testing.T) {
	repository := newFakeRepository()
	service := newService(repository)
	service.artifactSlots = make(chan struct{}, 1)
	service.artifactSlots <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := service.Ingest(ctx, principal(authorization.RoleSourceOperator, tenantA), tenantA,
		"SYNTHETIC", "private", uploadInput(), "text/csv", strings.NewReader("municipality_ibge,name\n4207304,Imbituba\n"), audit.Event{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Ingest() error = %v, want canceled while waiting for bounded artifact-work slot", err)
	}
	if repository.storeCalls != 0 {
		t.Fatalf("canceled ingest stored %d artifacts", repository.storeCalls)
	}
}

func TestArtifactWorkSlotsEnforceCapacityAndRelease(t *testing.T) {
	service := NewService(newFakeRepository(), &fakeBlobStore{maxBytes: 1024, content: make(map[string][]byte)})
	releases := make([]func(), MaxConcurrentArtifactOperations)
	for i := range releases {
		release, err := service.acquireArtifactSlot(context.Background())
		if err != nil {
			t.Fatalf("acquireArtifactSlot() #%d error = %v", i, err)
		}
		releases[i] = release
	}
	if got := len(service.artifactSlots); got != MaxConcurrentArtifactOperations {
		t.Fatalf("occupied artifact slots = %d, want %d", got, MaxConcurrentArtifactOperations)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.acquireArtifactSlot(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("acquireArtifactSlot() error = %v, want cancellation at capacity", err)
	}
	for _, release := range releases {
		release()
	}
	release, err := service.acquireArtifactSlot(context.Background())
	if err != nil {
		t.Fatalf("acquireArtifactSlot() after release error = %v", err)
	}
	release()
}

func TestArtifactWorkSlotWaitTimesOutAtCapacity(t *testing.T) {
	service := NewService(newFakeRepository(), &fakeBlobStore{maxBytes: 1024, content: make(map[string][]byte)})
	service.artifactSlots = make(chan struct{}, 1)
	service.artifactSlots <- struct{}{}
	if _, err := service.acquireArtifactSlotWithWait(context.Background(), time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("acquireArtifactSlotWithWait() error = %v, want deadline exceeded", err)
	}
	if got := len(service.artifactSlots); got != 1 {
		t.Fatalf("timed out acquisition changed slot occupancy to %d, want 1", got)
	}
}

func TestReprocessWaitsForBoundedSlotAndHonorsCancellation(t *testing.T) {
	repository := newFakeRepository()
	blobs := &fakeBlobStore{maxBytes: 1024, content: make(map[string][]byte)}
	service := NewService(repository, blobs)
	operator := principal(authorization.RoleSourceOperator, tenantA)
	first, err := service.Ingest(context.Background(), operator, tenantA, "SYNTHETIC", "private", uploadInput(),
		"text/csv", strings.NewReader("municipality_ibge,name\n4207304,Imbituba\n"), audit.Event{})
	if err != nil {
		t.Fatalf("seed Ingest() error = %v", err)
	}
	service.artifactSlots = make(chan struct{}, 1)
	service.artifactSlots <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	input := domainsources.ReprocessInput{MappingVersion: "mapping-v2", ColumnMap: map[string]string{"name": "name"}}
	if _, err := service.Reprocess(ctx, operator, tenantA, first.Artifact.ID, input, audit.Event{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Reprocess() error = %v, want canceled while waiting for bounded work slot", err)
	}
	if blobs.openCalls != 0 {
		t.Fatalf("canceled reprocess opened raw content %d times", blobs.openCalls)
	}
}

func TestReprocessReadsVerifiedRawAndAppendsMappingVersionIdempotently(t *testing.T) {
	repository := newFakeRepository()
	blobs := &fakeBlobStore{maxBytes: 1024, content: make(map[string][]byte)}
	service := NewService(repository, blobs)
	operator := principal(authorization.RoleSourceOperator, tenantA)
	content := "municipality_ibge,amount\n4207304,12.50\n"
	first, err := service.Ingest(context.Background(), operator, tenantA, "SYNTHETIC", "private", uploadInput(), "text/csv", strings.NewReader(content), audit.Event{})
	if err != nil {
		t.Fatalf("initial Ingest() error = %v", err)
	}
	input := domainsources.ReprocessInput{
		MappingVersion: "mapping-v2", ColumnMap: map[string]string{"municipality_ibge": "municipality_ibge", "amount": "amount"},
	}
	result, err := service.Reprocess(context.Background(), operator, tenantA, first.Artifact.ID, input, audit.Event{})
	if err != nil {
		t.Fatalf("Reprocess() error = %v", err)
	}
	if result.Duplicate || result.Artifact.ID != first.Artifact.ID || result.Observation.Version != 2 ||
		result.Observation.MappingVersion != input.MappingVersion || result.Observation.ContentSHA256 != first.Artifact.ContentSHA256 ||
		string(result.Observation.Fields) != `{"amount":"12.50","municipality_ibge":"4207304"}` ||
		blobs.openCalls != 1 {
		t.Fatalf("Reprocess() did not append a version from the verified raw artifact: result=%#v openCalls=%d", result, blobs.openCalls)
	}
	duplicate, err := service.Reprocess(context.Background(), operator, tenantA, first.Artifact.ID, input, audit.Event{})
	if err != nil || !duplicate.Duplicate || duplicate.Observation.Version != 2 {
		t.Fatalf("duplicate Reprocess() = %#v, error = %v", duplicate, err)
	}
	if _, err := service.Reprocess(context.Background(), principal(authorization.RoleTenantReader, tenantA), tenantA, first.Artifact.ID, input, audit.Event{}); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("reader Reprocess() error = %v, want denied", err)
	}
}

func TestReprocessRejectsUnsupportedFormatsAndMultipleRows(t *testing.T) {
	for _, test := range []struct {
		name        string
		contentType string
		content     string
		want        error
	}{
		{name: "json", contentType: "application/json", content: `{"municipality_ibge":"4207304"}`, want: domainsources.ErrReprocessUnsupported},
		{name: "multi-row csv", contentType: "text/csv", content: "municipality_ibge,amount\n4207304,1\n4207304,2\n", want: domainsources.ErrReprocessUnsupported},
		{name: "missing mapped column", contentType: "text/csv", content: "municipality_ibge,amount\n4207304,1\n", want: domainsources.ErrInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			repository := newFakeRepository()
			blobs := &fakeBlobStore{maxBytes: 1024, content: make(map[string][]byte)}
			service := NewService(repository, blobs)
			operator := principal(authorization.RoleSourceOperator, tenantA)
			input := uploadInput()
			if test.contentType != "text/csv" {
				input.Fields = []byte(`{}`)
			}
			first, err := service.Ingest(context.Background(), operator, tenantA, "SYNTHETIC", "private", input, test.contentType, strings.NewReader(test.content), audit.Event{})
			if err != nil {
				t.Fatalf("initial Ingest() error = %v", err)
			}
			_, err = service.Reprocess(context.Background(), operator, tenantA, first.Artifact.ID,
				domainsources.ReprocessInput{MappingVersion: "mapping-v2", ColumnMap: map[string]string{"absent": "target"}}, audit.Event{})
			if !errors.Is(err, test.want) {
				t.Fatalf("Reprocess() error = %v, want %v", err, test.want)
			}
			if repository.storeCalls != 1 {
				t.Fatalf("rejected reprocess reached repository; storeCalls=%d", repository.storeCalls)
			}
		})
	}
}

func TestMunicipalityClaimRestrictsSourceWritesAndArtifactReads(t *testing.T) {
	repository := newFakeRepository()
	service := newService(repository)
	operator := principal(authorization.RoleSourceOperator, tenantA)
	operator.MunicipalityIBGE = "4305108"
	if _, err := service.Ingest(context.Background(), operator, tenantA, "SYNTHETIC", "private", uploadInput(), "text/csv", strings.NewReader("municipality_ibge,name\n4207304,Imbituba\n"), audit.Event{}); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("out-of-municipality Ingest() error = %v, want denied", err)
	}
	if repository.storeCalls != 0 {
		t.Fatalf("out-of-municipality write reached repository %d times", repository.storeCalls)
	}
	first, err := service.Ingest(context.Background(), principal(authorization.RoleSourceOperator, tenantA), tenantA,
		"SYNTHETIC", "private", uploadInput(), "text/csv", strings.NewReader("municipality_ibge,name\n4207304,Imbituba\n"), audit.Event{})
	if err != nil {
		t.Fatalf("in-scope Ingest() error = %v", err)
	}
	reader := principal(authorization.RoleTenantReader, tenantA)
	reader.MunicipalityIBGE = "4305108"
	if _, err := service.GetArtifact(context.Background(), reader, first.Artifact.ID); !errors.Is(err, domainsources.ErrNotFound) {
		t.Fatalf("out-of-municipality GetArtifact() error = %v, want not found", err)
	}
}

func TestGetArtifactAuthorizesBeforeRepositoryLookup(t *testing.T) {
	repository := newFakeRepository()
	service := NewService(repository, &fakeBlobStore{maxBytes: 1024, content: make(map[string][]byte)})
	principalWithoutReadScope := authorization.Principal{
		Subject: "r007-test-user", ActorType: authorization.ActorUser, TenantIDs: []string{tenantA},
		Roles: []authorization.Role{authorization.RoleSourceOperator}, Scopes: []string{authorization.ScopeSourceSync},
	}
	if _, err := service.GetArtifact(context.Background(), principalWithoutReadScope, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("GetArtifact() error = %v, want denial", err)
	}
	if repository.getCalls != 0 {
		t.Fatalf("unauthorized principal triggered %d repository lookups", repository.getCalls)
	}
}

func TestPublicDatasetWritesRequireAdminOrScopedSourceIngestor(t *testing.T) {
	repository := newFakeRepository()
	service := newService(repository)
	input := uploadInput()
	input.Fields = []byte(`{}`)
	operator := principal(authorization.RoleSourceOperator, tenantA)
	if _, err := service.Ingest(context.Background(), operator, tenantA, "SYNTHETIC", "public", input, "application/octet-stream", strings.NewReader("public"), audit.Event{}); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("source operator public Ingest() error = %v, want denied", err)
	}
	admin := principal(authorization.RolePlatformAdmin, tenantA)
	result, err := service.Ingest(context.Background(), admin, tenantA, "SYNTHETIC", "public", input, "application/octet-stream", strings.NewReader("public"), audit.Event{})
	if err != nil {
		t.Fatalf("platform admin public Ingest() error = %v", err)
	}
	if result.Artifact.TenantID != "" || result.Observation.TenantID != "" {
		t.Fatalf("public data was attached to a tenant: artifact=%q observation=%q", result.Artifact.TenantID, result.Observation.TenantID)
	}
	serviceAccount := authorization.Principal{
		Subject: "fed01-worker", ClientID: "fed01-worker", ActorType: authorization.ActorServiceAccount,
		TenantIDs: []string{tenantA}, Roles: []authorization.Role{authorization.RoleSourceOperator},
		Scopes: []string{authorization.ScopeSourceSync, authorization.ScopeTenantRead},
	}
	workerInput := input
	workerInput.ExternalKey = "worker-2025-record"
	workerResult, err := service.Ingest(context.Background(), serviceAccount, tenantA, "SYNTHETIC", "public", workerInput,
		"application/octet-stream", strings.NewReader("public source row"), audit.Event{})
	if err != nil {
		t.Fatalf("scoped source ingestion service account public Ingest() error = %v", err)
	}
	if workerResult.Artifact.TenantID != "" || workerResult.Observation.TenantID != "" || !repository.access.PublicSourceIngestor {
		t.Fatalf("service-account public ingestion had incorrect scope: result=%#v access=%#v", workerResult, repository.access)
	}
	if _, err := service.GetArtifact(context.Background(), principal(authorization.RoleTenantReader, tenantB), result.Artifact.ID); err != nil {
		t.Fatalf("public artifact was not visible to another authorized tenant: %v", err)
	}
	adminWithoutTenant := authorization.Principal{
		Subject: "r007-platform-admin", ActorType: authorization.ActorUser,
		Roles:  []authorization.Role{authorization.RolePlatformAdmin},
		Scopes: []string{authorization.ScopeTenantRead, authorization.ScopeSourceSync},
	}
	if _, err := service.GetArtifact(context.Background(), adminWithoutTenant, result.Artifact.ID); err != nil {
		t.Fatalf("platform admin without a tenant claim could not read a public artifact: %v", err)
	}
}

func TestPlatformAdminServiceAccountCannotUseArtifactReadBypass(t *testing.T) {
	repository := newFakeRepository()
	service := NewService(repository, &fakeBlobStore{maxBytes: 1024, content: make(map[string][]byte)})
	adminServiceAccount := authorization.Principal{
		Subject: "r007-service-account", ActorType: authorization.ActorServiceAccount,
		TenantIDs: []string{tenantA}, Roles: []authorization.Role{authorization.RolePlatformAdmin},
		Scopes: []string{authorization.ScopeTenantRead},
	}
	if _, err := service.GetArtifact(context.Background(), adminServiceAccount, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("service-account platform admin GetArtifact() error = %v, want denied", err)
	}
	if repository.getCalls != 0 {
		t.Fatalf("denied service account caused %d artifact lookups", repository.getCalls)
	}
}

func TestListSourcesUsesFundingReadAndStableCursorWithoutMetadata(t *testing.T) {
	repository := newFakeRepository()
	for _, id := range []string{"SYNTHETIC-A", "SYNTHETIC-B", "SYNTHETIC-C"} {
		source := syntheticSource()
		source.ID = id
		source.Metadata = []byte(`{"private":"must not be returned"}`)
		repository.sources[id] = source
	}
	service := newService(repository)
	reader := authorization.Principal{
		Subject: "public-reader", ActorType: authorization.ActorUser, TenantIDs: []string{tenantA},
		Roles: []authorization.Role{authorization.RolePublicReader}, Scopes: []string{authorization.ScopeFundingRead},
	}
	first, err := service.ListSources(context.Background(), reader, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 2 || first.Items[0].ID != "SYNTHETIC-A" || first.Items[1].ID != "SYNTHETIC-B" || first.NextCursor == "" || first.AsOf.IsZero() ||
		first.Coverage.SourceCount != 3 || first.Coverage.VerifiedAdapters+first.Coverage.Unverified != first.Coverage.SourceCount {
		t.Fatalf("unexpected first source page: %#v", first)
	}
	if len(first.Items[0].Metadata) != 0 {
		t.Fatalf("source metadata escaped the public catalog page: %s", first.Items[0].Metadata)
	}
	second, err := service.ListSources(context.Background(), reader, 2, first.NextCursor)
	if err != nil || len(second.Items) != 1 || second.Items[0].ID != "SYNTHETIC-C" || second.NextCursor != "" {
		t.Fatalf("source cursor did not continue deterministically: page=%#v err=%v", second, err)
	}
	if repository.listSourceCalls != 2 {
		t.Fatalf("repository calls = %d, want 2", repository.listSourceCalls)
	}
}

func TestListSourcesRejectsMissingScopeAndInvalidCursorBeforeStore(t *testing.T) {
	repository := newFakeRepository()
	service := newService(repository)
	reader := authorization.Principal{
		Subject: "tenant-reader", ActorType: authorization.ActorUser, TenantIDs: []string{tenantA},
		Roles: []authorization.Role{authorization.RoleTenantReader}, Scopes: []string{authorization.ScopeTenantRead},
	}
	if _, err := service.ListSources(context.Background(), reader, 50, ""); !errors.Is(err, authorization.ErrDenied) {
		t.Fatalf("missing funding:read scope error = %v, want denied", err)
	}
	reader.Scopes = []string{authorization.ScopeFundingRead}
	if _, err := service.ListSources(context.Background(), reader, 50, "not-a-cursor"); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("malformed cursor error = %v, want invalid cursor", err)
	}
	if _, err := service.ListSources(context.Background(), reader, MaxSourcePageSize+1, ""); !errors.Is(err, domainsources.ErrInvalid) {
		t.Fatalf("oversized page error = %v, want invalid request", err)
	}
	if repository.listSourceCalls != 0 {
		t.Fatalf("unauthorized or invalid reads reached repository %d times", repository.listSourceCalls)
	}
}

func newService(repository *fakeRepository) Service {
	return NewService(repository, &fakeBlobStore{maxBytes: 1024, content: make(map[string][]byte)})
}

func principal(role authorization.Role, tenantID string) authorization.Principal {
	return authorization.Principal{
		Subject: "r007-test-user", ActorType: authorization.ActorUser, TenantIDs: []string{tenantID},
		Roles: []authorization.Role{role}, Scopes: []string{authorization.ScopeSourceSync, authorization.ScopeTenantRead},
	}
}

func syntheticSource() domainsources.DataSource {
	return domainsources.DataSource{
		ID: "SYNTHETIC", Name: "Synthetic source", Scope: "municipal", DiscoveryStatus: "P",
		OfficialURL: "https://example.invalid/source", ProposedMethod: "manual", Metadata: []byte(`{"synthetic":true}`),
	}
}

func syntheticManifest(sourceID, datasetID string, visibility domainsources.Visibility) domainsources.DatasetManifest {
	return domainsources.DatasetManifest{
		SourceID: sourceID, DatasetID: datasetID, AdapterVersion: "manual-v1", SchemaVersion: "v1",
		AuthRef: "none", Coverage: []byte(`{"status":"not_verified"}`), PaginationType: "manual",
		Cadence: "manual", Keys: []string{"external_key"}, SourceTimezone: "UTC",
		License: "synthetic-only", Visibility: visibility,
	}
}

func uploadInput() domainsources.UploadInput {
	return domainsources.UploadInput{
		ExternalKey: "sample-2026", ObservedAt: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
		MappingVersion: "mapping-v1", EntityType: "document", Fields: []byte(`{"municipality_ibge":"4207304"}`),
		Locator: []byte(`{"row":2}`),
	}
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
