package ibcli

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

func (a *App) configCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "config",
		Aliases: []string{"configure"},
		Short:   "Manage Infoblox configuration",
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runConfigOverview()
		},
	}
	newCmd := &cobra.Command{
		Use:   "new [PROFILE]",
		Short: "Create a new Infoblox profile",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			makeDefault, _ := cmd.Flags().GetBool("default")
			globalConfig, _ := cmd.Flags().GetBool("global-config")
			profileName := ""
			if len(args) > 0 {
				profileName = args[0]
			}
			return a.saveConfigInteractive(profileName, true, makeDefault, globalConfig)
		},
	}
	newCmd.Flags().Bool("default", false, "make this profile the default")
	newCmd.Flags().Bool("global-config", false, "create the profile in /etc/ib for Linux group access")
	cmd.AddCommand(newCmd)

	editCmd := &cobra.Command{
		Use:               "edit [PROFILE]",
		Short:             "Edit an existing Infoblox profile",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: a.profileArgCompletion(true),
		RunE: func(cmd *cobra.Command, args []string) error {
			makeDefault, _ := cmd.Flags().GetBool("default")
			globalConfig, _ := cmd.Flags().GetBool("global-config")
			profileName := ""
			if len(args) > 0 {
				profileName = args[0]
			}
			return a.saveConfigInteractive(profileName, false, makeDefault, globalConfig)
		},
	}
	editCmd.Flags().Bool("default", false, "make this profile the default")
	editCmd.Flags().Bool("global-config", false, "edit the profile in /etc/ib for Linux group access")
	cmd.AddCommand(editCmd)
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List configured profiles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.listProfiles()
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:               "use PROFILE",
		Short:             "Set the default profile",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.profileArgCompletion(true),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.useProfile(args[0])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:               "delete PROFILE",
		Short:             "Delete a non-default profile",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.profileArgCompletion(false),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.deleteProfile(args[0])
		},
	})
	cmd.AddCommand(a.completionCommand())
	cmd.AddCommand(a.cacheCommand())
	return cmd
}

func (a *App) cacheCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "cache", Short: "Manage local cache"}
	cmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Show cache status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := a.useDefaultConfigLocation(); err != nil {
				return err
			}
			snapshot, err := a.cacheStatusSnapshot()
			if err != nil {
				return err
			}
			if len(snapshot.Entries) == 0 && a.isTableOutput() {
				a.PrintWarning("No cache entries found.")
			}
			return a.emitCacheStatus(snapshot)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "clear",
		Short: "Clear cache entries",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := a.useDefaultConfigLocation(); err != nil {
				return err
			}
			if err := a.clearCache(); err != nil {
				return err
			}
			if !a.isTableOutput() {
				return a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, actionRow("clear", "CACHE", "selected", "", "", "cleared cache"))
			}
			a.PrintSuccess("SUCCESS: cleared cache")
			return nil
		},
	})
	revalidateCmd := &cobra.Command{
		Use:    "revalidate-record",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			profileName, _ := cmd.Flags().GetString("profile")
			view, _ := cmd.Flags().GetString("view")
			zone, _ := cmd.Flags().GetString("zone")
			return a.runRecordCacheRevalidate(profileName, view, zone)
		},
	}
	revalidateCmd.Flags().String("profile", "", "profile name")
	revalidateCmd.Flags().String("view", "", "DNS view")
	revalidateCmd.Flags().String("zone", "", "DNS zone")
	cmd.AddCommand(revalidateCmd)
	revalidateBatchCmd := &cobra.Command{
		Use:    "revalidate-records",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			profileName, _ := cmd.Flags().GetString("profile")
			view, _ := cmd.Flags().GetString("view")
			zones, _ := cmd.Flags().GetStringArray("zone")
			return a.runRecordCacheRevalidateBatch(profileName, view, zones)
		},
	}
	revalidateBatchCmd.Flags().String("profile", "", "profile name")
	revalidateBatchCmd.Flags().String("view", "", "DNS view")
	revalidateBatchCmd.Flags().StringArray("zone", nil, "DNS zone")
	cmd.AddCommand(revalidateBatchCmd)
	refreshZonesCmd := &cobra.Command{
		Use:    "refresh-zones",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			profileName, _ := cmd.Flags().GetString("profile")
			view, _ := cmd.Flags().GetString("view")
			return a.runZoneCacheRefresh(profileName, view)
		},
	}
	refreshZonesCmd.Flags().String("profile", "", "profile name")
	refreshZonesCmd.Flags().String("view", "", "DNS view")
	cmd.AddCommand(refreshZonesCmd)
	refreshNetCmd := &cobra.Command{
		Use:    "refresh-net",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			profileName, _ := cmd.Flags().GetString("profile")
			kind, _ := cmd.Flags().GetString("kind")
			networkView, _ := cmd.Flags().GetString("network-view")
			ip, _ := cmd.Flags().GetString("ip")
			return a.runNetCacheRefresh(profileName, kind, networkView, ip)
		},
	}
	refreshNetCmd.Flags().String("profile", "", "profile name")
	refreshNetCmd.Flags().String("kind", "", "net cache kind")
	refreshNetCmd.Flags().String("network-view", "", "IPAM network view")
	_ = refreshNetCmd.RegisterFlagCompletionFunc("network-view", a.networkViewFlagCompletion)
	refreshNetCmd.Flags().String("ip", "", "IPv4 address")
	cmd.AddCommand(refreshNetCmd)
	return cmd
}

func (a *App) completionCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "completion [bash|zsh|fish|windows]",
		Short:             "Generate or install shell completion",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: shellNameCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				a.PrintNote("Shell completion setup:")
				fmt.Fprintln(a.Stdout, `  Bash: ib config completion bash > ~/.ib-complete.bash && printf '\n# ib shell completion\n. ~/.ib-complete.bash\n' >> ~/.bashrc`)
				fmt.Fprintln(a.Stdout, `  Zsh:  ib config completion zsh > ~/.ib-complete.zsh && printf '\n# ib shell completion\n. ~/.ib-complete.zsh\n' >> ~/.zshrc`)
				fmt.Fprintln(a.Stdout, `  Fish: ib config completion fish > ~/.config/fish/completions/ib.fish`)
				if windowsCompletionAvailable() {
					fmt.Fprintln(a.Stdout, `  PowerShell: ib config completion windows`)
				}
				return nil
			}
			switch args[0] {
			case "bash":
				_, err := fmt.Fprint(a.Stdout, dynamicBashCompletionScript())
				return err
			case "zsh":
				_, err := fmt.Fprint(a.Stdout, dynamicZshCompletionScript())
				return err
			case "fish":
				_, err := fmt.Fprint(a.Stdout, dynamicFishCompletionScript())
				return err
			case "windows":
				return a.runWindowsCompletionSetup()
			default:
				return cliError("unsupported shell %q; use bash, zsh, fish, or windows", args[0])
			}
		},
	}
}

func (a *App) dnsCommand() *cobra.Command {
	a.dnsZoneOverride = ""
	a.dnsViewOverride = ""
	cmd := &cobra.Command{
		Use:   "dns",
		Short: "Manage Infoblox DNS records",
	}
	cmd.PersistentFlags().StringVarP(&a.dnsZoneOverride, "zone", "z", "", "DNS zone override for this command")
	cmd.PersistentFlags().StringVarP(&a.dnsViewOverride, "view", "v", "", "DNS view override for this command")
	_ = cmd.RegisterFlagCompletionFunc("zone", a.zoneFlagCompletion)
	_ = cmd.RegisterFlagCompletionFunc("view", a.dnsViewCompletion)
	cmd.AddCommand(a.dnsViewCommand())
	cmd.AddCommand(a.dnsZoneCommand())
	cmd.AddCommand(a.dnsNextIPCommand())
	cmd.AddCommand(a.dnsCreateCommand())
	cmd.AddCommand(a.dnsEnsureCommand())
	cmd.AddCommand(a.dnsEditCommand())
	cmd.AddCommand(a.dnsListCommand())
	cmd.AddCommand(a.dnsSearchCommand())
	cmd.AddCommand(a.dnsDeleteCommand())
	return cmd
}

func (a *App) netCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "net",
		Short: "Manage Infoblox IPAM networks",
	}
	cmd.AddCommand(a.netViewCommand())
	cmd.AddCommand(a.netListCommand())
	cmd.AddCommand(a.netSearchCommand())
	cmd.AddCommand(a.netShowCommand())
	cmd.AddCommand(a.netAddressCommand())
	cmd.AddCommand(a.netNextIPCommand())
	cmd.AddCommand(a.netRangeCommand())
	return cmd
}

func (a *App) vlanCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "vlan",
		Short: "Manage Infoblox VLANs",
	}
	cmd.AddCommand(a.vlanListCommand())
	cmd.AddCommand(a.vlanSearchCommand())
	cmd.AddCommand(a.vlanShowCommand())
	cmd.AddCommand(a.vlanUseCommand())
	cmd.AddCommand(a.vlanCreateCommand())
	cmd.AddCommand(a.vlanEditCommand())
	cmd.AddCommand(a.vlanDeleteCommand())
	return cmd
}

func (a *App) vlanListCommand() *cobra.Command {
	var networkView string
	var sortRaw string
	var columnsRaw string
	var refresh bool
	cmd := &cobra.Command{
		Use:               "list [SEARCH]",
		Short:             "List VLANs derived from IPAM networks and containers",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: zoneListArgCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			vlanSort, err := parseVLANSort(sortRaw, cmd.Flags().Changed("sort"))
			if err != nil {
				return err
			}
			columns, err := parseVLANColumns(columnsRaw)
			if err != nil {
				return err
			}
			search := ""
			if len(args) > 0 {
				search = args[0]
			}
			return a.runVLANList(search, networkView, vlanSort, columns, refresh)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view filter")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "refresh VLAN cache before listing")
	addVLANSortFlag(cmd, &sortRaw)
	addVLANColumnsFlag(cmd, &columnsRaw)
	return cmd
}

func (a *App) vlanSearchCommand() *cobra.Command {
	var networkView string
	var sortRaw string
	var columnsRaw string
	var refresh bool
	cmd := &cobra.Command{
		Use:               "search KEYWORD",
		Short:             "Search VLANs by id, name, network view, network, or comment",
		Args:              exactArgsOrUsage(1),
		ValidArgsFunction: completeFlagsAfterArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			vlanSort, err := parseVLANSort(sortRaw, cmd.Flags().Changed("sort"))
			if err != nil {
				return err
			}
			columns, err := parseVLANColumns(columnsRaw)
			if err != nil {
				return err
			}
			return a.runVLANSarch(args[0], networkView, vlanSort, columns, refresh)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view filter")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "refresh VLAN cache before searching")
	addVLANSortFlag(cmd, &sortRaw)
	addVLANColumnsFlag(cmd, &columnsRaw)
	return cmd
}

func (a *App) vlanShowCommand() *cobra.Command {
	var networkView string
	cmd := &cobra.Command{
		Use:               "show VLAN",
		Short:             "Show VLAN details and assigned networks",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.vlanArgCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runVLANShow(args[0], networkView)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view for the VLAN lookup")
	return cmd
}

func (a *App) vlanUseCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "use VLAN",
		Short: "Set the active VLAN for this shell session",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runVLANUse(args[0])
		},
	}
	return cmd
}

func (a *App) vlanCreateCommand() *cobra.Command {
	var comment string
	var networkView string
	cmd := &cobra.Command{
		Use:   "create VLAN_ID NAME",
		Short: "Create a VLAN (unsupported on stock NIOS WAPI)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runVLANCreate(args[0], args[1], networkView, comment)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view for the VLAN")
	cmd.Flags().StringVarP(&comment, "comment", "c", "", "VLAN comment")
	return cmd
}

func (a *App) vlanEditCommand() *cobra.Command {
	var name string
	var comment string
	var networkView string
	cmd := &cobra.Command{
		Use:   "edit VLAN",
		Short: "Edit a VLAN (unsupported on stock NIOS WAPI)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runVLANEdit(args[0], name, comment, networkView)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view for the VLAN")
	cmd.Flags().StringVar(&name, "name", "", "new VLAN name")
	cmd.Flags().StringVarP(&comment, "comment", "c", "", "new VLAN comment")
	return cmd
}

func (a *App) vlanDeleteCommand() *cobra.Command {
	var networkView string
	var skipConfirm bool
	cmd := &cobra.Command{
		Use:   "delete VLAN",
		Short: "Delete a VLAN (unsupported on stock NIOS WAPI)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runVLANDelete(args[0], networkView)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view for the VLAN")
	cmd.Flags().BoolVarP(&skipConfirm, "yes", "y", false, "skip delete confirmation prompt")
	return cmd
}

func (a *App) netViewCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "view", Short: "Manage IPAM network views"}
	var columnsRaw string
	list := &cobra.Command{
		Use:   "list",
		Short: "List IPAM network views",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			columns, err := parseIPAMColumns(columnsRaw, networkViewOutputColumns)
			if err != nil {
				return err
			}
			return a.runNetViewList(columns)
		},
	}
	addIPAMColumnsFlag(list, &columnsRaw, fixedIPAMColumns(networkViewOutputColumns))
	cmd.AddCommand(list)
	return cmd
}

func (a *App) netListCommand() *cobra.Command {
	var networkView string
	var sortRaw string
	var columnsRaw string
	var refresh bool
	cmd := &cobra.Command{
		Use:               "list [SEARCH]",
		Short:             "List IPAM networks and containers",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: zoneListArgCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			netSort, err := parseNetSort(sortRaw, cmd.Flags().Changed("sort"))
			if err != nil {
				return err
			}
			columns, err := parseNetworkColumns(columnsRaw)
			if err != nil {
				return err
			}
			search := ""
			if len(args) > 0 {
				search = args[0]
			}
			return a.runNetList(search, networkView, netSort, columns, refresh)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view filter")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "refresh IPAM cache before listing")
	addNetSortFlag(cmd, &sortRaw)
	addIPAMColumnsFlag(cmd, &columnsRaw, fixedIPAMColumns(networkSelectableOutputColumns))
	return cmd
}

func (a *App) netSearchCommand() *cobra.Command {
	var networkView string
	var sortRaw string
	var columnsRaw string
	var refresh bool
	cmd := &cobra.Command{
		Use:               "search KEYWORD",
		Short:             "Search IPAM networks and containers by type, CIDR, view, or comment",
		Args:              exactArgsOrUsage(1),
		ValidArgsFunction: completeFlagsAfterArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			netSort, err := parseNetSort(sortRaw, cmd.Flags().Changed("sort"))
			if err != nil {
				return err
			}
			columns, err := parseNetworkColumns(columnsRaw)
			if err != nil {
				return err
			}
			return a.runNetSearch(args[0], networkView, netSort, columns, refresh)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view filter")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "refresh IPAM cache before searching")
	addNetSortFlag(cmd, &sortRaw)
	addIPAMColumnsFlag(cmd, &columnsRaw, fixedIPAMColumns(networkSelectableOutputColumns))
	return cmd
}

func (a *App) netShowCommand() *cobra.Command {
	var networkView, columnsRaw string
	cmd := &cobra.Command{
		Use:               "show NETWORK",
		Short:             "Show IPAM network or container details",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.networkArgCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			columns, err := parseIPAMColumns(columnsRaw, networkShowOutputColumns)
			if err != nil {
				return err
			}
			return a.runNetShow(args[0], networkView, columns)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view for the target network")
	addIPAMColumnsFlag(cmd, &columnsRaw, fixedIPAMColumns(networkShowOutputColumns))
	return cmd
}

func (a *App) netAddressCommand() *cobra.Command {
	var networkView, columnsRaw string
	cmd := &cobra.Command{
		Use:               "address IP",
		Short:             "Show IPAM address details",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeFlagsAfterArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			columns, err := parseIPAMColumns(columnsRaw, ipv4AddressOutputColumns)
			if err != nil {
				return err
			}
			return a.runNetAddress(args[0], networkView, columns)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view for the address lookup")
	addIPAMColumnsFlag(cmd, &columnsRaw, fixedIPAMColumns(ipv4AddressOutputColumns))
	return cmd
}

func (a *App) dnsViewCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "view", Short: "Manage active DNS views"}
	cmd.AddCommand(a.dnsViewDiffCommand())
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List DNS views",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			profile, client, err := a.configuredClient()
			if err != nil {
				return err
			}
			params := url.Values{"_return_fields": []string{viewReturnFields}}
			results, err := pagedQuery(client, viewObject, params)
			if err != nil {
				return err
			}
			active := profile.DNSView
			rows := make([]map[string]any, 0, len(results))
			for _, result := range results {
				view := cleanString(result["name"])
				rows = append(rows, map[string]any{"active": view == active, "view": view})
			}
			sort.Slice(rows, func(i, j int) bool {
				return strings.ToLower(fmt.Sprint(rows[i]["view"])) < strings.ToLower(fmt.Sprint(rows[j]["view"]))
			})
			if a.isTableOutput() {
				a.PrintContext()
			}
			return a.emitRows(fmt.Sprintf("DNS Views (%d)", len(rows)), []string{"active", "view"}, rows)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:               "use VIEW",
		Short:             "Set the active DNS view for this shell session",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.dnsViewCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, client, err := a.configuredClient()
			if err != nil {
				return err
			}
			viewNames, err := queryViewNames(client)
			if err != nil {
				return err
			}
			selected, err := matchChoice(args[0], viewNames, "DNS view")
			if err != nil {
				return err
			}
			if err := a.writeSessionView(selected); err != nil {
				return err
			}
			if !a.isTableOutput() {
				return a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, actionRow("use", "VIEW", selected, "", selected, "active DNS view set"))
			}
			a.PrintSuccess("SUCCESS: active DNS view set to " + selected)
			a.PrintNote("This applies to the current shell session only.")
			return nil
		},
	})
	return cmd
}

func (a *App) dnsZoneCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "zone", Short: "Manage authoritative DNS zones"}
	createCmd := &cobra.Command{
		Use:   "create ZONE",
		Short: "Create a DNS zone",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			zoneFormat, _ := cmd.Flags().GetString("format")
			comment, _ := cmd.Flags().GetString("comment")
			nsGroup, _ := cmd.Flags().GetString("ns-group")
			return a.runZoneCreate(args[0], zoneFormat, comment, nsGroup)
		},
	}
	createCmd.Flags().String("format", "FORWARD", "zone format: FORWARD, IPV4, or IPV6")
	createCmd.Flags().String("comment", "", "zone comment")
	createCmd.Flags().String("ns-group", "", "name server group")
	cmd.AddCommand(createCmd)
	var zoneTypeFilter string
	var zoneExclude []string
	var zoneSortRaw string
	var zoneColumnsRaw string
	listCmd := &cobra.Command{
		Use:               "list [SEARCH]",
		Short:             "List DNS zones",
		Annotations:       map[string]string{disableZoneOverrideAnnotation: "true"},
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: zoneListArgCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			formats, err := parseZoneFormats(zoneTypeFilter)
			if err != nil {
				return err
			}
			zoneSort, err := parseZoneSort(zoneSortRaw, cmd.Flags().Changed("sort"))
			if err != nil {
				return err
			}
			zoneColumns, err := parseZoneColumns(zoneColumnsRaw)
			if err != nil {
				return err
			}
			search := ""
			if len(args) > 0 {
				search = args[0]
			}
			profile, client, err := a.configuredClient()
			if err != nil {
				return err
			}
			if a.isTableOutput() {
				a.PrintContext()
			}
			var zones []map[string]any
			if err := a.withSpinner("Loading DNS zones...", func() error {
				var loadErr error
				zones, loadErr = a.cachedZones(profile, client, search)
				return loadErr
			}); err != nil {
				return err
			}
			zones = filterListedZones(zones, formats, zoneExclude)
			applyZoneSort(zones, zoneSort)
			if len(zones) == 0 && a.isTableOutput() {
				a.PrintWarning("No zones found.")
			}
			return a.emitZones(zones, zoneColumns)
		},
	}
	listCmd.Flags().StringVarP(&zoneTypeFilter, "type", "t", "", "zone format filter, comma-separated")
	_ = listCmd.RegisterFlagCompletionFunc("type", zoneFormatFlagCompletion)
	listCmd.Flags().StringArrayVarP(&zoneExclude, "exclude", "e", nil, "exclude zones matching keyword")
	addZoneSortFlag(listCmd, &zoneSortRaw)
	addZoneColumnsFlag(listCmd, &zoneColumnsRaw)
	cmd.AddCommand(listCmd)
	infoCmd := &cobra.Command{
		Use:   "info ZONE",
		Short: "Show DNS zone details",
		Args:  cobra.ExactArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return flagCompletions(cmd, toComplete), cobra.ShellCompDirectiveNoFileComp
			}
			return a.zoneArgCompletion(cmd, args, toComplete)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runZoneInfo(args[0])
		},
	}
	cmd.AddCommand(infoCmd)
	var skipZoneDeleteConfirm bool
	deleteCmd := &cobra.Command{
		Use:   "delete ZONE",
		Short: "Delete a DNS zone",
		Args:  cobra.ExactArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return flagCompletions(cmd, toComplete), cobra.ShellCompDirectiveNoFileComp
			}
			return a.zoneArgCompletion(cmd, args, toComplete)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runZoneDelete(args[0], skipZoneDeleteConfirm)
		},
	}
	deleteCmd.Flags().BoolVarP(&skipZoneDeleteConfirm, "yes", "y", false, "skip delete confirmation")
	cmd.AddCommand(deleteCmd)
	useCmd := &cobra.Command{
		Use:   "use ZONE",
		Short: "Set the active DNS zone for this shell session",
		Args:  cobra.ExactArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return flagCompletions(cmd, toComplete), cobra.ShellCompDirectiveNoFileComp
			}
			return a.zoneArgCompletion(cmd, args, toComplete)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			zone, err := normalizeZoneName(args[0])
			if err != nil {
				return err
			}
			profile := a.defaultConfigValues()
			if err := a.writeSessionZone(zone, profile.Name); err != nil {
				return err
			}
			if !a.isTableOutput() {
				return a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, actionRow("use", "ZONE", zone, zone, "", "active DNS zone set"))
			}
			a.PrintSuccess("SUCCESS: active DNS zone set to " + zone)
			a.PrintNote("This applies to the current shell session and selected profile only.")
			a.PrintNote("For an explicit environment override, run: export " + defaultZoneEnv + "=" + shellQuote(zone))
			return nil
		},
	}
	cmd.AddCommand(useCmd)
	return cmd
}

func (a *App) dnsCreateCommand() *cobra.Command {
	var comment string
	var ttl int
	var noptr bool
	cmd := &cobra.Command{
		Use:   "create TYPE NAME VALUE",
		Short: "Create a DNS record",
		Example: strings.TrimSpace(`ib dns create host app 192.0.2.10 -c "Application host"
ib dns create ptr 192.0.2.10 app.example.com
ib dns create ns child ns1.example.com`),
		Args:              cobra.ExactArgs(3),
		ValidArgsFunction: createArgCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			recordType, err := normalizeRecordTypeArg(args[0])
			if err != nil {
				return err
			}
			value := args[2]
			return a.runDNSCreate(recordType, args[1], value, a.dnsZoneOverride, ttl, noptr, comment)
		},
	}
	cmd.Flags().IntVarP(&ttl, "ttl", "t", -1, "optional record TTL in seconds")
	cmd.Flags().BoolVar(&noptr, "noptr", false, "do not manage PTR records for A/AAAA workflows")
	cmd.Flags().StringVarP(&comment, "comment", "c", "", "record comment")
	return cmd
}
func (a *App) dnsNextIPCommand() *cobra.Command {
	return a.nextIPCommand(a.runDNSNextIP)
}

func (a *App) netNextIPCommand() *cobra.Command {
	var name, start, columnsRaw string
	var columns []string
	cmd := a.nextIPCommand(func(network, view string, num int, exclude []string) error {
		return a.runNextIP(network, view, num, exclude, false, true, columns)
	})
	runCIDR := cmd.RunE
	cmd.Use = "next-ip [NETWORK] [--range NAME]"
	cmd.Short = "Find available IPs in a network, container, or named range"
	cmd.Args = cobra.MaximumNArgs(1)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var err error
		columns, err = parseIPAMColumns(columnsRaw, netNextIPSelectableColumns(cmd))
		if err != nil {
			return err
		}
		if !cmd.Flags().Changed("range") {
			if cmd.Flags().Changed("range-start") {
				return cliError("--range-start requires --range")
			}
			if len(args) != 1 {
				return cliError("specify an IPv4 subnet or --range NAME")
			}
			return runCIDR(cmd, args)
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return cliError("--range requires a name")
		}
		var network string
		if len(args) == 1 {
			network = args[0]
		}
		view, _ := cmd.Flags().GetString("network-view")
		num, _ := cmd.Flags().GetInt("num")
		exclude, _ := cmd.Flags().GetStringArray("exclude")
		return a.runRangeNextIP(name, network, view, start, cmd.Flags().Changed("range-start"), num, exclude, columns)
	}
	cmd.Flags().Lookup("network-view").Usage = "network view for the target network, container, or range"
	cmd.Flags().StringVar(&name, "range", "", "exact name of the target IPv4 range")
	cmd.Flags().StringVar(&start, "range-start", "", "start IP to disambiguate matching ranges")
	_ = cmd.RegisterFlagCompletionFunc("range", a.rangeNameCompletion)
	addIPAMColumnsFlag(cmd, &columnsRaw, netNextIPSelectableColumns)
	return cmd
}

func (a *App) nextIPCommand(run func(string, string, int, []string) error) *cobra.Command {
	var networkView string
	var num int
	var exclude []string
	cmd := &cobra.Command{
		Use:               "next-ip NETWORK",
		Short:             "Find the next available IP in a network or container",
		Annotations:       map[string]string{disableDNSContextAnnotation: "true"},
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.networkArgCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(args[0], networkView, num, exclude)
		},
	}
	a.addNetworkViewFlag(cmd, &networkView, "network view for the target network")
	cmd.Flags().IntVarP(&num, "num", "n", 1, "number of IP addresses to request, 1-20")
	cmd.Flags().StringArrayVarP(&exclude, "exclude", "e", nil, "IP address to exclude from allocation; repeatable")
	return cmd
}

func (a *App) addNetworkViewFlag(cmd *cobra.Command, target *string, usage string) {
	cmd.Flags().StringVar(target, "network-view", "", usage)
	_ = cmd.RegisterFlagCompletionFunc("network-view", a.networkViewFlagCompletion)
}

func (a *App) dnsEditCommand() *cobra.Command {
	var comment string
	var ttl int
	var noptr bool
	cmd := &cobra.Command{
		Use:               "edit TYPE NAME [VALUE]",
		Short:             "Edit an existing DNS record",
		Args:              cobra.RangeArgs(2, 3),
		ValidArgsFunction: a.editArgCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			recordType, err := normalizeRecordTypeArg(args[0])
			if err != nil {
				return err
			}
			recordName := args[1]
			var value *string
			if len(args) == 3 {
				value = &args[2]
			}
			return a.runDNSEdit(recordName, recordType, value, a.dnsZoneOverride, ttl, noptr, comment)
		},
	}
	cmd.Flags().IntVarP(&ttl, "ttl", "t", -1, "optional record TTL in seconds")
	cmd.Flags().BoolVar(&noptr, "noptr", false, "do not manage PTR records for A/AAAA workflows")
	cmd.Flags().StringVarP(&comment, "comment", "c", "", "record comment")
	return cmd
}

func (a *App) dnsListCommand() *cobra.Command {
	var details bool
	var recursive bool
	var typeFilter string
	var exclude []string
	var sortRaw string
	var columnsRaw string
	cmd := &cobra.Command{
		Use:               "list [ZONE]",
		Short:             "List DNS records in a zone",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: a.dnsListArgCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			types, err := parseRecordTypes(typeFilter)
			if err != nil {
				return err
			}
			recordSort, err := parseRecordSort(sortRaw, cmd.Flags().Changed("sort"))
			if err != nil {
				return err
			}
			recordColumns, err := parseRecordColumns(columnsRaw)
			if err != nil {
				return err
			}
			zone := ""
			if len(args) > 0 {
				zone = args[0]
			}
			bareIP, _ := netip.ParseAddr(strings.TrimSpace(zone))
			if bareIP.Is4() {
				zone = netip.PrefixFrom(bareIP, 24).String()
			}
			profile, client, err := a.configuredClient()
			if err != nil {
				return err
			}
			target, err := a.resolveDNSZone(profile, zone)
			if err != nil {
				return err
			}
			// Use the network address consistently for backend lookups and cache keys.
			if prefix, err := netip.ParsePrefix(target); err == nil {
				target = prefix.Masked().String()
			}
			if bareIP.Is4() {
				fmt.Fprintf(a.Stderr, "INFO: No subnet prefix supplied for %s; using %s.\n", bareIP, target)
			}
			var records []TypedRecord
			if err := a.withSpinner("Loading DNS records...", func() error {
				var loadErr error
				records, loadErr = a.listRecordsForZone(profile, client, target, recursive, details)
				return loadErr
			}); err != nil {
				return err
			}
			records = filterListedRecords(records, SearchOptions{Types: types, Exclude: exclude})
			applyRecordSort(records, recordSort)
			if len(records) == 0 && a.isTableOutput() {
				scope := "zone " + target
				if recursive {
					scope += " or child zones"
				}
				a.PrintWarning("No records found in " + scope + ".")
			}
			return a.emitRecordsWithContext(records, true, recordColumns)
		},
	}
	cmd.Flags().BoolVar(&details, "details", false, "load per-record details such as explicit TTLs; slower for large zones")
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", false, "include child authoritative zones")
	cmd.Flags().StringVarP(&typeFilter, "type", "t", "", "record type filter, comma-separated")
	_ = cmd.RegisterFlagCompletionFunc("type", recordTypeFlagCompletion)
	cmd.Flags().StringArrayVarP(&exclude, "exclude", "e", nil, "exclude records matching keyword")
	addRecordSortFlag(cmd, &sortRaw)
	addRecordColumnsFlag(cmd, &columnsRaw)
	return cmd
}

func (a *App) dnsSearchCommand() *cobra.Command {
	var options SearchOptions
	var typeFilter string
	var sortRaw string
	var columnsRaw string
	cmd := &cobra.Command{
		Use:   "search <term>...",
		Short: "Search DNS records by required terms",
		Example: strings.TrimSpace(`ib dns search app
ib dns search ben-dr-vss.net.latrobe.edu.au
ib dns search web prd
ib dns search web --or tst --or dev
ib dns search app -t host
ib dns search app -z example.com
ib dns search app -z example.com -r
ib dns search app --global`),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return nil
			}
			if err := cmd.Usage(); err != nil {
				return err
			}
			return errUsageDisplayed
		},
		ValidArgsFunction: completeFlagsAfterArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			options.Keyword = args[0]
			options.Keywords = append([]string(nil), args...)
			types, err := parseRecordTypes(typeFilter)
			if err != nil {
				return err
			}
			recordSort, err := parseRecordSort(sortRaw, cmd.Flags().Changed("sort"))
			if err != nil {
				return err
			}
			recordColumns, err := parseRecordColumns(columnsRaw)
			if err != nil {
				return err
			}
			options.Types = types
			options.Sort = recordSort
			options.Zone = strings.TrimSpace(a.dnsZoneOverride)
			options.View = strings.TrimSpace(a.dnsViewOverride)
			profile, err := a.loadConfig(true)
			if err != nil {
				return err
			}
			client := a.newClient(profile)
			records, err := a.runDNSSearch(profile, client, options)
			if err != nil {
				return err
			}
			if len(records) == 0 && a.isTableOutput() {
				a.PrintWarning("No records found.")
				a.printRecordTableFooter(true, len(records))
				return nil
			}
			return a.emitRecordsWithContext(records, true, recordColumns)
		},
	}
	cmd.Flags().BoolVarP(&options.CaseSensitive, "case-sensitive", "i", false, "use case-sensitive matching")
	cmd.Flags().BoolVarP(&options.Global, "global", "g", false, "search across the selected DNS view")
	cmd.Flags().BoolVarP(&options.Recursive, "recursive", "r", false, "include child authoritative zones")
	cmd.Flags().BoolVarP(&options.Fuzzy, "fuzzy", "f", false, "enable fuzzy matching")
	cmd.Flags().StringVarP(&typeFilter, "type", "t", "", "record type filter, comma-separated")
	_ = cmd.RegisterFlagCompletionFunc("type", recordTypeFlagCompletion)
	cmd.Flags().StringArrayVar(&options.Any, "any", nil, "require at least one of these terms to match; repeatable (alias: --or)")
	cmd.Flags().StringArrayVar(&options.Any, "or", nil, "alias for --any")
	cmd.Flags().StringArrayVarP(&options.Exclude, "exclude", "e", nil, "exclude records matching keyword")
	addRecordSortFlag(cmd, &sortRaw)
	addRecordColumnsFlag(cmd, &columnsRaw)
	return cmd
}

func addRecordSortFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVarP(target, "sort", "s", "", "sort records by field: name, type, value, zone, ttl, or comment; prefix with - for descending")
	_ = cmd.RegisterFlagCompletionFunc("sort", recordSortFlagCompletion)
}

func addRecordColumnsFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVarP(target, "columns", "C", "", "record output columns, comma-separated")
	_ = cmd.RegisterFlagCompletionFunc("columns", recordColumnFlagCompletion)
}

func addZoneSortFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVarP(target, "sort", "s", "", "sort zones by field: zone, view, format, ns_group, or comment; prefix with - for descending")
	_ = cmd.RegisterFlagCompletionFunc("sort", zoneSortFlagCompletion)
}

func addZoneColumnsFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVarP(target, "columns", "C", "", "zone output columns, comma-separated")
	_ = cmd.RegisterFlagCompletionFunc("columns", zoneColumnFlagCompletion)
}

func addNetSortFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVarP(target, "sort", "s", "", "sort networks by field: network, type, network_view, assigned_vlan, assigned_vlan_name, or comment; prefix with - for descending")
	_ = cmd.RegisterFlagCompletionFunc("sort", netSortFlagCompletion)
}

func fixedIPAMColumns(columns []string) func(*cobra.Command) []string {
	return func(*cobra.Command) []string { return columns }
}

func netNextIPSelectableColumns(cmd *cobra.Command) []string {
	if cmd.Flags().Changed("range") {
		return rangeNextIPColumns
	}
	return netCIDRNextIPSelectableColumns
}

func addIPAMColumnsFlag(cmd *cobra.Command, target *string, allowed func(*cobra.Command) []string) {
	fields := allowed(cmd)
	cmd.Flags().StringVarP(target, "columns", "C", "", "output columns, comma-separated (e.g. "+strings.Join(fields[:2], ",")+")")
	cmd.Flags().StringVar(target, "column", "", "alias for --columns")
	complete := func(cmd *cobra.Command, _ []string, prefix string) ([]string, cobra.ShellCompDirective) {
		return ipamColumnCompletions(prefix, allowed(cmd)), cobra.ShellCompDirectiveNoFileComp
	}
	_ = cmd.RegisterFlagCompletionFunc("columns", complete)
	_ = cmd.RegisterFlagCompletionFunc("column", complete)
}

func addVLANSortFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVarP(target, "sort", "s", "", "sort VLANs by field: vlan_id, name, parent, network_view, networks, or comment; prefix with - for descending")
	_ = cmd.RegisterFlagCompletionFunc("sort", vlanSortFlagCompletion)
}

func addVLANColumnsFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVarP(target, "columns", "C", "", "VLAN output columns, comma-separated")
	_ = cmd.RegisterFlagCompletionFunc("columns", vlanColumnFlagCompletion)
}

func (a *App) dnsDeleteCommand() *cobra.Command {
	var skipConfirm bool
	cmd := &cobra.Command{
		Use:               "delete TYPE NAME [ZONE]",
		Short:             "Delete a DNS record by type and name",
		Args:              cobra.RangeArgs(2, 3),
		ValidArgsFunction: a.existingRecordArgCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			recordType, err := normalizeRecordTypeArg(args[0])
			if err != nil {
				return err
			}
			if recordType == "ns" {
				zone := ""
				if len(args) > 2 {
					zone = args[2]
				}
				return a.runDNSDelete(recordType, args[1], zone, skipConfirm)
			}
			zone := ""
			if len(args) > 2 {
				zone = args[2]
			}
			return a.runDNSDelete(recordType, args[1], zone, skipConfirm)
		},
	}
	cmd.Flags().BoolVarP(&skipConfirm, "yes", "y", false, "skip delete confirmation prompt")
	return cmd
}

func (a *App) configuredClient() (Profile, *WapiClient, error) {
	profile, err := a.loadConfig(true)
	if err != nil {
		return Profile{}, nil, err
	}
	return profile, a.newClient(profile), nil
}

func normalizeRecordTypeArg(raw string) (string, error) {
	recordType := strings.ToLower(strings.TrimSpace(raw))
	spec, ok := recordTypes[recordType]
	if !ok || spec.ReadOnly {
		return "", cliError("unsupported record type %q. Supported: %s", raw, strings.Join(supportedWritableRecordTypes(), ", "))
	}
	return recordType, nil
}

func (a *App) runConfigOverview() error {
	merged, err := a.readMergedConfig(false)
	if err != nil {
		return err
	}
	if len(merged.Profiles) == 0 {
		if !a.isTableOutput() {
			return a.emitRows("Infoblox Profiles (0)", configProfileFields(), []map[string]any{})
		}
		a.printConfigEmptyState()
		return nil
	}
	if err := a.listProfiles(); err != nil {
		return err
	}
	a.printConfigActions()
	return nil
}

func (a *App) listProfiles() error {
	merged, err := a.readMergedConfig(false)
	if err != nil {
		return err
	}
	if len(merged.Profiles) == 0 {
		if a.isTableOutput() {
			a.PrintWarning("No profiles configured. Run: ib config new [PROFILE]")
			return nil
		}
		return a.emitRows("Infoblox Profiles (0)", configProfileFields(), []map[string]any{})
	}
	names := make([]string, 0, len(merged.Profiles))
	for name := range merged.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := make([]map[string]any, 0, len(names))
	for _, name := range names {
		profile := merged.Profiles[name]
		location := merged.ProfileLocations[name]
		rows = append(rows, map[string]any{
			"profile":      name,
			"scope":        string(location.Scope),
			"default":      name == merged.DefaultProfile,
			"username":     profile.Username,
			"server":       profile.Server,
			"read_server":  profile.ReadServer,
			"wapi_version": profile.WAPIVersion,
			"verify_ssl":   profile.VerifySSL,
			"dns_view":     profile.DNSView,
			"default_zone": profile.DefaultZone,
		})
	}
	fields := configProfileFields()
	if err := a.emitConfigProfileRows(fmt.Sprintf("Infoblox Profiles (%d)", len(rows)), fields, rows); err != nil {
		return err
	}
	if a.isTableOutput() {
		fmt.Fprintln(a.Stdout)
		fmt.Fprintln(a.Stdout, renderTable("Config Metadata", []string{"Field", "Value"}, configMetadataTableRows(merged)))
	}
	return nil
}

func configProfileFields() []string {
	return []string{"profile", "scope", "default", "username", "server", "read_server", "wapi_version", "verify_ssl", "dns_view", "default_zone"}
}

func (a *App) emitConfigProfileRows(title string, fields []string, rows []map[string]any) error {
	if !a.isTableOutput() {
		return a.emitRows(title, fields, rows)
	}
	displayRows := make([][]string, 0, len(rows))
	rowStyles := map[int]lipgloss.Style{}
	cellStyles := map[tableCellPosition]lipgloss.Style{}
	for rowIndex, row := range rows {
		if profileRowIsActive(row) {
			rowStyles[rowIndex] = activeTableRowStyle
		}
		display := make([]string, 0, len(fields))
		for colIndex, field := range fields {
			value := stringify(row[field])
			if field == "scope" && strings.EqualFold(strings.TrimSpace(value), string(globalConfigScope)) {
				cellStyles[tableCellPosition{row: rowIndex, col: colIndex}] = globalScopeCellStyle
			}
			display = append(display, value)
		}
		displayRows = append(displayRows, display)
	}
	fmt.Fprintln(a.Stdout, renderTableWithStyles(title, titleCaseFields(fields), displayRows, rowStyles, cellStyles))
	return nil
}

func configMetadataTableRows(merged mergedConfigData) [][]string {
	settings := merged.Settings.complete()
	rows := [][]string{
		{"metadata_source", string(merged.SettingsLocation.Scope)},
		{"config_file", merged.SettingsLocation.File},
		{"default_profile", merged.DefaultProfile},
		{configCacheTTLKey, strconv.Itoa(settings.CacheTTLSeconds)},
		{configDNSSearchWorkerLimitKey, strconv.Itoa(settings.DNSSearchWorkerLimit)},
		{configDNSSearchPrimaryReadPercentKey, strconv.Itoa(settings.DNSSearchPrimaryReadPercent)},
		{configRecordsCacheSWRKey, strconv.Itoa(settings.RecordsCacheSWRSeconds)},
		{configMaxBackgroundWorkerWaitKey, strconv.Itoa(settings.MaxBackgroundWorkerWaitSeconds)},
		{configCompletionCachePrefetchKey, strconv.FormatBool(settings.CompletionCachePrefetch)},
		{configAuditLoggingEnabledKey, strconv.FormatBool(settings.AuditLoggingEnabled)},
		{configAuditLoggingMethodKey, settings.AuditLogMethod},
		{configAuditLogFileKey, settings.AuditLogFile},
	}
	if settings.GlobalGroup != "" {
		rows = append(rows, []string{configGlobalGroupKey, settings.GlobalGroup})
	}
	return rows
}

func profileRowIsActive(row map[string]any) bool {
	active, ok := row["default"].(bool)
	return ok && active
}

func (a *App) useProfile(profileName string) error {
	selected, err := normalizeProfileName(profileName)
	if err != nil {
		return err
	}
	merged, err := a.readMergedConfig(false)
	if err != nil {
		return err
	}
	location, ok := merged.ProfileLocations[selected]
	if !ok {
		return cliError("profile %q does not exist", selected)
	}
	a.useConfigLocation(a.localConfigLocation())
	defaultProfile, profiles, settings, err := a.readLocalConfigForUse()
	if err != nil {
		return err
	}
	if location.Scope == localConfigScope {
		if _, ok := profiles[selected]; !ok {
			return cliError("profile %q does not exist in local config %s", selected, a.LocalConfigFile)
		}
		defaultProfile = selected
		if err := a.writeConfigProfilesWithSettings(defaultProfile, profiles, settings); err != nil {
			return err
		}
	} else {
		defaultProfile = selected
		if err := a.writeConfigProfilesWithExternalDefault(defaultProfile, profiles, settings); err != nil {
			return err
		}
	}
	if !a.isTableOutput() {
		return a.emitObject("Action", []string{"status", "action", "profile", "default", "message"}, map[string]any{
			"status": "success", "action": "use", "profile": selected, "default": true, "message": "default profile set",
		})
	}
	a.PrintSuccess("SUCCESS: default profile set to '" + selected + "'.")
	return nil
}

func (a *App) readLocalConfigForUse() (string, map[string]Profile, ConfigSettings, error) {
	settings := defaultConfigSettings()
	defaultProfile := defaultProfileName
	profiles := map[string]Profile{}
	if _, err := os.Stat(a.ConfigFile); err != nil {
		if os.IsNotExist(err) {
			return defaultProfile, profiles, settings, nil
		}
		return "", nil, ConfigSettings{}, err
	}
	loadedDefault, loadedProfiles, _, err := a.readConfigProfiles(false)
	if err != nil {
		return "", nil, ConfigSettings{}, err
	}
	loadedSettings, _, err := a.readConfigSettings()
	if err != nil {
		return "", nil, ConfigSettings{}, err
	}
	if len(loadedProfiles) > 0 {
		profiles = loadedProfiles
	}
	return loadedDefault, profiles, loadedSettings, nil
}

func (a *App) deleteProfile(profileName string) error {
	a.useConfigLocation(a.localConfigLocation())
	selected, err := normalizeProfileName(profileName)
	if err != nil {
		return err
	}
	defaultProfile, profiles, _, err := a.readConfigProfiles(false)
	if err != nil {
		return err
	}
	if _, ok := profiles[selected]; !ok {
		return cliError("profile %q does not exist", selected)
	}
	deletedProfile := profiles[selected]
	settings, _, err := a.readConfigSettings()
	if err != nil {
		settings = defaultConfigSettings()
	}
	scope := a.activeConfigScopeName()
	if selected == defaultProfile {
		return cliError("cannot delete default profile %q. Run: ib config use OTHER_PROFILE", selected)
	}
	delete(profiles, selected)
	if err := a.writeConfigProfilesPreservingDefault(defaultProfile, profiles, settings); err != nil {
		return err
	}
	if err := a.clearProfileCache(selected); err != nil {
		return err
	}
	a.auditConfigProfileDelete(settings, deletedProfile, scope)
	if !a.isTableOutput() {
		return a.emitObject("Action", []string{"status", "action", "profile", "default", "message"}, map[string]any{
			"status": "success", "action": "delete", "profile": selected, "default": false, "message": "profile deleted and cache cleared",
		})
	}
	a.PrintSuccess("SUCCESS: profile '" + selected + "' deleted and cache cleared.")
	return nil
}

func (a *App) saveConfigInteractive(profileName string, create bool, makeDefault bool, globalConfig bool) error {
	autoGlobalEdit, err := a.useConfigLocationForInteractiveConfig(profileName, create, globalConfig)
	if err != nil {
		return err
	}
	defaultProfile := defaultProfileName
	profiles := map[string]Profile{}
	settings := defaultConfigSettings()
	if _, err := os.Stat(a.ConfigFile); err == nil {
		loadedDefault, loadedProfiles, _, err := a.readConfigProfiles(true)
		if err != nil {
			return err
		}
		defaultProfile, profiles = loadedDefault, loadedProfiles
		loadedSettings, _, err := a.readConfigSettings()
		if err != nil {
			return err
		}
		settings = loadedSettings
	}

	selected := profileName
	a.printConfigureIntro(create, selected)
	step := 1
	if selected == "" && create {
		selected, err = a.gum.Input("Profile name", "", false)
		if err != nil {
			return err
		}
	}
	if selected == "" {
		selected = defaultProfile
	}
	selected, err = normalizeProfileName(selected)
	if err != nil {
		return err
	}
	if create {
		if _, ok := profiles[selected]; ok {
			return cliError("profile %q already exists", selected)
		}
	} else {
		if _, ok := profiles[selected]; !ok {
			return cliError("profile %q does not exist", selected)
		}
	}
	if globalConfig {
		a.printConfigureStep(step, "Global Access", "Linux group allowed to read /etc/ib/config and /etc/ib/key.")
		step++
		group, err := a.promptGlobalConfigGroup(settings.GlobalGroup)
		if err != nil {
			return err
		}
		settings.GlobalGroup = group
	}
	detailsStartStep := step

	for {
		// Do not write partial profile updates when validation fails. The user can
		// retry the same flow until the primary connection and selected defaults
		// all validate successfully.
		err := a.saveConfigInteractiveDetails(selected, defaultProfile, profiles, makeDefault, detailsStartStep, settings)
		if err == nil {
			return nil
		}
		if autoGlobalEdit && configPermissionError(err) {
			a.warnGlobalConfigEditPermission()
			return err
		}
		if configInputCanceled(err) {
			return err
		}
		if retry := a.promptConfigRetry(err); !retry {
			return err
		}
	}
}

func (a *App) useConfigLocationForInteractiveConfig(profileName string, create bool, globalConfig bool) (bool, error) {
	if globalConfig {
		if !globalConfigSupported() {
			return false, cliError("--global-config is only supported on Linux")
		}
		if err := requireGlobalConfigRoot(); err != nil {
			return false, err
		}
		a.useConfigLocation(a.globalConfigLocation())
		return false, nil
	}
	if create {
		a.useConfigLocation(a.localConfigLocation())
		return false, nil
	}

	merged, err := a.readMergedConfig(false)
	if err != nil {
		return false, err
	}
	selected := strings.TrimSpace(profileName)
	if selected == "" {
		selected = merged.DefaultProfile
	}
	if selected != "" {
		normalized, err := normalizeProfileName(selected)
		if err != nil {
			return false, err
		}
		if location, ok := merged.ProfileLocations[normalized]; ok && location.Scope == globalConfigScope {
			a.activateConfigLocation(location, merged.FileData[location.Scope].Settings)
			return true, nil
		}
	}

	a.useConfigLocation(a.localConfigLocation())
	return false, nil
}

func configPermissionError(err error) bool {
	return err != nil && os.IsPermission(err)
}

func (a *App) warnGlobalConfigEditPermission() {
	a.PrintWarning("WARNING: cannot edit global config " + a.ConfigFile + ": permission denied. Re-run with sudo or ask an administrator.")
}

func (a *App) saveConfigInteractiveDetails(selected string, defaultProfile string, profiles map[string]Profile, makeDefault bool, startStep int, settings ConfigSettings) error {
	step := startStep
	current := profiles[selected].complete()
	a.printConfigureStep(step, "Infoblox Endpoint", "Enter the Grid Master URL; the WAPI suffix is normalized automatically.")
	step++
	server, verifySSL, tlsFingerprint, err := a.promptReachableServer(current.Server, firstNonZero(current.Timeout, defaultTimeoutSeconds))
	if err != nil {
		return err
	}
	wapiDefault := firstNonEmpty(current.WAPIVersion, defaultWAPIVersion)
	versionProbe := Profile{
		Name:           selected,
		Server:         server,
		VerifySSL:      verifySSL,
		TLSFingerprint: tlsFingerprint,
		Timeout:        firstNonZero(current.Timeout, defaultTimeoutSeconds),
	}.complete()
	preLoginWAPIDetected := false
	if detected, err := a.detectWAPIVersion(versionProbe); err == nil {
		wapiDefault = detected
		preLoginWAPIDetected = true
		a.printConfigureInfo("INFO: detected WAPI version " + detected + ".")
	} else {
		a.printConfigureInfo("INFO: could not auto-detect WAPI version; using " + wapiDefault + " as the default: " + wapiVersionDetectionSummary(err))
	}
	a.printConfigureStep(step, "Credentials", "Username and password are required; the password is encrypted before it is written.")
	step++
	credentialProbe := Profile{
		Name:           selected,
		Server:         server,
		WAPIVersion:    wapiDefault,
		DNSView:        firstNonEmpty(current.DNSView, "default"),
		VerifySSL:      verifySSL,
		TLSFingerprint: tlsFingerprint,
		Timeout:        firstNonZero(current.Timeout, defaultTimeoutSeconds),
	}.complete()
	username, password, err := a.promptValidatedCredentials(credentialProbe, current)
	if err != nil {
		return err
	}
	authenticatedVersionProbe := credentialProbe
	authenticatedVersionProbe.Username = username
	authenticatedVersionProbe.Password = password
	if detected, err := a.detectAuthenticatedWAPIVersion(authenticatedVersionProbe); err == nil {
		if !preLoginWAPIDetected || detected != wapiDefault {
			wapiDefault = detected
			a.printConfigureInfo("INFO: detected WAPI version " + detected + " after login.")
		}
	} else if !preLoginWAPIDetected {
		a.printConfigureInfo("INFO: could not auto-detect WAPI version after login; keeping " + wapiDefault + ": " + wapiVersionDetectionSummary(err))
	}
	a.printConfigureStep(step, "WAPI", "Confirm the auto-detected WAPI version before testing the connection.")
	step++
	wapiVersion, err := a.gum.Input("WAPI version", wapiDefault, false)
	if err != nil {
		return err
	}
	probe := Profile{
		Name:           selected,
		Server:         server,
		Username:       username,
		Password:       password,
		WAPIVersion:    wapiVersion,
		DNSView:        firstNonEmpty(current.DNSView, "default"),
		VerifySSL:      verifySSL,
		TLSFingerprint: tlsFingerprint,
		Timeout:        firstNonZero(current.Timeout, defaultTimeoutSeconds),
	}.complete()
	a.printConfigureStep(step, "Connection Test", "The profile is tested before any changes are saved.")
	step++
	a.printConfigureNote("Checking Infoblox credentials and WAPI access...")
	if err := a.withSpinner("Testing Infoblox connection...", func() error {
		return a.testConnection(probe)
	}); err != nil {
		return err
	}
	a.printConfigureSuccess("SUCCESS: Infoblox connection test passed.")

	a.printConfigureStep(step, "Read Endpoint", "Automatically test Grid Master Candidates for read-only GET routing.")
	step++
	// read_server is saved only after a direct read-only GET probe succeeds.
	// Otherwise leaving it blank keeps every request on the primary server.
	readServer, readServerVerifySSL, readTLSFingerprint, _ := a.promptReadServer(probe, current.ReadServer)
	probe.ReadServer = readServer
	probe.ReadServerVerifySSL = readServerVerifySSL
	probe.ReadTLSFingerprint = readTLSFingerprint
	probe.readServerVerifySSLSet = true
	a.printConfigureStep(step, "DNS View", "Pick the default DNS view for DNS commands.")
	step++
	dnsView := current.DNSView
	if dnsView == "" {
		dnsView = "default"
	}
	if viewNames, err := queryViewNames(a.newClient(probe)); err == nil && len(viewNames) > 0 {
		if len(viewNames) == 1 {
			dnsView = viewNames[0]
			a.printConfigureInfo("INFO: only one DNS view found; using " + dnsView + ".")
		} else {
			selectedView, err := a.gum.ListFilter("Default DNS View", viewNames, dnsView, "view")
			if err != nil {
				return err
			}
			dnsView = selectedView
		}
	} else {
		dnsView, err = a.gum.Input("Default DNS View", dnsView, false)
		if err != nil {
			return err
		}
	}
	probe.DNSView = dnsView

	a.printConfigureStep(step, "Default DNS Zone", "Pick the default forward primary zone for DNS commands.")
	step++
	defaultZone := a.promptDefaultZone(probe, current.DefaultZone)

	a.printConfigureStep(step, "Audit Logging", "Choose whether successful create, edit, and delete actions are logged.")
	step++
	settings, err = a.promptAuditLoggingSettings(settings)
	if err != nil {
		return err
	}

	oldProfile, profileExists := profiles[selected]
	savedProfile := Profile{
		Name:                   selected,
		Server:                 server,
		ReadServer:             readServer,
		ReadServerVerifySSL:    readServerVerifySSL,
		ReadTLSFingerprint:     readTLSFingerprint,
		readServerVerifySSLSet: true,
		Username:               username,
		Password:               password,
		WAPIVersion:            wapiVersion,
		DNSView:                dnsView,
		DefaultZone:            defaultZone,
		VerifySSL:              verifySSL,
		TLSFingerprint:         tlsFingerprint,
		Timeout:                probe.Timeout,
	}.complete()
	profiles[selected] = savedProfile
	if makeDefault || len(profiles) == 1 {
		defaultProfile = selected
	}
	if err := a.writeConfigProfilesPreservingDefault(defaultProfile, profiles, settings); err != nil {
		return err
	}
	if profileExists {
		a.auditConfigProfileEdit(settings, oldProfile, savedProfile)
	} else {
		a.auditConfigProfileCreate(settings, savedProfile, a.activeConfigScopeName())
	}
	isDefault := defaultProfile == selected
	if a.isTableOutput() {
		a.printConfigureSummary(savedProfile, isDefault)
	} else if isDefault {
		a.PrintSuccess("SUCCESS: profile '" + selected + "' saved and set as default.")
	} else {
		a.PrintSuccess("SUCCESS: profile '" + selected + "' saved.")
	}
	return nil
}

func (a *App) promptAuditLoggingSettings(settings ConfigSettings) (ConfigSettings, error) {
	settings = settings.complete()
	enabled, err := a.gum.Confirm("Enable audit logging?", settings.AuditLoggingEnabled)
	if err != nil {
		return settings, err
	}
	settings.AuditLoggingEnabled = enabled
	settings.auditLoggingEnabledSet = true
	if !enabled {
		return settings, nil
	}
	methodChoices := supportedAuditLogMethods()
	method := settings.AuditLogMethod
	if !containsString(methodChoices, method) {
		method = defaultAuditLogMethod()
	}
	for {
		selectedMethod, err := a.promptAuditLoggingMethod(methodChoices, method)
		if err != nil {
			return settings, err
		}
		settings.AuditLogMethod = selectedMethod
		if selectedMethod != auditLogMethodFile {
			return settings, nil
		}
		path, backToMethod, err := a.promptAuditLogFile(settings.AuditLogFile)
		if err != nil {
			return settings, err
		}
		if backToMethod {
			method = selectedMethod
			continue
		}
		settings.AuditLogFile = path
		return settings, nil
	}
}

func (a *App) promptAuditLoggingMethod(choices []string, defaultValue string) (string, error) {
	if len(choices) == 0 {
		return "", cliError("no audit logging methods available")
	}
	selected := defaultValue
	if !containsString(choices, selected) {
		selected = choices[0]
	}
	if a.gum != nil && a.gum.interactive() {
		options := make([]huh.Option[string], 0, len(choices))
		for _, choice := range choices {
			option := huh.NewOption(choice, choice)
			if choice == selected {
				option = option.Selected(true)
			}
			options = append(options, option)
		}
		form := huh.NewForm(
			huh.NewGroup(
				huh.NewSelect[string]().
					Title(gumPromptIndent + "Audit logging method").
					Options(options...).
					Value(&selected).
					Height(len(options) + 2),
			),
		).
			WithInput(a.Stdin).
			WithOutput(a.Stdout)
		if err := form.Run(); err != nil {
			if errors.Is(err, huh.ErrUserAborted) {
				return "", cliError("input canceled")
			}
			return "", err
		}
		return selected, nil
	}
	if a.gum == nil {
		return "", cliError("audit logging method prompt is unavailable")
	}
	return a.gum.fallbackChoose(gumPromptIndent+"Audit logging method", choices, selected)
}

func (a *App) promptAuditLogFile(currentPath string) (string, bool, error) {
	a.printConfigureWarning("WARNING: file audit logging uses a writable log file. Users with write access can modify or remove entries; syslog or Windows Event Log is usually stronger for audit trails.")
	continueWithFile, err := a.gum.Confirm("Continue with file audit logging?", false)
	if err != nil {
		return "", false, err
	}
	if !continueWithFile {
		return "", true, nil
	}
	defaultPath := strings.TrimSpace(currentPath)
	if defaultPath == "" {
		defaultPath = a.defaultAuditLogFile()
	}
	for {
		path, err := a.gum.Input("Audit log file", defaultPath, false)
		if err != nil {
			return "", false, err
		}
		path = strings.TrimSpace(path)
		if path == "" {
			path = defaultPath
		}
		if err := a.testAuditLogFileWritable(path); err != nil {
			a.printConfigureWarning("WARNING: audit log file is not writable: " + err.Error())
			retry, retryErr := a.gum.Confirm("Choose a different audit log file?", true)
			if retryErr != nil {
				return "", false, retryErr
			}
			if retry {
				defaultPath = path
				continue
			}
			return "", true, nil
		}
		return path, false, nil
	}
}

func (a *App) promptGlobalConfigGroup(currentGroup string) (string, error) {
	for {
		group, err := a.gum.Input("Linux group", currentGroup, false)
		if err != nil {
			return "", err
		}
		if a.gum.inputExhausted() {
			return "", cliError("input canceled: standard input is unavailable")
		}
		group = strings.TrimSpace(group)
		if group == "" {
			a.PrintWarning("WARNING: Linux group is required for global config access.")
			continue
		}
		group, err = a.prepareGlobalConfigGroup(group)
		if err == nil {
			return group, nil
		}
		a.PrintWarning("WARNING: " + err.Error())
	}
}

func (a *App) promptConfigRetry(err error) bool {
	if a.gum == nil || a.gum.inputExhausted() {
		return false
	}
	if isConnectionTestFailure(err) {
		return a.promptConnectionTestRetry(err)
	}
	a.PrintWarning("Configuration failed: " + configRetryErrorMessage(err))
	retry, retryErr := a.gum.Confirm("Try entering the details again", true)
	if retryErr != nil {
		return false
	}
	return retry
}

func configRetryErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimPrefix(err.Error(), "ERROR: ")
}

func configInputCanceled(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "input canceled")
}

type connectionTestError struct {
	err error
}

func (e *connectionTestError) Error() string {
	return "Infoblox connection test failed: " + e.err.Error()
}

func (e *connectionTestError) Unwrap() error {
	return e.err
}

func isConnectionTestFailure(err error) bool {
	var target *connectionTestError
	return errors.As(err, &target)
}

func firstNonZero(values ...int) int {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}

func (a *App) promptValidatedCredentials(base Profile, current Profile) (string, string, error) {
	usernameDefault := current.Username
	passwordLabel := "Password"
	allowPasswordBlank := current.Password != ""
	if allowPasswordBlank {
		passwordLabel = "Password (leave blank to keep current)"
	}
	for {
		username, err := a.gum.Input("Username", usernameDefault, false)
		if err != nil {
			return "", "", err
		}
		password, err := a.gum.Input(passwordLabel, "", true)
		if err != nil {
			return "", "", err
		}
		if password == "" && allowPasswordBlank {
			password = current.Password
		}
		if username == "" || password == "" {
			a.printConfigureWarning("WARNING: username and password are required.")
			usernameDefault = username
			continue
		}
		probe := base
		probe.Username = username
		probe.Password = password
		if err := a.validateCredentials(probe); err != nil {
			if summary, ok := credentialValidationSummary(err); ok {
				a.printConfigureWarning("WARNING: login failed: " + summary + ".")
				usernameDefault = username
				continue
			}
			return "", "", &connectionTestError{err: err}
		}
		a.printConfigureInfo("INFO: Infoblox login succeeded.")
		return username, password, nil
	}
}

func (a *App) validateCredentials(profile Profile) error {
	client := a.newClient(profile)
	params := url.Values{"_return_fields": []string{"name"}, "_max_results": []string{"1"}}
	_, err := client.Request(http.MethodGet, gridObject, params, nil)
	return err
}

func credentialValidationSummary(err error) (string, bool) {
	var wapiErr *WapiError
	if !errors.As(err, &wapiErr) {
		return "", false
	}
	switch wapiErr.Status {
	case http.StatusUnauthorized:
		return "Infoblox rejected the username or password (HTTP 401)", true
	case http.StatusForbidden:
		return "Infoblox authenticated the user but denied access (HTTP 403)", true
	default:
		return "", false
	}
}

func wapiVersionDetectionSummary(err error) string {
	var wapiErr *WapiError
	if errors.As(err, &wapiErr) {
		switch wapiErr.Status {
		case http.StatusUnauthorized:
			return "schema discovery requires authentication (HTTP 401)"
		case http.StatusForbidden:
			return "schema discovery was denied (HTTP 403)"
		}
	}
	return err.Error()
}

func (a *App) testConnection(profile Profile) error {
	client := a.newClient(profile)
	params := url.Values{"_return_fields": []string{"name"}, "_max_results": []string{"1"}}
	_, err := client.Request(http.MethodGet, gridObject, params, nil)
	if err != nil {
		return &connectionTestError{err: err}
	}
	return nil
}

func (a *App) detectWAPIVersion(profile Profile) (string, error) {
	return a.detectWAPIVersionWithAuth(profile, false)
}

func (a *App) detectAuthenticatedWAPIVersion(profile Profile) (string, error) {
	return a.detectWAPIVersionWithAuth(profile, true)
}

func (a *App) detectWAPIVersionWithAuth(profile Profile, authenticate bool) (string, error) {
	// Schema discovery is available from old WAPI versions and returns the
	// server's supported_versions list, so probe v1.0 before asking the user
	// which final version to store.
	probe := profile.complete()
	probe.WAPIVersion = "v1.0"
	client := a.newClient(probe)
	request := client.RequestUnauthenticated
	if authenticate {
		request = client.Request
	}
	response, err := request(http.MethodGet, "", url.Values{"_schema": []string{"1"}}, nil)
	if err != nil {
		return "", err
	}
	if version, ok := highestWAPIVersionFromSchema(response); ok {
		return version, nil
	}
	return "", cliError("schema response did not include supported WAPI versions")
}

func highestWAPIVersionFromSchema(response any) (string, bool) {
	payload, ok := response.(map[string]any)
	if !ok {
		return "", false
	}
	return highestWAPIVersion(versionStrings(payload["supported_versions"]))
}

func versionStrings(value any) []string {
	switch typed := value.(type) {
	case []any:
		versions := make([]string, 0, len(typed))
		for _, item := range typed {
			if version := strings.TrimSpace(fmt.Sprint(item)); version != "" && version != "<nil>" {
				versions = append(versions, version)
			}
		}
		return versions
	case []string:
		return typed
	case string:
		return strings.FieldsFunc(typed, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\n' || r == '\t'
		})
	default:
		return nil
	}
}

func highestWAPIVersion(versions []string) (string, bool) {
	var best string
	var bestParts []int
	for _, version := range versions {
		normalized, parts, ok := parseWAPIVersion(version)
		if !ok {
			continue
		}
		if best == "" || compareWAPIVersionParts(parts, bestParts) > 0 {
			best = normalized
			bestParts = parts
		}
	}
	return best, best != ""
}

func parseWAPIVersion(version string) (string, []int, bool) {
	cleaned := strings.TrimSpace(version)
	cleaned = strings.TrimPrefix(cleaned, "/")
	cleaned = strings.TrimPrefix(cleaned, "v")
	cleaned = strings.TrimPrefix(cleaned, "V")
	if cleaned == "" {
		return "", nil, false
	}
	pieces := strings.Split(cleaned, ".")
	parts := make([]int, 0, len(pieces))
	for _, piece := range pieces {
		if piece == "" {
			return "", nil, false
		}
		part, err := strconv.Atoi(piece)
		if err != nil || part < 0 {
			return "", nil, false
		}
		parts = append(parts, part)
	}
	return "v" + cleaned, parts, true
}

func compareWAPIVersionParts(left, right []int) int {
	maxLen := len(left)
	if len(right) > maxLen {
		maxLen = len(right)
	}
	for i := 0; i < maxLen; i++ {
		leftPart := 0
		if i < len(left) {
			leftPart = left[i]
		}
		rightPart := 0
		if i < len(right) {
			rightPart = right[i]
		}
		if leftPart > rightPart {
			return 1
		}
		if leftPart < rightPart {
			return -1
		}
	}
	return 0
}

func (a *App) promptReadServer(profile Profile, _ string) (string, bool, string, bool) {
	candidates, disabled, err := gcmReadServers(a.newClient(profile))
	if err != nil {
		a.printConfigureInfo("INFO: could not discover Grid Master Candidates; read queries will use the primary server: " + err.Error())
		return "", true, "", true
	}
	if len(disabled) > 0 {
		for _, host := range disabled {
			a.printConfigureInfo("INFO: Grid Master Candidate " + host + " has Read-Only API disabled and will not be used.")
		}
	}
	if len(candidates) == 0 {
		a.printConfigureInfo("INFO: no usable Grid Master Candidate found; read queries will use the primary server.")
		return "", true, "", true
	}
	declined := false
	for _, candidate := range candidates {
		readServerVerifySSL, readTLSFingerprint, ok := a.promptReadServerTLS(candidate, profile.Timeout)
		if !ok {
			continue
		}
		if err := a.testReadServer(profile, candidate, readServerVerifySSL, readTLSFingerprint); err != nil {
			a.printConfigureInfo("INFO: Grid Master Candidate " + candidate + " failed read-only API probe and will not be used: " + err.Error())
			continue
		}
		useCandidate, err := a.gum.Confirm("Use "+candidate+" for read-only DNS queries?", true)
		if err != nil {
			return "", true, "", true
		}
		if !useCandidate {
			declined = true
			a.printConfigureInfo("INFO: Grid Master Candidate " + candidate + " was not selected; checking the next candidate.")
			continue
		}
		a.printConfigureInfo("INFO: read-only GET requests will use Grid Master Candidate " + candidate + ".")
		return candidate, readServerVerifySSL, readTLSFingerprint, true
	}
	if declined {
		a.printConfigureInfo("INFO: no Grid Master Candidate was selected; read queries will use the primary server.")
		return "", true, "", true
	}
	a.printConfigureInfo("INFO: no Grid Master Candidate passed read-only API probe; read queries will use the primary server.")
	return "", true, "", true
}

func (a *App) promptReadServerTLS(readServer string, timeoutSeconds int) (bool, string, bool) {
	verifySSL, err := a.validateServerReachability(readServer, timeoutSeconds)
	if err == nil {
		return verifySSL, "", true
	}
	if certErr, ok := err.(*untrustedTLSCertificateError); ok {
		a.printUntrustedCertificate(certErr)
		trust, promptErr := a.gum.Confirm("Trust this Grid Master Candidate HTTPS certificate for read-only queries?", false)
		if promptErr != nil {
			return true, "", false
		}
		if trust {
			fingerprint := certificateFingerprint(certErr.certificate)
			a.printConfigureWarning("WARNING: the certificate fingerprint will be pinned for this read endpoint.")
			return false, fingerprint, true
		}
		a.printConfigureWarning("WARNING: Grid Master Candidate certificate was not trusted; checking the next candidate.")
		return true, "", false
	}
	a.printConfigureInfo("INFO: Grid Master Candidate " + readServer + " is not reachable and will not be used: " + err.Error())
	return true, "", false
}

func (a *App) testReadServer(profile Profile, readServer string, readServerVerifySSL bool, readTLSFingerprint string) error {
	probe := profile
	probe.ReadServer = readServer
	probe.ReadServerVerifySSL = readServerVerifySSL
	probe.ReadTLSFingerprint = readTLSFingerprint
	probe.readServerVerifySSLSet = true
	client := a.newClient(probe)
	params := url.Values{"_return_fields": []string{"name"}, "_max_results": []string{"1"}}
	_, err := client.Request(http.MethodGet, gridObject, params, nil)
	return err
}

func gcmReadServers(client *WapiClient) ([]string, []string, error) {
	params := url.Values{"master_candidate": []string{"true"}, "_return_fields": []string{"host_name,master_candidate,enable_ro_api_access"}}
	results, err := pagedQuery(client, memberObject, params)
	if err != nil {
		return nil, nil, err
	}
	var candidates []string
	var disabled []string
	for _, result := range results {
		host := cleanString(result["host_name"])
		if host == "" || !parseBool(cleanString(result["master_candidate"]), false) {
			continue
		}
		if !parseBool(cleanString(result["enable_ro_api_access"]), false) {
			disabled = append(disabled, host)
			continue
		}
		server, err := normalizeServer(host)
		if err == nil {
			candidates = append(candidates, server)
		}
	}
	sort.Strings(candidates)
	sort.Strings(disabled)
	return candidates, disabled, nil
}

func (a *App) promptDefaultZone(profile Profile, current string) string {
	client := a.newClient(profile)
	zones, err := queryZones(client, "")
	if err != nil {
		a.printConfigureWarning("WARNING: could not load DNS zones from Infoblox: " + err.Error())
		zone, _ := a.gum.Input("Default DNS zone (optional)", current, false)
		return strings.TrimRight(zone, ".")
	}
	var choices []string
	for _, zone := range zones {
		if isForwardZone(zone) && !isSecondaryZone(zone) {
			choices = append(choices, cleanString(zone["fqdn"]))
		}
	}
	if len(choices) == 0 {
		zone, _ := a.gum.Input("Default DNS zone (optional)", current, false)
		return strings.TrimRight(zone, ".")
	}
	if len(choices) == 1 {
		a.printConfigureInfo("INFO: only one DNS zone found; using " + choices[0] + ".")
		return strings.TrimRight(choices[0], ".")
	}
	selected, err := a.gum.ZoneFilter("Default DNS Zone", choices, current)
	if err != nil {
		return current
	}
	return strings.TrimRight(selected, ".")
}

func queryViewNames(client *WapiClient) ([]string, error) {
	params := url.Values{"_return_fields": []string{viewReturnFields}}
	results, err := pagedQuery(client, viewObject, params)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var names []string
	for _, result := range results {
		name := cleanString(result["name"])
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

func matchChoice(requested string, choices []string, label string) (string, error) {
	requested = strings.TrimSpace(requested)
	for _, choice := range choices {
		if choice == requested {
			return choice, nil
		}
	}
	var matches []string
	for _, choice := range choices {
		if strings.EqualFold(choice, requested) {
			matches = append(matches, choice)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return "", cliError("%s %q was not found", label, requested)
}

func (a *App) runZoneCreate(zoneName, zoneFormat, comment, nsGroup string) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	zone, err := normalizeZoneName(zoneName)
	if err != nil {
		return err
	}
	zoneFormat = strings.ToUpper(strings.TrimSpace(zoneFormat))
	if zoneFormat == "" {
		zoneFormat = "FORWARD"
	}
	if !containsString([]string{"FORWARD", "IPV4", "IPV6"}, zoneFormat) {
		return cliError("zone format must be FORWARD, IPV4, or IPV6")
	}
	payload := map[string]any{"fqdn": zone, "view": client.View, "zone_format": zoneFormat}
	if comment != "" {
		payload["comment"] = comment
	}
	if nsGroup != "" {
		payload["ns_group"] = nsGroup
	}
	ref, err := client.Request(http.MethodPost, zoneObject, nil, payload)
	if err != nil {
		return err
	}
	a.emitAuditEvent(profile.Name, "create", "dns.zone.create", "DNS_ZONE", zone, map[string]any{
		"view":       client.View,
		"ref":        ref,
		"new_values": payload,
	})
	a.queueZoneCacheRefresh(profile)
	a.queueRecordCacheRefreshAfterWrite(profile, zone)
	if !a.isTableOutput() {
		row := actionRow("create", "ZONE", zone, zone, client.View, "created DNS zone")
		row["ref"] = ref
		return a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, row)
	}
	a.PrintSuccess("SUCCESS: created DNS zone " + zone)
	a.PrintNote("Reference: " + fmt.Sprint(ref))
	return nil
}

func (a *App) runZoneInfo(zoneName string) error {
	_, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	var matches []map[string]any
	if err := a.withSpinner("Loading DNS zone info...", func() error {
		var findErr error
		matches, findErr = findZone(client, zoneName, zoneDetailFields)
		return findErr
	}); err != nil {
		return err
	}
	if len(matches) == 0 {
		return cliError("no DNS zone found for %s in view %s", zoneName, client.View)
	}
	if len(matches) > 1 {
		return cliError("multiple zones found for %s; target is ambiguous", zoneName)
	}
	zone := matches[0]
	fields := []string{"zone", "view", "format", "ns_group", "network_view", "serial_number", "soa_mname", "soa_rname", "refresh", "retry", "expiry", "negative_caching_ttl", "comment"}
	row := map[string]any{
		"zone":         cleanString(zone["fqdn"]),
		"view":         cleanString(zone["view"]),
		"format":       cleanString(zone["zone_format"]),
		"ns_group":     cleanString(zone["ns_group"]),
		"network_view": cleanString(zone["network_view"]),
		// Infoblox may encode SOA serials as JSON numbers, which Go can print
		// in scientific notation. Keep zone info operator output integer-like.
		"serial_number":        cleanIntegerString(zone["soa_serial_number"]),
		"soa_mname":            stringify(zone["member_soa_mnames"]),
		"soa_rname":            cleanString(zone["soa_email"]),
		"refresh":              cleanIntegerString(zone["soa_refresh"]),
		"retry":                cleanIntegerString(zone["soa_retry"]),
		"expiry":               cleanIntegerString(zone["soa_expire"]),
		"negative_caching_ttl": cleanIntegerString(zone["soa_negative_ttl"]),
		"comment":              cleanString(zone["comment"]),
	}
	if a.isTableOutput() {
		a.PrintContext()
		fmt.Fprintln(a.Stdout, renderTable("DNS Zone: "+cleanString(zone["fqdn"]), []string{"Field", "Value"}, objectDetailRows(fields, row)))
		return nil
	}
	return a.emitObject("DNS Zone: "+cleanString(zone["fqdn"]), fields, row)
}

func objectDetailRows(fields []string, row map[string]any) [][]string {
	labels := titleCaseFields(fields)
	rows := make([][]string, 0, len(fields))
	for i, field := range fields {
		value := stringify(row[field])
		if zoneInfoDurationField(field) {
			value = formatSecondsWithHumanDuration(value)
		}
		rows = append(rows, []string{labels[i], value})
	}
	return rows
}

func zoneInfoDurationField(field string) bool {
	switch field {
	case "refresh", "retry", "expiry", "negative_caching_ttl":
		return true
	default:
		return false
	}
}

func formatSecondsWithHumanDuration(value string) string {
	seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return value
	}
	return fmt.Sprintf("%d ( %s )", seconds, humanDuration(seconds))
}

func cleanIntegerString(value any) string {
	switch typed := value.(type) {
	case int:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	case int32:
		return strconv.FormatInt(int64(typed), 10)
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case float32:
		return strconv.FormatInt(int64(typed), 10)
	}
	text := cleanString(value)
	if text == "" {
		return ""
	}
	if parsed, err := strconv.ParseFloat(text, 64); err == nil {
		return strconv.FormatInt(int64(parsed), 10)
	}
	return text
}

func humanDuration(seconds int64) string {
	if seconds == 0 {
		return "0 seconds"
	}
	units := []struct {
		name    string
		seconds int64
	}{
		{"day", 86400},
		{"hour", 3600},
		{"minute", 60},
		{"second", 1},
	}
	remaining := seconds
	parts := []string{}
	for _, unit := range units {
		count := remaining / unit.seconds
		if count == 0 {
			continue
		}
		parts = append(parts, pluralizeDurationUnit(count, unit.name))
		remaining %= unit.seconds
	}
	return strings.Join(parts, " ")
}

func pluralizeDurationUnit(count int64, unit string) string {
	if count == 1 {
		return fmt.Sprintf("%d %s", count, unit)
	}
	return fmt.Sprintf("%d %ss", count, unit)
}

func (a *App) runZoneDelete(zoneName string, skipConfirm bool) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	target, err := normalizeZoneName(zoneName)
	if err != nil {
		return err
	}
	matches, err := findZone(client, target, zoneReturnFields)
	if err != nil {
		return err
	}
	if len(matches) == 0 {
		return cliError("no DNS zone found for %s in view %s", target, client.View)
	}
	if len(matches) > 1 {
		return cliError("multiple zones found for %s; delete target is ambiguous", target)
	}
	ref := cleanString(matches[0]["_ref"])
	if ref == "" {
		return cliError("matched zone does not include an _ref")
	}
	if err := a.confirmZoneDelete(target, client.View, ref, skipConfirm); err != nil {
		if errors.Is(err, errDeleteCancelled) {
			a.PrintNote("INFO: delete cancelled")
			return nil
		}
		return err
	}
	if _, err := client.Request(http.MethodDelete, ref, nil, nil); err != nil {
		return err
	}
	a.emitAuditEvent(profile.Name, "delete", "dns.zone.delete", "DNS_ZONE", target, map[string]any{
		"view":           client.View,
		"deleted_values": matches[0],
	})
	a.queueZoneCacheRefresh(profile)
	a.invalidateRecordCache(profile, target)
	if !a.isTableOutput() {
		return a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, actionRow("delete", "ZONE", target, target, client.View, "deleted DNS zone"))
	}
	a.PrintSuccess("SUCCESS: deleted DNS zone " + target)
	return nil
}

func (a *App) confirmZoneDelete(zone, view, ref string, skipConfirm bool) error {
	if skipConfirm {
		return nil
	}
	if a.zoneDeleteConfirmer != nil {
		confirmed, err := a.zoneDeleteConfirmer(zone, view, ref)
		if err != nil {
			return err
		}
		if !confirmed {
			return errDeleteCancelled
		}
		return nil
	}
	if !a.isTableOutput() || a.gum == nil || !a.gum.interactive() {
		return cliError("zone delete confirmation requires an interactive terminal; rerun with -y to skip confirmation")
	}
	confirmed, err := a.gum.Confirm(fmt.Sprintf("Delete DNS zone %s in view %s (ref=%s)?", zone, view, ref), false)
	if err != nil {
		return err
	}
	if !confirmed {
		return errDeleteCancelled
	}
	return nil
}

func (a *App) runDNSCreate(recordType, name, value, zone string, ttl int, noptr bool, comment string) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	recordType = strings.ToLower(recordType)
	if recordType == "ptr" {
		return a.runDNSCreatePTR(profile, client, name, value, zone, ttl, noptr, comment)
	}
	resolvedZone, err := a.resolveCreateZone(profile, client, recordType, name, zone)
	if err != nil {
		return err
	}
	warnValue := value
	if recordType == "cname" {
		warnValue, err = cnameTargetValue(value, resolvedZone)
		if err != nil {
			return err
		}
	}
	warnIfCNAMEUnresolved(a, recordType, warnValue)
	objectType, payload, err := createPayload(recordType, value, name, resolvedZone, ttl, comment, client)
	if err != nil {
		return err
	}
	var ptrAddress netip.Addr
	syncPTR := ptrManagedRecordType(recordType) && !noptr
	if syncPTR {
		ptrAddress, err = managedPTRAddressFromValue(recordType, value)
		if err != nil {
			return err
		}
	}
	targetName := cleanString(payload["name"])
	if targetName == "" {
		targetName = cleanString(payload["fqdn"])
	}
	if targetName == "" {
		targetName = name
	}
	if recordType == "ns" {
		if noptr {
			a.PrintWarning("WARNING: --noptr only applies to A/AAAA workflows and was ignored.")
		}
		return a.runDNSCreateDelegatedNS(profile, client, targetName, resolvedZone, payload)
	}
	if _, err := client.Request(http.MethodPost, objectType, nil, payload); err != nil {
		a.auditDNSRecordFailure(profile, client, "create", "dns.record.create", recordType, targetName, resolvedZone, payload, err)
		return err
	}
	a.auditDNSRecordCreate(profile, client, recordType, targetName, resolvedZone, payload)
	a.queueRecordCacheRefreshAfterWrite(profile, resolvedZone)
	if recordType == "host" {
		if address, err := netip.ParseAddr(strings.TrimSpace(value)); err == nil {
			if reverseZone, err := a.reverseZoneForIPForCacheRefresh(profile, client, address); err == nil && reverseZone != "" {
				a.queueRecordCacheRefreshAfterWrite(profile, reverseZone)
			}
		}
	}
	if noptr && recordType != "a" && recordType != "aaaa" {
		a.PrintWarning("WARNING: --noptr only applies to A/AAAA workflows and was ignored.")
	}
	if syncPTR {
		if _, err := a.syncPTRForAddress(profile, client, ptrAddress, targetName, ttl, comment); err != nil {
			return cliError("created %s record %s, but PTR sync failed: %v", strings.ToUpper(recordType), targetName, err)
		}
	}
	if !a.isTableOutput() {
		return a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, actionRow("create", strings.ToUpper(recordType), targetName, resolvedZone, client.View, "created DNS record"))
	}
	a.PrintSuccess("SUCCESS: created " + strings.ToUpper(recordType) + " record")
	return nil
}

func (a *App) runDNSCreatePTR(profile Profile, client *WapiClient, name, value, zone string, ttl int, noptr bool, comment string) error {
	address, err := netip.ParseAddr(strings.TrimSpace(name))
	if err != nil {
		return cliError("full IP address is required. Use: ib dns create ptr <ip-address> <ptr-target>")
	}
	reverseZone := ""
	if zone != "" {
		reverseZone, err = normalizeZoneName(zone)
		if err != nil {
			return err
		}
	} else {
		reverseZone, err = reverseZoneForIP(primaryReadClient(client), address)
		if err != nil {
			return err
		}
	}
	objectType, payload, err := createPayload("ptr", value, address.String(), reverseZone, ttl, comment, client)
	if err != nil {
		return err
	}
	if _, err := client.Request(http.MethodPost, objectType, nil, payload); err != nil {
		a.auditDNSRecordFailure(profile, client, "create", "dns.record.create", "ptr", address.String(), reverseZone, payload, err)
		return err
	}
	a.auditDNSRecordCreate(profile, client, "ptr", address.String(), reverseZone, payload)
	a.queueRecordCacheRefreshAfterWrite(profile, reverseZone)
	if noptr {
		a.PrintWarning("WARNING: --noptr only applies to A/AAAA workflows and was ignored.")
	}
	if !a.isTableOutput() {
		return a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, actionRow("create", "PTR", address.String(), reverseZone, client.View, "created PTR record"))
	}
	a.PrintSuccess("SUCCESS: created PTR record")
	return nil
}

func (a *App) runDNSEdit(recordNameValue, requestedType string, value *string, zone string, ttl int, noptr bool, comment string) error {
	if value != nil && requestedType == "" {
		return cliError("record type is required when updating the record value")
	}
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	target, matches, allMatches, err := a.findForwardRecords(profile, client, recordNameValue, zone, false, requestedType)
	if err != nil {
		return err
	}
	if requestedType == "ptr" || (requestedType == "" && len(matches) == 0) {
		if address, parseErr := netip.ParseAddr(strings.TrimSpace(recordNameValue)); parseErr == nil {
			ptrTarget, ptrMatches, err := ptrMatches(client, address)
			if err != nil {
				return err
			}
			target, matches, allMatches = ptrTarget, ptrMatches, ptrMatches
		}
	}
	if requestedType != "" {
		filtered := matches[:0]
		for _, match := range matches {
			if match.Type == requestedType {
				filtered = append(filtered, match)
			}
		}
		matches = filtered
	}
	if len(matches) == 0 {
		if requestedType != "" && len(allMatches) > 0 {
			return cliError("%s has existing record types %s; requested edit type was %s", target, recordTypeList(allMatches), strings.ToUpper(requestedType))
		}
		return cliError("no DNS record found for %s in view %s", target, client.View)
	}
	if len(matches) > 1 {
		return cliError("multiple records found for %s. Edit one _ref manually", target)
	}
	record := matches[0]
	ref, err := recordRef(record)
	if err != nil {
		return err
	}
	updateZone := ""
	if value != nil {
		warnValue := *value
		if strings.EqualFold(record.Type, "cname") {
			if cnameTargetNeedsZone(*value) {
				updateZone, err = a.resolveDNSZone(profile, zone)
				if err != nil {
					return err
				}
			}
			warnValue, err = cnameTargetValue(*value, updateZone)
			if err != nil {
				return err
			}
		}
		warnIfCNAMEUnresolved(a, record.Type, warnValue)
	}
	payload, err := updatePayload(record.Type, value, updateZone, ttl, comment)
	if err != nil {
		return err
	}
	var ptrAddress netip.Addr
	var oldPTRAddress netip.Addr
	oldPTRAddressChanged := false
	ptrName := target
	syncPTR := ptrManagedRecordType(record.Type) && !noptr
	if syncPTR {
		ptrAddress, err = managedPTRAddress(record.Type, value, record.Item)
		if err != nil {
			return err
		}
		oldPTRAddress, oldPTRAddressChanged, err = changedManagedPTRAddress(record.Type, value, record.Item)
		if err != nil {
			return err
		}
		if name := recordName(record.Item, record.Type); name != "" {
			ptrName = name
		}
	}
	if _, err := client.Request(http.MethodPut, ref, nil, payload); err != nil {
		a.auditDNSRecordFailure(profile, client, "edit", "dns.record.edit", record.Type, target, cleanString(record.Item["zone"]), payload, err)
		return err
	}
	a.auditDNSRecordEdit(profile, client, record, payload)
	a.queueRecordCacheRefreshAfterWrite(profile, cleanString(record.Item["zone"]))
	if noptr && record.Type != "a" && record.Type != "aaaa" {
		a.PrintWarning("WARNING: --noptr only applies to A/AAAA workflows and was ignored.")
	}
	if syncPTR {
		if _, err := a.syncPTRForAddress(profile, client, ptrAddress, ptrName, ttl, comment); err != nil {
			return cliError("updated %s record %s, but PTR sync failed: %v", strings.ToUpper(record.Type), target, err)
		}
		if oldPTRAddressChanged {
			if _, err := a.deleteManagedPTRForAddress(profile, client, oldPTRAddress, ptrName); err != nil {
				return cliError("updated %s record %s and synced PTR for %s, but old PTR cleanup failed: %v", strings.ToUpper(record.Type), target, ptrAddress, err)
			}
		}
	}
	if !a.isTableOutput() {
		return a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, actionRow("edit", strings.ToUpper(record.Type), target, cleanString(record.Item["zone"]), client.View, "updated DNS record"))
	}
	a.PrintSuccess("SUCCESS: updated " + strings.ToUpper(record.Type) + " record " + target)
	return nil
}

func ptrManagedRecordType(recordType string) bool {
	switch strings.ToLower(recordType) {
	case "a", "aaaa":
		return true
	default:
		return false
	}
}

func ptrDeleteManagedRecordType(recordType string) bool {
	switch strings.ToLower(recordType) {
	case "a", "aaaa", "host":
		return true
	default:
		return false
	}
}

func managedPTRAddresses(recordType string, value *string, item map[string]any) ([]netip.Addr, error) {
	if value != nil {
		address, err := managedPTRAddressFromValue(recordType, *value)
		if err != nil {
			return nil, err
		}
		return []netip.Addr{address}, nil
	}
	if strings.ToLower(recordType) != "host" {
		address, err := managedPTRAddress(recordType, nil, item)
		if err != nil {
			return nil, err
		}
		return []netip.Addr{address}, nil
	}

	var addresses []netip.Addr
	seen := map[netip.Addr]bool{}
	for _, key := range []string{"ipv4addrs", "ipv6addrs"} {
		for _, nested := range mapSliceFromAny(item[key]) {
			for _, nestedKey := range []string{"ipv4addr", "ipv6addr"} {
				address, err := netip.ParseAddr(cleanString(nested[nestedKey]))
				if err == nil && !seen[address] {
					seen[address] = true
					addresses = append(addresses, address)
				}
			}
		}
	}
	if len(addresses) == 0 {
		return nil, cliError("HOST record does not include an IP address before PTR can be managed")
	}
	return addresses, nil
}

func managedPTRAddress(recordType string, value *string, item map[string]any) (netip.Addr, error) {
	if value != nil {
		return managedPTRAddressFromValue(recordType, *value)
	}
	return managedPTRAddressFromValue(recordType, recordValue(recordType, item))
}

func changedManagedPTRAddress(recordType string, value *string, item map[string]any) (netip.Addr, bool, error) {
	if value == nil {
		return netip.Addr{}, false, nil
	}
	oldAddress, err := managedPTRAddress(recordType, nil, item)
	if err != nil {
		return netip.Addr{}, false, err
	}
	newAddress, err := managedPTRAddressFromValue(recordType, *value)
	if err != nil {
		return netip.Addr{}, false, err
	}
	if oldAddress == newAddress {
		return netip.Addr{}, false, nil
	}
	return oldAddress, true, nil
}

func managedPTRAddressFromValue(recordType, value string) (netip.Addr, error) {
	address, err := netip.ParseAddr(strings.TrimSpace(value))
	if err != nil {
		return netip.Addr{}, cliError("%s value must be an IP address before PTR can be managed", strings.ToUpper(recordType))
	}
	recordType = strings.ToLower(recordType)
	if recordType == "a" && !address.Is4() {
		return netip.Addr{}, cliError("A value must be an IPv4 address")
	}
	if recordType == "aaaa" && address.Is4() {
		return netip.Addr{}, cliError("AAAA value must be an IPv6 address")
	}
	return address, nil
}

func (a *App) syncPTRForAddress(profile Profile, client *WapiClient, address netip.Addr, ptrdname string, ttl int, comment string) (string, error) {
	ptrdname = cleanDNSName(ptrdname)
	if ptrdname == "" {
		return "", cliError("PTR target name is required")
	}
	lookupClient := primaryReadClient(client)
	reverseZone, err := reverseZoneForIP(lookupClient, address)
	if err != nil {
		return "", err
	}
	matches, err := ptrMatchesInZone(lookupClient, address, reverseZone)
	if err != nil {
		return "", err
	}
	if len(matches) > 1 {
		return "", cliError("multiple PTR records found for %s in reverse zone %s. Update one _ref manually", address, reverseZone)
	}
	if len(matches) == 0 {
		objectType, payload, err := createPayload("ptr", ptrdname, address.String(), reverseZone, ttl, comment, client)
		if err != nil {
			return "", err
		}
		if _, err := client.Request(http.MethodPost, objectType, nil, payload); err != nil {
			return "", err
		}
		a.auditDNSPTRSideEffect(profile, client, "create", address, ptrdname, reverseZone, nil)
		a.queueRecordCacheRefreshAfterWrite(profile, reverseZone)
		return reverseZone, nil
	}
	ref, err := recordRef(matches[0])
	if err != nil {
		return "", err
	}
	payload, err := updatePayload("ptr", &ptrdname, "", ttl, comment)
	if err != nil {
		return "", err
	}
	if _, err := client.Request(http.MethodPut, ref, nil, payload); err != nil {
		return "", err
	}
	a.auditDNSPTRSideEffect(profile, client, "edit", address, ptrdname, reverseZone, &matches[0])
	a.queueRecordCacheRefreshAfterWrite(profile, reverseZone)
	return reverseZone, nil
}

func (a *App) deleteManagedPTRForAddress(profile Profile, client *WapiClient, address netip.Addr, ptrdname string) (string, error) {
	reverseZone, err := a.deleteManagedPTRForAddressWithRefresh(profile, client, address, ptrdname, true)
	if err != nil {
		return "", err
	}
	return reverseZone, nil
}

func (a *App) deleteManagedPTRForAddressDeferredRefresh(profile Profile, client *WapiClient, address netip.Addr, ptrdname string) (string, error) {
	return a.deleteManagedPTRForAddressWithRefresh(profile, client, address, ptrdname, false)
}

func (a *App) deleteManagedPTRForAddressWithRefresh(profile Profile, client *WapiClient, address netip.Addr, ptrdname string, queueRefresh bool) (string, error) {
	ptrdname = cleanDNSName(ptrdname)
	if ptrdname == "" {
		return "", cliError("old PTR target name is required")
	}
	reverseZone, targetMatches, err := managedPTRMatchesForDelete(primaryReadClient(client), address, ptrdname)
	if err != nil {
		return "", err
	}
	if len(targetMatches) == 0 && client.ReadServer != "" && client.ReadServer != client.Server {
		readReverseZone, readTargetMatches, readErr := managedPTRMatchesForDelete(client, address, ptrdname)
		if readErr == nil {
			reverseZone = readReverseZone
			targetMatches = readTargetMatches
		}
	}
	if len(targetMatches) == 0 {
		a.refreshManagedPTRCache(profile, reverseZone, queueRefresh)
		return reverseZone, nil
	}
	if len(targetMatches) > 1 {
		if !queueRefresh {
			a.deleteRecordCacheEntry(profile, reverseZone)
		}
		return reverseZone, cliError("multiple old PTR records found for %s in reverse zone %s. Delete one _ref manually", address, reverseZone)
	}
	ref, err := recordRef(targetMatches[0])
	if err != nil {
		if !queueRefresh {
			a.deleteRecordCacheEntry(profile, reverseZone)
		}
		return reverseZone, err
	}
	if _, err := client.Request(http.MethodDelete, ref, nil, nil); err != nil {
		if !queueRefresh {
			a.deleteRecordCacheEntry(profile, reverseZone)
		}
		return reverseZone, err
	}
	a.auditDNSPTRSideEffect(profile, client, "delete", address, ptrdname, reverseZone, &targetMatches[0])
	a.refreshManagedPTRCache(profile, reverseZone, queueRefresh)
	return reverseZone, nil
}

func (a *App) refreshManagedPTRCache(profile Profile, reverseZone string, queueRefresh bool) {
	if queueRefresh {
		a.queueRecordCacheRefreshAfterWrite(profile, reverseZone)
		return
	}
	a.deleteRecordCacheEntry(profile, reverseZone)
}

func managedPTRMatchesForDelete(client *WapiClient, address netip.Addr, ptrdname string) (string, []TypedRecord, error) {
	reverseZone, err := reverseZoneForIP(client, address)
	if err != nil {
		return "", nil, err
	}
	matches, err := ptrMatchesInZone(client, address, reverseZone)
	if err != nil {
		return "", nil, err
	}
	var targetMatches []TypedRecord
	for _, match := range matches {
		if strings.EqualFold(cleanDNSName(recordValue("ptr", match.Item)), ptrdname) {
			targetMatches = append(targetMatches, match)
		}
	}
	return reverseZone, targetMatches, nil
}

func primaryReadClient(client *WapiClient) *WapiClient {
	cloned := *client
	cloned.ReadServer = client.Server
	return &cloned
}

func recordTypeList(records []TypedRecord) string {
	seen := map[string]bool{}
	var types []string
	for _, record := range records {
		t := strings.ToUpper(record.Type)
		if !seen[t] {
			seen[t] = true
			types = append(types, t)
		}
	}
	sort.Strings(types)
	return strings.Join(types, ", ")
}

var errDelegatedNSNotFound = errors.New("delegated NS zone not found")

func (a *App) runDNSDelete(recordType, recordName, zone string, skipConfirm bool) error {
	recordType = strings.ToLower(strings.TrimSpace(recordType))
	if recordType == "ptr" {
		if recordName == "" {
			return cliError("full IP address is required. Use: ib dns delete ptr <ip-address>")
		}
		return a.runDNSDeletePTR(recordName, skipConfirm)
	}
	if recordType == "ns" {
		if strings.TrimSpace(zone) != "" {
			err := a.runDNSDeleteDelegatedNS(recordName, zone, a.dnsZoneOverride, skipConfirm)
			if err == nil || !errors.Is(err, errDelegatedNSNotFound) {
				return err
			}
		}
	}
	return a.runDNSDeleteGeneric(recordType, recordName, zone, skipConfirm)
}

func (a *App) runDNSDeleteGeneric(recordType, recordName, zone string, skipConfirm bool) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	target, matches, allMatches, err := a.findForwardRecords(profile, client, recordName, zone, true, recordType)
	if err != nil {
		return err
	}
	filtered := matches[:0]
	for _, match := range matches {
		if match.Type == recordType {
			filtered = append(filtered, match)
		}
	}
	matches = filtered
	if len(matches) == 0 {
		if len(allMatches) > 0 {
			return cliError("%s has existing record types %s; requested delete type was %s", target, recordTypeList(allMatches), strings.ToUpper(recordType))
		}
		return cliError("no forward DNS record found for %s in view %s\nHINT: To delete a reverse DNS PTR entry, run: ib dns delete ptr <ip-address>", target, client.View)
	}
	if len(matches) > 1 {
		selected, err := a.selectDuplicateDeleteRecords(target, matches)
		if err != nil {
			if errors.Is(err, errDeleteCancelled) {
				a.PrintInfo("INFO: delete cancelled; no records were deleted")
				return nil
			}
			return err
		}
		matches = selected
	}
	if recordType == "ns" {
		handled, err := a.deleteSelectedNSCandidates(profile, client, target, matches, skipConfirm)
		if handled || err != nil {
			return err
		}
	}
	return a.deleteSelectedForwardDNSRecords(profile, client, target, matches, skipConfirm)
}

func (a *App) deleteSelectedForwardDNSRecords(profile Profile, client *WapiClient, target string, matches []TypedRecord, skipConfirm bool) error {
	plans := make([]preparedForwardDNSDelete, 0, len(matches))
	for _, record := range matches {
		plan, err := prepareForwardDNSDelete(record)
		if err != nil {
			return cliError("cannot prepare %s for deletion: %v", duplicateDeleteRecordDescription(record), err)
		}
		plans = append(plans, plan)
	}
	if err := a.confirmDNSDeleteRecords(target, matches, skipConfirm); err != nil {
		if errors.Is(err, errDeleteCancelled) {
			a.PrintInfo("INFO: delete cancelled; no records were deleted")
			return nil
		}
		return err
	}
	deferRefresh := len(plans) > 1
	var affectedZones []string
	if deferRefresh {
		defer func() {
			if len(affectedZones) > 0 {
				a.startRecordCacheRevalidationBatchAsync(profile, affectedZones)
			}
		}()
	}
	completedForwardDeletes := 0
	for _, plan := range plans {
		forwardDeleted, ptrCleanupFailed, reverseZones, err := a.deleteForwardDNSRecord(profile, client, target, plan, deferRefresh)
		if forwardDeleted {
			completedForwardDeletes++
			affectedZones = append(affectedZones, cleanString(plan.record.Item["zone"]))
			affectedZones = append(affectedZones, reverseZones...)
		}
		if err != nil {
			if ptrCleanupFailed {
				return cliError("forward delete succeeded for %s, but managed PTR cleanup failed; completed forward deletes: %d of %d selected records: %v", duplicateDeleteRecordDescription(plan.record), completedForwardDeletes, len(plans), err)
			}
			if forwardDeleted {
				return cliError("forward delete succeeded for %s, but action output failed; completed forward deletes: %d of %d selected records: %v", duplicateDeleteRecordDescription(plan.record), completedForwardDeletes, len(plans), err)
			}
			return cliError("forward DELETE failed for %s; completed forward deletes: %d of %d selected records: %v", duplicateDeleteRecordDescription(plan.record), completedForwardDeletes, len(plans), err)
		}
	}
	return nil
}

func (a *App) runDNSDeleteDelegatedNS(recordName, nameserver, explicitZone string, skipConfirm bool) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	resolvedZone, err := a.resolveCreateZone(profile, client, "ns", recordName, explicitZone)
	if err != nil {
		return err
	}
	targetName, err := fqdn(recordName, resolvedZone)
	if err != nil {
		return err
	}
	nameserver = cleanDNSName(nameserver)
	if nameserver == "" {
		return cliError("NS nameserver is required. Use: ib dns delete ns <child-zone> <nameserver>")
	}

	params := url.Values{}
	params.Set("fqdn", targetName)
	params.Set("view", client.View)
	params.Set("_return_fields", "delegate_to")
	response, err := client.Request(http.MethodGet, "zone_delegated", params, nil)
	if err != nil {
		a.auditDNSRecordFailure(profile, client, "delete", "dns.record.delete", "ns", targetName, resolvedZone, map[string]any{"name": targetName, "nameserver": nameserver, "view": client.View}, err)
		return err
	}
	matches, err := delegatedNSRows(response)
	if err != nil {
		return err
	}
	if len(matches) == 0 {
		return errDelegatedNSNotFound
	}
	if len(matches) > 1 {
		return cliError("multiple zone_delegated records found for %s in view %s", targetName, client.View)
	}

	match := matches[0]
	refValue, ok := match["_ref"].(string)
	ref := strings.TrimSpace(refValue)
	if !ok || ref == "" {
		return cliError("zone_delegated record for %s is malformed: missing _ref", targetName)
	}
	delegates, err := delegatedNSArray(match["delegate_to"], "existing")
	if err != nil {
		return err
	}
	matchedIndex := -1
	for index, delegate := range delegates {
		if sameDNSName(cleanString(delegate["name"]), nameserver) {
			if matchedIndex >= 0 {
				return cliError("multiple delegated nameservers named %s found for %s", nameserver, targetName)
			}
			matchedIndex = index
		}
	}
	if matchedIndex < 0 {
		return cliError("delegated zone %s does not contain nameserver %s", targetName, nameserver)
	}

	confirmationItem := make(map[string]any, len(match)+4)
	for key, value := range match {
		confirmationItem[key] = value
	}
	confirmationItem["name"] = targetName
	confirmationItem["nameserver"] = nameserver
	confirmationItem["zone"] = resolvedZone
	confirmationItem["view"] = client.View
	confirmationRecord := TypedRecord{Type: "ns", Item: confirmationItem}
	if err := a.confirmDNSDelete(targetName, confirmationRecord, skipConfirm); err != nil {
		if errors.Is(err, errDeleteCancelled) {
			a.PrintInfo("INFO: delete cancelled; no records were deleted")
			return nil
		}
		return err
	}

	auditItem := make(map[string]any, len(confirmationItem))
	for key, value := range confirmationItem {
		auditItem[key] = value
	}
	if len(delegates) == 1 {
		if _, err := client.Request(http.MethodDelete, ref, nil, nil); err != nil {
			a.auditDNSRecordFailure(profile, client, "delete", "dns.record.delete", "ns", targetName, resolvedZone, auditItem, err)
			return err
		}
		a.auditDNSRecordDelete(profile, client, TypedRecord{Type: "ns", Item: auditItem}, targetName)
		a.deleteRecordCacheEntry(profile, resolvedZone)
		a.queueRecordCacheRefreshAfterWrite(profile, resolvedZone)
		return emitDelegatedNSDeleteSuccess(a, targetName, resolvedZone, client.View, "deleted delegated zone", "deleted delegated NS zone")
	}

	filtered := make([]map[string]any, 0, len(delegates)-1)
	filtered = append(filtered, delegates[:matchedIndex]...)
	filtered = append(filtered, delegates[matchedIndex+1:]...)
	update := map[string]any{"delegate_to": filtered}
	if _, err := client.Request(http.MethodPut, ref, nil, update); err != nil {
		a.auditDNSRecordFailure(profile, client, "edit", "dns.record.edit", "ns", targetName, resolvedZone, update, err)
		return err
	}
	a.auditDNSRecordEdit(profile, client, TypedRecord{Type: "ns", Item: auditItem}, update)
	a.deleteRecordCacheEntry(profile, resolvedZone)
	a.queueRecordCacheRefreshAfterWrite(profile, resolvedZone)
	return emitDelegatedNSDeleteSuccess(a, targetName, resolvedZone, client.View, "removed nameserver from delegated zone", "removed NS nameserver from delegated zone")
}

func emitDelegatedNSDeleteSuccess(a *App, targetName, zone, view, message, tableMessage string) error {
	if !a.isTableOutput() {
		return a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, actionRow("delete", "NS", targetName, zone, view, message))
	}
	a.PrintSuccess("SUCCESS: " + tableMessage + " " + targetName)
	return nil
}

type preparedDelegatedNSDelete struct {
	profile    Profile
	client     *WapiClient
	targetName string
	zone       string
	view       string
	nameserver string
	ref        string
	match      map[string]any
	delegates  []map[string]any
	index      int
}

func (a *App) deleteSelectedNSCandidates(profile Profile, client *WapiClient, target string, matches []TypedRecord, skipConfirm bool) (bool, error) {
	delegated := make([]preparedDelegatedNSDelete, 0, len(matches))
	ordinary := make([]TypedRecord, 0, len(matches))
	for _, record := range matches {
		nameserver := cleanDNSName(recordValue("ns", record.Item))
		if nameserver == "" {
			ordinary = append(ordinary, record)
			continue
		}
		explicitZone := strings.TrimSpace(a.dnsZoneOverride)
		if explicitZone == "" {
			explicitZone = cleanString(record.Item["zone"])
		}
		plan, err := a.prepareDelegatedNSDelete(profile, client, recordName(record.Item, "ns"), nameserver, explicitZone)
		if err != nil {
			if errors.Is(err, errDelegatedNSNotFound) {
				ordinary = append(ordinary, record)
				continue
			}
			return true, err
		}
		delegated = append(delegated, plan)
	}
	if len(delegated) == 0 {
		return false, nil
	}

	for _, plan := range delegated {
		if err := a.confirmPreparedDelegatedNSDelete(plan, skipConfirm); err != nil {
			if errors.Is(err, errDeleteCancelled) {
				a.PrintInfo("INFO: delete cancelled; no records were deleted")
				return true, nil
			}
			return true, err
		}
	}
	if len(ordinary) > 0 {
		if err := a.deleteSelectedForwardDNSRecords(profile, client, target, ordinary, skipConfirm); err != nil {
			return true, err
		}
	}
	if err := a.applyPreparedDelegatedNSDeletes(delegated); err != nil {
		return true, err
	}
	return true, nil
}

func (a *App) prepareDelegatedNSDelete(profile Profile, client *WapiClient, recordName, nameserver, explicitZone string) (preparedDelegatedNSDelete, error) {
	resolvedZone, err := a.resolveCreateZone(profile, client, "ns", recordName, explicitZone)
	if err != nil {
		return preparedDelegatedNSDelete{}, err
	}
	targetName, err := fqdn(recordName, resolvedZone)
	if err != nil {
		return preparedDelegatedNSDelete{}, err
	}
	nameserver = cleanDNSName(nameserver)
	if nameserver == "" {
		return preparedDelegatedNSDelete{}, cliError("NS nameserver is required")
	}
	params := url.Values{}
	params.Set("fqdn", targetName)
	params.Set("view", client.View)
	params.Set("_return_fields", "delegate_to")
	response, err := client.Request(http.MethodGet, "zone_delegated", params, nil)
	if err != nil {
		a.auditDNSRecordFailure(profile, client, "delete", "dns.record.delete", "ns", targetName, resolvedZone, map[string]any{"name": targetName, "nameserver": nameserver, "view": client.View}, err)
		return preparedDelegatedNSDelete{}, err
	}
	matches, err := delegatedNSRows(response)
	if err != nil {
		return preparedDelegatedNSDelete{}, err
	}
	if len(matches) == 0 {
		return preparedDelegatedNSDelete{}, errDelegatedNSNotFound
	}
	if len(matches) > 1 {
		return preparedDelegatedNSDelete{}, cliError("multiple zone_delegated records found for %s in view %s", targetName, client.View)
	}
	match := matches[0]
	refValue, ok := match["_ref"].(string)
	ref := strings.TrimSpace(refValue)
	if !ok || ref == "" {
		return preparedDelegatedNSDelete{}, cliError("zone_delegated record for %s is malformed: missing _ref", targetName)
	}
	delegates, err := delegatedNSArray(match["delegate_to"], "existing")
	if err != nil {
		return preparedDelegatedNSDelete{}, err
	}
	matchedIndex := -1
	for index, delegate := range delegates {
		if sameDNSName(cleanString(delegate["name"]), nameserver) {
			if matchedIndex >= 0 {
				return preparedDelegatedNSDelete{}, cliError("multiple delegated nameservers named %s found for %s", nameserver, targetName)
			}
			matchedIndex = index
		}
	}
	if matchedIndex < 0 {
		return preparedDelegatedNSDelete{}, cliError("delegated zone %s does not contain nameserver %s", targetName, nameserver)
	}
	return preparedDelegatedNSDelete{
		profile:    profile,
		client:     client,
		targetName: targetName,
		zone:       resolvedZone,
		view:       client.View,
		nameserver: nameserver,
		ref:        ref,
		match:      match,
		delegates:  delegates,
		index:      matchedIndex,
	}, nil
}

func (a *App) confirmPreparedDelegatedNSDelete(plan preparedDelegatedNSDelete, skipConfirm bool) error {
	item := delegatedNSDeleteAuditItem(plan)
	return a.confirmDNSDelete(plan.targetName, TypedRecord{Type: "ns", Item: item}, skipConfirm)
}

func (a *App) applyPreparedDelegatedNSDelete(plan preparedDelegatedNSDelete) error {
	auditItem := delegatedNSDeleteAuditItem(plan)
	if len(plan.delegates) == 1 {
		if _, err := plan.client.Request(http.MethodDelete, plan.ref, nil, nil); err != nil {
			a.auditDNSRecordFailure(plan.profile, plan.client, "delete", "dns.record.delete", "ns", plan.targetName, plan.zone, auditItem, err)
			return err
		}
		a.auditDNSRecordDelete(plan.profile, plan.client, TypedRecord{Type: "ns", Item: auditItem}, plan.targetName)
		a.deleteRecordCacheEntry(plan.profile, plan.zone)
		a.queueRecordCacheRefreshAfterWrite(plan.profile, plan.zone)
		return emitDelegatedNSDeleteSuccess(a, plan.targetName, plan.zone, plan.view, "deleted delegated zone", "deleted delegated NS zone")
	}
	filtered := make([]map[string]any, 0, len(plan.delegates)-1)
	filtered = append(filtered, plan.delegates[:plan.index]...)
	filtered = append(filtered, plan.delegates[plan.index+1:]...)
	update := map[string]any{"delegate_to": filtered}
	if _, err := plan.client.Request(http.MethodPut, plan.ref, nil, update); err != nil {
		a.auditDNSRecordFailure(plan.profile, plan.client, "edit", "dns.record.edit", "ns", plan.targetName, plan.zone, update, err)
		return err
	}
	a.auditDNSRecordEdit(plan.profile, plan.client, TypedRecord{Type: "ns", Item: auditItem}, update)
	a.deleteRecordCacheEntry(plan.profile, plan.zone)
	a.queueRecordCacheRefreshAfterWrite(plan.profile, plan.zone)
	return emitDelegatedNSDeleteSuccess(a, plan.targetName, plan.zone, plan.view, "removed nameserver from delegated zone", "removed NS nameserver from delegated zone")
}

func (a *App) applyPreparedDelegatedNSDeletes(plans []preparedDelegatedNSDelete) error {
	type delegatedDeleteGroup struct {
		plans   []preparedDelegatedNSDelete
		indexes map[int]bool
	}
	groups := make(map[string]*delegatedDeleteGroup, len(plans))
	ordered := make([]*delegatedDeleteGroup, 0, len(plans))
	for _, plan := range plans {
		group := groups[plan.ref]
		if group == nil {
			group = &delegatedDeleteGroup{indexes: map[int]bool{}}
			groups[plan.ref] = group
			ordered = append(ordered, group)
		}
		group.plans = append(group.plans, plan)
		group.indexes[plan.index] = true
	}
	for _, group := range ordered {
		plan := group.plans[0]
		remaining := make([]map[string]any, 0, len(plan.delegates)-len(group.indexes))
		for index, delegate := range plan.delegates {
			if !group.indexes[index] {
				remaining = append(remaining, delegate)
			}
		}
		if len(remaining) == 0 {
			if _, err := plan.client.Request(http.MethodDelete, plan.ref, nil, nil); err != nil {
				a.auditDNSRecordFailure(plan.profile, plan.client, "delete", "dns.record.delete", "ns", plan.targetName, plan.zone, delegatedNSDeleteAuditItem(plan), err)
				return err
			}
			a.auditDNSRecordDelete(plan.profile, plan.client, TypedRecord{Type: "ns", Item: delegatedNSDeleteAuditItem(plan)}, plan.targetName)
			a.deleteRecordCacheEntry(plan.profile, plan.zone)
			a.queueRecordCacheRefreshAfterWrite(plan.profile, plan.zone)
			for _, selected := range group.plans {
				if err := emitDelegatedNSDeleteSuccess(a, selected.targetName, selected.zone, selected.view, "deleted delegated zone", "deleted delegated NS zone"); err != nil {
					return err
				}
			}
			continue
		}
		update := map[string]any{"delegate_to": remaining}
		if _, err := plan.client.Request(http.MethodPut, plan.ref, nil, update); err != nil {
			a.auditDNSRecordFailure(plan.profile, plan.client, "edit", "dns.record.edit", "ns", plan.targetName, plan.zone, update, err)
			return err
		}
		a.auditDNSRecordEdit(plan.profile, plan.client, TypedRecord{Type: "ns", Item: delegatedNSDeleteAuditItem(plan)}, update)
		a.deleteRecordCacheEntry(plan.profile, plan.zone)
		a.queueRecordCacheRefreshAfterWrite(plan.profile, plan.zone)
		for _, selected := range group.plans {
			if err := emitDelegatedNSDeleteSuccess(a, selected.targetName, selected.zone, selected.view, "removed nameserver from delegated zone", "removed NS nameserver from delegated zone"); err != nil {
				return err
			}
		}
	}
	return nil
}

func delegatedNSDeleteAuditItem(plan preparedDelegatedNSDelete) map[string]any {
	item := make(map[string]any, len(plan.match)+4)
	for key, value := range plan.match {
		item[key] = value
	}
	item["name"] = plan.targetName
	item["nameserver"] = plan.nameserver
	item["zone"] = plan.zone
	item["view"] = plan.view
	return item
}

type preparedForwardDNSDelete struct {
	record       TypedRecord
	ref          string
	ptrAddresses []netip.Addr
}

func prepareForwardDNSDelete(record TypedRecord) (preparedForwardDNSDelete, error) {
	ref, err := recordRef(record)
	if err != nil {
		return preparedForwardDNSDelete{}, err
	}
	var ptrAddresses []netip.Addr
	if ptrDeleteManagedRecordType(record.Type) {
		ptrAddresses, err = managedPTRAddresses(record.Type, nil, record.Item)
		if err != nil {
			return preparedForwardDNSDelete{}, err
		}
	}
	return preparedForwardDNSDelete{record: record, ref: ref, ptrAddresses: ptrAddresses}, nil
}

func (a *App) deleteForwardDNSRecord(profile Profile, client *WapiClient, target string, plan preparedForwardDNSDelete, deferRefresh bool) (bool, bool, []string, error) {
	record := plan.record
	if _, err := client.Request(http.MethodDelete, plan.ref, nil, nil); err != nil {
		a.auditDNSRecordFailure(profile, client, "delete", "dns.record.delete", record.Type, target, cleanString(record.Item["zone"]), record.Item, err)
		return false, false, nil, err
	}
	a.auditDNSRecordDelete(profile, client, record, target)
	a.deleteRecordCacheEntry(profile, cleanString(record.Item["zone"]))
	if !deferRefresh {
		a.queueRecordCacheRefreshAfterWrite(profile, cleanString(record.Item["zone"]))
	}
	var reverseZones []string
	if len(plan.ptrAddresses) > 0 {
		for _, ptrAddress := range plan.ptrAddresses {
			var reverseZone string
			var err error
			if deferRefresh {
				reverseZone, err = a.deleteManagedPTRForAddressDeferredRefresh(profile, client, ptrAddress, target)
			} else {
				reverseZone, err = a.deleteManagedPTRForAddress(profile, client, ptrAddress, target)
			}
			if reverseZone != "" {
				reverseZones = append(reverseZones, reverseZone)
			}
			if err != nil {
				return true, true, reverseZones, err
			}
		}
	}
	if !a.isTableOutput() {
		return true, false, reverseZones, a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, actionRow("delete", strings.ToUpper(record.Type), target, cleanString(record.Item["zone"]), client.View, "deleted DNS record"))
	}
	a.PrintSuccess("SUCCESS: deleted " + strings.ToUpper(record.Type) + " record " + target)
	return true, false, reverseZones, nil
}

func (a *App) selectDuplicateDeleteRecords(target string, matches []TypedRecord) ([]TypedRecord, error) {
	if a.dnsDeleteRecordSelector != nil {
		records, selected, err := a.dnsDeleteRecordSelector(target, matches)
		if err != nil {
			return nil, err
		}
		if !selected || len(records) == 0 {
			return nil, errDeleteCancelled
		}
		return records, nil
	}
	if !a.isTableOutput() || a.gum == nil || !a.gum.interactive() {
		return nil, duplicateDeleteError(target, matches)
	}

	selected, err := a.huhDuplicateDeleteSelect(target, matches)
	if err != nil {
		return nil, err
	}
	return selected, nil
}

func (a *App) huhDuplicateDeleteSelect(target string, records []TypedRecord) ([]TypedRecord, error) {
	if len(records) == 0 {
		return nil, cliError("no duplicate records available to select")
	}
	options := duplicateDeleteOptions(records)
	selected := []int{}
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewMultiSelect[int]().
				Title("Select duplicate DNS records to delete").
				Description("Use Space to select, Enter to continue, or Esc to cancel.").
				Options(options...).
				Value(&selected).
				Height(8),
		),
	).
		WithInput(a.Stdin).
		WithOutput(a.Stdout)
	if err := form.Run(); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return nil, errDeleteCancelled
		}
		return nil, err
	}
	if len(selected) == 0 {
		return nil, errDeleteCancelled
	}
	selectedRecords := make([]TypedRecord, 0, len(selected))
	for _, index := range selected {
		if index < 0 || index >= len(records) {
			return nil, cliError("invalid duplicate record selection")
		}
		selectedRecords = append(selectedRecords, records[index])
	}
	return selectedRecords, nil
}

func duplicateDeleteOptions(records []TypedRecord) []huh.Option[int] {
	options := make([]huh.Option[int], 0, len(records))
	for i, record := range records {
		options = append(options, huh.NewOption(duplicateDeleteChoice(i+1, record), i))
	}
	return options
}

func duplicateDeleteChoice(index int, record TypedRecord) string {
	fields := duplicateDeleteFields(record)
	return fmt.Sprintf("%d. %s %s | %s | zone=%s | ref=%s%s",
		index,
		fields["type"],
		fields["name"],
		fields["value"],
		fields["zone"],
		fields["ref"],
		duplicateDeleteCommentSuffix(fields["comment"]),
	)
}

func duplicateDeleteError(target string, records []TypedRecord) error {
	var builder strings.Builder
	fmt.Fprintf(&builder, "multiple records found for %s; run in an interactive terminal to choose records:\n", target)
	for i, record := range records {
		fields := duplicateDeleteFields(record)
		fmt.Fprintf(&builder, "  %d. type=%s name=%s value=%s zone=%s ref=%s%s\n",
			i+1,
			fields["type"],
			fields["name"],
			fields["value"],
			fields["zone"],
			fields["ref"],
			duplicateDeleteCommentSuffix(fields["comment"]),
		)
	}
	return cliError("%s", strings.TrimRight(builder.String(), "\n"))
}

func duplicateDeleteFields(record TypedRecord) map[string]string {
	return map[string]string{
		"type":    displayRecordTypeLabel(record.Type),
		"name":    recordName(record.Item, record.Type),
		"value":   recordValue(record.Type, record.Item),
		"zone":    cleanString(record.Item["zone"]),
		"comment": cleanString(record.Item["comment"]),
		"ref":     cleanString(record.Item["_ref"]),
	}
}

func duplicateDeleteCommentSuffix(comment string) string {
	if strings.TrimSpace(comment) == "" {
		return ""
	}
	return " | comment=" + comment
}

func duplicateDeleteRecordDescription(record TypedRecord) string {
	fields := duplicateDeleteFields(record)
	return fmt.Sprintf("%s %s | %s | zone=%s | ref=%s%s",
		fields["type"],
		fields["name"],
		fields["value"],
		fields["zone"],
		fields["ref"],
		duplicateDeleteCommentSuffix(fields["comment"]),
	)
}

func (a *App) confirmDNSDeleteRecords(target string, records []TypedRecord, skipConfirm bool) error {
	if len(records) == 1 {
		return a.confirmDNSDelete(target, records[0], skipConfirm)
	}
	if skipConfirm {
		return nil
	}
	confirmed, err := a.promptDNSDeleteBatchConfirmation(target, records)
	if err != nil {
		return err
	}
	if !confirmed {
		return errDeleteCancelled
	}
	return nil
}

func (a *App) confirmDNSDelete(target string, record TypedRecord, skipConfirm bool) error {
	if skipConfirm {
		return nil
	}
	confirmed, err := a.promptDNSDeleteConfirmation(target, record)
	if err != nil {
		return err
	}
	if !confirmed {
		return errDeleteCancelled
	}
	return nil
}

func (a *App) promptDNSDeleteBatchConfirmation(target string, records []TypedRecord) (bool, error) {
	if a.dnsDeleteBatchConfirmer != nil {
		return a.dnsDeleteBatchConfirmer(target, records)
	}
	if !a.isTableOutput() || a.gum == nil || !a.gum.interactive() {
		return false, cliError("delete confirmation requires an interactive terminal; rerun with -y to skip confirmation")
	}
	return a.huhDNSDeleteBatchConfirm(target, records)
}

func (a *App) huhDNSDeleteBatchConfirm(target string, records []TypedRecord) (bool, error) {
	confirmed := false
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title(fmt.Sprintf("Delete %d records?", len(records))).
				Description(deleteConfirmationBatchDescription(target, records)).
				Affirmative(fmt.Sprintf("Delete %d records", len(records))).
				Negative("Cancel").
				Value(&confirmed),
		),
	).
		WithInput(a.Stdin).
		WithOutput(a.Stdout)
	if err := form.Run(); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return false, errDeleteCancelled
		}
		return false, err
	}
	return confirmed, nil
}

func deleteConfirmationBatchDescription(target string, records []TypedRecord) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "Selected records for %s:\n", target)
	for _, record := range records {
		fmt.Fprintf(&builder, "- %s\n", duplicateDeleteRecordDescription(record))
	}
	builder.WriteString("This action is irreversible.")
	return builder.String()
}

func (a *App) promptDNSDeleteConfirmation(target string, record TypedRecord) (bool, error) {
	if a.dnsDeleteConfirmer != nil {
		return a.dnsDeleteConfirmer(target, record)
	}
	if !a.isTableOutput() || a.gum == nil || !a.gum.interactive() {
		return false, cliError("delete confirmation requires an interactive terminal; rerun with -y to skip confirmation")
	}

	return a.huhDNSDeleteConfirm(target, record)
}

func (a *App) huhDNSDeleteConfirm(target string, record TypedRecord) (bool, error) {
	confirmed := false
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Delete DNS record?").
				Description(deleteConfirmationDescription(target, record)).
				Affirmative("Delete").
				Negative("Cancel").
				Value(&confirmed),
		),
	).
		WithInput(a.Stdin).
		WithOutput(a.Stdout)
	if err := form.Run(); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return false, errDeleteCancelled
		}
		return false, err
	}
	return confirmed, nil
}

func deleteConfirmationDescription(target string, record TypedRecord) string {
	fields := duplicateDeleteFields(record)
	name := firstNonEmpty(fields["name"], target)
	return fmt.Sprintf("%s %s | %s | zone=%s | ref=%s%s",
		fields["type"],
		name,
		fields["value"],
		fields["zone"],
		fields["ref"],
		duplicateDeleteCommentSuffix(fields["comment"]),
	)
}

func (a *App) runDNSDeletePTR(ipValue string, skipConfirm bool) error {
	profile, client, err := a.configuredClient()
	if err != nil {
		return err
	}
	address, err := netip.ParseAddr(strings.TrimSpace(ipValue))
	if err != nil {
		return cliError("full IP address is required. Use: ib dns delete ptr <ip-address>")
	}
	reverseZone, matches, err := ptrMatches(client, address)
	if err != nil {
		return err
	}
	if len(matches) == 0 {
		return cliError("no PTR record found for %s in reverse zone %s and view %s", address, reverseZone, client.View)
	}
	if len(matches) > 1 {
		return cliError("multiple PTR records found for %s in reverse zone %s. Delete one _ref manually", address, reverseZone)
	}
	ref, err := recordRef(matches[0])
	if err != nil {
		return err
	}
	if err := a.confirmDNSDelete(address.String(), matches[0], skipConfirm); err != nil {
		if errors.Is(err, errDeleteCancelled) {
			a.PrintInfo("INFO: delete cancelled")
			return nil
		}
		return err
	}
	if _, err := client.Request(http.MethodDelete, ref, nil, nil); err != nil {
		a.auditDNSRecordFailure(profile, client, "delete", "dns.record.delete", "ptr", address.String(), reverseZone, matches[0].Item, err)
		return err
	}
	a.auditDNSRecordDelete(profile, client, matches[0], address.String())
	a.queueRecordCacheRefreshAfterWrite(profile, reverseZone)
	if !a.isTableOutput() {
		return a.emitObject("Action", []string{"status", "action", "type", "name", "zone", "view", "message"}, actionRow("delete", "PTR", address.String(), reverseZone, client.View, "deleted PTR record"))
	}
	a.PrintSuccess(fmt.Sprintf("SUCCESS: deleted PTR record %s from reverse zone %s", address, reverseZone))
	return nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
