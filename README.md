<p align="center">
  <a href="https://github.com/rwahyudi/gib/releases/latest"><img src="https://img.shields.io/github/v/release/rwahyudi/gib?color=0ea5e9" alt="Latest release"></a>
  <img src="https://img.shields.io/badge/go-1.26.12-00ADD8" alt="Go 1.26.12">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-22c55e" alt="MIT license"></a>
</p>

`gib` installs the `ib` command: a lightweight, operator-focused CLI for Infoblox DNS and IPAM work from the shell.

It is built for daily record and network tasks: compact tables for humans, plain JSON/CSV for automation, safe read/write routing, dynamic completion, and cache-backed searches that stay responsive on large zones.

<p align="center">
  <img src="./docs/assets/ib-demo.gif" width="100%" alt="Animated demo of using the ib Infoblox CLI">
</p>

## What `ib` helps you do

- Manage local and Linux-global Infoblox profiles with encrypted credentials.
- Work in the right DNS context from saved defaults, shell-session view/zone state, environment variables, or one-command `--view` and `--zone` overrides.
- List, search, create, edit, and delete DNS records with type filters, exclusions, sorting, selected columns, duplicate selection, and confirmation.
- Reconcile A, AAAA, CNAME, and PTR records idempotently with `ib dns ensure`, including conservative forward/PTR synchronization and machine-readable change status.
- Read IPAM network views, IPv4 networks, containers, named ranges, addresses, VLAN assignments, and next available IPs.
- Manage DHCP fixed-address reservations with explicit IPv4 addresses or next-available IP allocation from an IPAM network.
- Route read-only GET requests to a validated Grid Master Candidate with separate TLS trust while keeping POST, PUT, DELETE, and next-IP function calls on the primary Grid Master.
- Use Badger-backed zone, record, IPAM, VLAN, and DHCP reservation caches with bounded workers and stale-while-revalidate refreshes.
- Generate dynamic shell completion for profiles, views, zones, records, networks, record types, flags, columns, and output formats.
- Emit optional JSON Lines audit events for successful DNS/config writes and failed DNS record WAPI mutations while keeping read workflows quiet.

## Install

For Fedora or EPEL, Copr is the shortest path when you want a distro-built package. The Copr package is named `gib` and installs the command as `/usr/bin/ib`; the GitHub release RPM and DEB install it as `/usr/local/bin/ib`.

```bash
sudo dnf install dnf-plugins-core
sudo dnf copr enable rwahyudi/gib
sudo dnf install gib
```

GitHub release assets use stable filenames, so `/releases/latest/download/...` always points at the newest published version. Linux release assets are built with `CGO_ENABLED=0`, so they do not require a specific glibc version. macOS archives are published as `ib_darwin_amd64.tar.gz` and `ib_darwin_arm64.tar.gz` and are used by the Homebrew cask.

Linux tarball:

```bash
curl -fL https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.tar.gz | tar -xz ib
sudo install -m 0755 ib /usr/local/bin/ib
ib -v
ib --help
```

RPM or DEB package:

```bash
curl -fLO https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.rpm
sudo dnf install ./ib_linux_amd64.rpm

curl -fLO https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.deb
sudo apt install ./ib_linux_amd64.deb
```

GitHub release RPM and DEB packages install `ib` to `/usr/local/bin/ib`, Bash completion to `/etc/bash_completion.d/ib`, and the manual page to `/usr/share/man/man1/ib.1` (`man ib`). Copr RPMs use `/usr/bin/ib`. For the tarball, install completion manually:

```bash
sudo mkdir -p /etc/bash_completion.d
ib config completion bash | sudo tee /etc/bash_completion.d/ib >/dev/null
```

Open a new shell after installing completion.

macOS (Homebrew):

```bash
brew install --cask rwahyudi/tap/ib
ib -v
ib --help
```

Tagged releases update the `rwahyudi/tap` cask. To upgrade an existing
installation, run `brew update` followed by `brew upgrade --cask rwahyudi/tap/ib`.

### macOS Gatekeeper warning

macOS Gatekeeper checks downloaded software before running it. If the Homebrew
cask binary triggers “Apple could not verify `ib` is free of malware,” macOS
could not verify that downloaded artifact under its normal security checks.
That warning is not, by itself, evidence that `ib` is malware. It can appear
when an executable does not have the signing and notarization expected by
Gatekeeper.

You do not need an Apple Developer Program membership to build and run `ib`
locally. If you trust this project but want to avoid the cask artifact, build
from source and run the resulting binary from your user directory:

```bash
git clone https://github.com/rwahyudi/gib.git
cd gib
mkdir -p "$HOME/bin"
env GOCACHE=/tmp/go-build GOMODCACHE=/tmp/go-mod \
  go build -buildvcs=false -o "$HOME/bin/ib" ./cmd/ib
"$HOME/bin/ib" -v
```

If both the Homebrew-installed and local copies are present, check which one
your shell resolves first with `type -a ib`. Run `"$HOME/bin/ib"` explicitly or
put `$HOME/bin` before Homebrew in `PATH`. For other source-build options, see
[Build From Source](docs/build-from-source.md).

Windows ZIP:

```powershell
New-Item -ItemType Directory -Force "$HOME\bin" | Out-Null
$archive = "$env:TEMP\ib_windows_amd64.zip"
Invoke-WebRequest "https://github.com/rwahyudi/gib/releases/latest/download/ib_windows_amd64.zip" -OutFile $archive
Expand-Archive $archive "$HOME\bin\ib-latest" -Force
Copy-Item "$HOME\bin\ib-latest\ib.exe" "$HOME\bin\ib.exe" -Force
$binPath = Join-Path $HOME "bin"
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (($userPath -split ';') -notcontains $binPath) {
    [Environment]::SetEnvironmentVariable("Path", (($userPath, $binPath | Where-Object { $_ }) -join ';'), "User")
}
if (($env:Path -split ';') -notcontains $binPath) {
    $env:Path = (($env:Path, $binPath | Where-Object { $_ }) -join ';')
}
```

Open a new PowerShell window so the user `PATH` change is loaded, then run `ib config completion windows`. For source builds, see [Build From Source](docs/build-from-source.md). For publishing, see [Release Process](docs/release-process.md) and [Release Notes](docs/release-notes.md).

## First run

Create a profile, choose the active DNS context, then run the first read:

```bash
ib config new --default
ib dns view use "DNS Zone View"
ib dns zone use example.com
ib dns list
```

Profiles store the primary server, primary TLS trust or pinned certificate fingerprint, auto-detected WAPI version, optional validated GCM read endpoint with independent TLS settings, credentials, DNS view, default zone, and audit logging settings. Passwords are encrypted at rest. Unix builds use a key file; native Windows builds use user-scope DPAPI for new writes and can still read existing `enc:v1` key-file profiles.

Local profiles live under `~/.ib/`. On Linux, `sudo ib config new --global-config [PROFILE]` creates a shared profile under `/etc/ib/`; normal commands merge `/etc/ib/config` with `~/.ib/config` so user-local metadata can select a global profile without copying secrets.

Do not commit `~/.ib/config`, `~/.ib/key`, `/etc/ib/config`, `/etc/ib/key`, audit logs, or cache data.

## Daily workflows

| Workflow | Start with | Notes |
| --- | --- | --- |
| Configure access | `ib config new --default` | Validates server reachability, primary/read-endpoint TLS trust, credentials, WAPI version, DNS defaults, and optional audit logging. |
| List records | `ib dns list` | Uses the current DNS view/zone unless a positional zone, `--view`, or `--zone` is supplied. CIDR inputs are normalized to their network address: `ib dns list 10.128.0.1/24` looks up `10.128.0.0/24`. |
| Search records | `ib dns search app` | Searches record name, value, and comment fields case-insensitively by default. Multiple positional terms must all match; repeated `--any` or `--or` terms require at least one match. Use `--case-sensitive` to preserve case. Add `--global` for all searchable zones or `-r` for child zones under the current/root zone. |
| Create records | `ib dns create host app 192.0.2.10 -c "Application host"` | Type-first syntax keeps A, AAAA, CNAME, host, MX, NS, PTR, SRV, and TXT workflows consistent. |
| Ensure records | `ib dns ensure a app 192.0.2.10` | Idempotently creates or updates A, AAAA, CNAME, or PTR records; JSON reports status, `changed`, and forward/PTR outcomes. |
| Edit or delete records | `ib dns edit host app 192.0.2.20` | Deletes match forward DNS names case-insensitively and prompts for confirmation unless `-y` is used. |
| Delete a zone | `ib dns zone delete example.com` | Requires an interactive confirmation; use `-y` only for deliberate automation. |
| Read IPAM | `ib net list prod` | Lists or searches IPv4 networks and containers, including assigned VLAN fields when WAPI supports them. |
| Find addresses | `ib net next-ip 192.0.2.0/24 -n 3` | Resolves networks and containers, then asks the primary server for current next-IP results. |
| Discover named ranges | `ib net range search SDDCProd` | Shows range names, subnets, network views, and start/end addresses. |
| Reserve DHCP addresses | `ib dhcp reservation create 00:11:22:33:44:55 --next-ip 192.0.2.0/24` | Creates a fixed-address reservation; use `IP MAC` when the address is already known. MACs accept colon, hyphen, Cisco-period, or 12-hex continuous formats. |
| Inspect VLANs | `ib vlan list` | Derives VLAN rows from IPAM network/container metadata; stock NIOS has no VLAN CRUD WAPI. |

## Examples

### Browse and search DNS

DNS record commands use your current view and zone unless you override them.

```bash
ib dns view list
ib dns zone list
ib dns list
ib dns list 192.0.2.32
ib dns list --sort name --columns name,value,ttl
ib dns search web prd --any tst --or dev
ib dns search "web app" prd
ib dns search Web PRD --case-sensitive
ib dns search app --global
```

A bare IPv4 address uses its `/24` reverse DNS scope. For example,
`ib dns list 192.0.2.32` looks up `192.0.2.0/24` and prints an `INFO` notice
to stderr. Specify a CIDR to use a different prefix.

Search terms can match different fields on the same record: `web` might match
the name while `prd` matches the comment. Quote terms that contain spaces.

### Compare a DNS zone across views

```bash
# Reuse cached records when available
ib dns view diff example.com internal external

# Fetch both views live
ib dns view diff example.com internal external --refresh

# Include available TTLs and comments, and export for a script
ib dns view diff example.com internal external --details -o json
```

The diff reports records unique to either view and record values that differ.
The order of values does not matter. `--details` compares explicit TTLs and
comments returned by Infoblox; it does not calculate inherited TTLs. For example:

| Status | Record | Internal | External |
| --- | --- | --- | --- |
| Only in internal | `admin.example.com` A | `192.0.2.10` | — |
| Only in external | `public.example.com` A | — | `198.51.100.20` |
| Changed | `www.example.com` A | `192.0.2.30` | `198.51.100.30` |

Tab suggests only zones known to exist in at least two views. If `example.com`
exists in `internal`, `test`, and `external`, selecting `internal` first leaves
`test` and `external` for the second view. On a cold cache, type the arguments
directly or try Tab again after background prefetch has populated the cache.
The command compares one exact zone and does not change your active view. A missing
or unreadable side is reported as an error, not an empty zone.

### Create, edit, and delete DNS records

These commands change records in your current DNS context. Delete prompts for
confirmation by default.

```bash
ib dns create a app 192.0.2.10 -c "Application server"
ib dns edit a app 192.0.2.20
ib dns create ptr 192.0.2.10 app.example.com
ib dns delete a app
```

### Ensure DNS records

`ib dns ensure TYPE NAME VALUE` is an idempotent reconciliation command for A,
AAAA, CNAME, and PTR records. For PTR, `NAME` is the IP address and `VALUE` is
the PTR target. A and AAAA ensures reconcile the corresponding PTR by default;
use `--noptr` to manage only the forward record. CNAME and direct PTR ensures
manage only the specified record.
The command checks current state on the primary Infoblox server instead of
using the local cache or a read replica.

```bash
ib dns ensure a app 192.0.2.10
ib dns ensure aaaa app 2001:db8::10 --ttl 3600 --comment "Application host"
ib dns ensure cname www app.example.com
ib dns ensure ptr 192.0.2.10 app.example.com -t 5
ib dns ensure a app 192.0.2.10 --noptr
```

`--ttl` and `--comment` apply only to the specified record; omitting either
leaves that record's existing metadata unchanged. Pass `--comment ''` to clear
its comment. Automatic PTR reconciliation for A/AAAA does not infer ownership
from a PTR target: if preflight finds an unrelated PTR at the requested address,
it refuses to replace it. A direct `ib dns ensure ptr IP TARGET` may replace the
PTR record matched for that IP.
When changing an A/AAAA address, `ensure` does not delete the old PTR: matching
its target would not establish ownership. The result reports the old address
so you can review that PTR separately.

Use JSON when a script needs an exact change decision. The result reports
`status` (`created`, `updated`, or `unchanged`), a boolean `changed`, and
separate `forward` and `ptr` outcomes. Failures exit nonzero. Validation and
preflight failures may emit no JSON; if a forward write succeeds before a PTR
write fails, the JSON result reports `status: "partial"`. The two writes are
not atomic, so serialize automation that manages the same records.

Ansible can use the JSON change bit to report idempotence accurately:

```yaml
- name: Ensure application DNS address
  ansible.builtin.command:
    argv: [ib, dns, ensure, a, app, 192.0.2.10, -o, json]
  register: dns_ensure
  changed_when: dns_ensure.rc == 0 and (dns_ensure.stdout | from_json).changed
```

### Inspect networks and addresses

```bash
ib net view list
ib net list
ib net search 192.0.2.0/24
ib net show 192.0.2.0/24
ib net address 192.0.2.10
ib net next-ip 192.0.2.0/24 -n 3
```

### Named IPv4 ranges

List ranges or search by part of the name, then use the exact name shown in the
results to find an IP within that range:

```bash
ib net range list
ib net range search SDDCProd
ib net next-ip --range SDDCProd_PrivRange

# If the name matches multiple ranges, substitute the subnet from the search:
ib net next-ip 192.0.2.0/24 --range SDDCProd_PrivRange
```

List and search show one row per range. The label is the Infoblox range name,
or its comment when no name is set. Search is case-insensitive. `next-ip`
checks availability live within the chosen range; it does not reserve an IP.

Tab-complete `--range` from cached metadata. Put the subnet before `--range` to
limit suggestions to that subnet. Run `ib net range list --refresh` to populate
or reload the cache.

### DHCP reservations

```bash
ib dhcp reservation list
ib dhcp reservation show 192.0.2.25
ib dhcp reservation create 192.0.2.25 00:11:22:33:44:55 --name printer -c "Lab printer"
ib dhcp reservation create 00:11:22:33:44:66 --next-ip 192.0.2.0/24
ib dhcp reservation edit 192.0.2.25 --name printer-new
ib dhcp reservation delete 192.0.2.25
```

Reservations use the Infoblox fixedaddress object. Reads use GET routing, while create, edit, delete, and next-IP allocation use the primary server.

```
ib dhcp reservation list [SEARCH] [--network-view VIEW] [--name NAME] [--comment COMMENT] [--refresh]
ib dhcp reservation show IP [--network-view VIEW]
ib dhcp reservation create IP MAC [--network-view VIEW] [-n|--name NAME] [--comment COMMENT]
ib dhcp reservation create MAC --next-ip NETWORK [--network-view VIEW] [-n|--name NAME] [--comment COMMENT]
ib dhcp reservation edit IP [--mac MAC] [--network-view VIEW] [--name NAME] [--comment COMMENT]
ib dhcp reservation delete IP [--network-view VIEW] [-y|--yes]
```

create requires either positional IP MAC or positional MAC with --next-ip NETWORK (an IPv4 CIDR). MACs are accepted in colon, hyphen, Cisco-period, and continuous 12-hex formats and are normalized to lowercase colon form. For next-IP creates, a minimal POST response is checked with a primary GET when a reference is available; if the allocated address still cannot be confirmed, ib reports partial success and says not to retry. On edit, --network-view selects the source reservation and cannot move it to another view; edit requires at least one other field. Delete prompts for confirmation unless --yes is supplied.

### DHCP leases

```bash
ib dhcp lease list --state ACTIVE
ib dhcp lease show 192.0.2.25
```

Leases are read live from the WAPI `lease` object and are never cached. List supports `SEARCH`, `--network-view`, `--network`, `--mac`, `--hostname`, `--state`, `-C|--columns`, and `-s|--sort`; omitted network views use `default`.

```
ib dhcp lease list [SEARCH] [--network-view VIEW] [--network NETWORK] [--mac MAC] [--hostname HOSTNAME] [--state STATE]
ib dhcp lease show IP [--network-view VIEW]
```

### Inspect VLANs

```bash
ib vlan list
ib vlan search lab
ib vlan show 123
```

### Inspect the Infoblox Grid

```bash
ib grid status
ib grid members
ib grid members ddi.example.com -o json
ib grid restart-status
ib grid restart-requests
ib grid restart-progress
ib grid upgrades status
ib grid upgrades status --type VNODE
ib grid upgrades groups
ib grid upgrades schedules
ib grid upgrades distributions
ib grid licenses pools
ib grid licenses members
ib grid licenses grid-wide
```

Grid commands only read WAPI data. `restart-status` shows the appliance's
last reported restart-needed state without requesting a fresh poll.
`NO_REQUEST` is not the same as `NO`. Changed objects and restart progress
are separate views; a listed change by itself does not prove a service needs
another restart.

`upgrades` defaults to upgrade status; `licenses` defaults to pool inventory.
Use `upgrades status --type GRID|GROUP|VNODE|PNODE` to select a WAPI
status type. Member licenses are identified by hardware ID, as returned by WAPI.

Tables use green for healthy or successful states, yellow for warnings or
pending work, and red for failures or expired licenses. Status labels are
always shown, even without color. Missing values are shown as a dash or
`Not reported`.
Available data depends on the profile's WAPI version and permissions.

### Export results

```bash
ib dns search app --global --sort zone --columns zone,name,value -o csv > records.csv
ib net range search SDDCProd -o json
ib dhcp lease list --state ACTIVE -o csv > active-leases.csv
```

### Specify a zone or network view when needed

Use `--zone` to override the current DNS zone for one command. Use
`--network-view` if the same subnet and range name appear in more than one IPAM
view. If a name still matches multiple ranges in that subnet and view, add
`--range-start` with the exact first IP shown in the search results.

```bash
ib dns list --zone example.com
ib net next-ip 192.0.2.0/24 --network-view default --range SDDCProd_PrivRange
```

## Output controls

`-o, --output table|json|csv` is available from the root command and applies to every command. Table output is styled for operators; JSON and CSV remain plain for `jq`, spreadsheets, and scripts.

List-style commands can sort rows and select columns:

```bash
ib dns list --sort=-name --columns zone,name,value
ib dns zone list --sort zone --columns zone,format,comment -o json
ib net list --sort network --columns network,type,extattrs -o json
```

Every `ib net` output command supports `-C`, `--columns`, and `--column`
with a comma-separated list of fields. Tab completion suggests fields for the
current command. For `net next-ip`, put `--range NAME` before the column flag
to complete range-specific fields.

```bash
ib net view list --column name
ib net show 192.0.2.0/24 -C network,comment
ib net range search SDDCProd -C name,network,network_view
ib net next-ip --range SDDCProd_PrivRange --column ip -o csv
```

DNS record fields include `type`, `name`, `value`, `zone`, `ttl`, and `comment`. Zone fields include `zone`, `view`, `format`, `ns_group`, and `comment`. Network default output includes `network`, `type`, `assigned_vlan`, `assigned_vlan_name`, `comment`, and `extattrs`; `network_view` is available through `--columns`.

## How it stays safe and fast

<p align="center">
  <img src="./docs/assets/readme/workflow.svg" width="100%" alt="ib operational model for shell context, read/write routing, cache, and output">
</p>

<p align="center">
  <img src="./docs/assets/audit-write-flow.svg" width="100%" alt="ib audit flow for successful and failed DNS writes with redacted JSON Lines events">
</p>

`cmd/ib/main.go` starts the Cobra CLI and hands behavior to `internal/ibcli`. Profile loading decrypts the stored password, resolves the current DNS view/zone, and builds the WAPI client.

When a profile has a validated `read_server`, read-only GET requests can use that endpoint with its own TLS setting or certificate pin. Create, update, delete, and next-IP function calls always use the primary Grid Master. WAPI responses are size-limited and cancel when the command receives Ctrl-C.

Zone, record, IPAM, VLAN, and DHCP reservation rows are cached in `~/.ib/cache.badger/` for local profiles or `/etc/ib/cache.badger/` for Linux global profiles. Cache namespaces include the profile endpoint, so repointing a profile cannot reuse another Grid's data. Record, IPAM, and DHCP reservation freshness is calculated from `cached_at + cache_ttl`; stale rows inside `records_cache_swr_ttl` can be returned immediately while one lease-protected refresh runs in the background. Use `ib dhcp reservation list --refresh` when the list must wait for fresh WAPI data. Large DNS searches use bounded workers, reuse cache rows, and batch stale multi-zone record revalidation.

For the deeper cache and worker model, see [Performance & Caching](docs/performance-caching.md).

## Debugging and completion

Generate dynamic Bash completion:

```bash
ib config completion bash > ~/.ib-complete.bash
. ~/.ib-complete.bash
```

On Windows, install native PowerShell completion for the current user:

```powershell
ib config completion windows
```

The generated completion calls the installed `ib` binary for profiles, DNS views, zones, records, IPAM network views, subnets, range names, flags, and output formats.

To see what a command is doing and how long each step takes, add `--debug`. Debug output is written to stderr, so JSON and CSV stdout stay script-friendly:

```bash
ib dns list --debug -o csv > records.csv
ib dns search app --global --debug
```

If a DNS write reports a non-JSON WAPI response, `ib` prints the WAPI object, HTTP status, content type, and a short response snippet. An HTML snippet usually means the configured server, WAPI version, credentials, or a proxy/login page is answering the WAPI request instead of Infoblox JSON.

## Command map

| Module | Purpose | Start here |
| --- | --- | --- |
| `config` | Manage profiles, encrypted credentials, completion, and cache. | `ib config new --default` |
| `dns` | Manage Infoblox DNS views, zones, records (including idempotent `ensure`), searches, next-IP lookups, and context overrides. | `ib dns list` |
| `net` | Manage IPAM network views, IPv4 networks, containers and ranges, addresses, and next-IP lookups. | `ib net list` |
| `dhcp` | Manage DHCP fixed-address reservations with list, show, create, edit, and delete workflows. | `ib dhcp reservation list` |
| `vlan` | List, search, inspect, and select VLANs derived from IPAM VLAN metadata. | `ib vlan list` |
| `grid` | Inspect member health, restart state, upgrades, and licensing without changing the Grid. | `ib grid status` |

Use `ib <module> --help` or `ib <module> <command> --help` for the full command-specific reference generated by the current binary.

## License

`gib` is licensed under the MIT License. See [LICENSE](LICENSE). Binary release archives also include [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md) for bundled Go dependency notices. The dependency policy is documented in [docs/licensing.md](docs/licensing.md).
