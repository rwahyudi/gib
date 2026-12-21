package ibcli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestGridHealthRowsAllowlistFieldsAndFormatValues(t *testing.T) {
	rows := []map[string]any{{
		"host_name":      "member-a.example.test",
		"service_status": []any{"DNS", "DHCP"},
		"password":       "must-not-appear",
	}}
	got := gridHealthRows(rows, []string{"host_name", "service_status", "unknown"})
	want := [][]string{{"member-a.example.test", "DNS, DHCP", "—"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("gridHealthRows() = %#v, want %#v", got, want)
	}
}

func TestGridHealthRowsKeepsMissingValuesDistinctFromZero(t *testing.T) {
	rows := []map[string]any{{"count": float64(0)}}
	got := gridHealthRows(rows, []string{"missing", "count"})
	want := [][]string{{"—", "0"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("gridHealthRows() = %#v, want %#v", got, want)
	}
}

func TestGridHealthCommandNamesAndSnapshotHelp(t *testing.T) {
	app := &App{}
	root := &cobra.Command{Use: "ib"}
	grid := &cobra.Command{Use: "grid"}
	app.addGridHealthCommands(grid)
	root.AddCommand(grid)
	command, _, err := root.Find([]string{"grid", "restart-progress"})
	if err != nil {
		t.Fatal(err)
	}
	if command.CommandPath() != "ib grid restart-progress" {
		t.Fatalf("command path = %q", command.CommandPath())
	}
	if !strings.Contains(command.Long, "not polled") {
		t.Fatalf("restart-progress help does not explain snapshot semantics: %q", command.Long)
	}
}

func TestGridHealthStatusTableGroupsServiceRowsByHostname(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("request method = %s, want GET", r.Method)
		}
		switch trimWAPIPath(r.URL.Path) {
		case "grid":
			_, _ = w.Write([]byte(`[{"name":"grid-a","service_status":"WARNING","time_zone":"UTC"}]`))
		case "member":
			if got := r.URL.Query().Get("_return_fields"); got != "host_name,service_status" {
				t.Errorf("member return fields = %q", got)
			}
			_, _ = w.Write([]byte(`[
				{"host_name":"member-a.example.test","service_status":[{"service":"DNS","status":"WORKING"},{"service":"DHCP","status":"UNKNOWN"}]},
				{"host_name":"member-b.example.test","service_status":[{"service":"DNS","status":"OFFLINE"},{"service":"NTP"}]},
				{"host_name":"member-c.example.test","service_status":[]}
			]`))
		default:
			t.Errorf("unexpected request path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	app := dnsCommandTestApp(t, server.URL, "")
	app.Output = tableOutput
	cmd := app.gridHealthStatusCommand()
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	output := app.Stdout.(*bytes.Buffer).String()
	summary, rest, foundA := strings.Cut(output, "member-a.example.test")
	memberA, rest, foundB := strings.Cut(rest, "member-b.example.test")
	memberB, memberC, foundC := strings.Cut(rest, "member-c.example.test")
	if !foundA || !foundB || !foundC || !strings.Contains(summary, "grid-a") || !strings.Contains(summary, "WARNING") ||
		!strings.Contains(memberC, "No services reported.") || strings.Count(output, "Current Context:") != 1 {
		t.Fatalf("unexpected status sections:\n%s", output)
	}
	for _, tt := range []struct{ section, service, status string }{
		{memberA, "DNS", "WORKING"},
		{memberA, "DHCP", "UNKNOWN"},
		{memberB, "DNS", "OFFLINE"},
		{memberB, "NTP", "Not reported"},
	} {
		found := false
		for _, line := range strings.Split(tt.section, "\n") {
			if strings.Contains(line, tt.service) && strings.Contains(line, tt.status) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no row for %s / %s in:\n%s", tt.service, tt.status, tt.section)
		}
	}
}

func TestGridHealthStatusCSVKeepsGridSummary(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || trimWAPIPath(r.URL.Path) != "grid" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`[{"name":"grid-a","service_status":"WORKING","time_zone":"UTC"}]`))
	}))
	defer server.Close()

	app := dnsCommandTestApp(t, server.URL, "")
	app.Output = csvOutput
	cmd := app.gridHealthStatusCommand()
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, want := app.Stdout.(*bytes.Buffer).String(), "name,service_status,time_zone\ngrid-a,WORKING,UTC\n"; got != want {
		t.Fatalf("CSV = %q, want %q", got, want)
	}
}

func TestGridHealthCommandsUseDocumentedReadOnlyWAPIFields(t *testing.T) {
	tests := []struct {
		name, object, args, fields, fixture string
	}{
		{"status", "grid", "status", "name,service_status,time_zone", `{"name":"grid-a","service_status":"RUNNING","time_zone":"UTC","secret":"hidden"}`},
		{"members", "member", "members member-a.example.test", "host_name,platform,service_status,node_info", `{"host_name":"member-a.example.test","platform":"NIOS","service_status":[{"service":"DNS","status":"RUNNING","description":"DNS service"}],"node_info":[{"ha_status":"ACTIVE","hwid":"hw-active","hwmodel":"Model Active","hwtype":"appliance","physical_oid":"oid-active","service_status":[{"service":"DHCP","status":"RUNNING","description":"active DHCP","credential":"hidden"}],"private_key":"hidden"},{"ha_status":"PASSIVE","hwid":"hw-passive","hwmodel":"Model Passive","hwtype":"appliance","physical_oid":"oid-passive","service_status":[{"service":"DNS","status":"STOPPED","description":"passive DNS"}]}]}`},
		{"restart status", "restartservicestatus", "restart-status", "member,dns_status,dhcp_status,reporting_status", `{"member":"member-a","dns_status":"RUNNING","dhcp_status":"STOPPED","reporting_status":"RUNNING","secret":"hidden"}`},
		{"restart requests", "grid:servicerestart:request:changedobject", "restart-requests", "action,changed_properties,changed_time,object_name,object_type,user_name", `{"action":"UPDATE","changed_properties":["comment"],"changed_time":"2026-01-02T03:04:05Z","object_name":"host-a","object_type":"record:host","user_name":"operator","source":"hidden"}`},
		{"restart progress", "grid:servicerestart:status", "restart-progress", "parent,grouped,pending,needed_restart,pending_restart,processing,restarting,finished,success,no_restart,failures,timeouts", `{"parent":"member-a","grouped":false,"pending":1,"needed_restart":0,"pending_restart":1,"processing":0,"restarting":1,"finished":2,"success":2,"no_restart":0,"failures":0,"timeouts":0,"secret":"hidden"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotObject, gotFields, gotHost string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("request method = %s, want GET", r.Method)
				}
				gotObject = trimWAPIPath(r.URL.Path)
				gotFields = r.URL.Query().Get("_return_fields")
				gotHost = r.URL.Query().Get("host_name")
				var row map[string]any
				if err := json.Unmarshal([]byte(tt.fixture), &row); err != nil {
					t.Fatal(err)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{row}})
			}))
			defer server.Close()

			app := dnsCommandTestApp(t, server.URL, "")
			app.Output = jsonOutput
			grid := &cobra.Command{Use: "grid"}
			app.addGridHealthCommands(grid)
			root := &cobra.Command{Use: "ib"}
			root.AddCommand(grid)
			root.SetOut(&bytes.Buffer{})
			root.SetArgs([]string{"grid"})
			args := strings.Fields(tt.args)
			root.SetArgs(append([]string{"grid"}, args...))
			if err := root.Execute(); err != nil {
				t.Fatalf("execute: %v", err)
			}
			if gotObject != tt.object || gotFields != tt.fields {
				t.Fatalf("GET object/fields = %q / %q, want %q / %q", gotObject, gotFields, tt.object, tt.fields)
			}
			if tt.name == "members" && gotHost != "member-a.example.test" {
				t.Fatalf("host_name filter = %q", gotHost)
			}
			output := app.Stdout.(*bytes.Buffer).String()
			for _, forbidden := range []string{`"secret"`, `"private_key"`, `"credential"`, `"source"`} {
				if strings.Contains(output, forbidden) {
					t.Fatalf("allowlisted output leaked field %s: %s", forbidden, output)
				}
			}
			if strings.Contains(tt.name, "progress") && !strings.Contains(output, "not polled") {
				t.Fatalf("restart progress output lacks snapshot note: %s", output)
			}
			if tt.name == "members" {
				for _, want := range []string{`"node_info": [`, `"ha_status": "ACTIVE"`, `"ha_status": "PASSIVE"`, `"hwid": "hw-active"`, `"hwid": "hw-passive"`, `"service": "DHCP"`, `"description": "active DHCP"`, `"description": "passive DNS"`} {
					if !strings.Contains(output, want) {
						t.Fatalf("member detail output missing %q: %s", want, output)
					}
				}
				tableRows, _ := gridHealthMemberRows([]map[string]any{mustGridHealthFixture(t, tt.fixture)})
				for _, want := range []string{"ACTIVE; PASSIVE", "ACTIVE: DHCP: RUNNING", "PASSIVE: DNS: STOPPED"} {
					if !strings.Contains(strings.Join(tableRows[0], " | "), want) {
						t.Fatalf("member table summary missing %q: %#v", want, tableRows[0])
					}
				}
			}
		})
	}
}

func mustGridHealthFixture(t *testing.T, raw string) map[string]any {
	t.Helper()
	var row map[string]any
	if err := json.Unmarshal([]byte(raw), &row); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return row
}
