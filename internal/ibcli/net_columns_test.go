package ibcli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestNetColumnFlagsSelectOrderedCSVColumns(t *testing.T) {
	tests := []struct {
		name string
		flag string
	}{
		{name: "short", flag: "-C"},
		{name: "columns", flag: "--columns"},
		{name: "column alias", flag: "--column"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch trimWAPIPath(r.URL.Path) {
				case networkObject:
					_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
						"network": "192.0.2.0/24", "network_view": "default", "comment": "Office",
					}}})
				case networkContainerObject:
					_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{}})
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected request", http.StatusInternalServerError)
				}
			}))
			defer server.Close()

			app, stdout := dnsWorkflowApp(t, server.URL, server.URL)
			args := []string{"-o", "csv", "net", "list", tt.flag, "comment,network", "--network-view", "default"}
			if err := app.Execute(args); err != nil {
				t.Fatalf("net list %s: %v\nstdout:\n%s", tt.flag, err, stdout.String())
			}
			lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
			if len(lines) != 2 || lines[0] != "comment,network" || lines[1] != "Office,192.0.2.0/24" {
				t.Fatalf("CSV output = %#v, want ordered selected columns; raw:\n%s", lines, stdout.String())
			}
		})
	}
}

func TestNetShowColumnsKeepJSONObjectAndFieldValueTable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch trimWAPIPath(r.URL.Path) {
		case networkObject:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
				"_ref": "network/ref", "network": "192.0.2.0/24",
				"network_view": "default", "comment": "Office",
				"extattrs": map[string]any{"Marker": map[string]any{"value": "UNSELECTED_SENTINEL"}},
			}}})
		case networkContainerObject:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{}})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	app, stdout := dnsWorkflowApp(t, server.URL, server.URL)
	if err := app.Execute([]string{"-o", "json", "net", "show", "192.0.2.0/24", "--network-view", "default", "-C", "comment,network"}); err != nil {
		t.Fatalf("net show JSON: %v\nstdout:\n%s", err, stdout.String())
	}
	var row map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &row); err != nil {
		t.Fatalf("decode show JSON object: %v\n%s", err, stdout.String())
	}
	if !reflect.DeepEqual(sortedKeys(row), []string{"comment", "network"}) || cleanString(row["network"]) != "192.0.2.0/24" {
		t.Fatalf("show JSON row = %#v", row)
	}
	stdout.Reset()
	if err := app.Execute([]string{"net", "show", "192.0.2.0/24", "--network-view", "default", "--columns", "comment"}); err != nil {
		t.Fatalf("net show table: %v\nstdout:\n%s", err, stdout.String())
	}
	if !strings.Contains(strings.ToLower(stdout.String()), "field") || !strings.Contains(strings.ToLower(stdout.String()), "value") ||
		!strings.Contains(stdout.String(), "Comment") || !strings.Contains(stdout.String(), "Office") {
		t.Fatalf("show table should preserve Field/Value layout:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), "UNSELECTED_SENTINEL") {
		t.Fatalf("show table included unselected field content:\n%s", stdout.String())
	}
}

func TestNetColumnFlagsAppearInOutputCommandHelp(t *testing.T) {
	commands := [][]string{
		{"net", "list"},
		{"net", "search"},
		{"net", "show"},
		{"net", "address"},
		{"net", "next-ip"},
		{"net", "view", "list"},
		{"net", "range", "list"},
		{"net", "range", "search"},
	}
	for _, args := range commands {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			app := testApp(t)
			var stdout strings.Builder
			app.Stdout = &stdout
			app.Stderr = &strings.Builder{}
			app.gum = NewGum(app.Stdin, app.Stdout, app.Stderr)
			helpArgs := append(append([]string(nil), args...), "--help")
			if err := app.Execute(helpArgs); err != nil {
				t.Fatalf("%v --help: %v", args, err)
			}
			for _, want := range []string{"-C, --columns STRING", "--column", "Columns: -C, --columns, or --column"} {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("%v help missing %q:\n%s", args, want, stdout.String())
				}
			}
		})
	}
}

func TestNetColumnCompletionSupportsAliasesAndCommaSeparatedSelection(t *testing.T) {
	commands := [][]string{
		{"net", "list"},
		{"net", "search", "Office"},
		{"net", "show", "192.0.2.0/24"},
		{"net", "address"},
		{"net", "next-ip", "192.0.2.0/24"},
		{"net", "view", "list"},
		{"net", "range", "list"},
		{"net", "range", "search", "Office"},
	}
	for _, command := range commands {
		for _, flag := range []string{"-C", "--columns", "--column"} {
			t.Run(strings.Join(command, "_")+"_"+flag, func(t *testing.T) {
				output := runNetColumnCompletion(t, append(append([]string(nil), command...), flag, ""))
				want := "network"
				if reflect.DeepEqual(command, []string{"net", "view", "list"}) {
					want = "name"
				}
				if !strings.Contains(output, want) {
					t.Fatalf("completion for %v %s omitted %s:\n%s", command, flag, want, output)
				}
				assertNoDuplicateNetColumnCompletions(t, output)
			})
		}
	}

	// Completing a second column offers only fields valid for the active
	// command and excludes the already selected field.
	for _, tc := range []struct {
		args []string
		want string
		not  string
	}{
		{args: []string{"net", "list", "--columns", "network,"}, want: "comment", not: "network\t"},
		{args: []string{"net", "range", "list", "--columns", "name,"}, want: "start_addr", not: "name\t"},
		{args: []string{"net", "next-ip", "192.0.2.0/24", "--columns", "network,"}, want: "network_view", not: "network\t"},
		{args: []string{"net", "next-ip", "--range", "Office", "--columns", "network,"}, want: "start_addr", not: "type\t"},
	} {
		output := runNetColumnCompletion(t, tc.args)
		if !strings.Contains(output, "network,"+tc.want+"\t") && !strings.Contains(output, tc.want+"\t") {
			t.Errorf("completion %v missing %q:\n%s", tc.args, tc.want, output)
		}
		if strings.Contains(output, tc.not) {
			t.Errorf("completion %v included excluded candidate %q:\n%s", tc.args, tc.not, output)
		}
		assertNoDuplicateNetColumnCompletions(t, output)
	}
}

func TestNetNextIPColumnsProjectCIDRAndRangeResults(t *testing.T) {
	t.Run("CIDR includes selectable network view", func(t *testing.T) {
		server := dnsNextIPServer(t, []map[string]any{{
			"_ref": "network/ref", "network": "192.0.2.0/24", "network_view": "default",
		}}, map[string]any{"ips": []string{"192.0.2.10"}})
		defer server.Close()

		app, stdout := dnsWorkflowApp(t, server.URL, server.URL)
		if err := app.Execute([]string{"-o", "json", "net", "next-ip", "192.0.2.0/24", "--network-view", "default", "--columns", "network_view,ip"}); err != nil {
			t.Fatalf("CIDR next-ip: %v\nstdout:\n%s", err, stdout.String())
		}
		var rows []map[string]any
		if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
			t.Fatalf("decode CIDR next-ip: %v\n%s", err, stdout.String())
		}
		if len(rows) != 1 || !reflect.DeepEqual(sortedKeys(rows[0]), []string{"ip", "network_view"}) ||
			cleanString(rows[0]["network_view"]) != "default" || cleanString(rows[0]["ip"]) != "192.0.2.10" {
			t.Fatalf("CIDR next-ip projected rows = %#v", rows)
		}
	})

	t.Run("range preserves range-specific fields", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && trimWAPIPath(r.URL.Path) == "range":
				_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{
					"_ref": "range/office", "name": "Office", "network": "192.0.2.0/24",
					"network_view": "default", "start_addr": "192.0.2.10", "end_addr": "192.0.2.30",
				}}})
			case r.Method == http.MethodPost && trimWAPIPath(r.URL.Path) == "range/office":
				_ = json.NewEncoder(w).Encode(map[string]any{"ips": []string{"192.0.2.11"}})
			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				http.Error(w, "unexpected request", http.StatusInternalServerError)
			}
		}))
		defer server.Close()

		app, stdout := dnsWorkflowApp(t, server.URL, server.URL)
		if err := app.Execute([]string{"-o", "json", "net", "next-ip", "--range", "Office", "--network-view", "default", "--columns", "name,ip,start_addr"}); err != nil {
			t.Fatalf("range next-ip: %v\nstdout:\n%s", err, stdout.String())
		}
		var rows []map[string]any
		if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
			t.Fatalf("decode range next-ip: %v\n%s", err, stdout.String())
		}
		if len(rows) != 1 || !reflect.DeepEqual(sortedKeys(rows[0]), []string{"ip", "name", "start_addr"}) ||
			cleanString(rows[0]["name"]) != "Office" || cleanString(rows[0]["start_addr"]) != "192.0.2.10" ||
			cleanString(rows[0]["ip"]) != "192.0.2.11" {
			t.Fatalf("range next-ip projected rows = %#v", rows)
		}
	})
}

func runNetColumnCompletion(t *testing.T, args []string) string {
	t.Helper()
	app := testApp(t)
	var stdout strings.Builder
	app.Stdout = &stdout
	app.Stderr = &strings.Builder{}
	app.gum = NewGum(app.Stdin, app.Stdout, app.Stderr)
	completionArgs := append([]string{"__complete"}, args...)
	if err := app.Execute(completionArgs); err != nil {
		t.Fatalf("completion %v: %v\n%s", completionArgs, err, stdout.String())
	}
	return stdout.String()
}

func assertNoDuplicateNetColumnCompletions(t *testing.T, output string) {
	t.Helper()
	seen := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		candidate := strings.SplitN(line, "\t", 2)[0]
		if seen[candidate] {
			t.Errorf("duplicate column completion %q in:\n%s", candidate, output)
		}
		seen[candidate] = true
	}
}

func TestNetColumnsRejectInvalidAndDuplicateBeforeWAPI(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{}})
	}))
	defer server.Close()

	for _, columns := range []string{"bogus", "network,network"} {
		app, stdout := dnsWorkflowApp(t, server.URL, server.URL)
		err := app.Execute([]string{"net", "list", "--network-view", "default", "--columns", columns})
		if err == nil {
			t.Errorf("columns %q unexpectedly succeeded\nstdout:\n%s", columns, stdout.String())
		}
	}
	if requests != 0 {
		t.Fatalf("invalid column requests = %d, want no WAPI requests", requests)
	}
}
