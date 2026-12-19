package ibcli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type WapiError struct {
	Status int
	Text   string
}

func (e *WapiError) Error() string {
	if e.Status > 0 {
		return fmt.Sprintf("Infoblox WAPI %d: %s", e.Status, e.Text)
	}
	return e.Text
}

type WapiClient struct {
	Server                string
	ReadServer            string
	ReadVerifySSL         bool
	TLSFingerprint        string
	ReadTLSFingerprint    string
	WAPIVersion           string
	Username              string
	Password              string
	View                  string
	ForcePrimaryReads     bool
	cacheRefreshStartedAt int64
	httpClient            *http.Client
	readHTTPClient        *http.Client
	debug                 func(string, ...debugField)
	context               context.Context
}

const (
	minWAPIIdleConns = 32
)

var maxWAPIResponseBytes = 64 << 20

func (a *App) newClient(profile Profile) *WapiClient {
	profile = profile.complete()
	timeout := profile.Timeout
	if timeout == 0 {
		timeout = defaultTimeoutSeconds
	}

	httpClient := a.newWAPIHTTPClient(profile.VerifySSL, timeout, profile.TLSFingerprint)
	readHTTPClient := httpClient
	if profile.ReadServer != "" && (profile.ReadServerVerifySSL != profile.VerifySSL || profile.ReadTLSFingerprint != profile.TLSFingerprint) {
		readHTTPClient = a.newWAPIHTTPClient(profile.ReadServerVerifySSL, timeout, profile.ReadTLSFingerprint)
	}

	// read_server is intentionally optional. When config did not find a usable
	// Grid Master Candidate, reads and writes both go to the primary server.
	readServer := profile.ReadServer
	if readServer == "" {
		readServer = profile.Server
	}
	client := &WapiClient{
		Server:             profile.Server,
		ReadServer:         readServer,
		ReadVerifySSL:      profile.ReadServerVerifySSL,
		TLSFingerprint:     profile.TLSFingerprint,
		ReadTLSFingerprint: profile.ReadTLSFingerprint,
		WAPIVersion:        strings.TrimLeft(profile.WAPIVersion, "/"),
		Username:           profile.Username,
		Password:           profile.Password,
		View:               profile.DNSView,
		httpClient:         httpClient,
		readHTTPClient:     readHTTPClient,
		context:            a.requestContext,
	}
	if a.debugEnabled() {
		client.debug = a.debugEvent
	}
	return client
}

func (a *App) newWAPIHTTPClient(verifySSL bool, timeoutSeconds int, fingerprint string) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	a.tuneWAPITransport(transport)
	if !verifySSL || a.tlsRootCAs != nil || fingerprint != "" {
		tlsConfig := &tls.Config{}
		if !verifySSL || fingerprint != "" {
			tlsConfig.InsecureSkipVerify = true // #nosec G402 -- operator-controlled Infoblox profile setting
		}
		if fingerprint != "" {
			tlsConfig.VerifyConnection = certificateFingerprintVerifier(fingerprint)
		}
		if a.tlsRootCAs != nil {
			tlsConfig.RootCAs = a.tlsRootCAs
		}
		transport.TLSClientConfig = tlsConfig
	}
	return &http.Client{
		Timeout:   time.Duration(timeoutSeconds) * time.Second,
		Transport: transport,
	}
}

func certificateFingerprintVerifier(fingerprint string) func(tls.ConnectionState) error {
	expected := normalizeCertificateFingerprint(fingerprint)
	return func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return cliError("TLS peer did not provide a certificate")
		}
		sum := sha256.Sum256(state.PeerCertificates[0].Raw)
		if actual := normalizeCertificateFingerprint(fmt.Sprintf("%X", sum[:])); actual != expected {
			return cliError("TLS certificate fingerprint does not match the configured profile")
		}
		return nil
	}
}

func (a *App) tuneWAPITransport(transport *http.Transport) {
	if transport == nil {
		return
	}
	workerLimit := a.dnsSearchWorkerLimit()
	desiredIdleConns := workerLimit * 2
	if desiredIdleConns < minWAPIIdleConns {
		desiredIdleConns = minWAPIIdleConns
	}
	if transport.MaxIdleConns < desiredIdleConns {
		transport.MaxIdleConns = desiredIdleConns
	}
	transport.MaxIdleConnsPerHost = desiredIdleConns
	transport.MaxConnsPerHost = desiredIdleConns
}

func (c *WapiClient) clone() *WapiClient {
	if c == nil {
		return nil
	}
	cloned := *c
	return &cloned
}

func normalizeServer(value string) (string, error) {
	server := strings.TrimRight(strings.TrimSpace(value), "/")
	if server == "" {
		return "", cliError("Infoblox server is required")
	}
	if !strings.Contains(server, "://") {
		server = "https://" + server
	}
	parsed, err := url.Parse(server)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", cliError("invalid Infoblox server URL: %s", value)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", cliError("invalid Infoblox server URL scheme %q; use https:// or http://", parsed.Scheme)
	}

	// Operators often paste a full WAPI URL. Store only the appliance base URL
	// so versioned paths are generated consistently by endpoint().
	parsed.Path = stripWAPIPath(strings.TrimRight(parsed.Path, "/"))
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func stripWAPIPath(path string) string {
	lower := strings.ToLower(path)
	if index := strings.Index(lower, "/wapi/v"); index >= 0 {
		return strings.TrimRight(path[:index], "/")
	}
	return path
}

func (c *WapiClient) Request(method, objectPath string, params url.Values, payload any) (any, error) {
	return c.request(method, objectPath, params, payload, true)
}

func (c *WapiClient) RequestUnauthenticated(method, objectPath string, params url.Values, payload any) (any, error) {
	return c.request(method, objectPath, params, payload, false)
}

func (c *WapiClient) request(method, objectPath string, params url.Values, payload any, authenticate bool) (any, error) {
	method = strings.ToUpper(strings.TrimSpace(method))

	// Only GET is allowed to use the read endpoint. All write verbs stay on the
	// primary Grid Master because GCM read-only API support is not writable.
	// High-parallel DNS search can force selected worker GETs back to primary
	// while keeping the same pooled HTTP transport.
	base := c.Server
	if method == http.MethodGet && c.ReadServer != "" && !c.ForcePrimaryReads {
		base = c.ReadServer
	}
	target := "primary"
	if method == http.MethodGet && c.ReadServer != "" && base == c.ReadServer {
		target = "read"
	}
	httpClient := c.httpClient
	if target == "read" && c.readHTTPClient != nil {
		httpClient = c.readHTTPClient
	}
	endpoint := c.endpoint(base, objectPath, params)
	started := time.Now()
	if c.debug != nil {
		c.debugEvent("wapi start", df("method", method), df("object", objectPath), df("target", target), df("params", safeWAPIParamSummary(params)), df("payload", payload != nil))
	}

	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(c.requestContext(), method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if authenticate {
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(c.Username+":"+c.Password)))
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		wrapped := cliError("cannot reach Infoblox: %v", err)
		c.debugEvent("wapi error", df("method", method), df("object", objectPath), df("target", target), df("duration", time.Since(started)), df("error", wrapped.Error()))
		return nil, wrapped
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxWAPIResponseBytes)+1))
	if err != nil {
		c.debugEvent("wapi error", df("method", method), df("object", objectPath), df("target", target), df("status", resp.StatusCode), df("duration", time.Since(started)), df("error", err.Error()))
		return nil, err
	}
	if len(raw) > maxWAPIResponseBytes {
		err := cliError("Infoblox WAPI response exceeds the %d MiB limit", maxWAPIResponseBytes>>20)
		c.debugEvent("wapi error", df("method", method), df("object", objectPath), df("target", target), df("status", resp.StatusCode), df("duration", time.Since(started)), df("error", err.Error()))
		return nil, err
	}
	if resp.StatusCode >= 400 {
		wapiErr := &WapiError{Status: resp.StatusCode, Text: formatWapiError(raw)}
		c.debugEvent("wapi error", df("method", method), df("object", objectPath), df("target", target), df("status", resp.StatusCode), df("bytes", len(raw)), df("duration", time.Since(started)), df("error", wapiErr.Error()))
		return nil, wapiErr
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		c.debugEvent("wapi done", df("method", method), df("object", objectPath), df("target", target), df("status", resp.StatusCode), df("bytes", len(raw)), df("duration", time.Since(started)))
		return nil, nil
	}
	var result any
	if err := json.Unmarshal(raw, &result); err != nil {
		c.debugEvent("wapi error", df("method", method), df("object", objectPath), df("target", target), df("status", resp.StatusCode), df("duration", time.Since(started)), df("error", err.Error()))
		return nil, nonJSONWapiResponseError(method, objectPath, resp, raw)
	}
	c.debugEvent("wapi done", df("method", method), df("object", objectPath), df("target", target), df("status", resp.StatusCode), df("bytes", len(raw)), df("duration", time.Since(started)))
	return result, nil
}

func (c *WapiClient) requestContext() context.Context {
	if c != nil && c.context != nil {
		return c.context
	}
	return context.Background()
}

func (c *WapiClient) debugEvent(event string, fields ...debugField) {
	if c != nil && c.debug != nil {
		c.debug(event, fields...)
	}
}

func (c *WapiClient) endpoint(base, objectPath string, params url.Values) string {
	path := strings.TrimRight(base, "/") + "/wapi/" + strings.Trim(c.WAPIVersion, "/") + "/" + strings.TrimLeft(objectPath, "/")
	if encoded := params.Encode(); encoded != "" {
		path += "?" + encoded
	}
	return path
}

func formatWapiError(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err == nil {
		for _, key := range []string{"text", "Error", "error"} {
			if value := strings.TrimSpace(fmt.Sprint(payload[key])); value != "" && value != "<nil>" {
				return value
			}
		}
	}
	if text == "" {
		return "empty error response"
	}
	return text
}

func nonJSONWapiResponseError(method, objectPath string, resp *http.Response, raw []byte) error {
	details := []string{fmt.Sprintf("status %d", resp.StatusCode)}
	if contentType := strings.TrimSpace(resp.Header.Get("Content-Type")); contentType != "" {
		details = append(details, "content-type "+contentType)
	}
	message := fmt.Sprintf(
		"non-JSON response for %s %s (%s)",
		strings.ToUpper(strings.TrimSpace(method)),
		strings.TrimLeft(objectPath, "/"),
		strings.Join(details, ", "),
	)
	if snippet := responseSnippet(raw); snippet != "" {
		message += ": " + snippet
	}
	message += ". Check the configured Infoblox server, WAPI version, authentication, and any proxy or login page in front of WAPI."
	return &WapiError{Status: resp.StatusCode, Text: message}
}

func responseSnippet(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	text = strings.Join(strings.Fields(text), " ")
	const maxSnippet = 180
	if len(text) > maxSnippet {
		return text[:maxSnippet] + "..."
	}
	return text
}

func pagedQuery(client *WapiClient, objectType string, params url.Values) ([]map[string]any, error) {
	return pagedQueryWithPageSize(client, objectType, params, wapiPageSize)
}

func pagedQueryWithPageSize(client *WapiClient, objectType string, params url.Values, pageSize int) ([]map[string]any, error) {
	rows, _, err := pagedQueryWithPageSizeComplete(client, objectType, params, pageSize)
	return rows, err
}

func pagedQueryWithPageSizeComplete(client *WapiClient, objectType string, params url.Values, pageSize int) ([]map[string]any, bool, error) {
	// Infoblox returns either a plain list or an object with result/next_page_id
	// depending on paging support and object type. A plain list exactly at the
	// requested page size is ambiguous: it may be truncated with no continuation
	// token, so callers that cache all rows must treat it as incomplete.
	pageParams := cloneValues(params)
	pageParams.Set("_paging", "1")
	pageParams.Set("_return_as_object", "1")
	if pageSize <= 0 {
		pageSize = wapiPageSize
	}
	pageParams.Set("_max_results", fmt.Sprint(pageSize))

	var results []map[string]any
	pageID := ""
	for {
		requestParams := cloneValues(pageParams)
		if pageID != "" {
			requestParams.Set("_page_id", pageID)
		}
		response, err := client.Request(http.MethodGet, objectType, requestParams, nil)
		if err != nil {
			return nil, false, err
		}
		switch typed := response.(type) {
		case []any:
			rows := mapSliceFromAny(typed)
			if len(rows) != len(typed) {
				return results, false, nil
			}
			if len(rows) == pageSize {
				return nil, false, cliError("WAPI returned an ambiguous plain list of exactly %d rows; the result may be incomplete", pageSize)
			}
			return append(results, rows...), true, nil
		case map[string]any:
			raw, exists := typed["result"]
			if !exists {
				return results, false, nil
			}
			if raw != nil {
				page, ok := raw.([]any)
				if !ok {
					return results, false, nil
				}
				rows := mapSliceFromAny(page)
				if len(rows) != len(page) {
					return results, false, nil
				}
				results = append(results, rows...)
			}
			pageID = strings.TrimSpace(fmt.Sprint(typed["next_page_id"]))
			if pageID == "" || pageID == "<nil>" {
				return results, true, nil
			}
		default:
			return results, false, nil
		}
	}
}

func mapSliceFromAny(value any) []map[string]any {
	var rows []map[string]any
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if row, ok := item.(map[string]any); ok {
				rows = append(rows, row)
			}
		}
	case []map[string]any:
		rows = append(rows, typed...)
	}
	return rows
}

func cloneValues(values url.Values) url.Values {
	cloned := url.Values{}
	for key, list := range values {
		for _, value := range list {
			cloned.Add(key, value)
		}
	}
	return cloned
}

func safeWAPIParamSummary(params url.Values) string {
	if len(params) == 0 {
		return ""
	}
	safeKeys := []string{"_function", "_max_results", "_page_id", "_return_fields", "fqdn", "name", "network", "network_view", "view"}
	var parts []string
	for _, key := range safeKeys {
		values := params[key]
		if len(values) == 0 {
			continue
		}
		parts = append(parts, key+"="+strings.Join(values, ","))
	}
	if len(parts) == 0 {
		for key := range params {
			parts = append(parts, key)
		}
		sort.Strings(parts)
		return strings.Join(parts, ",")
	}
	return strings.Join(parts, ",")
}
