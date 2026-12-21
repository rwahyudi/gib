package ibcli

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const gridStatusNotReported = "Not reported"

func (a *App) emitGridMembersTable(memberRows []map[string]any) error {
	var out strings.Builder
	if len(memberRows) == 0 {
		out.WriteString("No Grid members reported.\n")
	}
	for i, member := range memberRows {
		if i > 0 {
			out.WriteByte('\n')
		}
		host := gridStatusText(member["host_name"], "Hostname not reported")
		fmt.Fprintln(&out, tableHeaderStyle.Render(host))
		services := gridHealthServices(member["service_status"])
		if len(services) == 0 {
			out.WriteString("No services reported.\n")
			continue
		}

		rows := make([][]string, 0, len(services))
		styles := make(map[tableCellPosition]lipgloss.Style, len(services))
		for j, service := range services {
			name := gridStatusText(service["service"], gridStatusNotReported)
			status := gridStatusText(service["status"], gridStatusNotReported)
			rows = append(rows, []string{name, status})
			styles[tableCellPosition{j, 1}] = gridStatusStyle(status)
		}
		fmt.Fprintln(&out, renderTableWithStyles("", []string{"Service", "Status"}, rows, nil, styles))
	}

	fmt.Fprintln(&out, a.netContextLine(len(memberRows)))
	_, err := fmt.Fprint(a.Stdout, out.String())
	return err
}

func gridStatusText(value any, fallback string) string {
	text, _ := value.(string)
	text = strings.Join(strings.Fields(gridTableText(text)), " ")
	if text == "" {
		return fallback
	}
	return text
}

func gridStatusStyle(status string) lipgloss.Style {
	return gridCellStyles[gridCellTone("status", status)]
}
