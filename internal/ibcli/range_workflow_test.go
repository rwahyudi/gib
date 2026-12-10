package ibcli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestNetRangeListFiltersAndWarmsMetadataCache(t *testing.T) {
	rangeRows := []map[string]any{
		{"_ref": "range/one", "name": "DHCP", "comment": "Office", "network": "192.0.2.0/24", "network_view": "default", "start_addr": "192.0.2.10", "end_addr": "192.0.2.30"},
		{"_ref": "range/two", "name": "Remote", "comment": "Remote users", "network": "192.0.2.0/24", "network_view": "default", "start_addr": "192.0.2.50", "end_addr": "192.0.2.60"},
		{"_ref": "range/four", "name": "", "comment": "Comment label", "network": "192.0.2.0/24", "network_view": "default", "start_addr": "192.0.2.70", "end_addr": "192.0.2.80"},
		{"_ref": "range/three", "name": "DHCP", "comment": "Lab", "network": "198.51.100.0/24", "network_view": "Production", "start_addr": "198.51.100.10", "end_addr": "198.51.100.20"},
	}
	gets := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || trimWAPIPath(r.URL.Path) != "range" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusInternalServerError)
			return
		}
		gets++
		if got := r.URL.Query().Get("_return_fields"); got != rangeReturnFields {
			t.Errorf("_return_fields = %q, want %q", got, rangeReturnFields)
			http.Error(w, "unexpected return fields", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": rangeRows})
	}))
	defer server.Close()

	app, stdout := dnsWorkflowApp(t, server.URL, server.URL)
	if err := app.Execute([]string{"-o", "json", "net", "range", "list", "--network", "192.0.2.0/24", "--network-view", "default"}); err != nil {
		t.Fatalf("net range list: %v\nstdout:\n%s", err, stdout.String())
	}
	assertRangeJSONRows(t, stdout.String(), 3)
	var listed []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &listed); err != nil {
		t.Fatalf("decode range list: %v\n%s", err, stdout.String())
	}
	foundCommentLabel := false
	for _, row := range listed {
		if cleanString(row["name"]) == "Comment label" {
			foundCommentLabel = true
		}
	}
	if !foundCommentLabel {
		t.Errorf("range list did not fall back to comment for an empty name: %#v", listed)
	}
	for _, name := range []string{"DHCP", "Remote", "Comment label"} {
		if !strings.Contains(stdout.String(), name) {
			t.Errorf("range list missing %q: %s", name, stdout.String())
		}
	}
	if strings.Contains(stdout.String(), "198.51.100.0/24") {
		t.Fatalf("range list returned an unmatching network: %s", stdout.String())
	}

	stdout.Reset()
	if err := app.Execute([]string{"-o", "json", "net", "range", "search", "dhc", "--network-view", "default"}); err != nil {
		t.Fatalf("net range search: %v\nstdout:\n%s", err, stdout.String())
	}
	assertRangeJSONRows(t, stdout.String(), 1)
	var matches []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &matches); err != nil {
		t.Fatalf("decode range search: %v\n%s", err, stdout.String())
	}
	if cleanString(matches[0]["name"]) != "DHCP" {
		t.Fatalf("range search rows = %#v", matches)
	}
	if gets != 1 {
		t.Fatalf("range GETs = %d, want one GET and a cache-backed search", gets)
	}
}

func TestNetNextIPForRangeUsesRangeRefAndReturnsMetadata(t *testing.T) {
	var requests []string
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || trimWAPIPath(r.URL.Path) != "range/office" {
			t.Errorf("primary request = %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected primary request", http.StatusInternalServerError)
			return
		}
		requests = append(requests, "POST range/office")
		if got := r.URL.Query().Get("_function"); got != "next_available_ip" {
			t.Errorf("_function = %q, want next_available_ip", got)
			http.Error(w, "unexpected function", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ips": []string{"192.0.2.11"}})
	}))
	defer primary.Close()
	read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || trimWAPIPath(r.URL.Path) != "range" {
			t.Errorf("read request = %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected read request", http.StatusInternalServerError)
			return
		}
		requests = append(requests, "GET range")
		if got := r.URL.Query().Get("_return_fields"); got != rangeReturnFields {
			t.Errorf("_return_fields = %q, want %q", got, rangeReturnFields)
			http.Error(w, "unexpected return fields", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
			"_ref": "range/office", "name": "Office DHCP", "comment": "Office pool",
			"network": "192.0.2.0/24", "network_view": "default",
			"start_addr": "192.0.2.10", "end_addr": "192.0.2.30",
		}}})
	}))
	defer read.Close()

	app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
	if err := app.Execute([]string{"-o", "json", "net", "next-ip", "--range", "Office DHCP", "--network-view", "default"}); err != nil {
		t.Fatalf("net next-ip --range: %v\nstdout:\n%s", err, stdout.String())
	}
	if !reflect.DeepEqual(requests, []string{"GET range", "POST range/office"}) {
		t.Fatalf("requests = %#v", requests)
	}
	var rows []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatalf("decode next-ip result: %v\n%s", err, stdout.String())
	}
	if len(rows) != 1 || cleanString(rows[0]["ip"]) != "192.0.2.11" {
		t.Fatalf("next-ip rows = %#v", rows)
	}
	for key, want := range map[string]string{
		"name": "Office DHCP", "network": "192.0.2.0/24", "network_view": "default",
		"start_addr": "192.0.2.10", "end_addr": "192.0.2.30",
	} {
		if got := cleanString(rows[0][key]); got != want {
			t.Errorf("%s = %q, want %q; row = %#v", key, got, want, rows[0])
		}
	}
}

func TestNetNextIPRangeRejectsAmbiguousName(t *testing.T) {
	postCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			postCount++
			t.Errorf("ambiguous range unexpectedly posted to %s", r.URL.Path)
			http.Error(w, "unexpected POST", http.StatusInternalServerError)
			return
		}
		if r.Method != http.MethodGet || trimWAPIPath(r.URL.Path) != "range" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{
			{"_ref": "range/one", "name": "DHCP", "network": "192.0.2.0/24", "network_view": "default"},
			{"_ref": "range/two", "name": "DHCP", "network": "198.51.100.0/24", "network_view": "default"},
		}})
	}))
	defer server.Close()

	app, stdout := dnsWorkflowApp(t, server.URL, server.URL)
	err := app.Execute([]string{"-o", "json", "net", "next-ip", "--range", "DHCP", "--network-view", "default"})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "multiple ranges") {
		t.Fatalf("net next-ip duplicate range error = %v, want ambiguity error\nstdout:\n%s", err, stdout.String())
	}
	if postCount != 0 {
		t.Fatalf("range function POST count = %d, want zero", postCount)
	}
}

func TestNetNextIPRangeCompletionUsesExactSubnetAndView(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("range completion made live WAPI request: %s %s", r.Method, r.URL.String())
		http.Error(w, "completion must use local cache", http.StatusInternalServerError)
	}))
	defer server.Close()

	app := testApp(t)
	profile := writeCompletionProfile(t, app, server.URL)
	now := time.Now()
	rows := []map[string]any{
		{"name": "Shared", "network": "192.0.2.0/24", "network_view": "default", "start_addr": "192.0.2.1", "end_addr": "192.0.2.20"},
		{"name": "Shared", "network": "192.0.2.0/24", "network_view": "default", "start_addr": "192.0.2.21", "end_addr": "192.0.2.40"},
		{"name": "SharedView", "network": "192.0.2.0/24", "network_view": "Production", "start_addr": "192.0.2.41", "end_addr": "192.0.2.60"},
		{"name": "SharedSubnet", "network": "198.51.100.0/24", "network_view": "default", "start_addr": "198.51.100.1", "end_addr": "198.51.100.20"},
	}
	if err := app.writeBadgerCacheEntry(cacheEntryKey(netCacheKindRanges, cacheProfileName(profile), "default"), badgerCacheEntry{
		Kind: netCacheKindRanges, Profile: cacheProfileName(profile), NetworkView: "default",
		CachedAt: now.Unix(), StaleExpiresAt: now.Add(time.Hour).Unix(), Rows: rows,
	}); err != nil {
		t.Fatalf("write range cache: %v", err)
	}
	var stdout strings.Builder
	app.Stdout = &stdout
	app.Stderr = &strings.Builder{}
	app.gum = NewGum(app.Stdin, app.Stdout, app.Stderr)
	args := []string{"__complete", "net", "next-ip", "192.0.2.0/24", "--network-view", "default", "--range", "Sha"}
	if err := app.Execute(args); err != nil {
		t.Fatalf("range completion %v: %v", args, err)
	}
	output := stdout.String()
	if !strings.Contains(output, "Shared\t") || strings.Contains(output, "SharedView") || strings.Contains(output, "SharedSubnet") {
		t.Fatalf("range completion not scoped to exact subnet/view or prefix:\n%s", output)
	}
	if !strings.Contains(output, ":4") {
		t.Fatalf("range completion did not disable file completion:\n%s", output)
	}
}

func assertRangeJSONRows(t *testing.T, output string, count int) {
	t.Helper()
	var rows []map[string]any
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		t.Fatalf("decode range rows: %v\n%s", err, output)
	}
	if len(rows) != count {
		t.Fatalf("range row count = %d, want %d: %#v", len(rows), count, rows)
	}
	for _, row := range rows {
		for _, key := range []string{"name", "network_view", "start_addr", "end_addr"} {
			if _, ok := row[key]; !ok {
				t.Errorf("range row missing %q: %#v", key, row)
			}
		}
	}
}
