package ibcli

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"

	"github.com/spf13/cobra"
)

type dnsEnsureOptions struct {
	ttl        int
	comment    string
	setComment bool
	noPTR      bool
}

type dnsEnsureTarget struct {
	kind, name, zone string
	lookup           func() ([]TypedRecord, error)
	desired          map[string]any
	create           map[string]any
}

type dnsEnsurePlan struct {
	target dnsEnsureTarget
	old    *TypedRecord
	ref    string
	patch  map[string]any
	action string
}

type dnsEnsureResult struct {
	forward, ptr, oldPTR string
	oldAddress           string
	message              string
}

func (a *App) dnsEnsureCommand() *cobra.Command {
	var options dnsEnsureOptions
	cmd := &cobra.Command{
		Use:   "ensure TYPE NAME VALUE",
		Short: "Create or update a DNS record only when needed",
		Example: `  ib dns ensure a www.example.com 192.0.2.10 -t 5 -o json
  ib dns ensure ptr 192.0.2.10 www.example.com -t 5
  ib dns ensure a www.example.com 192.0.2.10 --noptr`,
		Args:              exactArgsOrUsage(3),
		ValidArgsFunction: a.dnsEnsureCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			kind := strings.ToLower(args[0])
			if !ensureRecordType(kind) {
				return cliError("unsupported ensure record type %q; use A, AAAA, CNAME, or PTR", args[0])
			}
			if options.noPTR && !ptrManagedRecordType(kind) {
				return cliError("--noptr only applies to A and AAAA")
			}
			if cmd.Flags().Changed("ttl") && (options.ttl < 0 || uint64(options.ttl) > 1<<32-1) {
				return cliError("--ttl must be between 0 and 4294967295 seconds")
			}
			options.setComment = cmd.Flags().Changed("comment")
			return a.runDNSEnsure(kind, args[1], args[2], options)
		},
	}
	cmd.Flags().IntVarP(&options.ttl, "ttl", "t", -1, "manage this record's explicit TTL in seconds")
	cmd.Flags().StringVarP(&options.comment, "comment", "c", "", "manage this record's comment; an empty value clears it")
	cmd.Flags().BoolVar(&options.noPTR, "noptr", false, "ensure only the forward A or AAAA record")
	return cmd
}

func ensureRecordType(kind string) bool {
	return kind == "a" || kind == "aaaa" || kind == "cname" || kind == "ptr"
}

func (a *App) dnsEnsureCompletion(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	args = completionArgsBeforeCurrent(args, prefix)
	if strings.HasPrefix(prefix, "-") || len(args) >= 3 {
		return flagCompletions(cmd, prefix), cobra.ShellCompDirectiveNoFileComp
	}
	if len(args) == 0 {
		var choices []string
		for _, entry := range recordTypeCompletions(prefix) {
			if kind, _, _ := strings.Cut(entry, "\t"); ensureRecordType(kind) {
				choices = append(choices, entry)
			}
		}
		return choices, cobra.ShellCompDirectiveNoFileComp
	}
	if len(args) != 1 || !ensureRecordType(strings.ToLower(args[0])) {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	kind := strings.ToLower(args[0])
	if kind == "ptr" {
		return a.completePTRRecordNames(cmd, prefix), cobra.ShellCompDirectiveNoFileComp
	}
	return a.completeRecordNamesForType(cmd, commandZoneFlag(cmd), kind, prefix), cobra.ShellCompDirectiveNoFileComp
}

func (a *App) runDNSEnsure(kind, name, value string, options dnsEnsureOptions) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	client.ForcePrimaryReads = true
	result := dnsEnsureResult{forward: "skipped", ptr: "skipped", oldPTR: "skipped"}
	if kind == "ptr" {
		address, err := parseEnsureAddress(name)
		if err != nil {
			return cliError("PTR needs an IPv4 or IPv6 address: %v", err)
		}
		plan, err := prepareEnsurePTR(client, address, value, a.dnsZoneOverride, options, true)
		if err != nil {
			return err
		}
		result.ptr, err = a.applyDNSEnsure(profile, client, plan)
		return a.emitDNSEnsureResult(client.View, plan.target, result, err)
	}

	forward, err := a.prepareEnsureForward(profile, client, kind, name, value, options)
	if err != nil {
		return err
	}
	var ptr dnsEnsurePlan
	if ptrManagedRecordType(kind) && !options.noPTR {
		address, err := parseEnsureAddress(value)
		if err != nil {
			return err
		}
		ptr, err = prepareEnsurePTR(client, address, forward.target.name, "", dnsEnsureOptions{ttl: -1}, false)
		if err != nil {
			return err
		}
		if forward.old != nil {
			previous, err := parseEnsureAddress(cleanString(forward.old.Item[recordTypes[kind].ValueField]))
			if err != nil {
				return cliError("cannot determine the old address for %s; no records changed", forward.target.name)
			}
			if previous != address {
				// A matching PTR target does not establish ownership. Never
				// delete an old reverse record based on its target alone.
				result.oldAddress = previous.String()
				result.oldPTR = "preserved"
				result.message = fmt.Sprintf("check the old PTR at %s; ensure did not remove it", previous)
			}
		}
	}
	result.forward, err = a.applyDNSEnsure(profile, client, forward)
	if err == nil && ptr.action != "" {
		result.ptr, err = a.applyDNSEnsure(profile, client, ptr)
	}
	return a.emitDNSEnsureResult(client.View, forward.target, result, err)
}

func parseEnsureAddress(text string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(text))
	if err != nil || addr.Zone() != "" || addr.Is4In6() {
		return netip.Addr{}, cliError("invalid DNS address %q", text)
	}
	return addr, nil
}

func (a *App) prepareEnsureForward(profile Profile, client *WapiClient, kind, name, value string, options dnsEnsureOptions) (dnsEnsurePlan, error) {
	name = strings.TrimSpace(name)
	value = strings.TrimSpace(value)
	if value == "" {
		return dnsEnsurePlan{}, cliError("a record value is required")
	}
	if ptrManagedRecordType(kind) {
		addr, err := parseEnsureAddress(value)
		if err != nil {
			return dnsEnsurePlan{}, err
		}
		if kind == "a" && !addr.Is4() {
			return dnsEnsurePlan{}, cliError("A requires an IPv4 address")
		}
		if kind == "aaaa" && !addr.Is6() {
			return dnsEnsurePlan{}, cliError("AAAA requires an IPv6 address")
		}
		value = addr.String()
	}
	zone, err := a.resolveCreateZone(profile, client, kind, strings.ToLower(name), a.dnsZoneOverride)
	if err != nil {
		return dnsEnsurePlan{}, err
	}
	zone = strings.ToLower(cleanDNSName(zone))
	rawName := strings.ToLower(cleanDNSName(name))
	if rawName == "" || (strings.HasSuffix(name, ".") && !isZoneOrChild(rawName, zone)) {
		return dnsEnsurePlan{}, cliError("record name %q is invalid or outside zone %q", name, zone)
	}
	_, payload, err := createPayload(kind, value, rawName, zone, options.ttl, options.comment, client)
	if err != nil {
		return dnsEnsurePlan{}, err
	}
	if kind == "cname" && cleanString(payload["canonical"]) == "" {
		return dnsEnsurePlan{}, cliError("CNAME target name is required")
	}
	owner := cleanString(payload["name"])
	target := dnsEnsureTarget{kind: kind, name: owner, zone: zone, create: payload}
	target.lookup = func() ([]TypedRecord, error) { return lookupEnsureForward(client, kind, owner, zone) }
	target.desired = ensureDesiredFields(kind, payload, options)
	return prepareDNSEnsure(target, true)
}

func prepareEnsurePTR(client *WapiClient, address netip.Addr, value, zoneOverride string, options dnsEnsureOptions, allowReplace bool) (dnsEnsurePlan, error) {
	value = cleanDNSName(value)
	if value == "" {
		return dnsEnsurePlan{}, cliError("PTR target name is required")
	}
	zone, err := reverseZoneForIP(client, address)
	if err != nil {
		return dnsEnsurePlan{}, err
	}
	if zoneOverride != "" && !reverseZonesEquivalent(zone, zoneOverride) {
		return dnsEnsurePlan{}, cliError("PTR address %s belongs to reverse zone %q, not %q", address, zone, zoneOverride)
	}
	_, payload, err := createPayload("ptr", value, address.String(), zone, options.ttl, options.comment, client)
	if err != nil {
		return dnsEnsurePlan{}, err
	}
	target := dnsEnsureTarget{kind: "ptr", name: address.String(), zone: zone, create: payload}
	target.lookup = func() ([]TypedRecord, error) { return ptrMatchesInZone(client, address, zone) }
	target.desired = ensureDesiredFields("ptr", payload, options)
	return prepareDNSEnsure(target, allowReplace)
}

func ensureDesiredFields(kind string, payload map[string]any, options dnsEnsureOptions) map[string]any {
	valueField := recordTypes[kind].ValueField
	if kind == "ptr" {
		valueField = "ptrdname"
	}
	fields := map[string]any{valueField: payload[valueField]}
	if options.ttl >= 0 {
		fields["ttl"] = options.ttl
		fields["use_ttl"] = true
	}
	if options.setComment {
		fields["comment"] = cleanString(payload["comment"])
	}
	return fields
}

func lookupEnsureForward(client *WapiClient, kind, owner, zone string) ([]TypedRecord, error) {
	spec := recordTypes[kind]
	params := objectQueryParams(spec, client, map[string]string{
		"name~": "^" + caseInsensitiveLiteralPattern(owner) + "$", "zone": zone,
	})
	rows, complete, err := pagedQueryWithPageSizeComplete(client, spec.Object, params, wapiPageSize)
	if err != nil {
		return nil, err
	}
	if !complete {
		return nil, cliError("incomplete %s lookup for %s", kind, owner)
	}
	var matches []TypedRecord
	for _, row := range rows {
		if !strings.EqualFold(cleanDNSName(cleanString(row["name"])), owner) ||
			(cleanString(row["zone"]) != "" && !strings.EqualFold(cleanDNSName(cleanString(row["zone"])), zone)) ||
			(cleanString(row["view"]) != "" && cleanString(row["view"]) != client.View) {
			return nil, cliError("%s lookup returned a record outside the requested scope for %s", kind, owner)
		}
		matches = append(matches, TypedRecord{Type: kind, Item: row})
	}
	return matches, nil
}

func prepareDNSEnsure(target dnsEnsureTarget, allowReplace bool) (dnsEnsurePlan, error) {
	matches, err := target.lookup()
	if err != nil {
		return dnsEnsurePlan{}, err
	}
	plan := dnsEnsurePlan{target: target, action: "created"}
	switch len(matches) {
	case 0:
		return plan, nil
	case 1:
		plan.old = &matches[0]
	default:
		return dnsEnsurePlan{}, cliError("multiple %s records match %s in zone %s; no records changed", strings.ToUpper(target.kind), target.name, target.zone)
	}
	plan.patch = diffDNSEnsureFields(target, plan.old.Item)
	if len(plan.patch) == 0 {
		plan.action = "unchanged"
		return plan, nil
	}
	if !allowReplace {
		return dnsEnsurePlan{}, cliError("PTR conflict for %s: points to %q, not %q; no records changed", target.name, cleanString(plan.old.Item["ptrdname"]), target.desired["ptrdname"])
	}
	plan.ref, err = ensureRecordRef(*plan.old)
	plan.action = "updated"
	return plan, err
}

func ensureRecordRef(record TypedRecord) (string, error) {
	ref, err := recordRef(record)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(ref, recordTypes[record.Type].Object+"/") {
		return "", cliError("unexpected reference for a %s record", strings.ToUpper(record.Type))
	}
	return ref, nil
}

func diffDNSEnsureFields(target dnsEnsureTarget, current map[string]any) map[string]any {
	fields := make(map[string]any)
	for key, desired := range target.desired {
		same := false
		switch key {
		case "ttl":
			same = recordTTL(current) == cleanIntegerString(desired)
		case "use_ttl":
			use, ok := boolFromAny(current["use_ttl"])
			same = ok && use
		case "canonical", "ptrdname":
			same = strings.EqualFold(cleanDNSName(cleanString(current[key])), cleanDNSName(cleanString(desired)))
		case "ipv4addr", "ipv6addr":
			oldIP, oldErr := parseEnsureAddress(cleanString(current[key]))
			newIP, newErr := parseEnsureAddress(cleanString(desired))
			same = oldErr == nil && newErr == nil && oldIP == newIP
		case "comment":
			comment, _ := current[key].(string)
			same = comment == desired
		}
		if !same {
			fields[key] = desired
		}
	}
	if _, changed := fields["ttl"]; changed {
		fields["use_ttl"] = true
	}
	return fields
}

func (a *App) applyDNSEnsure(profile Profile, client *WapiClient, plan dnsEnsurePlan) (string, error) {
	target := plan.target
	if plan.action == "unchanged" {
		return plan.action, nil
	}
	method, path, payload, action := http.MethodPost, recordTypes[target.kind].Object, target.create, "create"
	if plan.action == "updated" {
		method, path, payload, action = http.MethodPut, plan.ref, plan.patch, "edit"
	}
	if _, err := client.Request(method, path, nil, payload); err != nil {
		a.auditDNSRecordFailure(profile, client, action, "dns.record."+action, target.kind, target.name, target.zone, payload, err)
		var wapiErr *WapiError
		if errors.As(err, &wapiErr) && wapiErr.Status >= 400 && wapiErr.Status < 500 && wapiErr.Status != http.StatusRequestTimeout && wapiErr.Status != http.StatusConflict {
			return "failed", fmt.Errorf("%s %s: %w", target.kind, target.name, err)
		}
		// The write may have reached the primary. Never replay it blindly.
		a.deleteRecordCacheEntry(profile, target.zone)
		matches, readErr := target.lookup()
		if readErr == nil && len(matches) == 1 && len(diffDNSEnsureFields(target, matches[0].Item)) == 0 {
			a.queueRecordCacheRefreshAfterWrite(profile, target.zone)
			return plan.action, nil
		}
		return "unconfirmed", fmt.Errorf("%s %s: write could not be confirmed; recheck or retry ensure: %w", target.kind, target.name, err)
	}
	if plan.old == nil {
		a.auditDNSRecordCreate(profile, client, target.kind, target.name, target.zone, payload)
	} else {
		a.auditDNSRecordEdit(profile, client, *plan.old, payload)
	}
	a.queueRecordCacheRefreshAfterWrite(profile, target.zone)
	return plan.action, nil
}

func (a *App) emitDNSEnsureResult(view string, target dnsEnsureTarget, result dnsEnsureResult, runErr error) error {
	changed := result.forward == "created" || result.forward == "updated" || result.ptr == "created" ||
		result.ptr == "updated"
	status := "unchanged"
	if changed {
		status = "updated"
		if result.forward == "created" || (target.kind == "ptr" && result.ptr == "created") {
			status = "created"
		}
	}
	if runErr != nil {
		status = "failed"
		if changed {
			status = "partial"
		}
		result.message = runErr.Error()
		if result.oldPTR == "preserved" && result.oldAddress != "" {
			result.message += "; check the old PTR at " + result.oldAddress
		}
	}
	if a.isTableOutput() {
		a.PrintInfo(fmt.Sprintf("%s: %s %s (forward: %s, PTR: %s, old PTR: %s)", status, strings.ToUpper(target.kind), target.name, result.forward, result.ptr, result.oldPTR))
		if result.message != "" {
			a.PrintWarning(result.message)
		}
		return runErr
	}
	fields := []string{"status", "changed", "type", "name", "zone", "view", "forward", "ptr", "old_ptr", "old_address", "message"}
	row := map[string]any{
		"status": status, "changed": changed, "type": target.kind, "name": target.name, "zone": target.zone, "view": view,
		"forward": result.forward, "ptr": result.ptr, "old_ptr": result.oldPTR, "old_address": result.oldAddress, "message": result.message,
	}
	if err := a.emitObject("Ensure DNS Record", fields, row); err != nil {
		return errors.Join(runErr, err)
	}
	return runErr
}
