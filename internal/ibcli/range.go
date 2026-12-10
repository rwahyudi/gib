package ibcli

import (
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const (
	netCacheKindRanges = "network_ranges"
	rangeReturnFields  = "name,comment,network,network_view,start_addr,end_addr"
)

var rangeColumns = []string{"name", "network", "network_view", "start_addr", "end_addr"}
var rangeNextIPColumns = []string{"name", "network", "network_view", "start_addr", "end_addr", "ip"}
var rangeNextIPSelectableColumns = append(slices.Clone(rangeNextIPColumns), "gateway")

func (a *App) netRangeCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "range", Short: "Discover IPv4 ranges in IPAM"}
	cmd.AddCommand(a.netRangeListCommand(false), a.netRangeListCommand(true))
	return cmd
}

func (a *App) netRangeListCommand(search bool) *cobra.Command {
	var network, view, columnsRaw string
	var refresh bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List IPv4 ranges and their subnets",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, args []string) error {
			var query string
			if search {
				query = strings.TrimSpace(args[0])
				if query == "" {
					return cliError("provide a range name search term")
				}
			}
			columns, err := parseIPAMColumns(columnsRaw, rangeColumns)
			if err != nil {
				return err
			}
			return a.runRangeList(query, network, view, refresh, columns)
		},
	}
	if search {
		cmd.Use = "search NAME"
		cmd.Short = "Search IPv4 range names"
		cmd.Args = cobra.ExactArgs(1)
	}
	cmd.Flags().StringVar(&network, "network", "", "only include ranges in this IPv4 subnet")
	_ = cmd.RegisterFlagCompletionFunc("network", func(cmd *cobra.Command, _ []string, prefix string) ([]string, cobra.ShellCompDirective) {
		return a.completeNetworkCIDRs(cmd, prefix), cobra.ShellCompDirectiveNoFileComp
	})
	a.addNetworkViewFlag(cmd, &view, "only include ranges in this network view")
	addIPAMColumnsFlag(cmd, &columnsRaw, fixedIPAMColumns(rangeColumns))
	cmd.Flags().BoolVar(&refresh, "refresh", false, "reload range metadata from Infoblox")
	return cmd
}

func queryRanges(client *WapiClient, network, view string) ([]map[string]any, error) {
	params := url.Values{"_return_fields": {rangeReturnFields}}
	if network != "" {
		params.Set("network", network)
	}
	if view != "" {
		params.Set("network_view", view)
	}
	// Use complete pagination: a partial result cannot establish uniqueness.
	rows, complete, err := pagedQueryWithPageSizeComplete(client, "range", params, wapiPageSize)
	if err == nil && !complete {
		return nil, cliError("Infoblox returned an incomplete IPv4 range listing")
	}
	return rows, err
}

func rangeName(row map[string]any) string {
	return firstNonEmpty(cleanString(row["name"]), cleanString(row["comment"]))
}

func rangeOutputRow(row map[string]any) map[string]any {
	return map[string]any{
		"name": rangeName(row), "network": cleanString(row["network"]),
		"network_view": cleanString(row["network_view"]),
		"start_addr":   cleanString(row["start_addr"]), "end_addr": cleanString(row["end_addr"]),
	}
}

func rangeInScope(row map[string]any, network, view string) bool {
	return (network == "" || cleanString(row["network"]) == network) &&
		(view == "" || cleanString(row["network_view"]) == view)
}

func sortRanges(rows []map[string]any) {
	sort.SliceStable(rows, func(i, j int) bool {
		for _, field := range rangeColumns {
			if diff := compareCaseInsensitiveText(cleanString(rows[i][field]), cleanString(rows[j][field])); diff != 0 {
				return diff < 0
			}
		}
		return false
	})
}

func rangeLocation(row map[string]any) string {
	return fmt.Sprintf("%s (view %s, %s–%s)", row["network"], row["network_view"], row["start_addr"], row["end_addr"])
}

func (a *App) readCachedRanges(profile Profile, view string) (cachedPayload, error) {
	entry, found, err := a.readProfileCacheEntry(profile, netCacheKindRanges, view)
	if err != nil || !found {
		return cachedPayload{}, err
	}
	return cachedPayloadFromBadger(entry), nil
}

func (a *App) refreshRangeCache(profile Profile, client *WapiClient, view string) ([]map[string]any, error) {
	view = strings.TrimSpace(view)
	rows, err := queryRanges(client, "", view)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	profileKey := cacheProfileName(profile)
	_ = a.writeBadgerCacheEntry(cacheEntryKey(netCacheKindRanges, profileKey, view), badgerCacheEntry{
		Kind: netCacheKindRanges, Profile: profileKey, NetworkView: view,
		CachedAt: now.Unix(), StaleExpiresAt: now.Add(a.recordsCacheSWRTTL()).Unix(), Rows: rows,
	})
	return rows, nil
}

func (a *App) runRangeList(query, network, view string, refresh bool, columns []string) error {
	if strings.TrimSpace(network) != "" {
		var err error
		network, err = normalizeNextIPNetwork(network)
		if err != nil {
			return err
		}
	} else {
		network = ""
	}
	view = strings.TrimSpace(view)
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	var ranges []map[string]any
	if err := a.withSpinner("Loading IPAM ranges...", func() error {
		var loadErr error
		ranges, loadErr = a.cachedNetRows(profile, netCacheKindRanges, view, "",
			func() (cachedPayload, error) { return a.readCachedRanges(profile, view) },
			func() ([]map[string]any, error) { return a.refreshRangeCache(profile, client, view) },
			netCacheOptions{ForceRefresh: refresh})
		return loadErr
	}); err != nil {
		return err
	}
	query = strings.ToLower(query)
	rows := make([]map[string]any, 0, len(ranges))
	for _, row := range ranges {
		if rangeInScope(row, network, view) && strings.Contains(strings.ToLower(rangeName(row)), query) {
			rows = append(rows, rangeOutputRow(row))
		}
	}
	sortRanges(rows)
	return a.emitIPAMRows(fmt.Sprintf("IPAM Ranges (%d)", len(rows)), rangeColumns, columns, rows)
}

func (a *App) runRangeNextIP(name, network, view, start string, hasStart bool, num int, exclude []string, columns []string) error {
	var err error
	if network != "" {
		network, err = normalizeNextIPNetwork(network)
		if err != nil {
			return err
		}
	}
	view = strings.TrimSpace(view)
	if hasStart {
		addr, err := netip.ParseAddr(strings.TrimSpace(start))
		if err != nil || !addr.Is4() {
			return cliError("--range-start must be an IPv4 address")
		}
		start = addr.String()
	}
	exclude, err = validateNextIPRequest(num, exclude)
	if err != nil {
		return err
	}
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	var rows []map[string]any
	if err := a.withSpinner("Loading next available IPs in range...", func() error {
		ranges, err := queryRanges(client, network, view)
		if err != nil {
			return err
		}
		var matches []map[string]any
		for _, row := range ranges {
			if rangeInScope(row, network, view) && rangeName(row) == name &&
				(!hasStart || cleanString(row["start_addr"]) == start) {
				matches = append(matches, row)
			}
		}
		switch len(matches) {
		case 0:
			return cliError("no range named %q matches the requested scope", name)
		case 1:
		default:
			locations := make([]string, 0, len(matches))
			for _, row := range matches {
				locations = append(locations, rangeLocation(rangeOutputRow(row)))
			}
			sort.Strings(locations)
			return cliError("multiple ranges named %q; specify a subnet, --network-view, or --range-start: %s", name, strings.Join(locations, "; "))
		}
		match := matches[0]
		ref := cleanString(match["_ref"])
		if !strings.HasPrefix(ref, "range/") {
			return cliError("matched range %q does not include a range reference", name)
		}
		first, firstErr := netip.ParseAddr(cleanString(match["start_addr"]))
		last, lastErr := netip.ParseAddr(cleanString(match["end_addr"]))
		if firstErr != nil || lastErr != nil || !first.Is4() || !last.Is4() || first.Compare(last) > 0 {
			return cliError("matched range %q does not include valid IPv4 bounds", name)
		}
		ips, err := requestNextAvailableIPs(client, ref, num, exclude)
		if err != nil {
			return err
		}
		for _, ip := range ips {
			addr, err := netip.ParseAddr(ip)
			if err != nil || !addr.Is4() || addr.Compare(first) < 0 || addr.Compare(last) > 0 {
				return cliError("Infoblox returned an address outside range %q: %s", name, ip)
			}
			row := rangeOutputRow(match)
			row["ip"] = ip
			rows = append(rows, row)
		}
		if a.wantsNextIPGateway(columns) {
			a.addNextIPGateways(profile, client, rows)
		}
		return nil
	}); err != nil {
		return err
	}
	fields := rangeNextIPColumns
	if a.isTableOutput() && len(columns) == 0 {
		fields = nextIPGatewayFields(fields, rows)
	}
	return a.emitIPAMRows("Next Available IPs", fields, columns, rows)
}

func (a *App) rangeNameCompletion(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	const directive = cobra.ShellCompDirectiveNoFileComp
	var network string
	if len(args) != 0 {
		var err error
		network, err = normalizeNextIPNetwork(args[0])
		if err != nil {
			return nil, directive
		}
	}
	view, _ := cmd.Flags().GetString("network-view")
	view = strings.TrimSpace(view)
	profile, err := a.completionProfile()
	if err != nil {
		return nil, directive
	}
	entry, err := a.readCachedRanges(profile, view)
	if err != nil {
		return nil, directive
	}
	if a.completionCachePrefetchEnabled() && (!entry.CacheFound || !a.cacheEntryFresh(entry, time.Now())) {
		a.startNetCacheRefreshAsync(profile, netCacheKindRanges, view, "")
	}
	if !entry.CacheFound && view != "" {
		entry, _ = a.readCachedRanges(profile, "")
	}
	locations := make(map[string][]string)
	for _, row := range entry.Rows {
		name := rangeName(row)
		if rangeInScope(row, network, view) && name != "" &&
			!strings.ContainsAny(name, "\r\n\t") && strings.HasPrefix(name, prefix) {
			locations[name] = append(locations[name], rangeLocation(rangeOutputRow(row)))
		}
	}
	suggestions := make([]string, 0, len(locations))
	for name, matches := range locations {
		description := matches[0]
		if len(matches) > 1 {
			description = fmt.Sprintf("%d matching ranges; use subnet or view to narrow", len(matches))
		}
		suggestions = append(suggestions, name+"\t"+strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(description))
	}
	sort.Strings(suggestions)
	return suggestions, directive
}
