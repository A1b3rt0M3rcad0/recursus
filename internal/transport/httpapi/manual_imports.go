package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"

	sourceapplication "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/gin-gonic/gin"
)

type manualImportHTTPService interface {
	PreviewManualImport(context.Context, authorization.Principal, string, string, string, sourceapplication.ManualImportInput, string, io.Reader, audit.Event) (domainsources.ManualImport, error)
	GetManualImport(context.Context, authorization.Principal, string, string) (domainsources.ManualImport, error)
	CommitManualImport(context.Context, authorization.Principal, string, string, audit.Event) (domainsources.ManualImport, error)
	ReprocessManualImport(context.Context, authorization.Principal, string, string, sourceapplication.ManualImportInput, audit.Event) (domainsources.ManualImport, error)
	OpenManualImportRaw(context.Context, authorization.Principal, string, string) (domainsources.ManualImport, io.ReadCloser, error)
}

func registerManualImportRoutes(
	router *gin.Engine,
	verifier TokenVerifier,
	sourceService SourceArtifactService,
	manualService manualImportHTTPService,
	auditSink audit.Sink,
) {
	router.POST("/v1/sources/:sourceID/datasets/:datasetID/imports",
		authenticatedRequest(verifier, auditSink, "manual_import.preview", "manual_import"),
		func(c *gin.Context) {
			tenantID := requestTenantID(c)
			sourceID, datasetID := c.Param("sourceID"), c.Param("datasetID")
			if err := sourceService.AuthorizeIngest(c.Request.Context(), principalFromContext(c), tenantID, sourceID, datasetID); err != nil {
				writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", err)
				return
			}
			releaseWorkSlot, acquired := acquireArtifactOperationSlot(c, auditSink, "manual_import.preview", "manual_import",
				tenantID, "", sourceArtifactWorkSlots, sourceapplication.ArtifactOperationSlotWait)
			if !acquired {
				return
			}
			defer releaseWorkSlot()
			maxUploadBytes := sourceService.MaxUploadBytes()
			if maxUploadBytes < 1 {
				maxUploadBytes = defaultMaxArtifactBytes
			}
			maxRequestBytes := maxUploadBytes + maxMultipartOverhead
			if c.Request.ContentLength > maxRequestBytes {
				writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", domainsources.ErrTooLarge)
				return
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBytes)
			if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
				var maxBytesError *http.MaxBytesError
				if errors.As(err, &maxBytesError) {
					writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", domainsources.ErrTooLarge)
				} else {
					writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", domainsources.ErrInvalid)
				}
				return
			}
			if c.Request.MultipartForm == nil {
				writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", domainsources.ErrInvalid)
				return
			}
			defer c.Request.MultipartForm.RemoveAll()
			if len(c.Request.MultipartForm.Value) != 1 || len(c.Request.MultipartForm.Value["metadata"]) != 1 ||
				len(c.Request.MultipartForm.File) != 1 || len(c.Request.MultipartForm.File["file"]) != 1 {
				writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", domainsources.ErrInvalid)
				return
			}
			var input sourceapplication.ManualImportInput
			metadata := c.Request.MultipartForm.Value["metadata"][0]
			if len(metadata) > int(maxMetadataBytes) || decodeJSONBytes([]byte(metadata), &input) != nil {
				writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", domainsources.ErrInvalid)
				return
			}
			fileHeader := c.Request.MultipartForm.File["file"][0]
			if fileHeader.Size > maxUploadBytes {
				writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", domainsources.ErrTooLarge)
				return
			}
			file, err := fileHeader.Open()
			if err != nil {
				writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", domainsources.ErrInvalid)
				return
			}
			defer file.Close()
			contentType, _, err := mime.ParseMediaType(fileHeader.Header.Get("Content-Type"))
			if err != nil {
				writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", domainsources.ErrInvalid)
				return
			}
			result, err := manualService.PreviewManualImport(c.Request.Context(), principalFromContext(c), tenantID,
				sourceID, datasetID, input, contentType, file,
				allowedResourceEvent(c, "manual_import.preview", "manual_import", tenantID))
			if err != nil {
				writeSourceError(c, auditSink, "manual_import.preview", "manual_import", tenantID, "", err)
				return
			}
			status := http.StatusCreated
			if result.Duplicate {
				status = http.StatusOK
			}
			c.JSON(status, result)
		})

	router.GET("/v1/manual-imports/:importID",
		authenticatedRequest(verifier, auditSink, "manual_import.read", "manual_import"),
		func(c *gin.Context) {
			tenantID := requestTenantID(c)
			result, err := manualService.GetManualImport(c.Request.Context(), principalFromContext(c), tenantID, c.Param("importID"))
			if err != nil {
				writeSourceError(c, auditSink, "manual_import.read", "manual_import", tenantID, c.Param("importID"), err)
				return
			}
			if !recordResourceEvent(c, auditSink, "manual_import.read", "manual_import", result.TenantID, result.ID, audit.OutcomeAllowed, "success") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			c.JSON(http.StatusOK, result)
		})

	router.GET("/v1/manual-imports/:importID/content",
		authenticatedRequest(verifier, auditSink, "manual_import.raw.read", "manual_import"),
		func(c *gin.Context) {
			tenantID := requestTenantID(c)
			result, reader, err := manualService.OpenManualImportRaw(c.Request.Context(), principalFromContext(c),
				tenantID, c.Param("importID"))
			if err != nil {
				writeSourceError(c, auditSink, "manual_import.raw.read", "manual_import", tenantID, c.Param("importID"), err)
				return
			}
			defer reader.Close()
			if !recordResourceEvent(c, auditSink, "manual_import.raw.read", "manual_import", result.TenantID, result.ID, audit.OutcomeAllowed, "success") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			c.Header("Content-Type", result.Artifact.ContentType)
			c.Header("Content-Length", fmt.Sprint(result.Artifact.SizeBytes))
			c.Header("Content-Disposition", "attachment; filename=\"manual-import-"+result.ID+"\"")
			c.Header("X-Content-SHA256", result.Artifact.ContentSHA256)
			c.Header("X-Source-ID", result.SourceID)
			c.Header("X-Dataset-ID", result.DatasetID)
			c.Header("Cache-Control", "private, no-store")
			c.Status(http.StatusOK)
			if _, err := io.Copy(c.Writer, reader); err != nil {
				c.Abort()
			}
		})

	router.POST("/v1/manual-imports/:importID/commit",
		authenticatedRequest(verifier, auditSink, "manual_import.commit", "manual_import"),
		func(c *gin.Context) {
			tenantID := requestTenantID(c)
			result, err := manualService.CommitManualImport(c.Request.Context(), principalFromContext(c), tenantID,
				c.Param("importID"), allowedResourceEvent(c, "manual_import.commit", "manual_import", tenantID))
			if err != nil {
				writeSourceError(c, auditSink, "manual_import.commit", "manual_import", tenantID, c.Param("importID"), err)
				return
			}
			c.JSON(http.StatusOK, result)
		})

	router.POST("/v1/manual-imports/:importID/reprocess",
		authenticatedRequest(verifier, auditSink, "manual_import.reprocess", "manual_import"),
		func(c *gin.Context) {
			tenantID := requestTenantID(c)
			var input sourceapplication.ManualImportInput
			if err := decodeJSON(c, &input, 128<<10); err != nil {
				writeSourceError(c, auditSink, "manual_import.reprocess", "manual_import", tenantID, c.Param("importID"), domainsources.ErrInvalid)
				return
			}
			result, err := manualService.ReprocessManualImport(c.Request.Context(), principalFromContext(c), tenantID,
				c.Param("importID"), input, allowedResourceEvent(c, "manual_import.reprocess", "manual_import", tenantID))
			if err != nil {
				writeSourceError(c, auditSink, "manual_import.reprocess", "manual_import", tenantID, c.Param("importID"), err)
				return
			}
			status := http.StatusCreated
			if result.Duplicate {
				status = http.StatusOK
			}
			c.JSON(status, result)
		})
}
