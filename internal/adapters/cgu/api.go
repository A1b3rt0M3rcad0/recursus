package cgu

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAPIResponseBytes = int64(16 << 20)
	maxAPIResponseBytes     = int64(256 << 20)
	defaultAPIMaxPages      = 100
	maxAPIMaxPages          = 10_000
)

type APIConfig struct {
	// Authentication scheme and header name are required inputs because the
	// official Swagger contract has not been observed in this environment.
	APIKeyHeader     string `json:"-"`
	APIKey           string `json:"-"`
	Transport        http.RoundTripper
	MaxResponseBytes int64
	MaxPages         int
}

type APIClient struct {
	client           *http.Client
	apiKeyHeader     string
	apiKey           string
	maxResponseBytes int64
	maxPages         int
}

type APIPage struct {
	Index        int       `json:"index"`
	SourceURL    string    `json:"source_url"`
	FetchedAt    time.Time `json:"fetched_at"`
	Body         []byte    `json:"-"`
	ContentType  string    `json:"content_type,omitempty"`
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"last_modified,omitempty"`
}

type APIImportSummary struct {
	ImportSummary
	Pages int `json:"pages"`
}

type APIPageArchiver func(APIPage) error

type UpstreamError struct {
	StatusCode int
	RetryAfter time.Duration
}

func (err UpstreamError) Error() string {
	return fmt.Sprintf("%v (status %d)", ErrUpstreamStatus, err.StatusCode)
}

func (err UpstreamError) Unwrap() error { return ErrUpstreamStatus }

// NewAPIClient pins requests to the official CGU API host. A caller must
// provide the actual API key header and endpoint path after authorized source
// discovery; the adapter does not guess either one.
func NewAPIClient(config APIConfig) (*APIClient, error) {
	header := http.CanonicalHeaderKey(strings.TrimSpace(config.APIKeyHeader))
	if header == "" || !apiHeaderPattern.MatchString(header) || isReservedHeader(header) {
		return nil, ErrInvalidAPIConfig
	}
	if strings.TrimSpace(config.APIKey) == "" || strings.ContainsAny(config.APIKey, "\x00\r\n") || len(config.APIKey) > 4096 {
		return nil, ErrAuthorizationRequired
	}
	maxBytes := config.MaxResponseBytes
	if maxBytes == 0 {
		maxBytes = defaultAPIResponseBytes
	}
	maxPages := config.MaxPages
	if maxPages == 0 {
		maxPages = defaultAPIMaxPages
	}
	if maxBytes < 1 || maxBytes > maxAPIResponseBytes || maxPages < 1 || maxPages > maxAPIMaxPages {
		return nil, ErrInvalidAPIConfig
	}
	transport := config.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &APIClient{client: client, apiKeyHeader: header, apiKey: config.APIKey, maxResponseBytes: maxBytes, maxPages: maxPages}, nil
}

// FetchPages executes one authorized point query and follows only same-origin
// HTTPS Link rel=next links. Other pagination schemes remain unconfigured
// until CGU documents them. Response bodies are returned untouched for the
// candidate JSON mapper or for archival by the caller. Consumers should stage
// writes until it returns successfully so later-page failures cannot publish
// a partial source snapshot.
func (client *APIClient) FetchPages(ctx context.Context, path string, query url.Values, visit func(APIPage) error) (int, error) {
	if client == nil || client.client == nil || ctx == nil || visit == nil {
		return 0, ErrInvalidInput
	}
	current, err := makeInitialURL(path, query)
	if err != nil {
		return 0, err
	}
	visited := make(map[string]struct{})
	pageCount := 0
	for {
		if err := ctx.Err(); err != nil {
			return pageCount, err
		}
		key := current.String()
		if _, exists := visited[key]; exists {
			return pageCount, ErrInvalidPagination
		}
		visited[key] = struct{}{}

		request, err := http.NewRequestWithContext(ctx, http.MethodGet, current.String(), nil)
		if err != nil {
			return pageCount, ErrInvalidInput
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set(client.apiKeyHeader, client.apiKey)
		response, err := client.client.Do(request)
		if err != nil {
			if ctx.Err() != nil {
				return pageCount, ctx.Err()
			}
			return pageCount, errors.New("FED-01 API request failed")
		}
		if response.Body == nil {
			return pageCount, errors.New("FED-01 API response was empty")
		}
		if response.StatusCode >= 300 && response.StatusCode < 400 {
			response.Body.Close()
			return pageCount, ErrUnexpectedRedirect
		}
		if response.StatusCode != http.StatusOK {
			retryAfter := parseRetryAfter(response.Header.Get("Retry-After"), time.Now())
			status := response.StatusCode
			response.Body.Close()
			return pageCount, UpstreamError{StatusCode: status, RetryAfter: retryAfter}
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, client.maxResponseBytes+1))
		closeErr := response.Body.Close()
		if readErr != nil || closeErr != nil {
			return pageCount, errors.New("FED-01 API response could not be read")
		}
		if int64(len(body)) > client.maxResponseBytes {
			return pageCount, ErrResponseTooLarge
		}
		pageCount++
		page := APIPage{
			Index: pageCount, SourceURL: provenanceURL(current), FetchedAt: time.Now().UTC(), Body: body, ContentType: response.Header.Get("Content-Type"),
			ETag: response.Header.Get("ETag"), LastModified: response.Header.Get("Last-Modified"),
		}
		if err := visit(page); err != nil {
			return pageCount, sanitizeHandlerError(err)
		}

		next, found, linkErr := nextPageURL(response.Header.Values("Link"), current)
		if linkErr != nil {
			return pageCount, linkErr
		}
		if !found {
			return pageCount, nil
		}
		if pageCount >= client.maxPages {
			return pageCount, ErrPaginationLimit
		}
		if _, exists := visited[next.String()]; exists {
			return pageCount, ErrInvalidPagination
		}
		current = next
	}
}

// ImportJSON fetches one authorized API result set, archives each raw page
// before mapping it, and streams candidate observations to emit. The callback
// must stage records until this method returns nil so a later-page failure
// cannot publish an incomplete result set. Archive and observation commits are
// owned by that callback transaction; completeness stays unknown.
func (client *APIClient) ImportJSON(ctx context.Context, datasetID, path string, query url.Values,
	options JSONOptions, archive APIPageArchiver, emit RecordHandler) (APIImportSummary, error) {
	if archive == nil || emit == nil {
		return APIImportSummary{}, ErrInvalidInput
	}
	result := APIImportSummary{ImportSummary: summaryFor(datasetID, 0, map[string]struct{}{})}
	rows := 0
	exercises := make(map[string]struct{})
	var mappingErr error
	pages, fetchErr := client.FetchPages(ctx, path, query, func(page APIPage) error {
		// The archiver owns its copy of Body. Keep a separate immutable byte slice
		// for parsing so a zeroing/redacting archive implementation cannot alter it.
		pageBodyForMapping := bytes.Clone(page.Body)
		if archiveErr := archive(page); archiveErr != nil {
			return sanitizeHandlerError(archiveErr)
		}
		pageOptions := options
		pageOptions.SourceURL = page.SourceURL
		pageOptions.PageNumber = page.Index
		if page.ETag != "" {
			pageOptions.SourceVersion = page.ETag
		} else if page.LastModified != "" {
			pageOptions.SourceVersion = page.LastModified
		}
		pageSummary, err := StreamJSONRecords(ctx, datasetID, bytes.NewReader(pageBodyForMapping), pageOptions, emit)
		if err != nil {
			mappingErr = err
			return err
		}
		rows += pageSummary.Rows
		for _, exercise := range pageSummary.Exercises {
			exercises[exercise] = struct{}{}
		}
		return nil
	})
	result.Pages = pages
	result.ImportSummary = summaryFor(datasetID, rows, exercises)
	if mappingErr != nil {
		return result, mappingErr
	}
	if fetchErr != nil {
		return result, fetchErr
	}
	return result, nil
}

func provenanceURL(current *url.URL) string {
	provenance := *current
	provenance.RawQuery = ""
	provenance.ForceQuery = false
	provenance.Fragment = ""
	return provenance.String()
}

func makeInitialURL(path string, query url.Values) (*url.URL, error) {
	if path == "" || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "?#\\\r\n") {
		return nil, ErrInvalidAPIConfig
	}
	parsed, err := url.Parse(path)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" {
		return nil, ErrInvalidAPIConfig
	}
	for _, segment := range strings.Split(parsed.Path, "/") {
		if segment == "." || segment == ".." {
			return nil, ErrInvalidAPIConfig
		}
	}
	if err := validateQuery(query); err != nil {
		return nil, err
	}
	parsed.Scheme = "https"
	parsed.Host = OfficialAPIHost
	parsed.RawQuery = query.Encode()
	return parsed, nil
}

func validateQuery(query url.Values) error {
	if len(query) > 100 {
		return ErrInvalidAPIConfig
	}
	for key, values := range query {
		if strings.TrimSpace(key) != key || key == "" || len(key) > 128 || len(values) > 100 {
			return ErrInvalidAPIConfig
		}
		normalized := strings.NewReplacer("-", "", "_", "", ".", "").Replace(strings.ToLower(key))
		if credentialQueryName(normalized) {
			return ErrInvalidAPIConfig
		}
		for _, value := range values {
			if len(value) > 2048 || strings.ContainsAny(value, "\x00\r\n") {
				return ErrInvalidAPIConfig
			}
		}
	}
	return nil
}

func credentialQueryName(normalized string) bool {
	if normalized == "key" || strings.HasSuffix(normalized, "key") || normalized == "auth" || normalized == "chave" ||
		normalized == "sig" || strings.HasSuffix(normalized, "signature") {
		return true
	}
	for _, marker := range []string{"apikey", "chaveapi", "token", "secret", "signature", "authorization", "credential", "password", "passwd", "session", "cookie", "oauth"} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func nextPageURL(headers []string, current *url.URL) (*url.URL, bool, error) {
	var selected *url.URL
	for _, header := range headers {
		for _, value := range splitLinkHeader(header) {
			parts := strings.Split(value, ";")
			if len(parts) < 2 {
				continue
			}
			relationIsNext := false
			for _, parameter := range parts[1:] {
				name, value, found := strings.Cut(strings.TrimSpace(parameter), "=")
				if found && strings.EqualFold(name, "rel") {
					for _, relation := range strings.Fields(strings.Trim(value, "\"' ")) {
						if strings.EqualFold(relation, "next") {
							relationIsNext = true
						}
					}
				}
			}
			if !relationIsNext {
				continue
			}
			target := strings.TrimSpace(parts[0])
			if len(target) < 3 || !strings.HasPrefix(target, "<") || !strings.HasSuffix(target, ">") {
				return nil, false, ErrInvalidPagination
			}
			target = strings.TrimSuffix(strings.TrimPrefix(target, "<"), ">")
			if strings.TrimSpace(target) == "" {
				return nil, false, ErrInvalidPagination
			}
			reference, err := url.Parse(target)
			if err != nil {
				return nil, false, ErrInvalidPagination
			}
			next := current.ResolveReference(reference)
			if next.Scheme != "https" || next.Host != OfficialAPIHost || next.User != nil || next.Fragment != "" || validateQuery(next.Query()) != nil {
				return nil, false, ErrInvalidPagination
			}
			if selected != nil && selected.String() != next.String() {
				return nil, false, ErrInvalidPagination
			}
			selected = next
		}
	}
	if selected == nil {
		return nil, false, nil
	}
	return selected, true, nil
}

func splitLinkHeader(header string) []string {
	var links []string
	start := 0
	inTarget := false
	for index, char := range header {
		switch char {
		case '<':
			inTarget = true
		case '>':
			inTarget = false
		case ',':
			if !inTarget {
				links = append(links, header[start:index])
				start = index + 1
			}
		}
	}
	if start <= len(header) {
		links = append(links, header[start:])
	}
	return links
}

func parseRetryAfter(raw string, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && seconds >= 0 {
		if seconds > int((24*time.Hour)/time.Second) {
			return 24 * time.Hour
		}
		return time.Duration(seconds) * time.Second
	}
	if retryAt, err := http.ParseTime(raw); err == nil && retryAt.After(now) {
		retry := retryAt.Sub(now)
		if retry > 24*time.Hour {
			return 24 * time.Hour
		}
		return retry
	}
	return 0
}

func isReservedHeader(header string) bool {
	switch strings.ToLower(header) {
	case "host", "content-length", "connection", "transfer-encoding", "upgrade":
		return true
	default:
		return false
	}
}
