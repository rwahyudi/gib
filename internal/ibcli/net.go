package ibcli

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

const (
	cacheRefreshStartedAtEnv  = "IB_CACHE_REFRESH_STARTED_AT"
	cacheRefreshProfileKeyEnv = "IB_CACHE_REFRESH_PROFILE_KEY"
	cacheRefreshLeaseTokenEnv = "IB_CACHE_REFRESH_LEASE_TOKEN" // #nosec G101 -- this is an environment variable name, not a credential
	cacheRefreshPrimaryEnv    = "IB_CACHE_REFRESH_PRIMARY"
	networkViewReturnFields   = "name,comment"
	ipv4AddressReturnFields   = "ip_address,network,network_view,status,types,names,mac_address,lease_state,usage,comment,extattrs"
	defaultNetSortField       = "network"
	dnsZoneCatalogCacheKind   = "dns_zone_catalog"
	netCacheKindViews         = "network_views"
	netCacheKindNetworks      = "networks"
	netCacheKindContainers    = "network_containers"
	netCacheKindAddresses     = "ipv4_addresses"
	ipamTypeNetwork           = "network"
	ipamTypeContainer         = "container"
)

// networkColumnHeaders maps network field names to display headers.
// VLAN-related fields are uppercased so "assigned_vlan" renders as "VLAN"
// rather than the generic titleCaseFields output "Assigned Vlan".
var networkColumnHeaders = map[string]string{
	"network":            "Network",
	"type":               "Type",
	"network_view":       "Network View",
	"assigned_vlan":      "VLAN",
	"assigned_vlan_name": "VLAN Name",
	"comment":            "Comment",
	"extattrs":           "ExtAttrs",
}

var (
	networkViewOutputColumns       = []string{"name", "comment"}
	networkOutputColumns           = []string{"network", "type", "assigned_vlan", "assigned_vlan_name", "comment", "extattrs"}
	networkSelectableOutputColumns = []string{"network", "type", "network_view", "assigned_vlan", "assigned_vlan_name", "comment", "extattrs"}
	networkDetailOutputColumns     = []string{"network", "type", "network_view", "assigned_vlan", "assigned_vlan_name", "comment"}
	networkShowOutputColumns       = append(slices.Clone(networkDetailOutputColumns), "extattrs")
	ipv4AddressOutputColumns       = []string{"ip", "network", "container", "network_view", "status", "types", "names", "mac_address", "lease_state", "comment", "extattrs"}
	netNextIPOutputColumns         = []string{"network", "type", "ip"}
	netCIDRNextIPSelectableColumns = append(slices.Clone(netNextIPOutputColumns), "network_view")
	netSortFields                  = []string{"network", "type", "network_view", "assigned_vlan", "assigned_vlan_name", "comment"}
	ipamTypeColors                 = map[string]lipgloss.Color{
		ipamTypeNetwork:   lipgloss.Color("#22c55e"),
		ipamTypeContainer: lipgloss.Color("#f59e0b"),
	}
	networkSizeColors = []struct {
		maxPrefixBits int
		color         lipgloss.Color
	}{
		{8, lipgloss.Color("#ef4444")},
		{16, lipgloss.Color("#f97316")},
		{23, lipgloss.Color("#f59e0b")},
		{24, lipgloss.Color("#22c55e")},
		{32, lipgloss.Color("#06b6d4")},
	}
)

type NetSort struct {
	Enabled bool
	Field   string
	Desc    bool
}

type netCacheOptions struct {
	ForceRefresh       bool
	ServeExpired       bool
	PropagateReadError bool
	OnStaleServed      func()
}

func (options netCacheOptions) notifyStaleServed() {
	if options.OnStaleServed != nil {
		options.OnStaleServed()
	}
}

func (a *App) runNetViewList(columns []string) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	var views []map[string]any
	if err := a.withSpinner("Loading IPAM network views...", func() error {
		var loadErr error
		views, loadErr = a.cachedNetworkViews(profile, client)
		return loadErr
	}); err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(views))
	for _, view := range views {
		rows = append(rows, map[string]any{
			"name":    cleanString(view["name"]),
			"comment": cleanString(view["comment"]),
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return compareCaseInsensitiveText(cleanString(rows[i]["name"]), cleanString(rows[j]["name"])) < 0
	})
	if len(rows) == 0 && a.isTableOutput() {
		a.PrintWarning("No IPAM network views found.")
	}
	return a.emitIPAMRows(fmt.Sprintf("IPAM Network Views (%d)", len(rows)), networkViewOutputColumns, columns, rows)
}

func (a *App) runNetList(search string, networkView string, option NetSort, columns []string, refresh bool) error {
	return a.runNetObjectList(search, networkView, option, columns, refresh)
}

func (a *App) runNetSearch(search string, networkView string, option NetSort, columns []string, refresh bool) error {
	return a.runNetObjectList(search, networkView, option, columns, refresh)
}

func (a *App) runNetObjectList(search string, networkView string, option NetSort, columns []string, refresh bool) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	staleCacheServed := false
	cacheOptions := netCacheOptions{
		ForceRefresh: refresh,
		ServeExpired: !refresh,
		OnStaleServed: func() {
			staleCacheServed = true
		},
	}
	var objects []map[string]any
	if err := a.withSpinner("Loading IPAM networks and containers...", func() error {
		var loadErr error
		objects, loadErr = a.cachedNetworkObjectsForList(profile, client, networkView, cacheOptions)
		return loadErr
	}); err != nil {
		return err
	}
	objects = filterNetworks(objects, search)
	rows := make([]map[string]any, 0, len(objects))
	for _, object := range objects {
		rows = append(rows, networkOutputRow(object))
	}
	sortNetworkRows(rows)
	applyNetSort(rows, option)
	rows = selectNetworkOutputRows(rows, columns)
	if len(rows) == 0 && a.isTableOutput() {
		a.PrintWarning("No IPAM networks or containers found.")
	}
	if a.isTableOutput() {
		if err := a.emitNetworkRows(fmt.Sprintf("IPAM Networks and Containers (%d)", len(rows)), columns, rows); err != nil {
			return err
		}
		if staleCacheServed {
			a.PrintInfo("INFO: showing cached IPAM data; refresh queued in background")
		}
		return nil
	}
	return a.emitRows(fmt.Sprintf("IPAM Networks and Containers (%d)", len(rows)), columns, rows)
}

func (a *App) cachedNetworkObjectsForList(profile Profile, client *WapiClient, networkView string, options netCacheOptions) ([]map[string]any, error) {
	networkView = strings.TrimSpace(networkView)
	if networkView != "" {
		return a.cachedNetworkObjectsForView(profile, client, networkView, options)
	}

	var rows []map[string]any
	var fallbackErr error
	unscopedRows, err := a.cachedNetworkObjectsForView(profile, client, "", options)
	if err == nil {
		rows = append(rows, unscopedRows...)
	} else {
		fallbackErr = err
	}

	views, err := a.cachedNetworkViewsWithOptions(profile, client, options)
	if err != nil {
		if len(rows) > 0 {
			return dedupeNetworkObjectRows(rows), nil
		}
		if fallbackErr != nil {
			return nil, fallbackErr
		}
		return nil, err
	}
	viewNames := networkViewNames(views)
	if len(viewNames) == 0 {
		if len(rows) > 0 {
			return dedupeNetworkObjectRows(rows), nil
		}
		if fallbackErr != nil {
			return nil, fallbackErr
		}
		return nil, nil
	}

	for _, viewName := range viewNames {
		viewRows, err := a.cachedNetworkObjectsForView(profile, client, viewName, options)
		if err != nil {
			if len(rows) == 0 {
				return nil, err
			}
			continue
		}
		rows = append(rows, viewRows...)
	}
	return dedupeNetworkObjectRows(rows), nil
}

func (a *App) cachedNetworkObjectsForView(profile Profile, client *WapiClient, networkView string, options netCacheOptions) ([]map[string]any, error) {
	networks, err := a.cachedNetworksWithOptions(profile, client, networkView, options)
	if err != nil {
		return nil, err
	}
	containers, err := a.cachedNetworkContainersWithOptions(profile, client, networkView, options)
	if err != nil {
		return nil, err
	}
	return networkObjectRows(networks, containers), nil
}

func (a *App) runNetShow(network string, networkView string, columns []string) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	var matchedNetwork map[string]any
	if err := a.withSpinner("Loading IPAM network details...", func() error {
		var loadErr error
		matchedNetwork, loadErr = a.cachedFindNetworkObject(profile, client, network, networkView)
		return loadErr
	}); err != nil {
		return err
	}
	row := networkDetailRow(matchedNetwork)
	title := ipamObjectTitle(row)
	rawExtAttrs := matchedNetwork["extattrs"]
	if a.isTableOutput() {
		var detailRows [][]string
		if len(columns) == 0 {
			detailRows = networkDetailTableRows(networkDetailOutputColumns, row)
			detailRows = append(detailRows, extAttrsDetailRows(rawExtAttrs)...)
		} else {
			detailRows = networkDetailTableRows(columns, row)
		}
		fmt.Fprintln(a.Stdout, renderTable(title, []string{"Field", "Value"}, detailRows))
		a.printNetTableFooter(1)
		return nil
	}
	if a.Output == jsonOutput {
		row["extattrs"] = rawExtAttrs
		if len(columns) != 0 {
			row = selectNetworkOutputColumns(row, columns)
		}
		encoder := json.NewEncoder(a.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(row)
	}
	return a.emitIPAMRows(title, networkShowOutputColumns, columns, []map[string]any{row})
}

func (a *App) runNetAddress(address string, networkView string, columns []string) error {
	ip, err := normalizeIPv4Address(address)
	if err != nil {
		return err
	}
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	var results []map[string]any
	if err := a.withSpinner("Loading IPAM address details...", func() error {
		var loadErr error
		results, loadErr = a.cachedIPv4Addresses(profile, client, ip, networkView)
		return loadErr
	}); err != nil {
		return err
	}
	if len(results) == 0 {
		return cliError("no IPv4 address found for %s", ip)
	}
	var containers []map[string]any
	if err := a.withSpinner("Loading IPAM network containers...", func() error {
		var loadErr error
		containers, loadErr = a.cachedNetworkContainers(profile, client, networkView)
		return loadErr
	}); err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(results))
	for _, result := range results {
		row := ipv4AddressOutputRow(result)
		row["container"] = containingContainerForIP(ip, cleanString(row["network_view"]), containers)
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if result := compareCaseInsensitiveText(cleanString(rows[i]["network_view"]), cleanString(rows[j]["network_view"])); result != 0 {
			return result < 0
		}
		return compareCaseInsensitiveText(cleanString(rows[i]["network"]), cleanString(rows[j]["network"])) < 0
	})
	return a.emitIPAMRows(fmt.Sprintf("IPAM Addresses (%d)", len(rows)), ipv4AddressOutputColumns, columns, rows)
}

func (a *App) runDNSNextIP(network string, networkView string, num int, exclude []string) error {
	return a.runNextIP(network, networkView, num, exclude, true, false, nil)
}

func (a *App) runNextIP(network string, networkView string, num int, exclude []string, printContext bool, cachedLookup bool, columns []string) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	var rows []map[string]any
	if cachedLookup {
		if err := a.withSpinner("Loading IPAM next available addresses...", func() error {
			matchedNetwork, findErr := a.cachedFindNetworkObject(profile, client, network, networkView)
			if findErr != nil {
				return findErr
			}
			var loadErr error
			rows, loadErr = nextAvailableIPRowsForNetwork(client, matchedNetwork, network, num, exclude)
			return loadErr
		}); err != nil {
			return err
		}
	} else {
		rows, err = nextAvailableIPRows(client, network, networkView, num, exclude)
		if err != nil {
			return err
		}
	}
	if printContext && a.isTableOutput() {
		a.PrintContext()
	}
	fields := nextIPOutputColumns
	if cachedLookup {
		fields = netNextIPOutputColumns
		if len(columns) != 0 {
			fields = columns
			rows = selectNetworkOutputRows(rows, columns)
		}
		if a.isTableOutput() {
			return a.emitNetworkRows("Next Available IPs", fields, rows)
		}
	}
	return a.emitRows("Next Available IPs", fields, rows)
}

func queryNetworkViews(client *WapiClient) ([]map[string]any, error) {
	params := url.Values{"_return_fields": []string{networkViewReturnFields}}
	return pagedQuery(client, networkViewObject, params)
}

func queryNetworkContainers(client *WapiClient, networkView string) ([]map[string]any, error) {
	params := url.Values{}
	params.Set("_return_fields", networkReturnFields)
	if strings.TrimSpace(networkView) != "" {
		params.Set("network_view", strings.TrimSpace(networkView))
	}
	return queryNetworkObjectRows(client, networkContainerObject, params)
}

func (a *App) cachedNetworkViews(profile Profile, client *WapiClient) ([]map[string]any, error) {
	return a.cachedNetworkViewsWithOptions(profile, client, netCacheOptions{})
}

func (a *App) cachedNetworkViewsWithOptions(profile Profile, client *WapiClient, options netCacheOptions) ([]map[string]any, error) {
	return a.cachedNetRows(
		profile,
		netCacheKindViews,
		"",
		"",
		func() (cachedPayload, error) { return a.readCachedNetworkViews(profile) },
		func() ([]map[string]any, error) { return a.refreshNetworkViewCache(profile, client) },
		options,
	)
}

func (a *App) cachedNetworks(profile Profile, client *WapiClient, networkView string) ([]map[string]any, error) {
	return a.cachedNetworksWithOptions(profile, client, networkView, netCacheOptions{})
}

func (a *App) cachedNetworksWithOptions(profile Profile, client *WapiClient, networkView string, options netCacheOptions) ([]map[string]any, error) {
	networkView = strings.TrimSpace(networkView)
	return a.cachedNetRows(
		profile,
		netCacheKindNetworks,
		networkView,
		"",
		func() (cachedPayload, error) { return a.readCachedNetworks(profile, networkView) },
		func() ([]map[string]any, error) { return a.refreshNetworkCache(profile, client, networkView) },
		options,
	)
}

func (a *App) cachedNetworkContainers(profile Profile, client *WapiClient, networkView string) ([]map[string]any, error) {
	return a.cachedNetworkContainersWithOptions(profile, client, networkView, netCacheOptions{})
}

func (a *App) cachedNetworkContainersWithOptions(profile Profile, client *WapiClient, networkView string, options netCacheOptions) ([]map[string]any, error) {
	networkView = strings.TrimSpace(networkView)
	return a.cachedNetRows(
		profile,
		netCacheKindContainers,
		networkView,
		"",
		func() (cachedPayload, error) { return a.readCachedNetworkContainers(profile, networkView) },
		func() ([]map[string]any, error) { return a.refreshNetworkContainerCache(profile, client, networkView) },
		options,
	)
}

func (a *App) cachedIPv4Addresses(profile Profile, client *WapiClient, ip string, networkView string) ([]map[string]any, error) {
	networkView = strings.TrimSpace(networkView)
	return a.cachedNetRows(
		profile,
		netCacheKindAddresses,
		networkView,
		ip,
		func() (cachedPayload, error) { return a.readCachedIPv4Addresses(profile, ip, networkView) },
		func() ([]map[string]any, error) { return a.refreshIPv4AddressCache(profile, client, ip, networkView) },
		netCacheOptions{},
	)
}

func (a *App) cachedNetRows(profile Profile, kind string, networkView string, ip string, read func() (cachedPayload, error), refresh func() ([]map[string]any, error), options netCacheOptions) ([]map[string]any, error) {
	now := time.Now()
	started := now
	entry, err := read()
	if err != nil && options.PropagateReadError {
		return nil, err
	}
	if err == nil && entry.CacheFound {
		if !options.ForceRefresh && a.cacheEntryFresh(entry, now) {
			a.debugEvent("cache ipam source", df("kind", kind), df("network_view", networkView), df("ip", ip), df("source", "fresh cache"), df("rows", len(entry.Rows)), df("duration", time.Since(started)))
			return entry.Rows, nil
		}
		// IPAM has no cheap serial equivalent. List/search may choose latency over
		// freshness and serve expired rows while one lease-protected worker
		// re-downloads the same WAPI data in the background.
		if !options.ForceRefresh && (now.Unix() < entry.StaleExpiresAt || options.ServeExpired) {
			a.startNetCacheRefreshAsync(profile, kind, networkView, ip)
			options.notifyStaleServed()
			a.debugEvent("cache ipam source", df("kind", kind), df("network_view", networkView), df("ip", ip), df("source", "stale cache"), df("rows", len(entry.Rows)), df("duration", time.Since(started)))
			return entry.Rows, nil
		}
	}

	if !options.ForceRefresh {
		if waited, waitErr := a.waitForActiveNetRefresh(profile, kind, networkView, ip, a.maxBackgroundWorkerWait(), 2*time.Millisecond); waitErr == nil && waited {
			now = time.Now()
			entry, err = read()
			if err == nil && entry.CacheFound {
				if a.cacheEntryFresh(entry, now) {
					a.debugEvent("cache ipam source", df("kind", kind), df("network_view", networkView), df("ip", ip), df("source", "fresh cache"), df("waited", true), df("rows", len(entry.Rows)), df("duration", time.Since(started)))
					return entry.Rows, nil
				}
				if now.Unix() < entry.StaleExpiresAt || options.ServeExpired {
					a.startNetCacheRefreshAsync(profile, kind, networkView, ip)
					options.notifyStaleServed()
					a.debugEvent("cache ipam source", df("kind", kind), df("network_view", networkView), df("ip", ip), df("source", "stale cache"), df("waited", true), df("rows", len(entry.Rows)), df("duration", time.Since(started)))
					return entry.Rows, nil
				}
			}
		}
	}
	rows, err := refresh()
	if err != nil {
		a.debugEvent("cache ipam source error", df("kind", kind), df("network_view", networkView), df("ip", ip), df("source", "wapi"), df("duration", time.Since(started)), df("error", err.Error()))
		return nil, err
	}
	a.debugEvent("cache ipam source", df("kind", kind), df("network_view", networkView), df("ip", ip), df("source", "wapi"), df("rows", len(rows)), df("duration", time.Since(started)))
	return rows, nil
}

func (a *App) refreshNetworkViewCache(profile Profile, client *WapiClient) ([]map[string]any, error) {
	rows, err := queryNetworkViews(client)
	if err != nil {
		return nil, err
	}
	_ = a.writeCachedNetworkViews(profile, rows, time.Now())
	return rows, nil
}

func (a *App) refreshNetworkCache(profile Profile, client *WapiClient, networkView string) ([]map[string]any, error) {
	rows, err := queryNetworks(client, networkView)
	if err != nil {
		return nil, err
	}
	_ = a.writeCachedNetworks(profile, networkView, rows, time.Now())
	return rows, nil
}

func (a *App) refreshNetworkContainerCache(profile Profile, client *WapiClient, networkView string) ([]map[string]any, error) {
	rows, err := queryNetworkContainers(client, networkView)
	if err != nil {
		return nil, err
	}
	_ = a.writeCachedNetworkContainers(profile, networkView, rows, time.Now())
	return rows, nil
}

func (a *App) refreshIPv4AddressCache(profile Profile, client *WapiClient, ip string, networkView string) ([]map[string]any, error) {
	params := url.Values{"_return_fields": []string{ipv4AddressReturnFields}, "ip_address": []string{ip}}
	if strings.TrimSpace(networkView) != "" {
		params.Set("network_view", strings.TrimSpace(networkView))
	}
	rows, err := pagedQuery(client, ipv4AddressObject, params)
	if err != nil {
		return nil, err
	}
	_ = a.writeCachedIPv4Addresses(profile, ip, networkView, rows, time.Now())
	return rows, nil
}

func (a *App) cachedFindNetwork(profile Profile, client *WapiClient, network string, networkView string) (map[string]any, error) {
	cidr, err := normalizeNextIPNetwork(network)
	if err != nil {
		return nil, err
	}
	networks, err := a.cachedNetworks(profile, client, networkView)
	if err != nil {
		return nil, err
	}
	return findNetworkInRows(networks, cidr)
}

func (a *App) cachedFindNetworkObject(profile Profile, client *WapiClient, network string, networkView string) (map[string]any, error) {
	cidr, err := normalizeNextIPNetwork(network)
	if err != nil {
		return nil, err
	}
	networks, err := a.cachedNetworks(profile, client, networkView)
	if err != nil {
		return nil, err
	}
	containers, err := a.cachedNetworkContainers(profile, client, networkView)
	if err != nil {
		return nil, err
	}
	return findNetworkObjectInRows(networkObjectRows(networks, containers), cidr)
}

func findNetworkInRows(networks []map[string]any, cidr string) (map[string]any, error) {
	var matches []map[string]any
	for _, network := range networks {
		if cleanString(network["network"]) == cidr {
			matches = append(matches, network)
		}
	}
	if len(matches) == 0 {
		return nil, cliError("no network found for %s", cidr)
	}
	if len(matches) > 1 {
		return nil, cliError("multiple networks found for %s; use --network-view to choose one", cidr)
	}
	return matches[0], nil
}

func findNetworkObjectInRows(objects []map[string]any, cidr string) (map[string]any, error) {
	var matches []map[string]any
	for _, object := range objects {
		if cleanString(object["network"]) == cidr {
			matches = append(matches, object)
		}
	}
	if len(matches) == 0 {
		return nil, cliError("no network or container found for %s", cidr)
	}
	containers := make([]map[string]any, 0, len(matches))
	for _, match := range matches {
		if cleanString(match["type"]) == ipamTypeContainer {
			containers = append(containers, match)
		}
	}
	if len(containers) > 0 {
		matches = containers
	}
	if len(matches) > 1 {
		return nil, cliError("multiple networks or containers found for %s; use --network-view to choose one", cidr)
	}
	return matches[0], nil
}

func (a *App) startNetCacheRefreshAsync(profile Profile, kind string, networkView string, ip string) {
	_ = a.startNetCacheRefresh(profile, kind, networkView, ip)
}

func (a *App) startNetCacheRefresh(profile Profile, kind string, networkView string, ip string) error {
	return a.startNetCacheRefreshWithOptions(profile, kind, networkView, ip, false)
}

func (a *App) startNetCacheRefreshPrimary(profile Profile, kind string, networkView string, ip string) error {
	return a.startNetCacheRefreshWithOptions(profile, kind, networkView, ip, true)
}

func (a *App) startNetCacheRefreshWithOptions(profile Profile, kind string, networkView string, ip string, forcePrimary bool) error {
	done := a.debugPhase("cache ipam refresh dispatch", df("profile", cacheProfileName(profile)), df("kind", kind), df("network_view", networkView), df("ip", ip))
	refreshStartedAt := time.Now()
	acquired, leaseToken, err := a.tryAcquireNetRefreshLeaseWithToken(profile, kind, networkView, ip, refreshStartedAt, recordRefreshLeaseTTL)
	if err != nil || !acquired {
		done(err)
		if err == nil {
			a.debugEvent("cache ipam refresh skipped", df("reason", "lease active"), df("kind", kind), df("network_view", networkView), df("ip", ip))
		}
		return err
	}
	release := func() {
		_ = a.releaseNetRefreshLeaseIfOwner(cacheProfileName(profile), kind, networkView, ip, leaseToken)
	}
	if a.backgroundNetRefresher != nil {
		if err := a.backgroundNetRefresher(profile, kind, networkView, ip); err != nil {
			release()
			done(err)
			return err
		}
		done(nil)
		return nil
	}
	executable, ok, err := backgroundRefreshExecutable()
	if err != nil {
		release()
		done(err)
		return err
	}
	if !ok {
		release()
		done(nil)
		return nil
	}
	args := []string{
		"config", "cache", "refresh-net",
		"--profile", firstNonEmpty(strings.TrimSpace(profile.Name), defaultProfileName),
		"--kind", kind,
	}
	if strings.TrimSpace(networkView) != "" {
		args = append(args, "--network-view", strings.TrimSpace(networkView))
	}
	if strings.TrimSpace(ip) != "" {
		args = append(args, "--ip", strings.TrimSpace(ip))
	}
	cmd := exec.Command(executable, args...) // #nosec G204 -- executable is this ib binary and args are fixed internal cache-refresh flags
	env := []string{
		cacheRefreshStartedAtEnv + "=" + fmt.Sprint(refreshStartedAt.UnixNano()),
		cacheRefreshProfileKeyEnv + "=" + cacheProfileName(profile),
		cacheRefreshLeaseTokenEnv + "=" + fmt.Sprint(leaseToken),
	}
	if forcePrimary {
		env = append(env, cacheRefreshPrimaryEnv+"=1")
	}
	cmd.Env = append(os.Environ(), env...)
	if err := cmd.Start(); err != nil {
		release()
		done(err)
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	done(nil)
	return nil
}

func (a *App) runNetCacheRefresh(profileName string, kind string, networkView string, ip string) error {
	releaseProfile := Profile{Name: strings.TrimSpace(profileName)}
	if releaseProfile.Name == "" {
		releaseProfile.Name = defaultProfileName
	}
	leaseProfileKey := strings.TrimSpace(os.Getenv(cacheRefreshProfileKeyEnv))
	leaseToken, _ := strconv.ParseInt(strings.TrimSpace(os.Getenv(cacheRefreshLeaseTokenEnv)), 10, 64)
	defer func() {
		if leaseProfileKey != "" {
			_ = a.releaseNetRefreshLeaseIfOwner(leaseProfileKey, kind, networkView, ip, leaseToken)
			return
		}
		if leaseToken != 0 {
			_ = a.releaseNetRefreshLeaseIfOwner(cacheProfileName(releaseProfile), kind, networkView, ip, leaseToken)
			return
		}
		_ = a.releaseNetRefreshLease(releaseProfile, kind, networkView, ip)
	}()
	profile, err := a.loadConfigProfile(profileName, true)
	if err != nil {
		return err
	}
	releaseProfile = profile
	client := a.newClient(profile)
	if startedAt, parseErr := strconv.ParseInt(strings.TrimSpace(os.Getenv(cacheRefreshStartedAtEnv)), 10, 64); parseErr == nil {
		client.cacheRefreshStartedAt = startedAt
	}
	if kind == dhcpReservationCacheKind && strings.TrimSpace(os.Getenv(cacheRefreshPrimaryEnv)) == "1" {
		// A mutation queues this refresh only after the primary write succeeds;
		// reading the primary avoids publishing lagging read-server state.
		client.ForcePrimaryReads = true
	}
	switch kind {
	case dnsZoneCatalogCacheKind:
		err = a.refreshDNSZoneCatalogCache(profile, client)
	case netCacheKindViews:
		_, err = a.refreshNetworkViewCache(profile, client)
	case netCacheKindNetworks:
		_, err = a.refreshNetworkCache(profile, client, networkView)
	case netCacheKindContainers:
		_, err = a.refreshNetworkContainerCache(profile, client, networkView)
	case netCacheKindRanges:
		_, err = a.refreshRangeCache(profile, client, networkView)
	case netCacheKindAddresses:
		if strings.TrimSpace(ip) == "" {
			err = cliError("--ip is required for %s refresh", netCacheKindAddresses)
			break
		}
		_, err = a.refreshIPv4AddressCache(profile, client, ip, networkView)
	case vlanCacheKind:
		_, err = a.refreshVLANCache(profile, client, networkView)
	case dhcpReservationCacheKind:
		_, err = a.refreshDHCPReservationCache(profile, client, networkView)
	default:
		err = cliError("unsupported net cache refresh kind %q", kind)
	}
	return err
}

func (a *App) refreshDNSZoneCatalogCache(profile Profile, client *WapiClient) error {
	views, err := queryViewNames(client)
	if err != nil {
		return err
	}
	var refreshedViews []string
	var firstRefreshErr error
	for _, view := range views {
		viewProfile := profile
		viewProfile.DNSView = view
		entry, readErr := a.readCachedZones(viewProfile)
		if readErr != nil {
			if firstRefreshErr == nil {
				firstRefreshErr = readErr
			}
			continue
		}
		if !entry.CacheFound || !a.cacheEntryFresh(entry, time.Now()) {
			viewClient := *client
			viewClient.View = view
			zones, queryErr := queryZones(&viewClient, "")
			if queryErr != nil {
				if firstRefreshErr == nil {
					firstRefreshErr = queryErr
				}
				continue
			}
			if writeErr := a.writeCachedZones(viewProfile, zones, time.Now()); writeErr != nil {
				if firstRefreshErr == nil {
					firstRefreshErr = writeErr
				}
				continue
			}
		}
		refreshedViews = append(refreshedViews, view)
	}
	if len(refreshedViews) == 0 && firstRefreshErr != nil {
		return firstRefreshErr
	}
	return a.writeBadgerCacheEntry(
		cacheEntryKey(dnsZoneCatalogCacheKind, cacheProfileName(profile)),
		badgerCacheEntry{
			Kind:     dnsZoneCatalogCacheKind,
			Profile:  cacheProfileName(profile),
			CachedAt: time.Now().Unix(),
			Rows:     dnsViewCatalogRows(refreshedViews),
		},
	)
}

func dnsViewCatalogRows(views []string) []map[string]any {
	rows := make([]map[string]any, 0, len(views))
	for _, view := range views {
		rows = append(rows, map[string]any{"name": view})
	}
	return rows
}

func filterNetworks(networks []map[string]any, search string) []map[string]any {
	search = strings.TrimSpace(search)
	if search == "" {
		rows := make([]map[string]any, 0, len(networks))
		seen := map[string]bool{}
		for _, network := range networks {
			appendNetworkSearchRow(&rows, seen, network)
		}
		return rows
	}
	filtered := make([]map[string]any, 0, len(networks))
	seen := map[string]bool{}
	for _, network := range networks {
		cidr := cleanString(network["network"])
		values := []string{
			cleanString(network["type"]),
			cidr,
			cleanString(network["network_view"]),
			cleanString(network["assigned_vlan"]),
			cleanString(network["assigned_vlan_name"]),
			cleanString(network["comment"]),
			flattenExtAttrs(network["extattrs"]),
		}
		cidrMatches := networkCIDRPrefixHierarchyExpansionEnabled(search) && networkCIDRContainsSearchPrefix(cidr, search)
		if searchValuesMatch(values, search, false, false) || cidrMatches {
			appendNetworkSearchRow(&filtered, seen, network)
			if shouldExpandNetworkHierarchyForSearch(network, search) {
				appendRelatedNetworkSearchRows(&filtered, seen, network, networks)
			}
		}
	}
	return filtered
}

func appendNetworkSearchRow(rows *[]map[string]any, seen map[string]bool, row map[string]any) {
	key := networkObjectKey(row)
	if seen[key] {
		return
	}
	seen[key] = true
	*rows = append(*rows, row)
}

func networkObjectKey(row map[string]any) string {
	return strings.Join([]string{
		cleanString(row["type"]),
		cleanString(row["network_view"]),
		cleanString(row["network"]),
	}, "\x00")
}

func shouldExpandNetworkHierarchyForSearch(network map[string]any, search string) bool {
	return textMatches(cleanString(network["network"]), search, false, false)
}

func appendRelatedNetworkSearchRows(rows *[]map[string]any, seen map[string]bool, network map[string]any, objects []map[string]any) {
	targetPrefix, ok := parseIPv4Prefix(cleanString(network["network"]))
	if !ok {
		return
	}
	networkView := cleanString(network["network_view"])
	for _, object := range objects {
		if cleanString(object["network_view"]) != networkView {
			continue
		}
		objectPrefix, ok := parseIPv4Prefix(cleanString(object["network"]))
		if !ok || objectPrefix == targetPrefix {
			continue
		}
		if networkPrefixesRelated(targetPrefix, objectPrefix) {
			appendNetworkSearchRow(rows, seen, object)
		}
	}
}

func networkPrefixesRelated(target netip.Prefix, candidate netip.Prefix) bool {
	switch {
	case candidate.Bits() < target.Bits():
		return candidate.Contains(target.Addr())
	case candidate.Bits() > target.Bits():
		return target.Contains(candidate.Addr())
	default:
		return false
	}
}

func networkViewNames(views []map[string]any) []string {
	seen := map[string]bool{}
	names := make([]string, 0, len(views))
	for _, view := range views {
		name := cleanString(view["name"])
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.SliceStable(names, func(i, j int) bool {
		return compareCaseInsensitiveText(names[i], names[j]) < 0
	})
	return names
}

func dedupeNetworkObjectRows(rows []map[string]any) []map[string]any {
	seen := map[string]bool{}
	deduped := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		appendNetworkSearchRow(&deduped, seen, row)
	}
	return deduped
}

func networkObjectRows(networks []map[string]any, containers []map[string]any) []map[string]any {
	rows := make([]map[string]any, 0, len(networks)+len(containers))
	for _, container := range containers {
		rows = append(rows, networkObjectRow(container, ipamTypeContainer))
	}
	for _, network := range networks {
		rows = append(rows, networkObjectRow(network, ipamTypeNetwork))
	}
	return rows
}

func networkObjectRow(item map[string]any, itemType string) map[string]any {
	assignedVLAN, assignedVLANName, _ := flattenVLANFields(item["vlans"])
	return map[string]any{
		"_ref":               cleanString(item["_ref"]),
		"type":               firstNonEmpty(cleanString(item["type"]), itemType),
		"network":            cleanString(item["network"]),
		"network_view":       cleanString(item["network_view"]),
		"assigned_vlan":      assignedVLAN,
		"assigned_vlan_name": assignedVLANName,
		"comment":            cleanString(item["comment"]),
		"extattrs":           item["extattrs"],
	}
}

func networkOutputRow(network map[string]any) map[string]any {
	return map[string]any{
		"type":               cleanString(network["type"]),
		"network":            cleanString(network["network"]),
		"network_view":       cleanString(network["network_view"]),
		"assigned_vlan":      cleanString(network["assigned_vlan"]),
		"assigned_vlan_name": cleanString(network["assigned_vlan_name"]),
		"comment":            cleanString(network["comment"]),
		"extattrs":           flattenExtAttrs(network["extattrs"]),
	}
}

func networkDetailRow(network map[string]any) map[string]any {
	return map[string]any{
		"type":               cleanString(network["type"]),
		"network":            cleanString(network["network"]),
		"network_view":       cleanString(network["network_view"]),
		"assigned_vlan":      cleanString(network["assigned_vlan"]),
		"assigned_vlan_name": cleanString(network["assigned_vlan_name"]),
		"comment":            cleanString(network["comment"]),
		"extattrs":           flattenExtAttrs(network["extattrs"]),
	}
}

func networkHeaders(fields []string) []string {
	headers := make([]string, 0, len(fields))
	for _, field := range fields {
		if header, ok := networkColumnHeaders[field]; ok {
			headers = append(headers, header)
			continue
		}
		headers = append(headers, titleCaseFields([]string{field})[0])
	}
	return headers
}

func (a *App) emitNetworkRows(title string, columns []string, rows []map[string]any) error {
	displayRows := make([][]string, 0, len(rows))
	for _, row := range rows {
		display := make([]string, 0, len(columns))
		for _, field := range columns {
			display = append(display, networkTableValue(field, row))
		}
		displayRows = append(displayRows, display)
	}
	fmt.Fprintln(a.Stdout, renderTable(title, networkHeaders(columns), displayRows))
	a.printNetTableFooter(len(rows))
	return nil
}

func (a *App) emitNetRows(title string, fields []string, rows []map[string]any) error {
	if !a.isTableOutput() {
		return a.emitRows(title, fields, rows)
	}
	displayRows := make([][]string, 0, len(rows))
	for _, row := range rows {
		display := make([]string, 0, len(fields))
		for _, field := range fields {
			display = append(display, stringify(row[field]))
		}
		displayRows = append(displayRows, display)
	}
	fmt.Fprintln(a.Stdout, renderTable(title, networkHeaders(fields), displayRows))
	a.printNetTableFooter(len(rows))
	return nil
}

func (a *App) emitIPAMRows(title string, defaults, columns []string, rows []map[string]any) error {
	if len(columns) == 0 {
		return a.emitNetRows(title, defaults, rows)
	}
	return a.emitNetRows(title, columns, selectNetworkOutputRows(rows, columns))
}

func (a *App) printNetTableFooter(count int) {
	fmt.Fprintln(a.Stdout, a.netContextLine(count))
}

func (a *App) netContextLine(count int) string {
	profile, scope := a.defaultConfigProfileAndScope()
	profileName := profile.Name
	if profileName == "" {
		profileName = defaultProfileName
	}
	return contextTitleStyle.Render("Current Context:") + " " + strings.Join([]string{
		renderContextPair("Profile", profileContextName(profileName, scope), contextProfileValueStyle),
		renderContextPair("Rows", fmt.Sprint(count), contextViewValueStyle),
	}, " | ")
}

func networkTableValue(field string, row map[string]any) string {
	switch field {
	case "network":
		return styledNetworkCIDR(stringify(row[field]))
	case "type":
		return styledIPAMType(stringify(row[field]))
	case "extattrs":
		return styledExtAttrs(stringify(row[field]))
	default:
		return stringify(row[field])
	}
}

func networkDetailTableRows(fields []string, row map[string]any) [][]string {
	labels := networkHeaders(fields)
	rows := make([][]string, 0, len(fields))
	for i, field := range fields {
		rows = append(rows, []string{labels[i], networkTableValue(field, row)})
	}
	return rows
}

func ipamTypeColor(itemType string) lipgloss.Color {
	if color, ok := ipamTypeColors[strings.ToLower(strings.TrimSpace(itemType))]; ok {
		return color
	}
	return defaultRecordTypeColor
}

func styledIPAMType(itemType string) string {
	label := strings.ToUpper(strings.TrimSpace(itemType))
	if label == "" {
		return ""
	}
	return lipgloss.NewStyle().Bold(true).Foreground(ipamTypeColor(itemType)).Render(label)
}

func networkSizeColor(cidr string) (lipgloss.Color, bool) {
	prefix, ok := parseIPv4Prefix(cidr)
	if !ok {
		return "", false
	}
	bits := prefix.Bits()
	for _, bucket := range networkSizeColors {
		if bits <= bucket.maxPrefixBits {
			return bucket.color, true
		}
	}
	return defaultRecordTypeColor, true
}

func styledNetworkCIDR(cidr string) string {
	label := strings.TrimSpace(cidr)
	if label == "" {
		return ""
	}
	color, ok := networkSizeColor(label)
	if !ok {
		return label
	}
	return lipgloss.NewStyle().Foreground(color).Render(label)
}

// styledExtAttrs color-codes the EA keys (Name=) in a flattened extattrs string
// like "Site=NYC, Owner=John" so keys are visually distinct from values.
func styledExtAttrs(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	keyStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#a78bfa"))
	parts := strings.Split(text, ", ")
	for i, part := range parts {
		if eq := strings.Index(part, "="); eq >= 0 {
			key := part[:eq]
			value := part[eq+1:]
			parts[i] = keyStyle.Render(key) + "=" + value
		}
	}
	return strings.Join(parts, ", ")
}

func ipamObjectTitle(row map[string]any) string {
	name := cleanString(row["network"])
	if cleanString(row["type"]) == ipamTypeContainer {
		return "IPAM Container: " + name
	}
	return "IPAM Network: " + name
}

func ipv4AddressOutputRow(item map[string]any) map[string]any {
	return map[string]any{
		"ip":           cleanString(firstNonEmpty(cleanString(item["ip_address"]), cleanString(item["ipv4addr"]))),
		"network":      cleanString(item["network"]),
		"container":    cleanString(item["container"]),
		"network_view": cleanString(item["network_view"]),
		"status":       cleanString(item["status"]),
		"types":        strings.Join(stringValues(item["types"]), ", "),
		"names":        strings.Join(stringValues(item["names"]), ", "),
		"mac_address":  cleanString(item["mac_address"]),
		"lease_state":  cleanString(item["lease_state"]),
		"comment":      cleanString(item["comment"]),
		"extattrs":     flattenExtAttrs(item["extattrs"]),
	}
}

func containingContainerForIP(ip string, networkView string, containers []map[string]any) string {
	address, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil || !address.Is4() {
		return ""
	}
	networkView = strings.TrimSpace(networkView)
	var best netip.Prefix
	var bestCIDR string
	for _, container := range containers {
		if networkView != "" && cleanString(container["network_view"]) != networkView {
			continue
		}
		cidr := cleanString(container["network"])
		prefix, ok := parseIPv4Prefix(cidr)
		if !ok || !prefix.Contains(address) {
			continue
		}
		if bestCIDR == "" || prefix.Bits() > best.Bits() {
			best = prefix
			bestCIDR = cidr
		}
	}
	return bestCIDR
}

func normalizeIPv4Address(raw string) (string, error) {
	address, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !address.Is4() {
		return "", cliError("address must be an IPv4 address")
	}
	return address.String(), nil
}

func parseNetSort(raw string, enabled bool) (NetSort, error) {
	if !enabled {
		return NetSort{}, nil
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = defaultNetSortField
	}
	desc := strings.HasPrefix(raw, "-")
	if desc {
		raw = strings.TrimPrefix(raw, "-")
	}
	field := strings.ToLower(strings.TrimSpace(raw))
	if !isNetSortField(field) {
		return NetSort{}, cliError("unsupported network sort field %q. Supported: %s", field, strings.Join(netSortFields, ", "))
	}
	return NetSort{Enabled: true, Field: field, Desc: desc}, nil
}

func isNetSortField(field string) bool {
	field = strings.ToLower(strings.TrimSpace(field))
	for _, candidate := range netSortFields {
		if field == candidate {
			return true
		}
	}
	return false
}

func sortNetworkRows(rows []map[string]any) {
	sort.SliceStable(rows, func(i, j int) bool {
		result := compareNetworkRows(rows[i], rows[j], defaultNetSortField, false)
		if result == 0 {
			return false
		}
		return result < 0
	})
}

func applyNetSort(rows []map[string]any, option NetSort) {
	if !option.Enabled || len(rows) < 2 {
		return
	}
	sort.SliceStable(rows, func(i, j int) bool {
		result := compareNetworkRows(rows[i], rows[j], option.Field, option.Desc)
		if result == 0 {
			return false
		}
		return result < 0
	})
}

func compareNetworkRows(left map[string]any, right map[string]any, field string, desc bool) int {
	var result int
	switch field {
	case "network":
		result = compareNetworkCIDR(cleanString(left["network"]), cleanString(right["network"]))
		if result == 0 {
			result = compareCaseInsensitiveText(cleanString(left["network_view"]), cleanString(right["network_view"]))
		}
	case "type":
		result = compareCaseInsensitiveText(cleanString(left["type"]), cleanString(right["type"]))
	case "network_view":
		result = compareCaseInsensitiveText(cleanString(left["network_view"]), cleanString(right["network_view"]))
	case "assigned_vlan":
		result = compareCaseInsensitiveText(cleanString(left["assigned_vlan"]), cleanString(right["assigned_vlan"]))
	case "assigned_vlan_name":
		result = compareCaseInsensitiveText(cleanString(left["assigned_vlan_name"]), cleanString(right["assigned_vlan_name"]))
	case "comment":
		result = compareCaseInsensitiveText(cleanString(left["comment"]), cleanString(right["comment"]))
	default:
		result = compareCaseInsensitiveText(cleanString(left[field]), cleanString(right[field]))
	}
	return applySortDirection(result, desc)
}

func compareNetworkCIDR(left string, right string) int {
	leftPrefix, leftOK := parseIPv4Prefix(left)
	rightPrefix, rightOK := parseIPv4Prefix(right)
	switch {
	case leftOK && rightOK:
		if result := leftPrefix.Addr().Compare(rightPrefix.Addr()); result != 0 {
			return result
		}
		switch {
		case leftPrefix.Bits() < rightPrefix.Bits():
			return -1
		case leftPrefix.Bits() > rightPrefix.Bits():
			return 1
		default:
			return 0
		}
	case leftOK:
		return -1
	case rightOK:
		return 1
	default:
		return compareCaseInsensitiveText(left, right)
	}
}

func parseIPv4Prefix(raw string) (netip.Prefix, bool) {
	prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
	if err != nil || !prefix.Addr().Is4() {
		return netip.Prefix{}, false
	}
	return prefix.Masked(), true
}

func defaultNetworkColumns() []string {
	return append([]string(nil), networkOutputColumns...)
}

func parseNetworkColumns(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return defaultNetworkColumns(), nil
	}
	return parseIPAMColumns(raw, networkSelectableOutputColumns)
}

func parseIPAMColumns(raw string, allowed []string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	seen := map[string]bool{}
	var columns []string
	for _, part := range strings.Split(raw, ",") {
		column := strings.ToLower(strings.TrimSpace(part))
		if column == "" {
			return nil, cliError("network column cannot be empty. Supported: %s", strings.Join(allowed, ", "))
		}
		if !slices.Contains(allowed, column) {
			return nil, cliError("unsupported network column %q. Supported: %s", column, strings.Join(allowed, ", "))
		}
		if seen[column] {
			return nil, cliError("duplicate network column %q", column)
		}
		seen[column] = true
		columns = append(columns, column)
	}
	return columns, nil
}

func selectNetworkOutputRows(rows []map[string]any, columns []string) []map[string]any {
	selected := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		selected = append(selected, selectNetworkOutputColumns(row, columns))
	}
	return selected
}

func selectNetworkOutputColumns(row map[string]any, columns []string) map[string]any {
	selected := make(map[string]any, len(columns))
	for _, column := range columns {
		selected[column] = row[column]
	}
	return selected
}

func stringValues(value any) []string {
	switch typed := value.(type) {
	case nil:
		return nil
	case []string:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			item = strings.TrimSpace(item)
			if item != "" {
				values = append(values, item)
			}
		}
		return values
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			text := cleanString(item)
			if text != "" {
				values = append(values, text)
			}
		}
		return values
	default:
		text := cleanString(value)
		if text == "" {
			return nil
		}
		return []string{text}
	}
}

func flattenExtAttrs(raw any) string {
	extAttrs, ok := raw.(map[string]any)
	if !ok || len(extAttrs) == 0 {
		return ""
	}
	keys := sortedKeys(extAttrs)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		value := extractExtAttrValue(extAttrs[key])
		if value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	return strings.Join(parts, ", ")
}

func extractExtAttrValue(raw any) string {
	if raw == nil {
		return ""
	}
	if m, ok := raw.(map[string]any); ok {
		v := m["value"]
		if s, ok := v.(string); ok {
			return s
		}
		if slice, ok := v.([]any); ok {
			return strings.Join(stringValues(slice), ", ")
		}
		return cleanString(v)
	}
	return cleanString(raw)
}

func extAttrsDetailRows(rawExtAttrs any) [][]string {
	extAttrs, ok := rawExtAttrs.(map[string]any)
	if !ok || len(extAttrs) == 0 {
		return nil
	}
	keys := sortedKeys(extAttrs)
	rows := make([][]string, 0, len(keys))
	for _, key := range keys {
		value := extractExtAttrValue(extAttrs[key])
		if value != "" {
			rows = append(rows, []string{key, value})
		}
	}
	return rows
}
