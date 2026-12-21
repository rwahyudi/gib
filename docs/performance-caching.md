# Performance & Caching

`ib` is built for large Infoblox DNS zones and IPAM read workflows. List and
search commands prefer the selected local or global Badger cache, DNS record reads use `/allrecords`
to avoid one request per record type, and multi-zone searches run with a bounded
worker pool.

## Quick Model

| Area | Behavior |
| --- | --- |
| Cache scope | DNS rows are keyed by profile, normalized endpoint, username, DNS view, and zone. IPAM rows use that same identity plus network view or IP. |
| Freshness | Fresh until `cached_at + cache_ttl`; `fresh_until` is not stored. |
| Stale window | Record and targeted IPAM rows can be served stale until `stale_expires_at`; IPAM list/search can serve older cached rows by default. |
| Revalidation | Stale rows return immediately; DNS rows renew locally when cached zone serials match, otherwise background refresh starts are lease-protected and batched for multi-zone search, with batch dispatch ordered by descending cached record count. |
| IPAM/DHCP refresh | IPAM and DHCP reservation cache refreshes skip serial checks and re-download the target WAPI data. Unqualified network list/search merges unscoped network/container rows with per-view rows so all visible IPAM objects are represented. DHCP reservation rows are keyed by requested network view, including an unscoped list; an ambiguous plain response exactly at the 20,000-row page limit fails as incomplete and is never displayed or cached. |
| Read endpoint | GET requests use `read_server` when configured, with `read_server_verify_ssl` and an optional `read_tls_fingerprint` pin controlling that endpoint's TLS trust; high-parallel DNS search can spread a configured share back to primary. |
| Write endpoint | POST, PUT, and DELETE always use the primary Grid Master. |
| Grid operations | Grid commands query WAPI directly without the local cache. Restart status is still a NIOS snapshot: `ib` does not request a fresh Grid poll. |
| Workers | Global and recursive search load multiple zones in parallel, limited by `dns_search_worker_limit`; the active/root zone is submitted first, then remaining zones descend by cached record count. |
| Connections | The WAPI HTTP client keeps an idle connection pool sized from `dns_search_worker_limit` for better TLS reuse. |

Default tuning in the profile config `[meta]` section:

| Setting | Default | Meaning |
| --- | ---: | --- |
| `cache_ttl` | `300` seconds | Normal freshness for zone, record, and IPAM cache rows. |
| `records_cache_swr_ttl` | `259200` seconds | How long expired record, IPAM, and DHCP reservation rows can be served stale while revalidating. |
| `dns_search_worker_limit` | `16` | Maximum parallel zone workers during multi-zone search. |
| `dns_search_primary_read_percent` | `20` | Primary-server share for global-search worker GETs when `dns_search_worker_limit` is greater than 10 and `read_server` is configured. |
| `max_background_worker_wait` | `3` seconds | Maximum wait for an active same-zone refresh before foreground WAPI work. |
| `completion_cache_prefetch` | `true` | Whether cache-backed shell completion starts background refresh helpers for missing or stale DNS/IPAM context caches. |
| refresh lease TTL | `300` seconds | Local lock lifetime that prevents duplicate refresh subprocesses. |

Settings are read once on demand and shared by workers within a command.
Configuration writes invalidate that snapshot; edits from another process are
picked up by the next command. Existing cache rows still use the current
`cache_ttl`, without rewriting their payloads.

## Cache Decision Flow

![Nord cache decision flow](assets/cache-decision-flow.svg)

The important performance point is the stale-while-revalidate path: if a record
or IPAM cache row is expired but still inside `records_cache_swr_ttl`, the user
gets cached data immediately. Multi-zone DNS search also reuses cached zone-list
SOA serials: when the zone serial matches the record-cache serial, `ib` renews
the stale record row locally and avoids both a per-zone serial HTTP request and
a detached refresh helper. Stale multi-zone rows that still need background
revalidation are handed to one batch helper instead of one helper process per
zone; before dispatch, leased zones are sorted by descending cached record count
with a lexical zone-name tie-breaker so the largest cached zones enter the
helper worker pool first. The helper snapshots cache rows, releases Badger
before WAPI serial and `/allrecords` requests, then reopens it only after all
batch network work completes to apply unchanged snapshots. `ib net list` and
`ib net search` prefer latency even
more aggressively: when network-view, network, or container cache rows exist,
they return those rows even after SWR expiry and queue a background refresh. Use
`--refresh` on those commands, or on `ib dhcp reservation list`, when the
command must block for fresh WAPI data.
DNS record reads and targeted IPAM reads only block on Infoblox when the row is
missing, changed, serial-less, or already outside the stale window. Before doing
that foreground work, they wait up to `max_background_worker_wait` seconds for
an active refresh of the same cache scope to finish.

For IPAM list/search, cached parent CIDRs are not expanded into synthetic child
rows. Results only include network and container objects returned by Infoblox or
already present in the selected cache.

Shell completion never performs a foreground Infoblox refresh for zone names,
record names, IPAM network CIDRs, or range names. With `completion_cache_prefetch = true`,
cache-backed completion starts only the matching detached refresh helper when
the selected zone-list, record, network-list, container-list, or range-list cache row is
missing or stale. Cheap completions for commands, flags, output formats,
columns, sorts, and record types skip Badger entirely. PTR delete completion
reads cached PTR records from cached reverse zones and completes owner IPs
instead of forward-zone names. With `completion_cache_prefetch = false`,
completion only reads selected cache rows and does not start background refresh
helpers.

`ib net range list` and `ib net range search` populate the range metadata cache.
Range-name completion filters those rows to the exact positional subnet and
`--network-view`, if supplied. `next-ip --range` resolves the range live and
asks the primary Grid Master for available IPs; no available IPs are cached.

`ib dns view diff` reads records through the existing per-view caches and
notifies on stderr when either side uses stale rows. `--refresh` fetches both
views live. Completion uses cached zone membership only; background prefetch
can populate missing view lists without a foreground Infoblox request.

## Read, Write, And Worker Flow

![Nord read/write and worker cache flow](assets/cache-workers.svg)

Read-only traffic can use a Grid Master Candidate when `ib config new/edit`
finds one that supports read-only WAPI access and passes its own TLS trust check.
When an operator accepts an untrusted certificate, its SHA-256 certificate
fingerprint is saved as `read_tls_fingerprint`; the pin applies only to that
read endpoint.
Writes never use that endpoint: create, edit, delete, and zone mutation commands
stay on the primary Grid Master. DHCP reservation refreshes queued after those
writes also read from the primary before repopulating the affected cache rows.
When `dns_search_worker_limit` is greater than 10 and `read_server` is distinct
from the primary server, global DNS search assigns `dns_search_primary_read_percent`
of record-loading workers to primary GETs and leaves the other workers on the
read server. Worker clients share the same pooled HTTP transport, so keep-alive
reuse remains sized from `dns_search_worker_limit` across both endpoints. Set
`dns_search_primary_read_percent = 0` to keep all worker GETs on the read
server.

## What The Workers Do

For a global search, `ib` first loads the searchable zone list, filters out
secondary zones, preloads matching record-cache rows with one Badger handle,
and then assigns zones to search workers. Each worker uses the preloaded row
when it is fresh or inside the SWR window, then falls back to the per-zone
cache/WAPI path only for missing or expired rows. Stale rows queued for batch
revalidation after the search are dispatched to the hidden refresh helper in
largest-cached-zone-first order. Each per-zone record load:

1. Use the preloaded Badger row, or open the Badger cache when a fallback is required.
2. Read the zone's `records` key.
3. Decode JSON records when a cache row exists.
4. Decide fresh, stale-inside-SWR, or expired-outside-SWR.
5. When a multi-zone search has a matching cached zone-list SOA serial, renew
   unchanged stale record rows locally without a per-zone HTTP serial check.
6. For missing, changed, serial-less, or expired-outside-SWR rows, wait briefly for any active same-zone
   refresh lease, then re-read cache if the helper completed.
7. Acquire a refresh lease and launch a detached refresh only when needed.
8. Normalize, deduplicate, sort, and match records by name, value, and comment.

The progress label `Checking cache` covers all of that local work. It can still
take visible time for large cached zones because JSON decoding and record
normalization happen before matching.

## Badger Cache Keyspace

![Nord Badger cache keyspace diagram](assets/badger-cache-keyspace.svg)

Badger keys are grouped by prefixes. Every cache identity includes the profile
name, normalized endpoint, and username, so repointing a profile or changing
its credentials cannot reuse another Grid's rows. `zones` caches authoritative
zone-list payloads per identity and view. `records` stores `/allrecords`
payloads per identity, view, and zone. `network_views`, `networks`,
`network_containers`, `network_ranges`, `ipv4_addresses`, and `dhcp_reservations` store IPAM and
DHCP reservation read payloads. DHCP reservation writes invalidate both the
affected network-view row and the unscoped row before queuing refreshes.
IPAM cache rows include extensible attributes (`extattrs`) when the WAPI returns them.
Extensible attributes are cached alongside other network, container, and address fields,
and are available immediately from cache for `net list`, `net search`, `net show`, and `net address` output.
`record_refresh_locks` and `net_refresh_locks` prevent duplicate background
refreshes for the same cache scope.

Cache values store Infoblox payloads as JSON. The CLI normalizes those
payloads into typed records or IPAM rows when listing, searching, completing, or
displaying data.

## Cache Updates After Changes

Successful record create, edit, and delete operations remove the affected
zone's record cache row and launch a background revalidation. A/AAAA workflows
that also update PTR records, plus HOST creates, queue refreshes for both the
forward and reverse zones.

Successful DNS zone create and delete operations refresh the zone-list cache in
the background. Deleting a zone removes that zone's record cache instead of
trying to refresh records for a zone that no longer exists.

Successful DHCP reservation creates, edits, and deletes invalidate the affected
network-view and unscoped reservation-list rows, then queue lease-protected
background refreshes. The list command applies filters after loading the
canonical cached fixed-address rows.

Use these commands when troubleshooting cache behavior:

```bash
ib config cache status
ib config cache clear
```

Search matching accepts multiple required terms and repeatable `--any` alternatives (or the `--or` alias); matching remains across record name, value, and comment fields. For example, `ib dns search web prd --any tst --or dev --global --debug` requires `web` and `prd`, plus either `tst` or `dev`, while printing timing lines to stderr.

`ib config cache clear` fences in-flight DHCP refreshes and removes the
selected local/global cache rows. The fence remains in Badger so a refresh
that was already running cannot resurrect cleared DHCP reservations.

Use `ib dns search KEYWORD --global --debug` to print timestamped command,
WAPI, and cache timing lines to stderr while keeping stdout unchanged. Cache
sources include `fresh cache`, `stale cache`, `serial-valid cache`, and
`allrecords`. `IB_SEARCH_DEBUG=1` remains available for the older per-zone
search cache-source output.
