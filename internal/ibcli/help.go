package ibcli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var (
	helpPanelStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#38bdf8")).
			Padding(1, 2)
	helpTitleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#4ade80"))
	helpSubtitleStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#cbd5e1"))
	helpSectionStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#67e8f9"))
	helpCommandStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#facc15"))
	helpExampleStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#a7f3d0"))
)

func (a *App) installHelp(root *cobra.Command) {
	var visit func(*cobra.Command)
	visit = func(cmd *cobra.Command) {
		cmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
			fmt.Fprint(cmd.OutOrStdout(), a.renderHelp(cmd))
		})
		cmd.SetUsageFunc(func(cmd *cobra.Command) error {
			fmt.Fprint(cmd.ErrOrStderr(), a.renderUsage(cmd))
			return nil
		})
		for _, child := range cmd.Commands() {
			visit(child)
		}
	}
	visit(root)
}

func (a *App) renderHelp(cmd *cobra.Command) string {
	var blocks []string
	blocks = append(blocks, a.helpHeader(cmd))
	if isDNSCommand(cmd) && cmd.CommandPath() != "ib dns view diff" {
		blocks = append(blocks, a.helpContext())
	}
	blocks = append(blocks, a.usageBlock(cmd))
	if details := a.commandDetails(cmd); details != "" {
		blocks = append(blocks, details)
	}
	if cmd.HasAvailableSubCommands() {
		blocks = append(blocks, a.childCommandsBlock(cmd))
	}
	if flags := localOptionsBlock(cmd); flags != "" {
		blocks = append(blocks, flags)
	}
	if flags := globalOptionsBlock(cmd); flags != "" {
		blocks = append(blocks, flags)
	}
	if examples := examplesBlock(cmd); examples != "" {
		blocks = append(blocks, examples)
	}
	if hint := helpDetailHint(cmd); hint != "" {
		blocks = append(blocks, hint)
	}
	return strings.Join(blocks, "\n") + "\n"
}

func (a *App) renderUsage(cmd *cobra.Command) string {
	var blocks []string
	blocks = append(blocks, a.usageBlock(cmd))
	if cmd.HasAvailableSubCommands() {
		blocks = append(blocks, a.childCommandsBlock(cmd))
	}
	if details := usageDetails(cmd); details != "" {
		blocks = append(blocks, details)
	}
	return strings.Join(blocks, "\n") + "\n"
}

func (a *App) helpHeader(cmd *cobra.Command) string {
	title := helpTitleStyle.Render(cmd.CommandPath())
	if cmd.Short == "" {
		return title
	}
	return title + helpSubtitleStyle.Render(" - "+cmd.Short)
}

func (a *App) usageBlock(cmd *cobra.Command) string {
	lines := []string{cmd.UseLine()}
	if cmd.CommandPath() == "ib dns ensure" {
		lines = append(lines, "ib dns ensure ptr IP TARGET [flags]")
	}
	if cmd.HasAvailableSubCommands() {
		lines = append(lines, cmd.CommandPath()+" <"+childArgumentName(cmd)+">")
	}
	if cmd.Flags().Lookup("column") != nil {
		lines = append(lines, "Columns: -C, --columns, or --column FIELD[,FIELD...]")
	}
	return sectionWithLines("Usage", lines)
}

func (a *App) commandDetails(cmd *cobra.Command) string {
	switch cmd.CommandPath() {
	case "ib":
		return sectionWithLines("Workflow", []string{
			"ib config new --default  ->  ib dns zone use example.com  ->  ib dns list",
			"ib net list  ->  ib net next-ip 192.0.2.0/24 -n 3",
			"ib vlan list  ->  ib vlan show 123",
			"ib grid status  ->  ib grid members",
			`ib dns create host app 192.0.2.10 -c "Application host"`,
			"ib dns ensure a app 192.0.2.10",
		})
	case "ib config":
		a.ensureConfigPathDefaults()
		storage := a.ConfigFile
		key := a.ConfigKeyFile
		if globalConfigSupported() {
			storage = fmt.Sprintf("local %s; Linux global %s merges when present", a.LocalConfigFile, a.GlobalConfigFile)
			key = fmt.Sprintf("local %s; selected global profiles use %s", a.LocalConfigKeyFile, a.GlobalConfigKeyFile)
		}
		return strings.Join([]string{
			sectionWithRows("Configuration Usage", [][]string{
				{"setup", "ib config new [PROFILE]"},
				{"global setup", "ib config new --global-config [PROFILE]"},
				{"edit", "ib config edit [PROFILE]"},
				{"switch", "ib config use PROFILE"},
				{"inspect", "ib config list"},
				{"completion", "ib config completion [bash|zsh|fish|windows]"},
				{"cache", "ib config cache status|clear"},
			}),
			sectionWithRows("Profile Details", [][]string{
				{"prompts", "server reachability/TLS trust, unauth/auth WAPI discovery, validated credentials, auto GCM read endpoint/TLS trust, DNS view, default zone, audit logging"},
				{"storage", storage},
				{"key", key},
				{"password", credentialProtectionDescription()},
			}),
		}, "\n")
	case "ib dns":
		return sectionWithRows("Context Overrides", [][]string{
			{"zone", "--zone/-z overrides ib dns zone use, IB_ZONE, and configured default for one command"},
			{"view", "--view/-v overrides ib dns view use, IB_VIEW, and configured view for one command"},
		})
	case "ib grid":
		return sectionWithRows("Grid reads", [][]string{
			{"scope", "Uses the configured Infoblox profile; no DNS view or zone is needed"},
			{"output", "Tables color-code status; use -o json for structured details or -o csv for table columns"},
			{"safety", "Does not start restarts, status polls, or upgrades"},
		})
	case "ib grid restart-status":
		return sectionWithLines("Status interpretation", []string{
			"Reads the existing NIOS snapshot without requesting a fresh member poll.",
			"NO_REQUEST is not the same as NO (no restart needed).",
		})
	case "ib grid restart-requests":
		return sectionWithLines("Changed objects", []string{
			"A listed change alone does not establish that another service restart is needed.",
		})
	case "ib dns view diff":
		return sectionWithRows("View Diff Usage", [][]string{
			{"scope", "compare one exact zone in VIEW1 and VIEW2; child zones are not included"},
			{"direction", "only_view1 and only_view2 refer to the first and second view arguments"},
			{"context", "does not change the active view or zone"},
			{"cache", "reuse cached records when available; --refresh fetches both sides live"},
			{"details", "--details also compares available TTLs and comments"},
			{"completion", "Tab suggests cached zones shared by two or more views, then views for that zone"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib config new":
		return sectionWithRows("Create Profile", [][]string{
			{"profile", "optional argument; blank prompt creates profile 'default'"},
			{"prompts", "endpoint reachability, TLS trust, unauth/auth WAPI discovery, credential validation, auto GCM, DNS defaults, audit logging"},
			{"test", "connection test must pass before saving"},
			{"retry", "failed connection test shows a retry prompt"},
			{"default", "--default makes this profile the selected default"},
			{"global", "--global-config writes Linux shared config, key, and cache under /etc/ib; requires root"},
			{"example", "ib config new prod --default"},
		})
	case "ib config edit":
		return sectionWithRows("Edit Profile", [][]string{
			{"profile", "optional argument; omit to edit the current default profile"},
			{"password", "leave blank to keep the existing encrypted password"},
			{"audit", "adjust JSON Lines, syslog, or Windows Event Log audit logging"},
			{"test", "connection test must pass before saving changes"},
			{"retry", "failed connection test shows a retry prompt"},
			{"default", "--default makes this profile the selected default"},
			{"global", "--global-config edits Linux shared config, key, and cache under /etc/ib; requires root"},
			{"example", "ib config edit prod"},
		})
	case "ib config list":
		return sectionWithRows("List Profiles", [][]string{
			{"shows", "profile, default, username, server, read endpoint, WAPI, SSL, DNS view, default zone"},
			{"metadata", "table output also shows merged config metadata"},
			{"formats", "-o table, -o json, or -o csv"},
			{"empty", "prints setup guidance when no profiles exist"},
		})
	case "ib config use":
		return sectionWithRows("Select Default Profile", [][]string{
			{"effect", "updates the local default_profile override"},
			{"scope", "can select local profiles or global profiles merged from /etc/ib/config"},
			{"completion", "PROFILE completes from configured profile names"},
			{"example", "ib config use prod"},
		})
	case "ib config delete":
		return sectionWithRows("Delete Profile", [][]string{
			{"allowed", "removes a non-default profile from the config file"},
			{"cache", "clears cache entries for the deleted local profile"},
			{"blocked", "the current default profile cannot be deleted"},
			{"before", "run ib config use OTHER_PROFILE to delete the current default"},
			{"example", "ib config delete old-profile"},
		})
	case "ib dns create":
		return sectionWithRows("Create Record Usage", [][]string{
			{"types", strings.Join(supportedWritableRecordTypes(), ", ")},
			{"zone", "--zone -> ib dns zone use -> IB_ZONE -> configured default"},
			{"ptr", "ib dns create ptr <ip-address> <ptr-target>; reverse zone is auto-detected"},
			{"ns", "ib dns create ns <child-zone> <nameserver>; creates a delegated zone on first use and appends the nameserver to the existing delegated zone on later use through zone_delegated, with delegate address 255.255.255.255"},
			{"ttl", "optional; omit to use the zone default"},
			{"example", `ib dns create host app 192.0.2.10 -c "Application host"`},
			{"creates", "HOST app.example.com with IPv4 address 192.0.2.10"},
		})
	case "ib dns ensure":
		return sectionWithRows("Ensure Record Usage", [][]string{
			{"types", "A, AAAA, CNAME, and PTR"},
			{"args", "ib dns ensure TYPE NAME VALUE; for PTR, NAME is the IP address and VALUE is the target"},
			{"forward", "A/AAAA reconcile PTR by default; --noptr makes the operation forward-only"},
			{"metadata", "--ttl and --comment affect only the specified record; omitted values are preserved"},
			{"clear", "--comment '' clears the specified record's comment"},
			{"safety", "automatic A/AAAA PTR reconciliation refuses unrelated PTR targets; direct ensure ptr may replace its matched PTR"},
			{"old PTR", "an address change reports the old address and does not remove its PTR"},
			{"result", "JSON reports created/updated/unchanged status, changed, and separate forward/PTR outcomes"},
			{"failure", "exits nonzero; preflight may have no JSON, later partial failures report structured outcomes"},
			{"automation", "serialize writers for conflicting desired state; WAPI forward and PTR writes are separate"},
			{"example", "ib dns ensure a app 192.0.2.10"},
		})
	case "ib dns list":
		return sectionWithRows("List Records Usage", [][]string{
			{"scope", "current zone by default; use -r to include child zones"},
			{"IPv4", "a bare IPv4 address uses its /24 subnet and prints an INFO notice to stderr"},
			{"type", "-t host or --type a,txt filters record types"},
			{"exclude", "-e keyword excludes matching name, value, or comment"},
			{"sort", "-s name or --sort=-name sorts by field; blank --sort uses name"},
			{"columns", "-C name,value prints selected output columns"},
			{"details", "--details loads explicit TTL/detail fields and can be slower"},
		})
	case "ib dns search":
		return sectionWithRows("Search Records Usage", [][]string{
			{"terms", "positional terms are all required; each matches name, value, or comment"},
			{"any", "--any or --or term is repeatable; at least one value must match"},
			{"scope", "current zone by default; FQDN can infer zone; use -r child or -g view-wide"},
			{"type", "-t host or --type a,txt filters record types"},
			{"exclude", "-e keyword excludes matching name, value, or comment"},
			{"sort", "-s name or --sort=-name sorts by field; blank --sort uses name"},
			{"columns", "-C name,value prints selected output columns"},
		})
	case "ib dns next-ip":
		return sectionWithRows("Next IP Usage", [][]string{
			{"network", "IPv4 network or container CIDR such as 192.0.2.0/24"},
			{"view", "--network-view chooses the IPAM network view when a CIDR is ambiguous"},
			{"type", "networks and containers can both request next_available_ip"},
			{"num", "-n 3 or --num 3 requests multiple addresses"},
			{"exclude", "-e 192.0.2.10 excludes an address from allocation; repeatable"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib net":
		return sectionWithRows("IPAM Usage", [][]string{
			{"views", "ib net view list shows IPAM network views"},
			{"networks", "ib net list [SEARCH] lists IPv4 networks and containers"},
			{"search", "ib net search KEYWORD matches type, CIDR, view, VLAN, or comment"},
			{"cidr", "CIDR matches include related parent and child networks or containers in the same view"},
			{"details", "ib net show NETWORK displays one network or container"},
			{"address", "ib net address IP displays IPv4 address state"},
			{"next-ip", "ib net next-ip NETWORK requests available IPv4 addresses"},
			{"ranges", "ib net range list or search shows named IPv4 ranges and subnets"},
			{"columns", "-C, --columns, or --column selects output fields on any net output command"},
		})
	case "ib net view":
		return sectionWithRows("Network View Usage", [][]string{
			{"list", "ib net view list"},
			{"shows", "IPAM network view name and comment"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib net view list":
		return sectionWithRows("Network View List Usage", [][]string{
			{"shows", "IPAM network view name and comment"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib net list":
		return sectionWithRows("Network List Usage", [][]string{
			{"search", "optional positional search matches type, CIDR, view, VLAN, comment, or extensible attributes"},
			{"cidr", "CIDR matches include related parent and child networks or containers in the same view"},
			{"view", "omit --network-view to scan all IPAM views, or set it to one view"},
			{"cache", "expired cache is shown immediately; --refresh waits for fresh WAPI data"},
			{"sort", "-s network or --sort=-comment sorts by field; blank --sort uses network"},
			{"columns", "-C network,type,extattrs prints selected columns (extattrs shows Name=Value, ...)"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib net search":
		return sectionWithRows("Network Search Usage", [][]string{
			{"keyword", "matches type, CIDR, view, VLAN, comment, or extensible attributes"},
			{"cidr", "CIDR matches include related parent and child networks or containers in the same view"},
			{"view", "omit --network-view to scan all IPAM views, or set it to one view"},
			{"cache", "expired cache is shown immediately; --refresh waits for fresh WAPI data"},
			{"sort", "-s network_view or --sort=-network sorts by field"},
			{"columns", "-C network,type,extattrs prints selected columns (extattrs shows Name=Value, ...)"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib net show":
		return sectionWithRows("Network Details Usage", [][]string{
			{"network", "IPv4 CIDR such as 192.0.2.0/24"},
			{"view", "--network-view chooses the IPAM network view when a CIDR is ambiguous"},
			{"type", "shows whether the object is a network or container"},
			{"extattrs", "extensible attributes appear as individual field rows"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib net address":
		return sectionWithRows("Address Details Usage", [][]string{
			{"ip", "IPv4 address such as 192.0.2.10"},
			{"view", "--network-view narrows the lookup to one IPAM network view"},
			{"shows", "network, parent container, status, types, names, MAC, lease state, comment, and extensible attributes when available"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib net next-ip":
		return sectionWithRows("Next IP Usage", [][]string{
			{"network", "IPv4 CIDR such as 192.0.2.0/24"},
			{"view", "--network-view chooses the IPAM network view when a CIDR is ambiguous"},
			{"type", "networks and containers can both request next_available_ip"},
			{"range", "--range NAME looks up an exact range label; add a CIDR, view, or --range-start to narrow matches"},
			{"discover", "ib net range search NAME finds labels and their subnets"},
			{"columns", "use -C network,ip or, with --range, -C name,ip"},
			{"num", "-n 3 or --num 3 requests multiple addresses"},
			{"exclude", "-e 192.0.2.10 excludes an address from allocation; repeatable"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib vlan":
		return sectionWithRows("VLAN Usage", [][]string{
			{"source", "VLANs are derived from the vlans array on IPAM networks and containers"},
			{"list", "ib vlan list [SEARCH] lists VLANs with parent, name, and assigned networks"},
			{"search", "ib vlan search KEYWORD matches id, name, parent, network view, network, or comment"},
			{"details", "ib vlan show VLAN displays one VLAN and its assigned networks"},
			{"use", "ib vlan use VLAN sets the active VLAN for the current shell session"},
			{"writes", "create/edit/delete are unsupported on stock NIOS WAPI; VLANs are managed via network device discovery"},
		})
	case "ib vlan list":
		return sectionWithRows("VLAN List Usage", [][]string{
			{"search", "optional positional search matches id, name, parent, network view, network, or comment"},
			{"view", "omit --network-view to scan all IPAM views, or set it to one view"},
			{"cache", "expired cache is shown immediately; --refresh waits for fresh WAPI data"},
			{"sort", "-s vlan_id or --sort=-name sorts by field; blank --sort uses vlan_id"},
			{"columns", "-C vlan_id,name,parent,networks,comment prints selected output columns"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib vlan search":
		return sectionWithRows("VLAN Search Usage", [][]string{
			{"keyword", "matches id, name, parent, network view, network, or comment"},
			{"view", "omit --network-view to scan all IPAM views, or set it to one view"},
			{"cache", "expired cache is shown immediately; --refresh waits for fresh WAPI data"},
			{"sort", "-s vlan_id or --sort=-name sorts by field"},
			{"columns", "-C vlan_id,name,parent,networks,comment prints selected output columns"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib vlan show":
		return sectionWithRows("VLAN Details Usage", [][]string{
			{"vlan", "VLAN id or name such as 4 or VLAN_4"},
			{"view", "--network-view chooses the IPAM network view when a VLAN is ambiguous"},
			{"shows", "VLAN ID, VLAN name, VLAN parent, network view, assigned networks, and comment when available"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib vlan use":
		return sectionWithRows("Select Active VLAN", [][]string{
			{"effect", "writes an active VLAN session file for the current shell"},
			{"scope", "applies to the current shell session and selected profile only"},
			{"example", "ib vlan use 123"},
		})
	case "ib vlan create":
		return sectionWithRows("Create VLAN Usage", [][]string{
			{"unsupported", "NIOS WAPI does not support VLAN creation; VLANs are imported from network devices"},
			{"args", "VLAN_ID NAME with optional --comment and --network-view"},
		})
	case "ib vlan edit":
		return sectionWithRows("Edit VLAN Usage", [][]string{
			{"unsupported", "NIOS WAPI does not support VLAN edits; VLANs are managed via network device discovery"},
			{"args", "VLAN with optional --name and --comment"},
		})
	case "ib vlan delete":
		return sectionWithRows("Delete VLAN Usage", [][]string{
			{"unsupported", "NIOS WAPI does not support VLAN deletion; VLANs are managed via network device discovery"},
			{"args", "VLAN with optional --network-view"},
		})
	case "ib dns zone list":
		return sectionWithRows("Zone List Usage", [][]string{
			{"search", "optional positional search matches zone name or comment"},
			{"type", "-t FORWARD or --type IPV4,IPV6 filters zone formats"},
			{"exclude", "-e keyword excludes matching zone name or comment"},
			{"sort", "-s zone or --sort=-comment sorts by field; blank --sort uses zone"},
			{"columns", "-C zone,comment prints selected output columns"},
		})
	case "ib dns delete":
		return sectionWithRows("Delete Record Usage", [][]string{
			{"forward", "ib dns delete <type> <record-name> [zone]"},
			{"ns", "ib dns delete ns <child-zone> <nameserver>; removes the delegate from zone_delegated or deletes the delegated zone when it is the last entry"},
			{"lookup", "forward record names match case-insensitively"},
			{"ptr", "ib dns delete ptr <ip-address>"},
			{"confirm", "prompts before deleting; use -y to skip"},
			{"duplicates", "interactive table mode lets you select one or more matching forward records; Space selects, Enter continues, and Esc cancels"},
			{"example", "ib dns delete a app"},
		})
	case "ib config completion":
		return strings.Join([]string{
			sectionWithRows("Completion Usage", [][]string{
				{"no arg", "print setup instructions"},
				{"bash", "generate Bash completion"},
				{"zsh", "generate Zsh completion"},
				{"fish", "generate Fish completion"},
				{"windows", "install PowerShell completion on Windows"},
			}),
			sectionWithLines("Setup", []string{
				"ib config completion bash > ~/.ib-complete.bash",
				`printf '\n# ib shell completion\n. ~/.ib-complete.bash\n' >> ~/.bashrc`,
				"ib config completion zsh > ~/.ib-complete.zsh",
				"ib config completion fish > ~/.config/fish/completions/ib.fish",
				"ib config completion windows",
			}),
		}, "\n")
	case "ib config cache":
		return sectionWithRows("Cache Usage", [][]string{
			{"status", "show DNS and IPAM cache entries with age and expiry"},
			{"clear", "delete DNS and IPAM cache entries"},
			{"scope", "DNS caches use profile/view/zone; IPAM caches use profile/network view/IP"},
			{"storage", "~/.ib/cache.badger locally or /etc/ib/cache.badger for Linux global profiles"},
		})
	case "ib config cache status":
		return sectionWithRows("Cache Status", [][]string{
			{"shows", "kind, profile, view/network view, zone/IP, serial, items, age, stale_expires"},
			{"stats", "table output adds a colored summary footer"},
			{"json", "returns statistics and entries"},
			{"csv", "keeps row-only output for scripts"},
			{"formats", "-o table, -o json, or -o csv"},
		})
	case "ib config cache clear":
		return sectionWithRows("Cache Clear", [][]string{
			{"clears", "local DNS and IPAM cache entries"},
			{"keeps", "configuration profiles, encryption key, and active session files"},
		})
	}
	return ""
}

func (a *App) helpContext() string {
	return a.dnsContextLine()
}

func (a *App) childCommandsBlock(cmd *cobra.Command) string {
	children := cmd.Commands()
	sort.Slice(children, func(i, j int) bool {
		return children[i].Name() < children[j].Name()
	})
	var rows [][]string
	for _, child := range children {
		if !child.IsAvailableCommand() || child.IsAdditionalHelpTopicCommand() {
			continue
		}
		rows = append(rows, []string{child.Name(), child.Short})
	}
	if len(rows) == 0 {
		return ""
	}
	return sectionWithRows(childSectionTitle(cmd), rows)
}

func childArgumentName(cmd *cobra.Command) string {
	if cmd == cmd.Root() {
		return "module"
	}
	return "command"
}

func childSectionTitle(cmd *cobra.Command) string {
	if cmd == cmd.Root() {
		return "Modules"
	}
	return "Commands"
}

func helpDetailHint(cmd *cobra.Command) string {
	if !cmd.HasAvailableSubCommands() {
		return ""
	}
	return helpSubtitleStyle.Render(fmt.Sprintf(`Use "%s <%s> --help" for more detail.`, cmd.CommandPath(), childArgumentName(cmd)))
}

func usageDetails(cmd *cobra.Command) string {
	switch cmd.CommandPath() {
	case "ib dns search":
		return strings.Join([]string{
			sectionWithLines("Example", []string{"ib dns search app", "ib dns search web prd", "ib dns search web --or tst --or dev", "ib dns search ben-dr-vss.net.latrobe.edu.au"}),
			helpSubtitleStyle.Render(`Use "ib dns search -h" for more info.`),
		}, "\n")
	case "ib dns next-ip":
		return strings.Join([]string{
			sectionWithLines("Example", []string{"ib dns next-ip 192.0.2.0/24 -n 3"}),
			helpSubtitleStyle.Render(`Use "ib dns next-ip -h" for more info.`),
		}, "\n")
	case "ib net next-ip":
		return strings.Join([]string{
			sectionWithLines("Example", []string{"ib net next-ip 192.0.2.0/24 -n 3"}),
			helpSubtitleStyle.Render(`Use "ib net next-ip -h" for more info.`),
		}, "\n")
	case "ib net search":
		return strings.Join([]string{
			sectionWithLines("Example", []string{"ib net search 10.129.0.0/16"}),
			helpSubtitleStyle.Render(`Use "ib net search -h" for more info.`),
		}, "\n")
	case "ib vlan search":
		return strings.Join([]string{
			sectionWithLines("Example", []string{"ib vlan search Users", "ib vlan search 123"}),
			helpSubtitleStyle.Render(`Use "ib vlan search -h" for more info.`),
		}, "\n")
	case "ib vlan show":
		return strings.Join([]string{
			sectionWithLines("Example", []string{"ib vlan show 123", "ib vlan show Users"}),
			helpSubtitleStyle.Render(`Use "ib vlan show -h" for more info.`),
		}, "\n")
	}
	return ""
}

func localOptionsBlock(cmd *cobra.Command) string {
	flagSets := []*pflag.FlagSet{cmd.NonInheritedFlags(), cmd.PersistentFlags()}
	if cmd == cmd.Root() {
		flagSets = []*pflag.FlagSet{cmd.LocalNonPersistentFlags()}
	}
	rows := flagRowsForCommand(cmd, false, flagSets...)
	if len(rows) == 0 {
		return ""
	}
	return sectionWithRows("Options", rows)
}

func globalOptionsBlock(cmd *cobra.Command) string {
	rows := [][]string{{"-h, --help", "show help for this command"}}
	flags := cmd.InheritedFlags()
	if cmd == cmd.Root() {
		flags = cmd.PersistentFlags()
	}
	rows = append(rows, flagRowsForCommand(cmd, false, flags)...)
	return sectionWithRows("Global Options", rows)
}

func flagsBlock(title string, flags *pflag.FlagSet, includeHelp bool) string {
	if flags == nil || !flags.HasAvailableFlags() {
		return ""
	}
	rows := flagRows(flags, includeHelp)
	if len(rows) == 0 {
		return ""
	}
	return sectionWithRows(title, rows)
}

func flagRows(flags *pflag.FlagSet, includeHelp bool) [][]string {
	return flagRowsForSets(includeHelp, flags)
}

func flagRowsForSets(includeHelp bool, sets ...*pflag.FlagSet) [][]string {
	return flagRowsForCommand(nil, includeHelp, sets...)
}

func flagRowsForCommand(cmd *cobra.Command, includeHelp bool, sets ...*pflag.FlagSet) [][]string {
	var rows [][]string
	seen := map[string]bool{}
	for _, flags := range sets {
		if flags == nil {
			continue
		}
		flags.VisitAll(func(flag *pflag.Flag) {
			if seen[flag.Name] || flag.Hidden || (!includeHelp && flag.Name == "help") || suppressFlagForCommand(cmd, flag.Name) {
				return
			}
			seen[flag.Name] = true
			name := "--" + flag.Name
			if flag.Shorthand != "" {
				name = "-" + flag.Shorthand + ", " + name
			}
			if flag.NoOptDefVal == "" && flag.Value.Type() != "bool" {
				name += " " + strings.ToUpper(flag.Value.Type())
			}
			detail := flag.Usage
			if flag.DefValue != "" && flag.DefValue != "false" && flag.DefValue != "-1" {
				detail += " (default " + flag.DefValue + ")"
			}
			rows = append(rows, []string{name, detail})
		})
	}
	return rows
}

func examplesBlock(cmd *cobra.Command) string {
	example := strings.TrimSpace(cmd.Example)
	if example == "" {
		return ""
	}
	return sectionWithLines("Examples", strings.Split(example, "\n"))
}

func sectionWithLines(title string, lines []string) string {
	var builder strings.Builder
	builder.WriteString(helpSectionStyle.Render(title))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		builder.WriteString("\n  ")
		builder.WriteString(helpCommandStyle.Render(line))
	}
	return builder.String()
}

func sectionWithRows(title string, rows [][]string) string {
	var builder strings.Builder
	builder.WriteString(helpSectionStyle.Render(title))
	labelWidth := 0
	for _, row := range rows {
		if len(row) > 0 && len(row[0]) > labelWidth {
			labelWidth = len(row[0])
		}
	}
	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		label := row[0]
		detail := ""
		if len(row) > 1 {
			detail = row[1]
		}
		builder.WriteString("\n  ")
		builder.WriteString(helpCommandStyle.Render(label))
		if detail != "" {
			builder.WriteString(strings.Repeat(" ", labelWidth-len(label)+2))
			builder.WriteString(helpSubtitleStyle.Render(detail))
		}
	}
	return builder.String()
}

func isDNSCommand(cmd *cobra.Command) bool {
	path := cmd.CommandPath()
	return path == "ib dns" || strings.HasPrefix(path, "ib dns ")
}
