package httpapi

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/A1b3rt0M3rcad0/recursus/internal/application/queries"
	sourceapplication "github.com/A1b3rt0M3rcad0/recursus/internal/application/sources"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/audit"
	"github.com/A1b3rt0M3rcad0/recursus/internal/domain/authorization"
	domainsources "github.com/A1b3rt0M3rcad0/recursus/internal/domain/sources"
	"github.com/gin-gonic/gin"
)

type CanonicalAmendmentQuery interface {
	Search(context.Context, queries.Request) (queries.Result, error)
	Series(context.Context, queries.Filters) (queries.SeriesResult, error)
	Trace(context.Context, string, string) (queries.AmendmentTrace, error)
	TraceCatalog(context.Context, queries.TraceCatalogRequest) (queries.TraceCatalogResult, error)
}

type SourceCatalogReader interface {
	ListSources(context.Context, authorization.Principal, int, string) (sourceapplication.SourcePage, error)
}

// NewSecureRouterWithReadAPI adds the public, read-only REST surface to the
// existing authenticated API and reuses its verifier and audit sink.
func NewSecureRouterWithReadAPI(database ReadinessChecker, verifier TokenVerifier, tenantQuery TenantQuery, auditSink audit.Sink,
	sourceService SourceArtifactService, syncRunReader SyncRunReader, syncRunEnqueuer SyncRunEnqueuer,
	identityService IdentityResolutionService, amendmentQuery CanonicalAmendmentQuery, sourceCatalog SourceCatalogReader,
	reconciliationServices ...ReconciliationService) *gin.Engine {
	router := newSecureRouter(database, verifier, tenantQuery, auditSink, sourceService, syncRunReader, syncRunEnqueuer, identityService, reconciliationServices...)
	registerReadAPIRoutes(router, verifier, auditSink, amendmentQuery, sourceCatalog)
	return router
}

func registerReadAPIRoutes(router *gin.Engine, verifier TokenVerifier, auditSink audit.Sink,
	amendmentQuery CanonicalAmendmentQuery, sourceCatalog SourceCatalogReader) {
	if amendmentQuery != nil {
		router.GET("/v1/amendments", authenticatedRequest(verifier, auditSink, "amendment.list", "amendment"), requireFundingRead(auditSink, "amendment.list", "amendment"), func(c *gin.Context) {
			filters, limit, cursor, err := parseReadQuery(c.Request.URL.Query(), true)
			if err != nil {
				writeReadAPIError(c, auditSink, "amendment.list", "amendment", "", err)
				return
			}
			filters = queries.ApplyPrincipalTerritory(filters, principalFromContext(c))
			result, err := amendmentQuery.Search(c.Request.Context(), queries.Request{Filters: filters, Limit: limit, Cursor: cursor})
			if err != nil {
				writeReadAPIError(c, auditSink, "amendment.list", "amendment", "", err)
				return
			}
			if !recordResourceEvent(c, auditSink, "amendment.list", "amendment", "", "", audit.OutcomeAllowed, "success") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			c.JSON(http.StatusOK, result)
		})

		router.GET("/v1/amendments/export.csv", authenticatedRequest(verifier, auditSink, "amendment.export", "amendment"), requireFundingRead(auditSink, "amendment.export", "amendment"), func(c *gin.Context) {
			filters, limit, cursor, err := parseReadQuery(c.Request.URL.Query(), true)
			if err != nil {
				writeReadAPIError(c, auditSink, "amendment.export", "amendment", "", err)
				return
			}
			filters = queries.ApplyPrincipalTerritory(filters, principalFromContext(c))
			result, err := amendmentQuery.Search(c.Request.Context(), queries.Request{Filters: filters, Limit: limit, Cursor: cursor})
			if err != nil {
				writeReadAPIError(c, auditSink, "amendment.export", "amendment", "", err)
				return
			}
			if !recordResourceEvent(c, auditSink, "amendment.export", "amendment", "", "", audit.OutcomeAllowed, "success") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			c.Header("Content-Type", "text/csv; charset=utf-8")
			c.Header("Content-Disposition", `attachment; filename="amendments.csv"`)
			if result.NextCursor != "" {
				c.Header("X-Next-Cursor", result.NextCursor)
			}
			c.Writer.Write([]byte{0xef, 0xbb, 0xbf})
			writer := csv.NewWriter(c.Writer)
			metadata, err := json.Marshal(struct {
				SchemaVersion string           `json:"schema_version"`
				AsOf          time.Time        `json:"as_of"`
				Currency      string           `json:"currency"`
				Filters       queries.Filters  `json:"filters"`
				Coverage      queries.Coverage `json:"coverage"`
			}{SchemaVersion: "1", AsOf: result.AsOf.UTC(), Currency: "BRL", Filters: filters, Coverage: result.Coverage})
			if err != nil {
				writeReadAPIError(c, auditSink, "amendment.export", "amendment", "", err)
				return
			}
			_ = writer.Write([]string{"# recursus_metadata", string(metadata)})
			_ = writer.Write([]string{"id", "origin_sphere", "origin_jurisdiction", "budget_year", "official_code", "provisional_key", "type", "object_original", "status", "authorized_amount", "destined_amount", "authors"})
			for _, item := range result.Items {
				row := []string{
					item.ID, item.OriginSphere, item.OriginJurisdiction, strconv.Itoa(item.BudgetYear),
					stringValue(item.OfficialCode), stringValue(item.ProvisionalKey), stringValue(item.Type),
					stringValue(item.ObjectOriginal), item.Status, stringValue(item.AuthorizedAmount),
					stringValue(item.DestinedAmount), authorNames(item.Authors),
				}
				for index := range row {
					row[index] = safeCSVCell(row[index])
				}
				if err := writer.Write(row); err != nil {
					return
				}
			}
			writer.Flush()
		})

		router.GET("/v1/summary", authenticatedRequest(verifier, auditSink, "amendment.summary", "amendment"), requireFundingRead(auditSink, "amendment.summary", "amendment"), func(c *gin.Context) {
			filters, _, _, err := parseReadQuery(c.Request.URL.Query(), false)
			if err != nil {
				writeReadAPIError(c, auditSink, "amendment.summary", "amendment", "", err)
				return
			}
			filters = queries.ApplyPrincipalTerritory(filters, principalFromContext(c))
			result, err := amendmentQuery.Search(c.Request.Context(), queries.Request{Filters: filters, Limit: 1})
			if err != nil {
				writeReadAPIError(c, auditSink, "amendment.summary", "amendment", "", err)
				return
			}
			if !recordResourceEvent(c, auditSink, "amendment.summary", "amendment", "", "", audit.OutcomeAllowed, "success") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			c.JSON(http.StatusOK, struct {
				Total    int64            `json:"total"`
				AsOf     time.Time        `json:"as_of"`
				Metrics  queries.Metrics  `json:"metrics"`
				Coverage queries.Coverage `json:"coverage"`
			}{Total: result.Total, AsOf: result.AsOf, Metrics: result.Metrics, Coverage: result.Coverage})
		})

		router.GET("/v1/summary/series", authenticatedRequest(verifier, auditSink, "amendment.summary.series", "amendment"), requireFundingRead(auditSink, "amendment.summary.series", "amendment"), func(c *gin.Context) {
			filters, _, _, err := parseReadQuery(c.Request.URL.Query(), false)
			if err != nil {
				writeReadAPIError(c, auditSink, "amendment.summary.series", "amendment", "", err)
				return
			}
			filters = queries.ApplyPrincipalTerritory(filters, principalFromContext(c))
			result, err := amendmentQuery.Series(c.Request.Context(), filters)
			if err != nil {
				writeReadAPIError(c, auditSink, "amendment.summary.series", "amendment", "", err)
				return
			}
			if !recordResourceEvent(c, auditSink, "amendment.summary.series", "amendment", "", "", audit.OutcomeAllowed, "success") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			c.JSON(http.StatusOK, result)
		})

		router.GET("/v1/amendments/:amendmentID", authenticatedRequest(verifier, auditSink, "amendment.read", "amendment"), requireFundingRead(auditSink, "amendment.read", "amendment"), func(c *gin.Context) {
			if len(c.Request.URL.Query()) != 0 {
				writeReadAPIError(c, auditSink, "amendment.read", "amendment", c.Param("amendmentID"), queries.ErrInvalidRequest)
				return
			}
			filters := queries.ApplyPrincipalTerritory(queries.Filters{AmendmentID: c.Param("amendmentID")}, principalFromContext(c))
			result, err := amendmentQuery.Search(c.Request.Context(), queries.Request{Filters: filters, Limit: 1})
			if err != nil {
				writeReadAPIError(c, auditSink, "amendment.read", "amendment", c.Param("amendmentID"), err)
				return
			}
			if result.Total == 0 || len(result.Items) == 0 {
				writeReadAPIError(c, auditSink, "amendment.read", "amendment", c.Param("amendmentID"), domainsources.ErrNotFound)
				return
			}
			traceValue, traceErr := amendmentQuery.Trace(c.Request.Context(), c.Param("amendmentID"), filters.Municipality)
			if traceErr != nil {
				writeReadAPIError(c, auditSink, "amendment.read", "amendment", c.Param("amendmentID"), traceErr)
				return
			}
			trace := &traceValue
			if !recordResourceEvent(c, auditSink, "amendment.read", "amendment", "", c.Param("amendmentID"), audit.OutcomeAllowed, "success") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			c.JSON(http.StatusOK, struct {
				Item     queries.Amendment       `json:"item"`
				AsOf     time.Time               `json:"as_of"`
				Metrics  queries.Metrics         `json:"metrics"`
				Coverage queries.Coverage        `json:"coverage"`
				Trace    *queries.AmendmentTrace `json:"trace,omitempty"`
			}{Item: result.Items[0], AsOf: result.AsOf, Metrics: result.Metrics, Coverage: result.Coverage, Trace: trace})
		})

		catalogHandler := func(c *gin.Context) {
			kind, ok := traceCatalogKind(c.Param("kind"))
			if !ok {
				writeReadAPIError(c, auditSink, "trace.catalog", "catalog", c.Param("resourceID"), queries.ErrInvalidRequest)
				return
			}
			values := c.Request.URL.Query().Clone()
			status := ""
			if values.Has("status") {
				if len(values["status"]) != 1 {
					writeReadAPIError(c, auditSink, "trace.catalog", string(kind), c.Param("resourceID"), queries.ErrInvalidRequest)
					return
				}
				status = values.Get("status")
				values.Del("status")
			}
			filters, limit, cursor, err := parseReadQuery(values, true)
			if err != nil {
				writeReadAPIError(c, auditSink, "trace.catalog", string(kind), c.Param("resourceID"), err)
				return
			}
			filters = queries.ApplyPrincipalTerritory(filters, principalFromContext(c))
			result, err := amendmentQuery.TraceCatalog(c.Request.Context(), queries.TraceCatalogRequest{
				Kind: kind, ResourceID: c.Param("resourceID"), ResourceStatus: status,
				Filters: filters, Limit: limit, Cursor: cursor,
			})
			if err != nil {
				writeReadAPIError(c, auditSink, "trace.catalog", string(kind), c.Param("resourceID"), err)
				return
			}
			if c.Param("resourceID") != "" && len(result.Items) == 0 {
				writeReadAPIError(c, auditSink, "trace.catalog", string(kind), c.Param("resourceID"), domainsources.ErrNotFound)
				return
			}
			if !recordResourceEvent(c, auditSink, "trace.catalog", string(kind), "", c.Param("resourceID"), audit.OutcomeAllowed, "success") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			c.JSON(http.StatusOK, result)
		}
		router.GET("/v1/catalog/:kind", authenticatedRequest(verifier, auditSink, "trace.catalog", "catalog"), requireFundingRead(auditSink, "trace.catalog", "catalog"), catalogHandler)
		router.GET("/v1/catalog/:kind/:resourceID", authenticatedRequest(verifier, auditSink, "trace.catalog", "catalog"), requireFundingRead(auditSink, "trace.catalog", "catalog"), catalogHandler)
	}

	if sourceCatalog != nil {
		router.GET("/v1/sources", authenticatedRequest(verifier, auditSink, "source.list", "source"), requireFundingRead(auditSink, "source.list", "source"), func(c *gin.Context) {
			if err := rejectUnknownOrRepeatedQuery(c.Request.URL.Query(), map[string]bool{"limit": true, "cursor": true}); err != nil {
				writeReadAPIError(c, auditSink, "source.list", "source", "", err)
				return
			}
			limit, err := parseLimit(c.Query("limit"))
			if err != nil {
				writeReadAPIError(c, auditSink, "source.list", "source", "", err)
				return
			}
			if c.Request.URL.Query().Has("limit") && c.Query("limit") == "" {
				writeReadAPIError(c, auditSink, "source.list", "source", "", queries.ErrInvalidRequest)
				return
			}
			page, err := sourceCatalog.ListSources(c.Request.Context(), principalFromContext(c), limit, c.Query("cursor"))
			if err != nil {
				writeReadAPIError(c, auditSink, "source.list", "source", "", err)
				return
			}
			if !recordResourceEvent(c, auditSink, "source.list", "source", "", "", audit.OutcomeAllowed, "success") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				return
			}
			for index := range page.Items {
				page.Items[index].Metadata = nil
			}
			c.JSON(http.StatusOK, page)
		})
	}
}

func traceCatalogKind(value string) (queries.TraceCatalogKind, bool) {
	kind := queries.TraceCatalogKind(value)
	switch kind {
	case queries.TraceCatalogInstruments, queries.TraceCatalogAuthors, queries.TraceCatalogTransfers, queries.TraceCatalogEvents:
		return kind, true
	default:
		return "", false
	}
}

func requireFundingRead(auditSink audit.Sink, action, resourceType string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := (authorization.Policy{}).Authorize(principalFromContext(c), authorization.Permission{Scope: authorization.ScopeFundingRead}); err != nil {
			if !recordResourceEvent(c, auditSink, action, resourceType, "", "", audit.OutcomeDenied, "policy_denied") {
				writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
				c.Abort()
				return
			}
			writeAPIError(c, http.StatusForbidden, "forbidden", "Access denied")
			c.Abort()
			return
		}
		c.Next()
	}
}

func parseReadQuery(values url.Values, withPaging bool) (queries.Filters, int, string, error) {
	allowed := map[string]bool{
		"origin_sphere": true, "uf": true, "municipality_ibge": true,
		"budget_year": true, "exercise_from": true, "exercise_to": true,
		"organization": true, "author_id": true, "query": true, "amendment_type": true,
		"status": true, "beneficiary": true, "object": true, "source_id": true,
		"updated_since": true, "period_from": true, "period_to": true,
	}
	if withPaging {
		allowed["limit"], allowed["cursor"] = true, true
	}
	if err := rejectUnknownOrRepeatedQuery(values, allowed); err != nil {
		return queries.Filters{}, 0, "", err
	}
	get := func(key string) string { return values.Get(key) }
	filters := queries.Filters{
		OriginSphere: get("origin_sphere"), UF: get("uf"), Municipality: get("municipality_ibge"),
		Organization: get("organization"), AuthorID: get("author_id"), Query: get("query"),
		AmendmentType: get("amendment_type"), Status: get("status"), Beneficiary: get("beneficiary"),
		Object: get("object"), SourceID: get("source_id"),
	}
	var err error
	if filters.ExerciseFrom, err = parseOptionalInt(get("exercise_from")); err != nil {
		return queries.Filters{}, 0, "", err
	}
	if filters.ExerciseTo, err = parseOptionalInt(get("exercise_to")); err != nil {
		return queries.Filters{}, 0, "", err
	}
	if get("budget_year") != "" {
		if get("exercise_from") != "" || get("exercise_to") != "" {
			return queries.Filters{}, 0, "", queries.ErrInvalidRequest
		}
		year, parseErr := strconv.Atoi(get("budget_year"))
		if parseErr != nil {
			return queries.Filters{}, 0, "", queries.ErrInvalidRequest
		}
		filters.ExerciseFrom, filters.ExerciseTo = year, year
	}
	if (values.Has("budget_year") && get("budget_year") == "") ||
		(values.Has("exercise_from") && get("exercise_from") == "") ||
		(values.Has("exercise_to") && get("exercise_to") == "") ||
		(values.Has("author_id") && get("author_id") == "") ||
		(values.Has("period_from") && get("period_from") == "") ||
		(values.Has("period_to") && get("period_to") == "") ||
		(values.Has("amendment_type") && get("amendment_type") == "") ||
		(values.Has("status") && get("status") == "") ||
		(values.Has("beneficiary") && get("beneficiary") == "") ||
		(values.Has("object") && get("object") == "") ||
		(values.Has("source_id") && get("source_id") == "") ||
		(values.Has("updated_since") && get("updated_since") == "") {
		return queries.Filters{}, 0, "", queries.ErrInvalidRequest
	}
	if get("period_from") != "" {
		date, parseErr := time.Parse("2006-01-02", get("period_from"))
		if parseErr != nil {
			return queries.Filters{}, 0, "", queries.ErrInvalidRequest
		}
		filters.PeriodFrom = &date
	}
	if get("period_to") != "" {
		date, parseErr := time.Parse("2006-01-02", get("period_to"))
		if parseErr != nil {
			return queries.Filters{}, 0, "", queries.ErrInvalidRequest
		}
		filters.PeriodTo = &date
	}
	if get("updated_since") != "" {
		updatedSince, parseErr := time.Parse(time.RFC3339Nano, get("updated_since"))
		if parseErr != nil {
			return queries.Filters{}, 0, "", queries.ErrInvalidRequest
		}
		filters.UpdatedSince = &updatedSince
	}
	limit, cursor := 0, ""
	if withPaging {
		limit, err = parseLimit(get("limit"))
		if err != nil {
			return queries.Filters{}, 0, "", err
		}
		if values.Has("limit") && get("limit") == "" {
			return queries.Filters{}, 0, "", queries.ErrInvalidRequest
		}
		cursor = get("cursor")
	}
	filters, err = queries.NormalizeFilters(filters)
	if err != nil {
		return queries.Filters{}, 0, "", err
	}
	return filters, limit, cursor, nil
}

func rejectUnknownOrRepeatedQuery(values url.Values, allowed map[string]bool) error {
	for key, supplied := range values {
		if !allowed[key] || len(supplied) != 1 {
			return queries.ErrInvalidRequest
		}
	}
	return nil
}

func parseOptionalInt(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, queries.ErrInvalidRequest
	}
	return parsed, nil
}

func parseLimit(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 || parsed > queries.MaxPageSize {
		return 0, queries.ErrInvalidRequest
	}
	return parsed, nil
}

func writeReadAPIError(c *gin.Context, sink audit.Sink, action, resourceType, resourceID string, err error) {
	status, code, reason, outcome := http.StatusInternalServerError, "internal_error", "internal_error", audit.OutcomeError
	switch {
	case errors.Is(err, authorization.ErrDenied):
		status, code, reason, outcome = http.StatusForbidden, "forbidden", "policy_denied", audit.OutcomeDenied
	case errors.Is(err, queries.ErrInvalidCursor), errors.Is(err, sourceapplication.ErrInvalidCursor):
		status, code, reason, outcome = http.StatusBadRequest, "invalid_cursor", "invalid_cursor", audit.OutcomeDenied
	case errors.Is(err, queries.ErrInvalidRequest), errors.Is(err, domainsources.ErrInvalid):
		status, code, reason, outcome = http.StatusBadRequest, "invalid_request", "invalid_request", audit.OutcomeDenied
	case errors.Is(err, domainsources.ErrNotFound):
		status, code, reason, outcome = http.StatusNotFound, "not_found", "not_found", audit.OutcomeDenied
	}
	if !recordResourceEvent(c, sink, action, resourceType, "", resourceID, outcome, reason) {
		writeAPIError(c, http.StatusServiceUnavailable, "audit_unavailable", "Request unavailable")
		return
	}
	message := "Request failed"
	if status == http.StatusForbidden {
		message = "Access denied"
	} else if status == http.StatusBadRequest {
		message = "Invalid query request"
	} else if status == http.StatusNotFound {
		message = "Amendment not found"
	}
	writeAPIError(c, status, code, message)
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func authorNames(authors []queries.Author) string {
	names := make([]string, 0, len(authors))
	for _, author := range authors {
		if strings.TrimSpace(author.Name) != "" {
			names = append(names, author.Name)
		}
	}
	return strings.Join(names, "; ")
}

func safeCSVCell(value string) string {
	if value == "" {
		return value
	}
	first := strings.TrimLeft(value, " \t\r\n")
	if first == "" {
		return value
	}
	switch first[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}
