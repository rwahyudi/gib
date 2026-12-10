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

func TestNetNextIPGatewayColumnResolvesRangeNetworkOptions(t *testing.T) {
	var networkLookups int
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || trimWAPIPath(r.URL.Path) != "range/office" {
			t.Errorf("primary request = %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected primary request", http.StatusInternalServerError)
			return
		}
		if got := r.URL.Query().Get("_function"); got != "next_available_ip" {
			t.Errorf("_function = %q, want next_available_ip", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ips": []string{"192.0.2.11"}})
	}))
	defer primary.Close()

	read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && trimWAPIPath(r.URL.Path) == "range":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"_ref": "range/office", "name": "Office", "network": "192.0.2.0/24",
				"network_view": "Blue", "start_addr": "192.0.2.10", "end_addr": "192.0.2.30",
			}}})
		case r.Method == http.MethodGet && trimWAPIPath(r.URL.Path) == networkObject:
			networkLookups++
			if got := r.URL.Query().Get("network"); got != "192.0.2.0/24" {
				t.Errorf("gateway lookup network = %q, want exact subnet", got)
			}
			if got := r.URL.Query().Get("network_view"); got != "Blue" {
				t.Errorf("gateway lookup network_view = %q, want Blue", got)
			}
			if got := r.URL.Query().Get("_return_fields"); got != "options,network,network_view" {
				t.Errorf("gateway lookup _return_fields = %q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"network": "192.0.2.0/24", "network_view": "Blue",
				"options": []map[string]any{
					{"name": "routers", "num": "3", "vendor_class": "", "use_option": true, "value": "192.0.2.1"},
					{"name": "domain-name-servers", "num": "6", "vendor_class": "", "use_option": true, "value": "192.0.2.53"},
					{"name": "routers", "num": "3", "vendor_class": "", "use_option": true, "value": "192.0.2.2"},
				},
			}}})
		default:
			t.Errorf("unexpected read request: %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusInternalServerError)
		}
	}))
	defer read.Close()

	app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
	if err := app.Execute([]string{"-o", "json", "net", "next-ip", "--range", "Office", "--network-view", "Blue", "-C", "ip,gateway"}); err != nil {
		t.Fatalf("range next-ip with gateway: %v\nstdout:\n%s", err, stdout.String())
	}
	if networkLookups != 1 {
		t.Fatalf("gateway network lookups = %d, want 1", networkLookups)
	}
	var rows []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatalf("decode next-ip result: %v\n%s", err, stdout.String())
	}
	if len(rows) != 1 || !reflect.DeepEqual(sortedKeys(rows[0]), []string{"gateway", "ip"}) ||
		cleanString(rows[0]["ip"]) != "192.0.2.11" ||
		cleanString(rows[0]["gateway"]) != "192.0.2.1, 192.0.2.2" {
		t.Fatalf("projected next-ip rows = %#v", rows)
	}
}

func TestNetNextIPGatewayColumnIsBlankWhenOptionsUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name       string
		statusCode int
	}{
		{name: "no router option"},
		{name: "lookup failure", statusCode: http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || trimWAPIPath(r.URL.Path) != "range/office" {
					t.Errorf("primary request = %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected primary request", http.StatusInternalServerError)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"ips": []string{"192.0.2.11"}})
			}))
			defer primary.Close()
			read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch trimWAPIPath(r.URL.Path) {
				case "range":
					_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
						"_ref": "range/office", "name": "Office", "network": "192.0.2.0/24",
						"network_view": "default", "start_addr": "192.0.2.10", "end_addr": "192.0.2.30",
					}}})
				case networkObject:
					if tc.statusCode != 0 {
						http.Error(w, "gateway lookup unavailable", tc.statusCode)
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
						"network": "192.0.2.0/24", "network_view": "default",
						"options": []map[string]any{
							{"name": "routers", "num": "3", "vendor_class": "", "use_option": false, "value": "192.0.2.1"},
							{"name": "domain-name-servers", "num": "6", "vendor_class": "", "use_option": true, "value": "192.0.2.53"},
						},
					}}})
				default:
					t.Errorf("unexpected read request: %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected request", http.StatusInternalServerError)
				}
			}))
			defer read.Close()

			app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
			if err := app.Execute([]string{"-o", "json", "net", "next-ip", "--range", "Office", "--network-view", "default", "-C", "ip,gateway"}); err != nil {
				t.Fatalf("next-ip with unavailable gateway: %v\nstdout:\n%s", err, stdout.String())
			}
			var rows []map[string]any
			if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
				t.Fatalf("decode next-ip result: %v\n%s", err, stdout.String())
			}
			if len(rows) != 1 || !reflect.DeepEqual(sortedKeys(rows[0]), []string{"gateway", "ip"}) ||
				cleanString(rows[0]["gateway"]) != "" {
				t.Fatalf("next-ip rows = %#v, want blank projected gateway", rows)
			}
		})
	}
}

func TestNetNextIPDefaultJSONDoesNotResolveGateway(t *testing.T) {
	primaryRequests := 0
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryRequests++
		if r.Method != http.MethodPost || trimWAPIPath(r.URL.Path) != "network/ref" {
			t.Errorf("primary request = %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected primary request", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ips": []string{"192.0.2.20"}})
	}))
	defer primary.Close()
	read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("default JSON unexpectedly queried gateway/network: %s %s", r.Method, r.URL.Path)
		http.Error(w, "unexpected read request", http.StatusInternalServerError)
	}))
	defer read.Close()

	app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
	profile := Profile{Name: defaultProfileName, DNSView: "default"}
	if err := app.writeCachedNetworks(profile, "default", []map[string]any{{
		"_ref": "network/ref", "network": "192.0.2.0/24", "network_view": "default",
	}}, time.Now()); err != nil {
		t.Fatalf("write network cache: %v", err)
	}
	if err := app.writeCachedNetworkContainers(profile, "default", nil, time.Now()); err != nil {
		t.Fatalf("write container cache: %v", err)
	}

	if err := app.Execute([]string{"-o", "json", "net", "next-ip", "192.0.2.0/24", "--network-view", "default"}); err != nil {
		t.Fatalf("default JSON next-ip: %v\nstdout:\n%s", err, stdout.String())
	}
	if primaryRequests != 1 {
		t.Fatalf("primary requests = %d, want one next-ip POST", primaryRequests)
	}
	var rows []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatalf("decode next-ip result: %v\n%s", err, stdout.String())
	}
	if len(rows) != 1 {
		t.Fatalf("default JSON rows = %#v, want one row", rows)
	}
	if _, exists := rows[0]["gateway"]; exists {
		t.Fatalf("default JSON unexpectedly contains gateway: %#v", rows[0])
	}
}

func TestNetNextIPGatewayColumnCompletion(t *testing.T) {
	output := runNetColumnCompletion(t, []string{"net", "next-ip", "192.0.2.0/24", "-C", ""})
	if !strings.Contains(output, "gateway\t") {
		t.Fatalf("next-ip column completion omitted gateway:\n%s", output)
	}
}

func TestNextIPChildNetworkChoosesMostSpecificSubnetInSameView(t *testing.T) {
	row := map[string]any{
		"network": "192.0.2.0/24", "network_view": "Blue", "ip": "192.0.2.19",
	}
	networks := []map[string]any{
		{"network": "192.0.2.0/24", "network_view": "Blue"},
		{"network": "192.0.2.0/26", "network_view": "Blue"},
		{"network": "192.0.2.16/28", "network_view": "Blue"},
		// More-specific candidates in another view must not win.
		{"network": "192.0.2.16/29", "network_view": "Red"},
	}
	if got, want := nextIPChildNetwork(row, networks), "192.0.2.16/28"; got != want {
		t.Fatalf("nextIPChildNetwork = %q, want %q", got, want)
	}
}

func TestNetNextIPDefaultTableShowsGatewayOnlyWhenAvailable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options []map[string]any
		want    bool
	}{
		{
			name: "gateway available",
			options: []map[string]any{{
				"name": "routers", "num": "3", "vendor_class": "",
				"use_option": true, "value": "192.0.2.1",
			}},
			want: true,
		},
		{name: "gateway absent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || trimWAPIPath(r.URL.Path) != "network/ref" {
					t.Errorf("primary request = %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected primary request", http.StatusInternalServerError)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"ips": []string{"192.0.2.20"}})
			}))
			defer primary.Close()
			read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || trimWAPIPath(r.URL.Path) != networkObject {
					t.Errorf("read request = %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected read request", http.StatusInternalServerError)
					return
				}
				if got := r.URL.Query().Get("network"); got != "192.0.2.0/24" {
					t.Errorf("gateway lookup network = %q", got)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
					"network": "192.0.2.0/24", "network_view": "default",
					"options": tc.options,
				}}})
			}))
			defer read.Close()

			app, stdout := dnsWorkflowApp(t, primary.URL, read.URL)
			profile := Profile{Name: defaultProfileName, DNSView: "default"}
			if err := app.writeCachedNetworks(profile, "default", []map[string]any{{
				"_ref": "network/ref", "network": "192.0.2.0/24", "network_view": "default",
			}}, time.Now()); err != nil {
				t.Fatalf("write network cache: %v", err)
			}
			if err := app.writeCachedNetworkContainers(profile, "default", nil, time.Now()); err != nil {
				t.Fatalf("write container cache: %v", err)
			}
			if err := app.Execute([]string{"net", "next-ip", "192.0.2.0/24", "--network-view", "default"}); err != nil {
				t.Fatalf("table next-ip: %v\nstdout:\n%s", err, stdout.String())
			}
			hasGateway := strings.Contains(strings.ToLower(stdout.String()), "gateway")
			if hasGateway != tc.want {
				t.Fatalf("table Gateway header present = %v, want %v:\n%s", hasGateway, tc.want, stdout.String())
			}
			if tc.want && !strings.Contains(stdout.String(), "192.0.2.1") {
				t.Fatalf("table omitted gateway value:\n%s", stdout.String())
			}
		})
	}
}
