package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	sourceapplication "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/gin-gonic/gin"
)

const (
	defaultMaxArtifactBytes = int64(10 << 20)
	maxMetadataBytes        = int64(64 << 10)
	maxMultipartOverhead    = int64(128 << 10)
)

var sourceArtifactWorkSlots = make(chan struct{}, sourceapplication.MaxConcurrentArtifactOperations)

type SourceArtifactService interface {
	MaxUploadBytes() int64
	RegisterSource(context.Context, authorization.Principal, string, domainsources.DataSource, audit.Event) error
	RegisterDataset(context.Context, authorization.Principal, string, domainsources.Dataset, audit.Event) error
	AuthorizeIngest(context.Context, authorization.Principal, string, string, string) error
	GetSource(context.Context, authorization.Principal, string, string) (domainsources.DataSource, error)
	GetDataset(context.Context, authorization.Principal, string, string, string) (domainsources.Dataset, error)
	Ingest(context.Context, authorization.Principal, string, string, string, domainsources.UploadInput, string, io.Reader, audit.Event) (domainsources.IngestResult, error)
	Reprocess(context.Context, authorization.Principal, string, string, domainsources.ReprocessInput, audit.Event) (domainsources.IngestResult, error)
	GetArtifact(context.Context, authorization.Principal, string) (domainsources.IngestResult, error)
	OpenArtifact(context.Context, authorization.Principal, string) (domainsources.RawArtifact, io.ReadCloser, error)
}

func registerSourceRoutes(router *gin.Engine, verifier TokenVerifier, sourceService SourceArtifactService, auditSink audit.Sink) {
	router.POST("/v1/sources", authenticatedRequest(verifier, auditSink, "source.register", "source"), func(c *gin.Context) {
		var source domainsources.DataSource
		if err := decodeJSON(c, &source, maxMetadataBytes); err != nil {
			writeSourceError(c, auditSink, "source.register", "source", requestTenantID(c), "", domainsources.ErrInvalid)
			return
		}
		tenantID := requestTenantID(c)
		if err := sourceService.RegisterSource(c.Request.Context(), principalFromContext(c), tenantID, source,
			allowedResourceEvent(c, "source.register", "source", tenantID)); err != nil {
			writeSourceError(c, auditSink, "source.register", "source", tenantID, "", err)
			return
		}
		c.JSON(http.StatusCreated, source)
	})
	router.GET("/v1/sources/:sourceID", authenticatedRequest(verifier, auditSink, "source.read", "source"), func(c *gin.Context) {
		tenantID := requestTenantID(c)
		source, err := sourceService.GetSource(c.Request.Context(), principalFromContext(c), tenantID, c.Param("sourceID"))
		if err != nil {
			writeSourceError(c, auditSink, "source.read", "source", tenantID, "", err)
			return
		}
		if !recordResourceEvent(c, auditSink, "source.read", "source", tenantID, "", audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		source.Metadata = nil
		c.JSON(http.StatusOK, source)
	})
	router.POST("/v1/sources/:sourceID/datasets", authenticatedRequest(verifier, auditSink, "dataset.register", "dataset"), func(c *gin.Context) {
		var dataset domainsources.Dataset
		if err := decodeJSON(c, &dataset, maxMetadataBytes); err != nil {
			writeSourceError(c, auditSink, "dataset.register", "dataset", requestTenantID(c), "", domainsources.ErrInvalid)
			return
		}
		dataset.SourceID = c.Param("sourceID")
		tenantID := requestTenantID(c)
		if err := sourceService.RegisterDataset(c.Request.Context(), principalFromContext(c), tenantID, dataset,
			allowedResourceEvent(c, "dataset.register", "dataset", tenantID)); err != nil {
			writeSourceError(c, auditSink, "dataset.register", "dataset", tenantID, "", err)
			return
		}
		c.JSON(http.StatusCreated, dataset)
	})
	router.GET("/v1/sources/:sourceID/datasets/:datasetID", authenticatedRequest(verifier, auditSink, "dataset.read", "dataset"), func(c *gin.Context) {
		tenantID := requestTenantID(c)
		dataset, err := sourceService.GetDataset(c.Request.Context(), principalFromContext(c), tenantID, c.Param("sourceID"), c.Param("datasetID"))
		if err != nil {
			writeSourceError(c, auditSink, "dataset.read", "dataset", tenantID, "", err)
			return
		}
		if !recordResourceEvent(c, auditSink, "dataset.read", "dataset", tenantID, "", audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		dataset.Metadata = nil
		c.JSON(http.StatusOK, dataset)
	})
	router.POST("/v1/sources/:sourceID/datasets/:datasetID/artifacts", authenticatedRequest(verifier, auditSink, "artifact.write", "raw_artifact"), func(c *gin.Context) {
		tenantID := requestTenantID(c)
		if err := sourceService.AuthorizeIngest(c.Request.Context(), principalFromContext(c), tenantID, c.Param("sourceID"), c.Param("datasetID")); err != nil {
			writeSourceError(c, auditSink, "artifact.write", "raw_artifact", tenantID, "", err)
			return
		}
		releaseWorkSlot, acquired := acquireArtifactOperationSlot(c, auditSink, "artifact.write", "raw_artifact", tenantID, "",
			sourceArtifactWorkSlots, sourceapplication.ArtifactOperationSlotWait)
		if !acquired {
			return
		}
		defer releaseWorkSlot()
		maxArtifactBytes := sourceService.MaxUploadBytes()
		if maxArtifactBytes < 1 {
			maxArtifactBytes = defaultMaxArtifactBytes
		}
		maxRequestBytes := maxArtifactBytes + maxMultipartOverhead
		if c.Request.ContentLength > maxRequestBytes {
			writeSourceError(c, auditSink, "artifact.write", "raw_artifact", tenantID, "", domainsources.ErrTooLarge)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBytes)
		if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
			var maxBytesError *http.MaxBytesError
			if errors.As(err, &maxBytesError) {
				writeSourceError(c, auditSink, "artifact.write", "raw_artifact", tenantID, "", domainsources.ErrTooLarge)
			} else {
				writeSourceError(c, auditSink, "artifact.write", "raw_artifact", tenantID, "", domainsources.ErrInvalid)
			}
			return
		}
		if c.Request.MultipartForm != nil {
			defer c.Request.MultipartForm.RemoveAll()
			if len(c.Request.MultipartForm.Value) != 1 || len(c.Request.MultipartForm.Value["metadata"]) != 1 ||
				len(c.Request.MultipartForm.File) != 1 || len(c.Request.MultipartForm.File["file"]) != 1 {
				writeSourceError(c, auditSink, "artifact.write", "raw_artifact", tenantID, "", domainsources.ErrInvalid)
				return
			}
		}
		var input domainsources.UploadInput
		metadata := c.Request.MultipartForm.Value["metadata"][0]
		if len(metadata) > int(maxMetadataBytes) || decodeJSONBytes([]byte(metadata), &input) != nil {
			writeSourceError(c, auditSink, "artifact.write", "raw_artifact", tenantID, "", domainsources.ErrInvalid)
			return
		}
		fileHeader := c.Request.MultipartForm.File["file"][0]
		if fileHeader.Size > maxArtifactBytes {
			writeSourceError(c, auditSink, "artifact.write", "raw_artifact", tenantID, "", domainsources.ErrTooLarge)
			return
		}
		file, err := fileHeader.Open()
		if err != nil {
			writeSourceError(c, auditSink, "artifact.write", "raw_artifact", tenantID, "", domainsources.ErrInvalid)
			return
		}
		defer file.Close()
		contentType, _, err := mime.ParseMediaType(fileHeader.Header.Get("Content-Type"))
		if err != nil {
			writeSourceError(c, auditSink, "artifact.write", "raw_artifact", tenantID, "", domainsources.ErrInvalid)
			return
		}
		result, err := sourceService.Ingest(c.Request.Context(), principalFromContext(c), tenantID,
			c.Param("sourceID"), c.Param("datasetID"), input, contentType, file,
			allowedResourceEvent(c, "artifact.write", "raw_artifact", tenantID))
		if err != nil {
			writeSourceError(c, auditSink, "artifact.write", "raw_artifact", tenantID, "", err)
			return
		}
		status := http.StatusCreated
		if result.Duplicate {
			status = http.StatusOK
		}
		c.JSON(status, result)
	})
	router.POST("/v1/artifacts/:artifactID/observations", authenticatedRequest(verifier, auditSink, "observation.reprocess", "observation"), func(c *gin.Context) {
		artifactID := c.Param("artifactID")
		tenantID := requestTenantID(c)
		releaseWorkSlot, acquired := acquireArtifactOperationSlot(c, auditSink, "observation.reprocess", "observation", tenantID, artifactID,
			sourceArtifactWorkSlots, sourceapplication.ArtifactOperationSlotWait)
		if !acquired {
			return
		}
		defer releaseWorkSlot()
		var input domainsources.ReprocessInput
		if err := decodeJSON(c, &input, 2<<20); err != nil {
			writeSourceError(c, auditSink, "observation.reprocess", "observation", tenantID, artifactID, domainsources.ErrInvalid)
			return
		}
		result, err := sourceService.Reprocess(c.Request.Context(), principalFromContext(c), tenantID, artifactID, input,
			allowedResourceEvent(c, "observation.reprocess", "observation", tenantID))
		if err != nil {
			writeSourceError(c, auditSink, "observation.reprocess", "observation", tenantID, artifactID, err)
			return
		}
		status := http.StatusCreated
		if result.Duplicate {
			status = http.StatusOK
		}
		c.JSON(status, result)
	})
	router.GET("/v1/artifacts/:artifactID", authenticatedRequest(verifier, auditSink, "artifact.read", "raw_artifact"), func(c *gin.Context) {
		result, err := sourceService.GetArtifact(c.Request.Context(), principalFromContext(c), c.Param("artifactID"))
		if err != nil {
			writeSourceError(c, auditSink, "artifact.read", "raw_artifact", "", c.Param("artifactID"), err)
			return
		}
		if !recordResourceEvent(c, auditSink, "artifact.read", "raw_artifact", result.Artifact.TenantID, result.Artifact.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.JSON(http.StatusOK, result)
	})
	router.GET("/v1/artifacts/:artifactID/content", authenticatedRequest(verifier, auditSink, "artifact.read", "raw_artifact"), func(c *gin.Context) {
		artifact, reader, err := sourceService.OpenArtifact(c.Request.Context(), principalFromContext(c), c.Param("artifactID"))
		if err != nil {
			writeSourceError(c, auditSink, "artifact.read", "raw_artifact", "", c.Param("artifactID"), err)
			return
		}
		defer reader.Close()
		if !recordResourceEvent(c, auditSink, "artifact.read", "raw_artifact", artifact.TenantID, artifact.ID, audit.OutcomeAllowed, "success") {
			writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
			return
		}
		c.Header("Content-Type", artifact.ContentType)
		c.Header("Content-Length", fmt.Sprint(artifact.SizeBytes))
		c.Header("Content-Disposition", `attachment; filename="artifact-`+artifact.ID+`"`)
		c.Header("X-Content-SHA256", artifact.ContentSHA256)
		c.Header("X-Source-ID", artifact.SourceID)
		c.Header("X-Dataset-ID", artifact.DatasetID)
		c.Header("Cache-Control", "private, no-store")
		c.Status(http.StatusOK)
		if _, err := io.Copy(c.Writer, reader); err != nil {
			c.Abort()
		}
	})
	if manualImports, ok := sourceService.(manualImportHTTPService); ok {
		registerManualImportRoutes(router, verifier, sourceService, manualImports, auditSink)
	}
}

func acquireBoundedWorkSlot(ctx context.Context, slots chan struct{}, wait time.Duration) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if wait <= 0 {
		return nil, context.DeadlineExceeded
	}
	waitContext, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	select {
	case slots <- struct{}{}:
		if err := waitContext.Err(); err != nil {
			<-slots
			return nil, err
		}
		return func() { <-slots }, nil
	case <-waitContext.Done():
		return nil, waitContext.Err()
	}
}

func acquireArtifactOperationSlot(c *gin.Context, sink audit.Sink, action, resourceType, tenantID, resourceID string, slots chan struct{}, wait time.Duration) (func(), bool) {
	release, err := acquireBoundedWorkSlot(c.Request.Context(), slots, wait)
	if err == nil {
		return release, true
	}
	if c.Request.Context().Err() == nil {
		writeSourceError(c, sink, action, resourceType, tenantID, resourceID, err)
	}
	return nil, false
}

func requestTenantID(c *gin.Context) string {
	return strings.ToLower(strings.TrimSpace(c.GetHeader("X-Tenant-ID")))
}

func decodeJSON(c *gin.Context, destination any, maxBytes int64) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return err
	}
	return decodeJSONBytes(body, destination)
}

func decodeJSONBytes(body []byte, destination any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON data")
	}
	return nil
}

func writeSourceError(c *gin.Context, sink audit.Sink, action, resourceType, tenantID, resourceID string, err error) {
	status, outcome, code, reason := http.StatusInternalServerError, audit.OutcomeError, "internal_error", "internal_error"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		status, outcome, code, reason = http.StatusServiceUnavailable, audit.OutcomeError, "artifact_capacity", "artifact_capacity"
	case errors.Is(err, authorization.ErrDenied):
		status, outcome, code, reason = http.StatusForbidden, audit.OutcomeDenied, "forbidden", "policy_denied"
	case errors.Is(err, domainsources.ErrNotFound):
		status, outcome, code, reason = http.StatusNotFound, audit.OutcomeDenied, "not_found", "not_found"
	case errors.Is(err, domainsources.ErrConflict):
		status, outcome, code, reason = http.StatusConflict, audit.OutcomeDenied, "conflict", "conflict"
	case errors.Is(err, domainsources.ErrManualImportNotReady):
		status, outcome, code, reason = http.StatusConflict, audit.OutcomeDenied, "manual_import_not_ready", "manual_import_not_ready"
	case errors.Is(err, domainsources.ErrTooLarge):
		status, outcome, code, reason = http.StatusRequestEntityTooLarge, audit.OutcomeDenied, "payload_too_large", "payload_too_large"
	case errors.Is(err, domainsources.ErrReprocessUnsupported):
		status, outcome, code, reason = http.StatusUnprocessableEntity, audit.OutcomeDenied, "unsupported_reprocess_format", "unsupported_reprocess_format"
	case errors.Is(err, domainsources.ErrInvalid), errors.Is(err, domainsources.ErrEmptyArtifact):
		status, outcome, code, reason = http.StatusBadRequest, audit.OutcomeDenied, "invalid_request", "invalid_request"
	case errors.Is(err, domainsources.ErrCorruptArtifact):
		status, outcome, code, reason = http.StatusInternalServerError, audit.OutcomeError, "artifact_integrity_error", "artifact_integrity_error"
	}
	if !recordResourceEvent(c, sink, action, resourceType, tenantID, resourceID, outcome, reason) {
		writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
		return
	}
	message := "Request failed"
	if status == http.StatusForbidden {
		message = "Access denied"
	} else if status == http.StatusNotFound {
		message = "Source artifact not found"
	} else if errors.Is(err, domainsources.ErrManualImportNotReady) {
		message = "Manual import has no accepted rows"
	} else if status == http.StatusConflict {
		message = "Source catalog conflict"
	} else if status == http.StatusRequestEntityTooLarge {
		message = "Artifact exceeds the configured size limit"
	} else if status == http.StatusBadRequest {
		message = "Invalid source artifact request"
	} else if status == http.StatusUnprocessableEntity {
		message = "Source artifact format is not supported for reprocessing"
	}
	writeAPIError(c, status, code, message)
}

func allowedResourceEvent(c *gin.Context, action, resourceType, tenantID string) audit.Event {
	principal := principalFromContext(c)
	if !authorization.ValidTenantID(tenantID) {
		tenantID = ""
	}
	return audit.Event{
		RequestID: requestID(c), Transport: "rest", ActorSubject: principal.Subject,
		ActorType: string(principal.ActorType), TenantID: tenantID, Action: action,
		ResourceType: resourceType, Outcome: audit.OutcomeAllowed, ReasonCode: "success",
	}
}
