package ibcli

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDNSViewDiffJSONComparesCanonicalRecords(t *testing.T) {
	app, stdout := dnsViewDiffCachedApp(t,
		[]map[string]any{
			{"type": "record:a", "name": "www", "zone": "example.com", "ipv4addr": "192.0.2.10"},
			{"type": "record:txt", "name": "same", "zone": "example.com", "text": "z"},
			{"type": "record:txt", "name": "same", "zone": "example.com", "text": "a"},
			{"type": "record:a", "name": "changed", "zone": "example.com", "ipv4addr": "192.0.2.11"},
			{"type": "record:aaaa", "name": "left", "zone": "example.com", "ipv6addr": "2001:db8::1"},
		},
		[]map[string]any{
			{"type": "record:a", "name": "www.example.com.", "zone": "example.com", "ipv4addr": "192.0.2.10"},
			{"type": "record:txt", "name": "same.example.com.", "zone": "example.com", "text": "a"},
			{"type": "record:txt", "name": "same", "zone": "example.com", "text": "z"},
			{"type": "record:a", "name": "changed.example.com.", "zone": "example.com", "ipv4addr": "192.0.2.12"},
			{"type": "record:cname", "name": "right", "zone": "example.com", "canonical": "target.example.com"},
		},
	)

	if err := app.Execute([]string{"-o", "json", "dns", "view", "diff", "example.com", "blue", "green"}); err != nil {
		t.Fatalf("view diff: %v\nstdout:\n%s", err, stdout.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatalf("decode JSON output: %v\nstdout:\n%s", err, stdout.String())
	}

	byName := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		name, ok := row["name"].(string)
		if !ok {
			t.Fatalf("row has non-string name: %#v", row)
		}
		byName[name] = row
	}
	if len(byName) != 3 {
		t.Fatalf("diff rows = %#v; want three distinct differences (equal/reordered records omitted)", rows)
	}
	assertViewDiffRow(t, byName, "changed.example.com", "changed", "a", "blue", "green", []string{"192.0.2.11"}, []string{"192.0.2.12"})
	assertViewDiffRow(t, byName, "left.example.com", "only_view1", "aaaa", "blue", "green", []string{"2001:db8::1"}, []string{})
	assertViewDiffRow(t, byName, "right.example.com", "only_view2", "cname", "blue", "green", []string{}, []string{"target.example.com"})
	if _, exists := byName["same.example.com"]; exists {
		t.Fatalf("reordered TXT values were reported as a difference: %#v", byName["same.example.com"])
	}
	if _, exists := byName["www.example.com"]; exists {
		t.Fatalf("equal records were reported as a difference: %#v", byName["www.example.com"])
	}
}

func TestDNSViewDiffCSVAndTableOutput(t *testing.T) {
	for _, output := range []string{"csv", "table"} {
		t.Run(output, func(t *testing.T) {
			app, stdout := dnsViewDiffCachedApp(t,
				[]map[string]any{{"type": "record:a", "name": "old", "zone": "example.com", "ipv4addr": "192.0.2.1"}},
				[]map[string]any{{"type": "record:a", "name": "new", "zone": "example.com", "ipv4addr": "192.0.2.2"}},
			)
			if err := app.Execute([]string{"-o", output, "dns", "view", "diff", "example.com", "blue", "green"}); err != nil {
				t.Fatalf("view diff: %v\nstdout:\n%s", err, stdout.String())
			}
			switch output {
			case "csv":
				records, err := csv.NewReader(strings.NewReader(stdout.String())).ReadAll()
				if err != nil {
					t.Fatalf("parse CSV: %v\nstdout:\n%s", err, stdout.String())
				}
				if len(records) != 3 || len(records[0]) == 0 {
					t.Fatalf("CSV records = %#v, want header and two result rows", records)
				}
				if !strings.Contains(stdout.String(), "old.example.com") || !strings.Contains(stdout.String(), "new.example.com") {
					t.Fatalf("CSV missing canonical record names:\n%s", stdout.String())
				}
				for _, status := range []string{"only_view1", "only_view2"} {
					if !strings.Contains(stdout.String(), status) {
						t.Errorf("CSV missing machine status %q:\n%s", status, stdout.String())
					}
				}
			case "table":
				for _, want := range []string{"old.example.com", "new.example.com", "Only in blue", "Only in green"} {
					if !strings.Contains(stdout.String(), want) {
						t.Errorf("table output missing %q:\n%s", want, stdout.String())
					}
				}
			}
		})
	}
}

func TestDNSViewDiffRejectsDuplicateViews(t *testing.T) {
	app, stdout := dnsViewDiffCachedApp(t, nil, nil)
	err := app.Execute([]string{"dns", "view", "diff", "example.com", "blue", "blue"})
	if err == nil {
		t.Fatalf("view diff with duplicate views succeeded; stdout:\n%s", stdout.String())
	}
}

func TestDNSViewDiffRefreshRoutesPerViewAndReplacesCachedRows(t *testing.T) {
	requests := make([]string, 0, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := trimWAPIPath(r.URL.Path)
		view := r.URL.Query().Get("view")
		requests = append(requests, r.Method+" "+kind+" view="+view)
		switch kind {
		case "zone_auth":
			if r.Method != http.MethodGet || r.URL.Query().Get("fqdn") != "example.com" {
				t.Errorf("zone_auth request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"fqdn": "example.com", "view": view, "zone_format": "FORWARD", "soa_serial_number": "2026122001",
			}}})
		case "allrecords":
			if r.Method != http.MethodGet || r.URL.Query().Get("zone") != "example.com" {
				t.Errorf("allrecords request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			}
			addr := "192.0.2.101"
			if view == "green" {
				addr = "192.0.2.202"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"type": "record:a", "name": "fresh", "zone": "example.com", "ipv4addr": addr,
			}}})
		default:
			t.Errorf("unexpected WAPI request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	app, stdout := dnsViewDiffCachedApp(t,
		[]map[string]any{{"type": "record:a", "name": "stale", "zone": "example.com", "ipv4addr": "192.0.2.1"}},
		[]map[string]any{{"type": "record:a", "name": "stale", "zone": "example.com", "ipv4addr": "192.0.2.2"}},
	)
	profile := mustLoadProfile(t, app)
	profile.Server = server.URL
	profile.ReadServer = server.URL
	profile.DNSView = "blue"
	if err := app.writeConfigProfiles(defaultProfileName, map[string]Profile{defaultProfileName: profile}); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	if err := app.Execute([]string{"-o", "json", "dns", "view", "diff", "example.com", "blue", "green", "--refresh"}); err != nil {
		t.Fatalf("view diff --refresh: %v\nstdout:\n%s", err, stdout.String())
	}
	if want := []string{
		"GET zone_auth view=blue", "GET allrecords view=blue",
		"GET zone_auth view=green", "GET allrecords view=green",
	}; !reflect.DeepEqual(requests, want) {
		t.Fatalf("WAPI requests = %#v, want exact per-view routing %#v", requests, want)
	}
	var rows []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatalf("decode refreshed JSON: %v\nstdout:\n%s", err, stdout.String())
	}
	if len(rows) != 1 || rows[0]["name"] != "fresh.example.com" {
		t.Fatalf("refreshed diff rows = %#v; stale cache should be replaced/bypassed", rows)
	}
}

func TestDNSViewDiffReportsViewLoadFailures(t *testing.T) {
	for _, tc := range []struct {
		name        string
		failView    string
		wantInError string
	}{
		{name: "zone lookup", failView: "green", wantInError: "green"},
		{name: "record load", failView: "blue", wantInError: "blue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				view := r.URL.Query().Get("view")
				if view == tc.failView {
					http.Error(w, "view unavailable", http.StatusInternalServerError)
					return
				}
				switch trimWAPIPath(r.URL.Path) {
				case "zone_auth":
					_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
						"fqdn": "example.com", "view": view, "soa_serial_number": "1",
					}}})
				case "allrecords":
					_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{}})
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			app, stdout := dnsViewDiffCachedApp(t, nil, nil)
			profile := mustLoadProfile(t, app)
			profile.Server, profile.ReadServer = server.URL, server.URL
			if err := app.writeConfigProfiles(defaultProfileName, map[string]Profile{defaultProfileName: profile}); err != nil {
				t.Fatalf("write profile: %v", err)
			}
			err := app.Execute([]string{"dns", "view", "diff", "example.com", "blue", "green", "--refresh"})
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.wantInError)) {
				t.Fatalf("view diff error = %v, want failure mentioning %q; stdout:\n%s", err, tc.wantInError, stdout.String())
			}
		})
	}
}

func TestDNSViewDiffRefreshRejectsMissingAllRecordsResultForView(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		view := r.URL.Query().Get("view")
		switch trimWAPIPath(r.URL.Path) {
		case "zone_auth":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"fqdn": "example.com", "view": view, "soa_serial_number": "1",
			}}})
		case "allrecords":
			if view == "green" {
				_, _ = w.Write([]byte("{}"))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"type": "record:a", "name": "blue-only", "zone": "example.com", "ipv4addr": "192.0.2.1",
			}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	app, stdout := dnsViewDiffCachedApp(t, nil, nil)
	profile := mustLoadProfile(t, app)
	profile.Server, profile.ReadServer = server.URL, server.URL
	if err := app.writeConfigProfiles(defaultProfileName, map[string]Profile{defaultProfileName: profile}); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	err := app.Execute([]string{"-o", "json", "dns", "view", "diff", "example.com", "blue", "green", "--refresh"})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "green") {
		t.Fatalf("view diff error = %v, want a green-view result-envelope error; stdout:\n%s", err, stdout.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != "" {
		t.Fatalf("view diff emitted a partial result despite green-view failure: %s", got)
	}
}

func TestDNSViewDiffDetailsFlagAccepted(t *testing.T) {
	app, stdout := dnsViewDiffCachedApp(t,
		[]map[string]any{{"type": "record:a", "name": "host", "zone": "example.com", "ipv4addr": "192.0.2.1", "_ref": "record:a/blue"}},
		[]map[string]any{{"type": "record:a", "name": "host", "zone": "example.com", "ipv4addr": "192.0.2.2", "_ref": "record:a/green"}},
	)
	if err := app.Execute([]string{"-o", "json", "dns", "view", "diff", "example.com", "blue", "green", "--details"}); err != nil {
		t.Fatalf("view diff --details: %v\nstdout:\n%s", err, stdout.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil || len(rows) != 1 {
		t.Fatalf("details JSON = %s, decode error = %v", stdout.String(), err)
	}
	if _, ok := rows[0]["details1"]; !ok {
		t.Fatalf("details output missing details1: %#v", rows[0])
	}
	if _, ok := rows[0]["details2"]; !ok {
		t.Fatalf("details output missing details2: %#v", rows[0])
	}
}

func dnsViewDiffCachedApp(t *testing.T, view1Rows, view2Rows []map[string]any) (*App, *bytes.Buffer) {
	t.Helper()
	read := emptyReadServer(t)
	t.Cleanup(read.Close)
	app, _ := dnsWorkflowApp(t, read.URL, read.URL)
	profile := mustLoadProfile(t, app)
	for _, view := range []struct {
		name string
		rows []map[string]any
	}{{"blue", view1Rows}, {"green", view2Rows}} {
		viewProfile := profile
		viewProfile.DNSView = view.name
		if err := app.writeCachedRecords(viewProfile, "example.com", "2026122001", view.rows, time.Now()); err != nil {
			t.Fatalf("write %s record cache: %v", view.name, err)
		}
	}
	// dnsWorkflowApp captures stdout in a bytes.Buffer. The app's writer is retained
	// so tests can inspect the emitted format independent of cache setup.
	stdout := &bytes.Buffer{}
	app.Stdout = stdout
	app.gum = NewGum(app.Stdin, app.Stdout, app.Stderr)
	return app, stdout
}

func assertViewDiffRow(t *testing.T, rows map[string]map[string]any, name, status, recordType, view1, view2 string, values1, values2 []string) {
	t.Helper()
	row, ok := rows[name]
	if !ok {
		t.Fatalf("missing row %q in %#v", name, rows)
	}
	for key, want := range map[string]any{
		"status": status, "zone": "example.com", "name": name, "type": recordType,
		"view1": view1, "view2": view2,
	} {
		if got := row[key]; got != want {
			t.Errorf("row %q field %s = %#v, want %#v", name, key, got, want)
		}
	}
	for key, want := range map[string][]string{"values1": values1, "values2": values2} {
		raw, ok := row[key].([]any)
		if !ok {
			t.Errorf("row %q field %s = %#v, want array", name, key, row[key])
			continue
		}
		got := make([]string, len(raw))
		for i, value := range raw {
			got[i], _ = value.(string)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("row %q field %s = %#v, want %#v", name, key, got, want)
		}
	}
}
