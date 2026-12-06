package transferegov_especiais

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxResponseBytes = int64(64 << 20)

type APIConfig struct {
	Headers          http.Header `json:"-"`
	Transport        http.RoundTripper
	MaxResponseBytes int64
}

type APIClient struct {
	client           *http.Client
	headers          http.Header
	maxResponseBytes int64
}

type APIPage struct {
	SourceURL         string    `json:"source_url"`
	FetchedAt         time.Time `json:"fetched_at"`
	Body              []byte    `json:"-"`
	ContentType       string    `json:"content_type,omitempty"`
	ETag              string    `json:"etag,omitempty"`
	LastModified      string    `json:"last_modified,omitempty"`
	CursorFingerprint string    `json:"cursor_fingerprint"`
	NextCursor        string    `json:"next_cursor,omitempty"`
}

type APIImportSummary struct {
	ImportSummary
	NextCursor string `json:"next_cursor,omitempty"`
}

type APICollectionOptions struct {
	JSON             JSONOptions
	MaxPages         int
	MaxTotalBytes    int64
	KeepSourceFields bool
}

type APICollectionSummary struct {
	ImportSummary
	Pages              int   `json:"pages"`
	TotalBytes         int64 `json:"total_bytes"`
	PaginationComplete bool  `json:"pagination_complete"`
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

func NewAPIClient(config APIConfig) (*APIClient, error) {
	maxBytes := config.MaxResponseBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxPageBytes
	}
	if maxBytes < 1 || maxBytes > maxResponseBytes {
		return nil, ErrInvalidAPIConfig
	}
	headers := make(http.Header, len(config.Headers))
	for name, values := range config.Headers {
		canonical := http.CanonicalHeaderKey(strings.TrimSpace(name))
		if !validHeaderName(canonical) || reservedRequestHeader(canonical) || len(values) > 20 {
			return nil, ErrInvalidAPIConfig
		}
		for _, value := range values {
			if len(value) > 4096 || strings.ContainsAny(value, "\x00\r\n") {
				return nil, ErrInvalidAPIConfig
			}
			headers.Add(canonical, value)
		}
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
	return &APIClient{client: client, headers: headers, maxResponseBytes: maxBytes}, nil
}

// FetchPage requests one configured endpoint page. The API contract is not
// verified; endpoint and initial filters are caller supplied, and only a
// same-origin Link rel=next cursor is followed on the next call.
func (client *APIClient) FetchPage(ctx context.Context, path string, query url.Values, cursor string) (APIPage, error) {
	if client == nil || client.client == nil || ctx == nil {
		return APIPage{}, ErrInvalidInput
	}
	current, err := makeInitialURL(path, query)
	if err != nil {
		return APIPage{}, err
	}
	if cursor != "" {
		current, err = parseCursor(cursor)
		if err != nil {
			return APIPage{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return APIPage{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, current.String(), nil)
	if err != nil {
		return APIPage{}, ErrInvalidInput
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Accept-Encoding", "identity")
	for name, values := range client.headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	response, err := client.client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return APIPage{}, ctx.Err()
		}
		return APIPage{}, errors.New("FED-02 API request failed")
	}
	if response.Body == nil {
		return APIPage{}, errors.New("FED-02 API response was empty")
	}
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		response.Body.Close()
		return APIPage{}, ErrUnexpectedRedirect
	}
	if response.StatusCode != http.StatusOK {
		retryAfter := parseRetryAfter(response.Header.Get("Retry-After"), time.Now())
		status := response.StatusCode
		response.Body.Close()
		return APIPage{}, UpstreamError{StatusCode: status, RetryAfter: retryAfter}
	}
	if encoding := strings.TrimSpace(response.Header.Get("Content-Encoding")); encoding != "" && !strings.EqualFold(encoding, "identity") {
		response.Body.Close()
		return APIPage{}, ErrUnsupportedEncoding
	}
	body, readErr := io.ReadAll(io.LimitReader(response.Body, client.maxResponseBytes+1))
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil {
		return APIPage{}, errors.New("FED-02 API response could not be read")
	}
	if int64(len(body)) > client.maxResponseBytes {
		return APIPage{}, ErrResponseTooLarge
	}
	nextCursor, err := nextPageCursor(response.Header.Values("Link"), current)
	if err != nil {
		return APIPage{}, err
	}
	digest := sha256.Sum256([]byte(current.String()))
	return APIPage{
		SourceURL: provenanceURL(current), FetchedAt: time.Now().UTC(), Body: body,
		ContentType: response.Header.Get("Content-Type"), ETag: response.Header.Get("ETag"),
		LastModified: response.Header.Get("Last-Modified"), CursorFingerprint: hex.EncodeToString(digest[:]),
		NextCursor: nextCursor,
	}, nil
}

// ImportJSONPage stages the untouched response before mapping its candidate
// records. The caller must discard staged raw/records if this method fails.
func (client *APIClient) ImportJSONPage(ctx context.Context, datasetID, path string, query url.Values, cursor string,
	options JSONOptions, archive APIPageArchiver, emit RecordHandler) (APIImportSummary, error) {
	if archive == nil || emit == nil {
		return APIImportSummary{}, ErrInvalidInput
	}
	page, err := client.FetchPage(ctx, path, query, cursor)
	if err != nil {
		return APIImportSummary{}, err
	}
	pageBodyForMapping := bytes.Clone(page.Body)
	if archiveErr := archive(page); archiveErr != nil {
		return APIImportSummary{}, ErrRawArchiveFailed
	}
	responseMetadata, err := apiResponseMetadata(page)
	if err != nil {
		return APIImportSummary{}, err
	}
	options.SourceURL = page.SourceURL
	options.ObservedAt = page.FetchedAt
	options.PageNumber = max(options.PageNumber, 1)
	options.CursorFingerprint = page.CursorFingerprint
	if page.ETag != "" {
		options.SourceVersion = page.ETag
	} else if page.LastModified != "" {
		options.SourceVersion = page.LastModified
	}
	summary, err := StreamJSONRecords(ctx, datasetID, bytes.NewReader(pageBodyForMapping), options, func(record Record) error {
		record.ResponseMetadata = responseMetadata
		return emit(record)
	})
	result := APIImportSummary{ImportSummary: summary, NextCursor: page.NextCursor}
	if err != nil {
		return result, err
	}
	return result, nil
}

// ImportJSONPages fetches and validates a complete Link pagination chain before
// handing any mapped record to the publisher. Raw pages are archived as they
// arrive; a later fetch or parse failure therefore leaves raw evidence but no
// partial observations. The cursor is caller supplied and is never logged.
func (client *APIClient) ImportJSONPages(ctx context.Context, datasetID, path string, query url.Values, cursor string,
	options APICollectionOptions, archive APIPageArchiver, emit RecordHandler) (APICollectionSummary, error) {
	if client == nil || client.client == nil || ctx == nil || archive == nil || emit == nil {
		return APICollectionSummary{}, ErrInvalidInput
	}
	if _, ok := datasetContracts[datasetID]; !ok {
		return APICollectionSummary{}, ErrUnsupportedDataset
	}
	maxPages := options.MaxPages
	if maxPages == 0 {
		maxPages = DefaultMaxDatasetPages
	}
	if maxPages < 1 || maxPages > MaxDatasetPages {
		return APICollectionSummary{}, ErrInvalidInput
	}
	maxTotalBytes := options.MaxTotalBytes
	if maxTotalBytes == 0 {
		maxTotalBytes = DefaultMaxDatasetBytes
	}
	if maxTotalBytes < 1 || maxTotalBytes > MaxDatasetBytes {
		return APICollectionSummary{}, ErrInvalidInput
	}
	maxRecords := options.JSON.MaxRecords
	if maxRecords == 0 {
		maxRecords = DefaultMaxRecords
	}
	if maxRecords < 1 || maxRecords > DefaultMaxRecords || options.JSON.MaxBytes < 0 || options.JSON.MaxBytes > MaxPageBytes ||
		options.JSON.PageNumber < 0 {
		return APICollectionSummary{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return APICollectionSummary{}, err
	}

	pageNumber := options.JSON.PageNumber
	if pageNumber == 0 {
		pageNumber = 1
	}
	currentCursor := cursor
	seenPages := make(map[string]struct{}, maxPages)
	staged := make([]Record, 0)
	exercises := make(map[string]struct{})
	result := APICollectionSummary{ImportSummary: summaryFor(datasetID, 0, exercises)}
	for result.Pages < maxPages {
		page, err := client.FetchPage(ctx, path, query, currentCursor)
		if err != nil {
			return collectionSummary(datasetID, len(staged), exercises, result), err
		}
		if _, seen := seenPages[page.CursorFingerprint]; seen {
			return collectionSummary(datasetID, len(staged), exercises, result), ErrInvalidPagination
		}
		seenPages[page.CursorFingerprint] = struct{}{}
		pageBytes := int64(len(page.Body))
		if pageBytes > maxTotalBytes-result.TotalBytes {
			return collectionSummary(datasetID, len(staged), exercises, result), ErrCollectionTooLarge
		}
		pageBodyForMapping := bytes.Clone(page.Body)
		if err := archive(page); err != nil {
			return collectionSummary(datasetID, len(staged), exercises, result), ErrRawArchiveFailed
		}
		responseMetadata, err := apiResponseMetadata(page)
		if err != nil {
			return collectionSummary(datasetID, len(staged), exercises, result), err
		}
		pageIndex := result.Pages
		result.Pages++
		result.TotalBytes += pageBytes

		remainingRecords := maxRecords - len(staged)
		if remainingRecords < 1 {
			return collectionSummary(datasetID, len(staged), exercises, result), ErrInvalidInput
		}
		pageOptions := options.JSON
		pageOptions.PageNumber = pageNumber + pageIndex
		pageOptions.MaxRecords = remainingRecords
		pageOptions.SourceURL = page.SourceURL
		pageOptions.ObservedAt = page.FetchedAt
		pageOptions.CursorFingerprint = page.CursorFingerprint
		if page.ETag != "" {
			pageOptions.SourceVersion = page.ETag
		} else if page.LastModified != "" {
			pageOptions.SourceVersion = page.LastModified
		}
		pageRecords := make([]Record, 0)
		pageSummary, err := StreamJSONRecords(ctx, datasetID, bytes.NewReader(pageBodyForMapping), pageOptions, func(record Record) error {
			record.ResponseMetadata = responseMetadata
			if !options.KeepSourceFields {
				record.SourceFields = nil
			}
			pageRecords = append(pageRecords, record)
			return nil
		})
		if err != nil {
			return collectionSummary(datasetID, len(staged)+len(pageRecords), exercises, result), err
		}
		staged = append(staged, pageRecords...)
		for _, exercise := range pageSummary.Exercises {
			exercises[exercise] = struct{}{}
		}
		result.ImportSummary = summaryFor(datasetID, len(staged), exercises)

		if page.NextCursor == "" {
			break
		}
		if result.Pages == maxPages || cursorFingerprintSeen(cursorFingerprint(page.NextCursor), seenPages) {
			if result.Pages == maxPages {
				return collectionSummary(datasetID, len(staged), exercises, result), ErrTooManyPages
			}
			return collectionSummary(datasetID, len(staged), exercises, result), ErrInvalidPagination
		}
		currentCursor = page.NextCursor
	}
	result.PaginationComplete = true

	for _, record := range staged {
		if err := ctx.Err(); err != nil {
			return collectionSummary(datasetID, len(staged), exercises, result), err
		}
		if err := emit(record); err != nil {
			return collectionSummary(datasetID, len(staged), exercises, result), sanitizeHandlerError(err)
		}
	}
	return collectionSummary(datasetID, len(staged), exercises, result), nil
}

func cursorFingerprint(cursor string) string {
	digest := sha256.Sum256([]byte(cursor))
	return hex.EncodeToString(digest[:])
}

func cursorFingerprintSeen(fingerprint string, seen map[string]struct{}) bool {
	_, exists := seen[fingerprint]
	return exists
}

func collectionSummary(datasetID string, rows int, exercises map[string]struct{}, current APICollectionSummary) APICollectionSummary {
	current.ImportSummary = summaryFor(datasetID, rows, exercises)
	return current
}

func apiResponseMetadata(page APIPage) (json.RawMessage, error) {
	metadata := make(map[string]string, 3)
	for name, value := range map[string]string{
		"content_type":  page.ContentType,
		"etag":          page.ETag,
		"last_modified": page.LastModified,
	} {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if len(value) > 4096 || strings.ContainsAny(value, "\x00\r\n") {
			return nil, ErrInvalidInput
		}
		metadata[name] = value
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return nil, ErrInvalidInput
	}
	return encoded, nil
}

func makeInitialURL(path string, query url.Values) (*url.URL, error) {
	if path == "" || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "?#\\\r\n") {
		return nil, ErrInvalidAPIConfig
	}
	parsed, err := url.Parse(path)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" || !safePath(parsed.Path) {
		return nil, ErrInvalidAPIConfig
	}
	if err := validateQuery(query); err != nil {
		return nil, err
	}
	parsed.Scheme = "https"
	parsed.Host = OfficialAPIHost
	parsed.RawQuery = query.Encode()
	return parsed, nil
}

func parseCursor(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || !sameOrigin(parsed) || parsed.User != nil || parsed.Fragment != "" || !safePath(parsed.Path) || validateEncodedQuery(parsed) != nil {
		return nil, ErrInvalidPagination
	}
	return parsed, nil
}

func safePath(path string) bool {
	if path == "" || strings.ContainsAny(path, "\\\x00\r\n") {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func validateQuery(query url.Values) error {
	if len(query) > 100 {
		return ErrInvalidAPIConfig
	}
	for name, values := range query {
		if strings.TrimSpace(name) != name || name == "" || len(name) > 128 || strings.ContainsAny(name, "\x00\r\n") || len(values) > 100 || credentialQueryName(name) {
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

func validateEncodedQuery(parsed *url.URL) error { return validateQuery(parsed.Query()) }

func credentialQueryName(name string) bool {
	normalized := strings.NewReplacer("-", "", "_", "", ".", "").Replace(strings.ToLower(name))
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

func reservedRequestHeader(name string) bool {
	switch strings.ToLower(name) {
	case "host", "connection", "content-length", "transfer-encoding", "proxy-authorization", "cookie":
		return true
	default:
		return false
	}
}

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, value := range name {
		if value <= 32 || value >= 127 || strings.ContainsRune("()<>@,;:\\\"/[]?={} \t", value) {
			return false
		}
	}
	return true
}

func sameOrigin(parsed *url.URL) bool {
	return parsed != nil && parsed.Scheme == "https" && strings.EqualFold(parsed.Hostname(), OfficialAPIHost) && (parsed.Port() == "" || parsed.Port() == "443")
}

func nextPageCursor(headers []string, current *url.URL) (string, error) {
	var next *url.URL
	for _, header := range headers {
		links, err := splitLinkHeader(header)
		if err != nil {
			return "", ErrInvalidPagination
		}
		for _, link := range links {
			left := strings.IndexByte(link, '<')
			right := strings.IndexByte(link, '>')
			parameterStart := strings.IndexByte(link, ';')
			if left >= 0 && right > left {
				parameterStart = right + 1
			}
			relationIsNext := false
			parameters := ""
			if parameterStart >= 0 {
				parameters = link[parameterStart:]
			}
			parametersList, err := splitLinkParameters(parameters)
			if err != nil {
				return "", ErrInvalidPagination
			}
			for _, parameter := range parametersList {
				name, value, found := strings.Cut(strings.TrimSpace(parameter), "=")
				if !found || !strings.EqualFold(name, "rel") {
					continue
				}
				for _, relation := range strings.Fields(strings.Trim(value, "\"' ")) {
					if strings.EqualFold(relation, "next") {
						relationIsNext = true
					}
				}
			}
			if !relationIsNext {
				continue
			}
			if left < 0 || right <= left || strings.TrimSpace(link[:left]) != "" {
				return "", ErrInvalidPagination
			}
			target, err := url.Parse(link[left+1 : right])
			if err != nil {
				return "", ErrInvalidPagination
			}
			resolved := current.ResolveReference(target)
			if !sameOrigin(resolved) || resolved.User != nil || resolved.Fragment != "" || !safePath(resolved.Path) || validateEncodedQuery(resolved) != nil {
				return "", ErrInvalidPagination
			}
			if next != nil && next.String() != resolved.String() {
				return "", ErrInvalidPagination
			}
			next = resolved
		}
	}
	if next == nil {
		return "", nil
	}
	if next.String() == current.String() {
		return "", ErrInvalidPagination
	}
	return next.String(), nil
}

func splitLinkHeader(header string) ([]string, error) {
	var links []string
	start := 0
	inAngle, inQuote, escaped := false, false, false
	for index := 0; index < len(header); index++ {
		value := header[index]
		if inQuote {
			if escaped {
				escaped = false
				continue
			}
			if value == '\\' {
				escaped = true
				continue
			}
			if value == '"' {
				inQuote = false
			}
			continue
		}
		switch value {
		case '<':
			if inAngle {
				return nil, ErrInvalidPagination
			}
			inAngle = true
		case '>':
			if !inAngle {
				return nil, ErrInvalidPagination
			}
			inAngle = false
		case '"':
			inQuote = true
		case ',':
			if !inAngle && !inQuote {
				links = append(links, strings.TrimSpace(header[start:index]))
				start = index + 1
			}
		}
	}
	if tail := strings.TrimSpace(header[start:]); tail != "" {
		links = append(links, tail)
	}
	if inAngle || inQuote || escaped {
		return nil, ErrInvalidPagination
	}
	return links, nil
}

func splitLinkParameters(parameters string) ([]string, error) {
	var parts []string
	start := 0
	inQuote, escaped := false, false
	for index := 0; index < len(parameters); index++ {
		value := parameters[index]
		if inQuote {
			if escaped {
				escaped = false
				continue
			}
			switch value {
			case '\\':
				escaped = true
			case '"':
				inQuote = false
			}
			continue
		}
		switch value {
		case '"':
			inQuote = true
		case ';':
			parts = append(parts, parameters[start:index])
			start = index + 1
		}
	}
	if inQuote || escaped {
		return nil, ErrInvalidPagination
	}
	return append(parts, parameters[start:]), nil
}

func provenanceURL(current *url.URL) string {
	provenance := *current
	provenance.RawQuery = ""
	provenance.ForceQuery = false
	provenance.Fragment = ""
	return provenance.String()
}

func parseRetryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil && seconds > 0 {
		if seconds > int64((24*time.Hour)/time.Second) {
			return 24 * time.Hour
		}
		return time.Duration(seconds) * time.Second
	}
	if retryAt, err := http.ParseTime(value); err == nil && retryAt.After(now) {
		return min(retryAt.Sub(now), 24*time.Hour)
	}
	return 0
}
