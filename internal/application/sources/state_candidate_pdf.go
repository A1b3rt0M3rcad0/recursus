package sources

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
)

type doePDFFields struct {
	ActID           string `json:"act_id,omitempty"`
	ActType         string `json:"act_type,omitempty"`
	InstrumentCode  string `json:"instrument_code,omitempty"`
	DocumentURL     string `json:"document_url"`
	Edition         string `json:"edition"`
	PageNumber      string `json:"page_number"`
	PublicationDate string `json:"publication_date,omitempty"`
}

func (service Service) ingestDOEManualPDF(
	ctx context.Context,
	principal authorization.Principal,
	tenantID string,
	dataset domainsources.Dataset,
	input domainsources.UploadInput,
	content io.Reader,
	event audit.Event,
) ([]domainsources.IngestResult, error) {
	if principal.MunicipalityIBGE != "" {
		return nil, authorization.ErrDenied
	}
	if ctx == nil || content == nil || service.repository == nil || service.blobs == nil ||
		service.stateCandidateValidator == nil || input.EntityType != "document" || input.MappingVersion != "doe-pdf-candidate-v1" {
		return nil, domainsources.ErrInvalid
	}
	inspector, ok := service.stateCandidateValidator.(StateCandidatePDFInspector)
	if !ok {
		return nil, domainsources.ErrInvalid
	}
	var fields doePDFFields
	decoder := json.NewDecoder(bytes.NewReader(input.Fields))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&fields) != nil || decoder.Decode(new(any)) != io.EOF || strings.TrimSpace(fields.DocumentURL) == "" ||
		strings.TrimSpace(fields.Edition) == "" || strings.TrimSpace(fields.PageNumber) == "" {
		return nil, domainsources.ErrInvalid
	}
	if len(fields.ActID) > 256 || len(fields.ActType) > 128 || len(fields.InstrumentCode) > 128 ||
		strings.IndexFunc(fields.ActID+fields.ActType+fields.InstrumentCode, unicode.IsControl) >= 0 {
		return nil, domainsources.ErrInvalid
	}
	if fields.PublicationDate != "" {
		if _, err := time.Parse("2006-01-02", fields.PublicationDate); err != nil {
			return nil, domainsources.ErrInvalid
		}
	}
	release, err := service.acquireArtifactSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	inspection, err := inspector.InspectPDF(ctx, StateCandidatePDFInput{
		SourceURL: input.SourceURL, DocumentURL: fields.DocumentURL, Edition: fields.Edition,
		PageNumber: fields.PageNumber, CapturedAt: input.ObservedAt,
	}, content, func(ctx context.Context, mediaType string, reader io.Reader) (domainsources.StoredBlob, error) {
		if mediaType != "application/pdf" {
			return domainsources.StoredBlob{}, domainsources.ErrInvalid
		}
		return service.blobs.Put(ctx, reader)
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, domainsources.ErrTooLarge) {
			return nil, err
		}
		return nil, domainsources.ErrInvalid
	}
	if inspection.StorageKey != domainsources.StorageKey(inspection.OriginalPDFSHA256) ||
		inspection.OriginalPDFBytes < 1 || inspection.ExtractionStatus != "TEXT_UNAVAILABLE" ||
		inspection.AutomatedExtractionValidated || inspection.ValueAttribution != "UNATTRIBUTED" {
		return nil, domainsources.ErrInvalid
	}
	artifactID, err := newUUID()
	if err != nil {
		return nil, err
	}
	observationID, err := newUUID()
	if err != nil {
		return nil, err
	}
	identity := "document\x00" + strings.Join([]string{inspection.DocumentURL, inspection.Edition, inspection.PageNumber}, "\x00")
	if strings.TrimSpace(fields.ActID) != "" {
		identity = "act\x00" + strings.TrimSpace(fields.ActID)
	}
	digest := sha256.Sum256([]byte(identity))
	externalKey := "SC-04:pdf:" + hex.EncodeToString(digest[:])
	referenceDates := map[string]string{}
	if fields.PublicationDate != "" {
		referenceDates["publication_date"] = fields.PublicationDate
	}
	observationFields, err := json.Marshal(map[string]any{
		"act_id": strings.TrimSpace(fields.ActID), "act_type": strings.TrimSpace(fields.ActType),
		"instrument_code": strings.TrimSpace(fields.InstrumentCode), "document_url": inspection.DocumentURL,
		"edition": inspection.Edition, "page_number": inspection.PageNumber,
		"pdf_sha256": inspection.OriginalPDFSHA256, "pdf_size_bytes": inspection.OriginalPDFBytes,
		"extraction_status": inspection.ExtractionStatus, "automated_extraction_validated": inspection.AutomatedExtractionValidated,
		"value_attribution_status": inspection.ValueAttribution, "reference_dates": referenceDates,
	})
	if err != nil {
		return nil, domainsources.ErrInvalid
	}
	metadata, err := json.Marshal(map[string]any{
		"candidate_type": "document_evidence_candidate", "layout_version": "candidate-v1",
		"source_schema_verified": false, "completeness": "unknown",
		"extraction_status": inspection.ExtractionStatus, "automated_extraction_validated": inspection.AutomatedExtractionValidated,
		"value_attribution_status": inspection.ValueAttribution,
	})
	if err != nil {
		return nil, domainsources.ErrInvalid
	}
	coverage := json.RawMessage(`{"verified":false,"completeness":"unknown"}`)
	artifactMetadata := input.ResponseMetadata
	if len(artifactMetadata) == 0 {
		artifactMetadata = json.RawMessage(`{}`)
	}
	sourceVersion := input.SourceVersion
	if sourceVersion == "" {
		sourceVersion = "candidate-v1"
	}
	fetchedAt := time.Now().UTC()
	artifact := domainsources.RawArtifact{
		ID: artifactID, SourceID: "SC-04", DatasetID: "atos_portarias", TenantID: tenantID,
		Visibility: dataset.Visibility, ExternalKey: externalKey,
		ContentSHA256: inspection.OriginalPDFSHA256, StorageKey: inspection.StorageKey,
		ContentType: "application/pdf", SizeBytes: inspection.OriginalPDFBytes,
		SourceURL: input.SourceURL, SourceVersion: sourceVersion,
		Metadata: artifactMetadata, Version: 1, FetchedAt: fetchedAt,
	}
	artifactTenantID := tenantID
	if dataset.Visibility == domainsources.VisibilityPublic {
		artifactTenantID = ""
		artifact.TenantID = ""
	}
	observation := domainsources.Observation{
		ID: observationID, ArtifactID: artifactID, SourceID: artifact.SourceID, DatasetID: artifact.DatasetID,
		TenantID: artifactTenantID, Visibility: dataset.Visibility, ExternalKey: externalKey,
		ObservedAt: input.ObservedAt.UTC(), ContentSHA256: inspection.OriginalPDFSHA256,
		SchemaVersion: dataset.SchemaVersion, MappingVersion: "doe-pdf-candidate-v1", EntityType: "document",
		Metadata: metadata, Coverage: coverage, Fields: observationFields, Version: 1,
	}
	if artifact.Validate() != nil || observation.Validate() != nil {
		return nil, domainsources.ErrInvalid
	}
	result, err := service.repository.StoreArtifact(ctx, artifact, observation, principal.TenantAccess(), allowedMutationEvent(event, artifactID))
	if err != nil {
		return nil, err
	}
	return []domainsources.IngestResult{result}, nil
}
