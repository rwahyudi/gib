package ibcli

import (
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func (a *App) dnsViewDiffCommand() *cobra.Command {
	var refresh, details bool
	cmd := &cobra.Command{
		Use:               "diff ZONE VIEW1 VIEW2",
		Short:             "Compare the records for one DNS zone across two views",
		Example:           "  ib dns view diff example.com internal external\n  ib dns view diff example.com internal external --refresh -o json\n  ib dns view diff example.com internal external --details",
		Args:              exactArgsOrUsage(3),
		Annotations:       map[string]string{disableDNSContextAnnotation: "true"},
		ValidArgsFunction: a.dnsViewDiffCompletion,
		RunE: func(_ *cobra.Command, args []string) error {
			return a.runDNSViewDiff(args[0], args[1], args[2], refresh, details)
		},
	}
	cmd.Flags().BoolVar(&refresh, "refresh", false, "fetch both views live instead of using cached records")
	cmd.Flags().BoolVar(&details, "details", false, "also compare available TTLs and comments; may make extra requests")
	return cmd
}

func (a *App) runDNSViewDiff(zone, left, right string, refresh, details bool) error {
	zone, err := normalizeZoneName(zone)
	if err != nil {
		return err
	}
	zone = strings.ToLower(zone)
	if prefix, err := netip.ParsePrefix(zone); err == nil {
		zone = prefix.Masked().String()
	}
	left, right = strings.TrimSpace(left), strings.TrimSpace(right)
	if left == "" || right == "" || strings.EqualFold(left, right) {
		return cliError("specify two different DNS views")
	}
	profile, err := a.loadConfig(true)
	if err != nil {
		return err
	}

	var leftRecords, rightRecords cachedRecordLoadResult
	if err := a.withSpinner("Comparing DNS view records...", func() error {
		var err error
		leftRecords, err = a.loadViewDiffSide(profile, zone, left, refresh, details)
		if err != nil {
			return fmt.Errorf("view1 %q, zone %q: %w", left, zone, err)
		}
		rightRecords, err = a.loadViewDiffSide(profile, zone, right, refresh, details)
		if err != nil {
			return fmt.Errorf("view2 %q, zone %q: %w", right, zone, err)
		}
		return nil
	}); err != nil {
		return err
	}
	for _, side := range []struct{ view, source string }{{left, leftRecords.Source}, {right, rightRecords.Source}} {
		if side.source == recordCacheSourceStaleCache {
			fmt.Fprintf(a.Stderr, "INFO: Using stale cached records for view %q; use --refresh to fetch both views live.\n", side.view)
		}
	}
	rows := diffDNSViewRecords(zone, left, right, leftRecords.Records, rightRecords.Records, details)
	title := fmt.Sprintf("DNS View Diff: %s (%s vs %s)", zone, left, right)
	if a.isTableOutput() {
		if len(rows) == 0 {
			a.PrintInfo(title + ": no differences")
			return nil
		}
		headers := []string{"Status", "Name", "Type", left, right}
		display := make([][]string, 0, len(rows))
		for _, row := range rows {
			status, _ := row["status"].(string)
			switch status {
			case "only_view1":
				status = "Only in " + left
			case "only_view2":
				status = "Only in " + right
			default:
				status = "Changed"
			}
			values1, values2 := stringify(row["values1"]), stringify(row["values2"])
			if details {
				values1 = describeViewDiffDetails(row["details1"].([]viewDiffDetail))
				values2 = describeViewDiffDetails(row["details2"].([]viewDiffDetail))
			}
			display = append(display, []string{status, stringify(row["name"]), strings.ToUpper(stringify(row["type"])), values1, values2})
		}
		fmt.Fprintln(a.Stdout, renderTable(title, headers, display))
		return nil
	}
	columns := []string{"status", "zone", "name", "type", "view1", "view2", "values1", "values2"}
	if details {
		columns = append(columns, "details1", "details2")
		if a.Output == csvOutput {
			for _, row := range rows {
				for _, field := range []string{"details1", "details2"} {
					entries := row[field].([]viewDiffDetail)
					values := make([]any, 0, len(entries))
					for _, entry := range entries {
						values = append(values, entry)
					}
					row[field] = values
				}
			}
		}
	}
	return a.emitRows(title, columns, rows)
}

func (a *App) loadViewDiffSide(profile Profile, zone, view string, refresh, details bool) (cachedRecordLoadResult, error) {
	profile.DNSView = view
	client := a.newClient(profile)
	if !refresh {
		return a.cachedRecordsForZoneLoad(profile, client, zone, cachedRecordLoadOptions{Enrich: details})
	}
	// Check exact zone existence before reading records: an unknown zone must
	// never be presented as an empty zone.
	serial, _, err := currentZoneSerial(client, zone)
	if err != nil {
		return cachedRecordLoadResult{}, err
	}
	rows, err := allRecordRowsForZone(client, zone, details)
	if err != nil {
		return cachedRecordLoadResult{}, err
	}
	_ = a.writeCachedRecords(profile, zone, serial, rows, time.Now())
	return cachedRecordLoadResult{Records: recordsFromAllRecordRows(rows), Source: recordCacheSourceAllRecords}, nil
}

type viewDiffKey struct{ Name, Type string }

type viewDiffDetail struct {
	Value   string `json:"value"`
	TTL     string `json:"ttl,omitempty"`
	Comment string `json:"comment,omitempty"`
}

func describeViewDiffDetails(details []viewDiffDetail) string {
	text := make([]string, 0, len(details))
	for _, detail := range details {
		text = append(text, fmt.Sprintf("%s (TTL: %s, comment: %q)", detail.Value, firstNonEmpty(detail.TTL, "unavailable"), detail.Comment))
	}
	return strings.Join(text, "; ")
}

func diffDNSViewRecords(zone, leftView, rightView string, left, right []TypedRecord, details bool) []map[string]any {
	group := func(records []TypedRecord) map[viewDiffKey]map[viewDiffDetail]struct{} {
		groups := make(map[viewDiffKey]map[viewDiffDetail]struct{})
		for _, record := range records {
			recordType := strings.ToLower(record.Type)
			name := viewDiffOwner(recordName(record.Item, recordType), zone)
			key := viewDiffKey{name, recordType}
			if name == "" {
				continue
			}
			if groups[key] == nil {
				groups[key] = make(map[viewDiffDetail]struct{})
			}
			value := recordValue(recordType, record.Item)
			if canonicalDisplayRecordType(recordType) == "txt" {
				// Whitespace and case belong to TXT RDATA, not DNS name syntax.
				if text, ok := record.Item["text"].(string); ok {
					value = text
				}
			}
			entry := viewDiffDetail{Value: dnsViewDiffValue(recordType, value)}
			if details {
				entry.TTL = recordTTL(record.Item)
				entry.Comment = firstNonEmpty(cleanString(record.Item["comment"]), cleanString(nestedRecord(record.Item)["comment"]))
			}
			groups[key][entry] = struct{}{}
		}
		return groups
	}
	lhs, rhs := group(left), group(right)
	keys := make([]viewDiffKey, 0, len(lhs)+len(rhs))
	for key := range lhs {
		keys = append(keys, key)
	}
	for key := range rhs {
		if lhs[key] == nil {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Name == keys[j].Name {
			return keys[i].Type < keys[j].Type
		}
		return keys[i].Name < keys[j].Name
	})
	rows := make([]map[string]any, 0)
	for _, key := range keys {
		l, r := sortedViewDiffDetails(lhs[key]), sortedViewDiffDetails(rhs[key])
		if slices.Equal(l, r) {
			continue
		}
		status := "changed"
		if len(l) == 0 {
			status = "only_view2"
		} else if len(r) == 0 {
			status = "only_view1"
		}
		row := map[string]any{
			"status": status, "zone": zone, "name": key.Name, "type": key.Type,
			"view1": leftView, "view2": rightView, "values1": viewDiffValues(l), "values2": viewDiffValues(r),
		}
		if details {
			row["details1"], row["details2"] = l, r
		}
		rows = append(rows, row)
	}
	return rows
}

func sortedViewDiffDetails(entries map[viewDiffDetail]struct{}) []viewDiffDetail {
	result := make([]viewDiffDetail, 0, len(entries))
	for entry := range entries {
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool {
		l, r := result[i], result[j]
		if l.Value != r.Value {
			return l.Value < r.Value
		}
		if l.TTL != r.TTL {
			return l.TTL < r.TTL
		}
		return l.Comment < r.Comment
	})
	return result
}

func viewDiffValues(entries []viewDiffDetail) []string {
	values := make([]string, 0, len(entries))
	for _, entry := range entries {
		values = append(values, entry.Value)
	}
	return slices.Compact(values)
}

func viewDiffOwner(name, zone string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "@" {
		return zone
	}
	if name == "" || name == zone || strings.HasSuffix(name, ".") || strings.HasSuffix(name, "."+zone) {
		return strings.TrimSuffix(name, ".")
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return name
	}
	if _, err := netip.ParsePrefix(zone); err == nil {
		return name
	}
	return name + "." + zone
}

func dnsViewDiffValue(recordType, value string) string {
	name := func(s string) string { return strings.ToLower(strings.TrimSuffix(s, ".")) }
	ip := func(s string) string {
		if addr, err := netip.ParseAddr(s); err == nil {
			return addr.String()
		}
		return s
	}
	switch canonicalDisplayRecordType(recordType) {
	case "a", "aaaa":
		return ip(value)
	case "cname", "ptr", "ns":
		return name(value)
	case "mx", "srv":
		parts := strings.Fields(value)
		if len(parts) > 0 {
			parts[len(parts)-1] = name(parts[len(parts)-1])
		}
		return strings.Join(parts, " ")
	case "host":
		parts := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })
		for i := range parts {
			if _, err := netip.ParseAddr(parts[i]); err != nil {
				return value
			}
			parts[i] = ip(parts[i])
		}
		slices.Sort(parts)
		return strings.Join(slices.Compact(parts), ", ")
	default:
		return value
	}
}
