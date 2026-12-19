package ibcli

import (
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// dnsViewDiffCompletion completes only from per-view zone caches. It deliberately
// never creates a WAPI client: completion must not perform foreground network
// requests.
func (a *App) dnsViewDiffCompletion(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	noFileComp := cobra.ShellCompDirectiveNoFileComp
	if strings.HasPrefix(strings.TrimSpace(toComplete), "-") {
		return nil, noFileComp
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			return nil, noFileComp
		}
	}
	if len(args) > 2 {
		return nil, noFileComp
	}

	profile, err := a.completionProfile()
	if err != nil {
		return nil, noFileComp
	}
	views, err := a.readCachedZoneViews(profile)
	if err != nil {
		return nil, noFileComp
	}
	if catalog, found, err := a.readProfileCacheEntry(profile, dnsZoneCatalogCacheKind); err == nil && found {
		views = filterCachedViewsToCatalog(views, catalog.Rows)
	}
	if a.completionCachePrefetchEnabled() {
		a.prefetchCachedZoneViews(profile)
	}

	commonCounts := commonZoneViewCounts(views)
	var candidates []string
	switch len(args) {
	case 0:
		for _, view := range sortedCachedViewNames(views) {
			entry := views[view]
			for _, zone := range zoneNamesFromRows(entry.Rows) {
				if commonCounts[normalizeDiffZone(zone)] >= 2 {
					candidates = append(candidates, normalizeDiffZone(zone))
				}
			}
		}
	case 1:
		zone := args[0]
		if commonCounts[normalizeDiffZone(zone)] >= 2 {
			for _, view := range sortedCachedViewNames(views) {
				entry := views[view]
				if cachedZoneName(entry, zone) != "" {
					candidates = append(candidates, view)
				}
			}
		}
	case 2:
		zone := args[0]
		firstView := cachedViewName(views, args[1])
		if firstView != "" && cachedZoneName(views[firstView], zone) != "" && commonCounts[normalizeDiffZone(zone)] >= 2 {
			for _, view := range sortedCachedViewNames(views) {
				entry := views[view]
				if strings.EqualFold(view, firstView) {
					continue
				}
				if cachedZoneName(entry, zone) != "" {
					candidates = append(candidates, view)
				}
			}
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return strings.ToLower(candidates[i]) < strings.ToLower(candidates[j])
	})
	return matchingCompletionNames(uniqueDiffCandidates(candidates, len(args) == 0 || len(args) == 1), toComplete), noFileComp
}

func sortedCachedViewNames(views map[string]cachedPayload) []string {
	names := make([]string, 0, len(views))
	for name := range views {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		return strings.ToLower(names[i]) < strings.ToLower(names[j])
	})
	return names
}

func filterCachedViewsToCatalog(views map[string]cachedPayload, catalogRows []map[string]any) map[string]cachedPayload {
	known := make(map[string]bool, len(catalogRows))
	for _, row := range catalogRows {
		if name := strings.TrimSpace(cleanString(row["name"])); name != "" {
			known[strings.ToLower(name)] = true
		}
	}
	filtered := make(map[string]cachedPayload)
	for view, entry := range views {
		if known[strings.ToLower(view)] {
			filtered[view] = entry
		}
	}
	return filtered
}

func uniqueDiffCandidates(candidates []string, zones bool) []string {
	seen := make(map[string]bool, len(candidates))
	unique := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		key := strings.ToLower(strings.TrimSpace(candidate))
		if zones {
			key = normalizeDiffZone(candidate)
		}
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, candidate)
	}
	return unique
}

func commonZoneViewCounts(views map[string]cachedPayload) map[string]int {
	counts := make(map[string]int)
	for _, entry := range views {
		seen := make(map[string]bool)
		for _, name := range zoneNamesFromRows(entry.Rows) {
			key := normalizeDiffZone(name)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			counts[key]++
		}
	}
	return counts
}

func cachedViewName(views map[string]cachedPayload, requested string) string {
	for view := range views {
		if strings.EqualFold(view, strings.TrimSpace(requested)) {
			return view
		}
	}
	return ""
}

func cachedZoneName(entry cachedPayload, requested string) string {
	requested = normalizeDiffZone(requested)
	if requested == "" {
		return ""
	}
	for _, zone := range zoneNamesFromRows(entry.Rows) {
		if normalizeDiffZone(zone) == requested {
			return zone
		}
	}
	return ""
}

func normalizeDiffZone(zone string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(zone), "."))
}

func (a *App) prefetchCachedZoneViews(profile Profile) {
	catalog, found, err := a.readProfileCacheEntry(profile, dnsZoneCatalogCacheKind)
	if err != nil || !found || !a.cacheEntryFresh(cachedPayloadFromBadger(catalog), time.Now()) {
		a.startNetCacheRefreshAsync(profile, dnsZoneCatalogCacheKind, "", "")
	}
}
