package ibcli

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func (a *App) addGridMaintenanceCommands(root *cobra.Command) {
	upgrades := &cobra.Command{Use: "upgrades", Short: "Inspect Grid upgrade status and schedules"}
	upgrades.AddCommand(a.gridMaintenanceStatusCommand())
	upgrades.AddCommand(
		a.gridMaintenanceListCommand("groups", "List Grid upgrade groups and members", "upgradegroup",
			[]string{"name", "comment", "upgrade_policy", "upgrade_time", "distribution_policy", "distribution_time", "members"}),
		a.gridMaintenanceListCommand("schedules", "Show Grid upgrade schedule", "upgradeschedule",
			[]string{"active", "start_time", "time_zone", "upgrade_groups"}),
		a.gridMaintenanceListCommand("distributions", "Show Grid distribution schedule", "distributionschedule",
			[]string{"active", "start_time", "time_zone", "upgrade_groups"}),
	)
	upgrades.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("use upgrades status, groups, schedules, or distributions")
		}
		return a.runGridMaintenanceList(cmd, "upgradestatus", gridMaintenanceStatusFields, nil)
	}
	upgrades.Args = cobra.MaximumNArgs(0)
	root.AddCommand(upgrades)

	licenses := &cobra.Command{Use: "licenses", Short: "Inspect Grid license pools and assignments"}
	licenses.AddCommand(
		a.gridMaintenanceListCommand("pools", "List Grid license pools", "grid:license_pool",
			[]string{"type", "model", "limit", "installed", "assigned", "temp_assigned", "expiration_status", "expiry_date"}),
		a.gridMaintenanceListCommand("members", "List member license assignments (HWID/node identifier; hostname is not returned)", "member:license",
			[]string{"hwid", "kind", "type", "limit", "limit_context", "expiration_status", "expiry_date"}),
		a.gridMaintenanceListCommand("grid-wide", "Show Grid-wide license status", "license:gridwide",
			[]string{"type", "limit", "limit_context", "expiration_status", "expiry_date"}),
	)
	licenses.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("use licenses pools, members, or grid-wide")
		}
		return a.runGridMaintenanceList(cmd, "grid:license_pool",
			[]string{"type", "model", "limit", "installed", "assigned", "temp_assigned", "expiration_status", "expiry_date"}, nil)
	}
	licenses.Args = cobra.MaximumNArgs(0)
	root.AddCommand(licenses)
}

var gridMaintenanceStatusFields = []string{
	"member", "type", "element_status", "grid_state", "upgrade_state", "current_version",
	"status_value", "distribution_state", "distribution_version", "alternate_version",
	"upgrade_group", "message", "status_value_update_time",
}

func (a *App) gridMaintenanceStatusCommand() *cobra.Command {
	var statusType string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show upgrade status (without --type, use the WAPI default scope)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params := url.Values{}
			if statusType != "" {
				switch statusType {
				case "GRID", "GROUP", "PNODE", "VNODE":
				default:
					return fmt.Errorf("--type must be GRID, GROUP, PNODE, or VNODE")
				}
				params.Set("type", statusType)
			}
			return a.runGridMaintenanceList(cmd, "upgradestatus", gridMaintenanceStatusFields, params)
		},
	}
	cmd.Flags().StringVar(&statusType, "type", "", "filter by exact WAPI status type: GRID, GROUP, PNODE, or VNODE")
	return cmd
}

func (a *App) gridMaintenanceListCommand(use, short, object string, fields []string) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runGridMaintenanceList(cmd, object, fields, nil)
		},
	}
}

func (a *App) runGridMaintenanceList(cmd *cobra.Command, object string, fields []string, filters url.Values) error {
	client, err := a.gridClient(cmd.Context())
	if err != nil {
		return err
	}
	params := gridMaintenanceParams(fields, filters)
	result, err := gridQuery(client, object, params)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(result))
	jsonRows := make([]map[string]any, 0, len(result))
	for _, row := range result {
		values, safeRow := gridMaintenanceProjectRow(row, fields)
		rows = append(rows, values)
		jsonRows = append(jsonRows, safeRow)
	}
	return a.emitGridRows(fields, rows, jsonRows)
}

func gridMaintenanceParams(fields []string, filters url.Values) url.Values {
	params := url.Values{"_return_fields": {strings.Join(fields, ",")}}
	for key, values := range filters {
		for _, value := range values {
			params.Add(key, value)
		}
	}
	return params
}

func gridMaintenanceProjectRow(row map[string]any, fields []string) ([]string, map[string]any) {
	values := make([]string, len(fields))
	safeRow := make(map[string]any, len(fields))
	for i, field := range fields {
		value := row[field]
		if field == "members" {
			value = gridMaintenanceProjectMembers(row["members"])
		} else if field == "upgrade_groups" {
			value = gridMaintenanceProjectSchedules(row[field])
		} else {
			value = gridMaintenanceJSONScalar(value)
		}
		safeRow[field] = value
		values[i] = gridMaintenanceDisplayValue(field, value)
	}
	return values, safeRow
}

func gridMaintenanceProjectMembers(raw any) any {
	members, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(members))
	for _, item := range members {
		member, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if name, ok := member["member"].(string); ok {
			out = append(out, name)
		}
	}
	return out
}

func gridMaintenanceProjectSchedules(raw any) any {
	schedules, ok := raw.([]any)
	if !ok {
		return nil
	}
	allowed := []string{"name", "upgrade_time", "distribution_time", "time_zone", "upgrade_dependent_group", "distribution_dependent_group"}
	out := make([]map[string]any, 0, len(schedules))
	for _, item := range schedules {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		projected := make(map[string]any, len(allowed))
		for _, field := range allowed {
			projected[field] = gridMaintenanceJSONScalar(entry[field])
		}
		out = append(out, projected)
	}
	return out
}

func gridMaintenanceJSONScalar(value any) any {
	switch typed := value.(type) {
	case nil, string, bool, json.Number, float64, int, int64, uint64:
		return typed
	default:
		return nil
	}
}

func gridMaintenanceDisplayValue(field string, value any) string {
	if value == nil {
		return "—"
	}
	if field == "members" {
		if members, ok := value.([]string); ok {
			return strings.Join(members, ", ")
		}
	}
	if field == "upgrade_groups" {
		if groups, ok := value.([]map[string]any); ok {
			names := make([]string, 0, len(groups))
			for _, group := range groups {
				if name, ok := group["name"].(string); ok && name != "" {
					names = append(names, name)
				}
			}
			if len(names) > 0 {
				return strings.Join(names, ", ")
			}
			return "—"
		}
	}
	if strings.HasSuffix(field, "_time") || field == "expiry_date" || field == "status_value_update_time" {
		if text, ok := value.(string); ok {
			if parsed, err := gridMaintenanceParseTime(text); err == nil {
				return parsed.UTC().Format(time.RFC3339)
			}
		}
		if epoch, ok := gridMaintenanceEpoch(value); ok {
			if epoch == 0 {
				return "—"
			}
			return time.Unix(epoch, 0).UTC().Format(time.RFC3339)
		}
	}
	switch typed := value.(type) {
	case string:
		if typed == "" {
			return "—"
		}
		return typed
	case bool:
		return strconv.FormatBool(typed)
	default:
		return fmt.Sprint(typed)
	}
}

func gridMaintenanceParseTime(value string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, value)
}

func gridMaintenanceEpoch(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case uint64:
		return int64(typed), true
	case float64:
		return int64(typed), true
	case json.Number:
		epoch, err := typed.Int64()
		return epoch, err == nil
	default:
		return 0, false
	}
}
