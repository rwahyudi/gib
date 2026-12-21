package ibcli

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

func (a *App) gridCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "grid",
		Short:       "Inspect Infoblox Grid health, restarts, upgrades, and licenses",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{disableDNSContextAnnotation: "true"},
		Example:     "  ib grid status\n  ib grid members -o json\n  ib grid restart-status",
	}
	a.addGridHealthCommands(cmd)
	a.addGridMaintenanceCommands(cmd)
	return cmd
}

func (a *App) gridClient(ctx context.Context) (*WapiClient, error) {
	_, client, err := a.configuredClient()
	if err != nil {
		return nil, err
	}
	client.context = ctx
	return client, nil
}

func gridQuery(client *WapiClient, object string, params url.Values) ([]map[string]any, error) {
	rows, complete, err := pagedQueryWithPageSizeComplete(client, object, params, wapiPageSize)
	if err != nil {
		return nil, fmt.Errorf("read Grid data (%s): %w", object, err)
	}
	if !complete {
		return nil, cliError("incomplete Grid response for %s", object)
	}
	return rows, nil
}

var gridCellStyles = map[string]lipgloss.Style{
	"good":    lipgloss.NewStyle().Foreground(lipgloss.Color("#4ade80")),
	"warning": lipgloss.NewStyle().Foreground(lipgloss.Color("#facc15")),
	"bad":     lipgloss.NewStyle().Foreground(lipgloss.Color("#f87171")),
	"muted":   lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8")),
	"accent":  lipgloss.NewStyle().Foreground(lipgloss.Color("#67e8f9")),
}

func (a *App) emitGridRows(cols []string, rows [][]string, jsonValue any) error {
	switch a.Output {
	case jsonOutput:
		encoder := json.NewEncoder(a.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(jsonValue)
	case csvOutput:
		writer := csv.NewWriter(a.Stdout)
		if err := writer.Write(gridColumnKeys(cols)); err != nil {
			return err
		}
		for _, row := range rows {
			values := append([]string(nil), row...)
			for i, value := range values {
				if value == "—" {
					values[i] = ""
				}
			}
			if err := writer.Write(values); err != nil {
				return err
			}
		}
		writer.Flush()
		return writer.Error()
	case "", tableOutput:
		if len(rows) == 0 {
			_, err := fmt.Fprintln(a.Stdout, "No matching Grid entries.\n"+a.netContextLine(0))
			return err
		}
		keys := gridColumnKeys(cols)
		headers := make([]string, len(cols))
		for i, col := range cols {
			headers[i] = strings.ReplaceAll(col, "_", " ")
		}
		display := make([][]string, len(rows))
		styles := make(map[tableCellPosition]lipgloss.Style)
		for i, row := range rows {
			display[i] = make([]string, len(cols))
			for j, key := range keys {
				value := ""
				if j < len(row) {
					value = gridTableText(row[j])
				}
				if key == "changed_time" {
					if epoch, err := strconv.ParseInt(value, 10, 64); err == nil && epoch > 0 {
						value = time.Unix(epoch, 0).UTC().Format(time.RFC3339)
					}
				}
				if strings.TrimSpace(value) == "" {
					value = "—"
				}
				if style, ok := gridCellStyles[gridCellTone(key, value)]; ok {
					styles[tableCellPosition{i, j}] = style
				}
				display[i][j] = value
			}
		}
		_, err := fmt.Fprintln(a.Stdout, renderTableWithStyles("", headers, display, nil, styles)+"\n"+a.netContextLine(len(rows)))
		return err
	default:
		return fmt.Errorf("unsupported output format %q", a.Output)
	}
}

func gridColumnKeys(cols []string) []string {
	keys := make([]string, len(cols))
	for i, col := range cols {
		keys[i] = strings.Join(strings.Fields(strings.ReplaceAll(strings.ToLower(col), "-", " ")), "_")
	}
	return keys
}

func gridTableText(value string) string {
	// Appliance-supplied text is data, not terminal control or formatting.
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			if r == '\r' || r == '\n' || r == '\t' {
				return ' '
			}
			return -1
		}
		return r
	}, value)
}

func gridCellTone(key, value string) string {
	if key == "member_services" || key == "node_services" {
		// Give a combined health cell the strongest reported state; service
		// labels and each individual state remain visible without color.
		rank := map[string]int{"": 0, "muted": 1, "accent": 2, "good": 3, "warning": 4, "bad": 5}
		tone := "muted"
		for _, entry := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' }) {
			if i := strings.LastIndexByte(entry, ':'); i >= 0 {
				if next := gridCellTone("status", entry[i+1:]); rank[next] > rank[tone] {
					tone = next
				}
			}
		}
		return tone
	}
	if key == "ha_status" && strings.Contains(value, ";") {
		return "accent"
	}
	state := strings.Join(strings.Fields(strings.ReplaceAll(strings.ReplaceAll(strings.ToUpper(value), "_", " "), "-", " ")), " ")
	switch state {
	case "", "—", "UNKNOWN", "UNAVAILABLE", "NOT RETURNED", "NOT CONFIGURED", "NOT APPLICABLE", "N/A":
		return "muted"
	}
	switch key {
	case "failures", "failed", "timeouts", "timed_out":
		if count, err := strconv.Atoi(value); err == nil && count > 0 {
			return "bad"
		}
	case "pending", "pending_restart", "restart_pending", "restarting", "processing", "needed_restart":
		if count, err := strconv.Atoi(value); err == nil && count > 0 {
			return "warning"
		}
	case "success", "succeeded":
		if count, err := strconv.Atoi(value); err == nil && count > 0 {
			return "good"
		}
	case "service", "group", "upgrade_group", "platform", "role", "type", "scope", "pnode_role":
		return "accent"
	case "active":
		if state == "TRUE" {
			return "accent"
		}
		if state == "FALSE" {
			return "muted"
		}
	}
	if !(strings.Contains(key, "status") || strings.Contains(key, "state") || strings.Contains(key, "health") ||
		strings.Contains(key, "expiry") || strings.Contains(key, "expiration") || key == "dns" || key == "dhcp" ||
		key == "reporting" || key == "upgrade" || key == "distribution" || key == "result") {
		return ""
	}
	switch {
	case strings.HasSuffix(state, " FAILED"):
		return "bad"
	case strings.HasSuffix(state, " COMPLETE"):
		return "good"
	case strings.HasSuffix(state, " PAUSED"), strings.HasSuffix(state, " WAITING"):
		return "warning"
	}
	switch state {
	case "WORKING", "RUNNING", "HEALTHY", "ONLINE", "SUCCESS", "SUCCESSFUL", "COMPLETE", "COMPLETED",
		"NO", "NOT NEEDED", "NO RESTART", "NOT EXPIRED", "PERMANENT", "UPGRADED", "DISTRIBUTED", "DONE":
		return "good"
	case "YES", "NEEDED", "RESTART NEEDED", "WARNING", "CAUTION", "PENDING", "RESTART PENDING", "RESTARTING",
		"REQUESTING", "PROCESSING", "IN PROGRESS", "PROGRESSING", "SCHEDULED", "EXPIRING SOON", "EXPIRING VERY SOON",
		"DEGRADED", "DISTRIBUTING", "UPGRADING", "GROUP DISTRIBUTING", "GROUP UPGRADING", "UPGRADE STARTED", "REVERTING", "TEST UPGRADING":
		return "warning"
	case "FAILED", "FAILURE", "OFFLINE", "ERROR", "CONFIG ERROR", "EXPIRED", "TIMEOUT", "TIMED OUT", "NO PERMISSION", "NOT CONNECTED":
		return "bad"
	case "NO REQUEST", "NOT POLLED", "NOT REFRESHED", "DISABLED", "INACTIVE", "IDLE", "NONE", "GROUP NONE", "NO STATUS", "DEFAULT":
		return "muted"
	case "ACTIVE", "PASSIVE", "UPLOADED":
		return "accent"
	}
	return ""
}
