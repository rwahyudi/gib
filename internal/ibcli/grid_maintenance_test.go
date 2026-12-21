package ibcli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestGridMaintenanceProjectRowUsesAllowlistAndPreservesJSONTypes(t *testing.T) {
	fields := []string{"type", "assigned", "active", "expiry_date"}
	row := map[string]any{
		"type":        "DHCP",
		"assigned":    float64(0),
		"active":      false,
		"expiry_date": nil,
		"key":         "LICENSE-SECRET",
		"subpools":    []any{map[string]any{"key": "NESTED-SECRET"}},
		"extra":       "unexpected",
	}

	values, jsonRow := gridMaintenanceProjectRow(row, fields)
	if want := []string{"DHCP", "0", "false", "—"}; !reflect.DeepEqual(values, want) {
		t.Fatalf("projected columns = %#v, want %#v", values, want)
	}
	if want := map[string]any{"type": "DHCP", "assigned": float64(0), "active": false, "expiry_date": nil}; !reflect.DeepEqual(jsonRow, want) {
		t.Fatalf("projected JSON row = %#v, want %#v", jsonRow, want)
	}
	encoded, err := json.Marshal(jsonRow)
	if err != nil {
		t.Fatalf("marshal projected row: %v", err)
	}
	if strings.Contains(string(encoded), "LICENSE-SECRET") || strings.Contains(string(encoded), "NESTED-SECRET") {
		t.Fatalf("license key leaked in JSON: %s", encoded)
	}
}

func TestGridMaintenanceProjectsOnlyMemberNamesAndScheduleFields(t *testing.T) {
	members := gridMaintenanceProjectMembers([]any{
		map[string]any{"member": "node-a", "time_zone": "UTC", "key": "secret"},
		map[string]any{"member": "node-b", "unknown": "ignored"},
	})
	if want := []string{"node-a", "node-b"}; !reflect.DeepEqual(members, want) {
		t.Fatalf("projected members = %#v, want %#v", members, want)
	}
	_, projected := gridMaintenanceProjectRow(map[string]any{
		"members": []any{map[string]any{"member": "node-a", "time_zone": "UTC", "key": "secret"}},
	}, []string{"members"})
	if want := map[string]any{"members": []string{"node-a"}}; !reflect.DeepEqual(projected, want) {
		t.Fatalf("projected group member field = %#v, want %#v", projected, want)
	}
	groups := gridMaintenanceProjectSchedules([]any{
		map[string]any{"name": "Group A", "upgrade_time": "2026-12-22T10:00:00Z", "secret": "license"},
	})
	if got := groups.([]map[string]any)[0]; len(got) != 6 || got["name"] != "Group A" || got["secret"] != nil {
		t.Fatalf("projected schedule group = %#v", got)
	}
}

func TestGridMaintenanceTimestampDisplayUsesOnlyKnownUTCValues(t *testing.T) {
	if got := gridMaintenanceDisplayValue("start_time", float64(1_700_000_000)); got != "2023-11-14T22:13:20Z" {
		t.Fatalf("epoch timestamp display = %q", got)
	}
	if got := gridMaintenanceDisplayValue("start_time", float64(0)); got != "—" {
		t.Fatalf("zero timestamp display = %q, want unavailable marker", got)
	}
	if got := gridMaintenanceDisplayValue("start_time", "2026-12-22T10:00:00"); got != "2026-12-22T10:00:00" {
		t.Fatalf("timezone-less timestamp was changed to %q", got)
	}
}

func TestGridMaintenanceQueryUsesExactGETAndRequestedFields(t *testing.T) {
	var gotMethod, gotPath string
	var gotQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.Query()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": []any{map[string]any{
				"type": "GRID", "assigned": float64(0), "active": false, "key": "LICENSE-SECRET",
			}},
		})
	}))
	defer server.Close()

	client := &WapiClient{
		Server:         server.URL,
		ReadServer:     server.URL,
		WAPIVersion:    "v2.13.7",
		httpClient:     server.Client(),
		readHTTPClient: server.Client(),
	}
	fields := []string{"type", "assigned", "active"}
	params := gridMaintenanceParams(fields, url.Values{"type": {"GRID"}})
	rows, err := gridQuery(client, "upgradestatus", params)
	if err != nil {
		t.Fatalf("gridQuery: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/wapi/v2.13.7/upgradestatus" {
		t.Fatalf("request = %s %s, want GET /wapi/v2.13.7/upgradestatus", gotMethod, gotPath)
	}
	if got := gotQuery.Get("_return_fields"); got != "type,assigned,active" {
		t.Fatalf("_return_fields = %q", got)
	}
	if got := gotQuery.Get("type"); got != "GRID" {
		t.Fatalf("type filter = %q", got)
	}
	values, safe := gridMaintenanceProjectRow(rows[0], fields)
	if want := []string{"GRID", "0", "false"}; !reflect.DeepEqual(values, want) {
		t.Fatalf("display values = %#v, want %#v", values, want)
	}
	if _, found := safe["key"]; found {
		t.Fatal("extra API key field was not omitted")
	}
}

func TestGridMaintenanceGroupQueryRequestsMembersAndOmitsStructExtras(t *testing.T) {
	var gotMethod, gotPath, gotFields string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotFields = r.Method, r.URL.Path, r.URL.Query().Get("_return_fields")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": []any{map[string]any{
				"name": "Group A",
				"members": []any{
					map[string]any{"member": "node-a", "time_zone": "UTC", "key": "LICENSE-SECRET"},
				},
			}},
		})
	}))
	defer server.Close()

	client := &WapiClient{
		Server:         server.URL,
		ReadServer:     server.URL,
		WAPIVersion:    "v2.13.7",
		httpClient:     server.Client(),
		readHTTPClient: server.Client(),
	}
	fields := []string{"name", "members"}
	rows, err := gridQuery(client, "upgradegroup", gridMaintenanceParams(fields, nil))
	if err != nil {
		t.Fatalf("gridQuery: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/wapi/v2.13.7/upgradegroup" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotFields != "name,members" {
		t.Fatalf("_return_fields = %q, want name,members", gotFields)
	}
	_, projected := gridMaintenanceProjectRow(rows[0], fields)
	if want := map[string]any{"name": "Group A", "members": []string{"node-a"}}; !reflect.DeepEqual(projected, want) {
		t.Fatalf("projected response = %#v, want %#v", projected, want)
	}
}

func TestGridMaintenanceCommandsHaveReadOnlyAreasAndDefaults(t *testing.T) {
	app := &App{}
	root := &cobra.Command{Use: "grid"}
	app.addGridMaintenanceCommands(root)

	for _, command := range [][]string{
		{"upgrades"},
		{"upgrades", "status"},
		{"upgrades", "groups"},
		{"upgrades", "schedules"},
		{"upgrades", "distributions"},
		{"licenses"},
		{"licenses", "pools"},
		{"licenses", "members"},
		{"licenses", "grid-wide"},
	} {
		found, _, err := root.Find(command)
		if err != nil {
			t.Fatalf("find %v command: %v", command, err)
		}
		if found.RunE == nil {
			t.Errorf("%v has no read-only handler", command)
		}
	}
}
