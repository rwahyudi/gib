package ibcli

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
)

// addGridHealthCommands installs read-only views of Grid/member and service
// restart state. Restart data is a point-in-time snapshot; these commands do
// not initiate a restart or poll for changes.
func (a *App) addGridHealthCommands(root *cobra.Command) {
	root.AddCommand(
		a.gridHealthStatusCommand(),
		a.gridHealthMembersCommand(),
		a.gridHealthListCommand("restart-status", "Show per-service restart status by member", "restartservicestatus", []string{"member", "dns_status", "dhcp_status", "reporting_status", "snapshot"}),
		a.gridHealthListCommand("restart-requests", "Show objects changed by service restart requests", "grid:servicerestart:request:changedobject", []string{"action", "changed_properties", "changed_time", "object_name", "object_type", "user_name", "snapshot"}),
		a.gridHealthListCommand("restart-progress", "Show the current service restart progress snapshot (not refreshed or polled)", "grid:servicerestart:status", []string{"parent", "grouped", "pending", "needed_restart", "pending_restart", "processing", "restarting", "finished", "success", "no_restart", "failures", "timeouts", "snapshot"}),
	)
}

func (a *App) gridHealthStatusCommand() *cobra.Command {
	columns := []string{"name", "service_status", "time_zone"}
	return &cobra.Command{
		Use:   "status",
		Short: "Show Grid health and services by member",
		Long:  "Show overall Grid health and per-member service status in tables. JSON and CSV show the Grid-wide summary only.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := a.gridClient(cmd.Context())
			if err != nil {
				return err
			}
			rows, err := gridQuery(client, "grid", url.Values{"_return_fields": {strings.Join(columns, ",")}})
			if err != nil {
				return err
			}
			if a.Output != "" && a.Output != tableOutput {
				return a.emitGridRows(columns, gridHealthRows(rows, columns), gridHealthJSONRows(rows, columns))
			}
			members, err := gridQuery(client, "member", url.Values{"_return_fields": {"host_name,service_status"}})
			if err != nil {
				return err
			}
			return a.emitGridStatusTable(rows, members)
		},
	}
}

func (a *App) gridHealthListCommand(name, short, object string, columns []string) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: short,
		Long:  short + ". Data is returned as a point-in-time snapshot and is not polled or refreshed.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := a.gridClient(cmd.Context())
			if err != nil {
				return err
			}
			returnFields := withoutGridHealthSnapshot(columns)
			params := url.Values{}
			params.Set("_return_fields", strings.Join(returnFields, ","))
			rows, err := gridQuery(client, object, params)
			if err != nil {
				return err
			}
			return a.emitGridRows(columns, gridHealthRows(rows, columns), gridHealthJSONRows(rows, columns))
		},
	}
}

func (a *App) gridHealthMembersCommand() *cobra.Command {
	const object = "member"
	columns := []string{"host_name", "platform", "service_status", "node_info"}
	displayColumns := []string{"Hostname", "Platform", "Member Services", "HA Status", "Node Services", "Hardware"}
	cmd := &cobra.Command{
		Use:   "members [HOSTNAME]",
		Short: "List Grid members, optionally matching a hostname",
		Long:  "List Grid members and selected health fields. An optional HOSTNAME is an exact WAPI hostname filter.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := a.gridClient(cmd.Context())
			if err != nil {
				return err
			}
			params := url.Values{}
			params.Set("_return_fields", strings.Join(columns, ","))
			if len(args) == 1 {
				host := strings.TrimSpace(args[0])
				if host == "" {
					return fmt.Errorf("hostname must not be empty")
				}
				params.Set("host_name", host)
			}
			rows, err := gridQuery(client, object, params)
			if err != nil {
				return err
			}
			displayRows, jsonRows := gridHealthMemberRows(rows)
			return a.emitGridRows(displayColumns, displayRows, jsonRows)
		},
	}
	return cmd
}

var gridHealthNodeInfoFields = []string{"ha_status", "hwid", "hwmodel", "hwtype", "physical_oid", "service_status"}
var gridHealthServiceFields = []string{"service", "status", "description"}

func gridHealthMemberRows(rows []map[string]any) ([][]string, []map[string]any) {
	displayRows := make([][]string, 0, len(rows))
	jsonRows := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		memberServices := gridHealthServices(row["service_status"])
		nodes := gridHealthNodes(row["node_info"])
		nodeStatuses := make([]string, 0, len(nodes))
		nodeServiceSummaries := make([]string, 0, len(nodes))
		hardwareSummaries := make([]string, 0, len(nodes))
		jsonNodes := make([]map[string]any, 0, len(nodes))
		for _, node := range nodes {
			haStatus := gridHealthString(node["ha_status"])
			nodeStatuses = append(nodeStatuses, haStatus)
			nodeServices := gridHealthServices(node["service_status"])
			serviceSummary := gridHealthServiceSummary(nodeServices)
			if haStatus != "—" && serviceSummary != "—" {
				serviceSummary = haStatus + ": " + serviceSummary
			}
			nodeServiceSummaries = append(nodeServiceSummaries, serviceSummary)
			hardware := gridHealthHardware(node)
			if haStatus != "—" && hardware != "—" {
				hardware = haStatus + ": " + hardware
			}
			hardwareSummaries = append(hardwareSummaries, hardware)
			jsonNode := map[string]any{}
			for _, field := range gridHealthNodeInfoFields {
				if field == "service_status" {
					jsonNode[field] = nodeServices
				} else if value, ok := node[field]; ok && value != nil {
					jsonNode[field] = gridHealthSafeValue(value)
				}
			}
			jsonNodes = append(jsonNodes, jsonNode)
		}
		displayRows = append(displayRows, []string{
			gridHealthString(row["host_name"]),
			gridHealthString(row["platform"]),
			gridHealthServiceSummary(memberServices),
			gridHealthStatusList(nodeStatuses),
			gridHealthJoinNodes(nodeServiceSummaries),
			gridHealthJoinNodes(hardwareSummaries),
		})
		jsonRow := map[string]any{
			"host_name":      row["host_name"],
			"platform":       row["platform"],
			"service_status": memberServices,
			"node_info":      jsonNodes,
		}
		jsonRows = append(jsonRows, jsonRow)
	}
	return displayRows, jsonRows
}

func gridHealthStatusList(values []string) string {
	if len(values) == 0 {
		return "—"
	}
	return strings.Join(values, "; ")
}

func gridHealthHardware(node map[string]any) string {
	parts := make([]string, 0, 3)
	for _, field := range []string{"hwmodel", "hwtype", "hwid"} {
		value := gridHealthString(node[field])
		if value != "—" {
			parts = append(parts, value)
		}
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, " ")
}

func gridHealthNodes(value any) []map[string]any {
	switch typed := value.(type) {
	case []any:
		nodes := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if node, ok := item.(map[string]any); ok {
				nodes = append(nodes, node)
			}
		}
		return nodes
	case []map[string]any:
		return typed
	case map[string]any:
		return []map[string]any{typed}
	default:
		return nil
	}
}

func gridHealthJoinNodes(values []string) string {
	filtered := make([]string, 0, len(values))
	for i, value := range values {
		if value == "" || value == "—" {
			continue
		}
		label := fmt.Sprintf("Node %d", i+1)
		switch strings.ToUpper(value) {
		case "ACTIVE":
			label = "Active"
		case "PASSIVE":
			label = "Passive"
		}
		if strings.Contains(value, ":") {
			filtered = append(filtered, value)
		} else {
			filtered = append(filtered, label+": "+value)
		}
	}
	if len(filtered) == 0 {
		return "—"
	}
	return strings.Join(filtered, "; ")
}

func gridHealthServices(value any) []map[string]any {
	var entries []any
	switch typed := value.(type) {
	case []any:
		entries = typed
	case map[string]any:
		entries = []any{typed}
	}
	services := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		service := make(map[string]any, len(gridHealthServiceFields))
		for _, field := range gridHealthServiceFields {
			if value, exists := item[field]; exists && value != nil {
				service[field] = gridHealthSafeValue(value)
			}
		}
		services = append(services, service)
	}
	return services
}

func gridHealthServiceSummary(services []map[string]any) string {
	if len(services) == 0 {
		return "—"
	}
	summary := make([]string, 0, len(services))
	for _, service := range services {
		name := gridHealthString(service["service"])
		status := gridHealthString(service["status"])
		if name == "" {
			name = "service"
		}
		if status == "" {
			status = "unknown"
		}
		summary = append(summary, name+": "+status)
	}
	return strings.Join(summary, ", ")
}

// gridHealthRows applies a strict output-field allowlist, so even unexpected
// fields returned by a server cannot leak into table/CSV/JSON output.
func gridHealthRows(rows []map[string]any, columns []string) [][]string {
	result := make([][]string, 0, len(rows))
	for _, row := range rows {
		values := make([]string, 0, len(columns))
		for _, column := range columns {
			value, exists := row[column]
			if column == "snapshot" {
				values = append(values, "point-in-time; not polled")
				continue
			}
			if !exists || value == nil {
				values = append(values, "—")
				continue
			}
			values = append(values, gridHealthString(value))
		}
		result = append(result, values)
	}
	return result
}

func withoutGridHealthSnapshot(columns []string) []string {
	result := make([]string, 0, len(columns))
	for _, column := range columns {
		if column != "snapshot" {
			result = append(result, column)
		}
	}
	return result
}

func gridHealthJSONRows(rows []map[string]any, columns []string) []map[string]any {
	result := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		item := make(map[string]any, len(columns))
		for _, column := range columns {
			if column == "snapshot" {
				item[column] = "point-in-time; not polled"
				continue
			}
			if value, exists := row[column]; exists && value != nil {
				item[column] = gridHealthSafeValue(value)
			}
		}
		result = append(result, item)
	}
	return result
}

func gridHealthSafeValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		if ref, ok := typed["_ref"].(string); ok {
			return ref
		}
		return "[object]"
	case []any:
		values := make([]any, 0, len(typed))
		for _, item := range typed {
			values = append(values, gridHealthSafeValue(item))
		}
		return values
	default:
		return value
	}
}

func gridHealthString(value any) string {
	if value == nil {
		return "—"
	}
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			items = append(items, gridHealthString(item))
		}
		return strings.Join(items, ", ")
	case map[string]any:
		if ref, ok := typed["_ref"].(string); ok {
			return ref
		}
		return "[object]"
	default:
		return fmt.Sprint(value)
	}
}
