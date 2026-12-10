package ibcli

import (
	"context"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	gatewayReturnFields = "options,network,network_view"
	nextIPGatewayBudget = 3 * time.Second
)

func (a *App) wantsNextIPGateway(columns []string) bool {
	return slices.Contains(columns, "gateway") || (len(columns) == 0 && a.isTableOutput())
}

func nextIPGatewayFields(fields []string, rows []map[string]any) []string {
	for _, row := range rows {
		if cleanString(row["gateway"]) != "" {
			return append(slices.Clone(fields), "gateway")
		}
	}
	return fields
}

// addNextIPGateways enriches results without making optional DHCP metadata a
// prerequisite for finding available addresses. Read each subnet at most once.
func (a *App) addNextIPGateways(profile Profile, client *WapiClient, rows []map[string]any) {
	ctx, cancel := context.WithTimeout(client.requestContext(), nextIPGatewayBudget)
	defer cancel()
	lookupClient := *client
	lookupClient.context = ctx

	type scope struct{ network, view string }
	gateways := make(map[scope]string)
	childNetworks := make(map[string][]map[string]any)
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		key := scope{cleanString(row["network"]), cleanString(row["network_view"])}
		if cleanString(row["type"]) == ipamTypeContainer {
			networks, loaded := childNetworks[key.view]
			if !loaded && key.view != "" {
				networks, _ = a.cachedNetworks(profile, &lookupClient, key.view)
				childNetworks[key.view] = networks
			}
			key.network = nextIPChildNetwork(row, networks)
		}
		if key.network == "" || key.view == "" {
			continue
		}
		gateway, loaded := gateways[key]
		if !loaded {
			gateway = a.networkGateway(&lookupClient, key.network, key.view)
			gateways[key] = gateway
		}
		if gateway != "" {
			row["gateway"] = gateway
		}
	}
}

func nextIPChildNetwork(row map[string]any, networks []map[string]any) string {
	parent, err := netip.ParsePrefix(cleanString(row["network"]))
	if err != nil {
		return ""
	}
	ip, err := netip.ParseAddr(cleanString(row["ip"]))
	if err != nil || !parent.Contains(ip) {
		return ""
	}
	view := cleanString(row["network_view"])
	var best netip.Prefix
	for _, network := range networks {
		if cleanString(network["network_view"]) != view {
			continue
		}
		prefix, err := netip.ParsePrefix(cleanString(network["network"]))
		if err == nil && prefix.Bits() >= parent.Bits() && prefix.Contains(ip) &&
			(!best.IsValid() || prefix.Bits() > best.Bits()) {
			best = prefix.Masked()
		}
	}
	if !best.IsValid() {
		return ""
	}
	return best.String()
}

func (a *App) networkGateway(client *WapiClient, network, view string) string {
	params := url.Values{
		"_return_fields": {gatewayReturnFields},
		"network":        {network},
		"network_view":   {view},
	}
	rows, complete, err := pagedQueryWithPageSizeComplete(client, networkObject, params, wapiPageSize)
	if err != nil || !complete {
		a.debugEvent("next-ip gateway metadata unavailable", df("network", network), df("network_view", view), df("error", err))
		return ""
	}
	if len(rows) != 1 || cleanString(rows[0]["network"]) != network || cleanString(rows[0]["network_view"]) != view {
		return ""
	}
	return dhcpRouters(rows[0]["options"])
}

func dhcpRouters(value any) string {
	var routers []string
	seen := make(map[netip.Addr]bool)
	for _, option := range mapSliceFromAny(value) {
		vendor := cleanString(option["vendor_class"])
		if vendor != "" && !strings.EqualFold(vendor, "dhcp") {
			continue
		}
		if !strings.EqualFold(cleanString(option["name"]), "routers") && cleanIntegerString(option["num"]) != "3" {
			continue
		}
		if use, ok := option["use_option"].(bool); ok && !use {
			continue
		}
		for _, field := range strings.FieldsFunc(cleanString(option["value"]), func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
		}) {
			if ip, err := netip.ParseAddr(field); err == nil && ip.Is4() && !ip.IsUnspecified() && !seen[ip] {
				seen[ip] = true
				routers = append(routers, ip.String())
			}
		}
	}
	return strings.Join(routers, ", ")
}
