package postgres

import (
	"testing"

	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

func TestManualImportArtifactReuseRequiresMatchingParserProvenance(t *testing.T) {
	requested := domainsources.RawArtifact{
		SourceID: "SMOKE-SOURCE", DatasetID: "manual", TenantID: "11111111-1111-4111-8111-111111111111",
		Visibility: domainsources.VisibilityPrivate, MunicipalityIBGE: "4207304", ExternalKey: "manual-import:abc",
		ContentSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		StorageKey:    "sha256/aa/aa/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ContentType:   "text/csv", SizeBytes: 64, SourceURL: "https://example.invalid/export", SourceVersion: "rev-1",
		Metadata: []byte(`{"status":"synthetic"}`),
	}
	if !manualImportArtifactMatches(requested, requested) {
		t.Fatal("identical artifact provenance did not match")
	}

	tests := []struct {
		name   string
		mutate func(*domainsources.RawArtifact)
	}{
		{name: "content type", mutate: func(artifact *domainsources.RawArtifact) { artifact.ContentType = "application/json" }},
		{name: "municipality", mutate: func(artifact *domainsources.RawArtifact) { artifact.MunicipalityIBGE = "4305108" }},
		{name: "size", mutate: func(artifact *domainsources.RawArtifact) { artifact.SizeBytes++ }},
		{name: "source URL", mutate: func(artifact *domainsources.RawArtifact) { artifact.SourceURL = "https://example.invalid/other" }},
		{name: "source version", mutate: func(artifact *domainsources.RawArtifact) { artifact.SourceVersion = "rev-2" }},
		{name: "response metadata", mutate: func(artifact *domainsources.RawArtifact) { artifact.Metadata = []byte(`{"status":"other"}`) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			existing := requested
			test.mutate(&existing)
			if manualImportArtifactMatches(existing, requested) {
				t.Fatalf("artifact with mismatched %s was reused", test.name)
			}
		})
	}
}

func TestManualImportArtifactMetadataComparisonIgnoresJSONFormatting(t *testing.T) {
	if !manualImportJSONValuesEqual([]byte(`{"source":"manual","version":1}`), []byte("{ \"version\": 1, \"source\": \"manual\" }")) {
		t.Fatal("semantically equal metadata was treated as different")
	}
	if manualImportJSONValuesEqual([]byte(`{"sequence":9007199254740993}`), []byte(`{"sequence":9007199254740992}`)) {
		t.Fatal("distinct large integer metadata values were treated as equal")
	}
}
