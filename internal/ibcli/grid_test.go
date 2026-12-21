package ibcli

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestGridTableColorAndMachineOutput(t *testing.T) {
	original := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(original) })

	cols := []string{"Member", "Service status", "Failures"}
	rows := [][]string{
		{"a.example", "WORKING", "0"},
		{"b.example", "WARNING", "—"},
		{"c.example", "OFFLINE", "2"},
		{"d.example\x1b[31m", "UNKNOWN", "0"},
	}
	jsonRows := []map[string]any{{"member": "a.example", "service_status": "WORKING", "failures": 0}}
	app := testApp(t)
	out := &bytes.Buffer{}
	app.Stdout = out
	app.Output = tableOutput
	if err := app.emitGridRows(cols, rows, jsonRows); err != nil {
		t.Fatal(err)
	}
	table := out.String()
	for label, tone := range map[string]string{"WORKING": "good", "WARNING": "warning", "OFFLINE": "bad", "UNKNOWN": "muted"} {
		want := gridCellStyles[tone].Render(label)
		if want == label || !strings.Contains(table, want) {
			t.Errorf("table missing %s styling for %q", tone, label)
		}
	}
	if !strings.Contains(table, "Current Context:") {
		t.Error("table missing Grid profile context")
	}
	if strings.Contains(table, "\x1b[31m") {
		t.Fatal("table rendered an untrusted terminal sequence")
	}

	out.Reset()
	app.Output = jsonOutput
	if err := app.emitGridRows(cols, rows, jsonRows); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(out.Bytes()) || strings.ContainsAny(out.String(), "\x1b—") || strings.Contains(out.String(), "Current Context") {
		t.Fatalf("JSON output is not machine-readable: %q", out)
	}

	out.Reset()
	app.Output = csvOutput
	if err := app.emitGridRows(cols, rows[:3], jsonRows); err != nil {
		t.Fatal(err)
	}
	got, err := csv.NewReader(out).ReadAll()
	if err != nil || len(got) != 4 || got[0][1] != "service_status" || got[1][2] != "0" || got[2][2] != "" {
		t.Fatalf("CSV output: %#v, %v", got, err)
	}
}

func TestGridRestartColorsKeepUnpolledDistinct(t *testing.T) {
	for value, want := range map[string]string{
		"NO_REQUEST": "muted", "NO": "good", "YES": "warning", "NO_PERMISSION": "bad",
	} {
		if got := gridCellTone("dns", value); got != want {
			t.Errorf("restart state %s: got %q, want %q", value, got, want)
		}
	}
	if got := gridCellTone("member_services", "DNS: WORKING, DHCP: OFFLINE"); got != "bad" {
		t.Errorf("mixed member health color = %q, want bad", got)
	}
	if got := gridCellTone("grid_state", "DISTRIBUTING_FAILED"); got != "bad" {
		t.Errorf("distribution failure color = %q, want bad", got)
	}
}

func TestGridQueryFollowsPagesOnReadServerAndRejectsPartialPayload(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request to primary: %s %s", r.Method, r.URL.Path)
		http.Error(w, "unexpected endpoint", http.StatusInternalServerError)
	}))
	defer primary.Close()
	read := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Query().Get("_paging") != "1" {
			t.Errorf("expected paged GET, got %s %s", r.Method, r.URL)
		}
		switch {
		case r.URL.Query().Get("_page_id") == "next":
			_, _ = w.Write([]byte(`{"result":[{"name":"second"}]}`))
		case strings.HasSuffix(r.URL.Path, "/member"):
			_, _ = w.Write([]byte(`{"result":[{"name":"first"}],"next_page_id":"next"}`))
		default:
			_, _ = w.Write([]byte(`{"result":"unexpected reply"}`))
		}
	}))
	defer read.Close()
	app := dhcpWorkflowApp(t, primary.URL, read.URL, jsonOutput)
	client, err := app.gridClient(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := gridQuery(client, "member", nil)
	if err != nil || len(rows) != 2 || rows[1]["name"] != "second" {
		t.Fatalf("paged Grid query: %#v, %v", rows, err)
	}
	if _, err := gridQuery(client, "upgradestatus", nil); err == nil || !strings.Contains(err.Error(), "incomplete Grid response") {
		t.Fatalf("expected an incomplete response error, got %v", err)
	}
}
