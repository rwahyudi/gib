# Release Notes

## Unreleased

## v0.4.11 - 2027-01-01

### Quickstart

- Refresh the Quickstart guide with clearer installation paths and module-based
  examples. The terminal demo now has a separate animated play/stop control.

### Dependencies

- Refresh Go dependencies and update the bundled third-party license notices.

## v0.4.10 - 2026-12-10

### IPAM

- Select output fields on any `ib net` output command with `-C`, `--columns`,
  or `--column`. Help lists all three spellings, and shell completion suggests
  valid fields for the current command, including range-specific fields for
  `net next-ip --range`. Default output is unchanged.

## v0.4.9 - 2026-12-10

### IPAM and DNS

- Find the next available IP in a named IPv4 range with `ib net next-ip --range NAME`. Use `ib net range list` and `ib net range search NAME` to discover ranges and warm the shell completion cache. Supply a subnet to narrow both lookup and completion.
- A bare IPv4 address passed to `ib dns list` now selects its `/24` reverse DNS scope and prints an `INFO` notice to stderr without changing JSON or CSV output.
- The README now groups command examples by workflow and shows when a network view or zone override is needed.

### Dependencies

- Build with Go 1.26.12 and update direct and transitive build dependencies on their current module paths. The Charmbracelet v2 migration is not part of this release.

## v0.4.8 - 2026-11-12

### Release Process

- Published binaries are now gated on a reachable-vulnerability scan of imported modules and the Go standard library. The scan uses a pinned `govulncheck` and runs before GoReleaser publishes assets, so a finding blocks the release instead of shipping it.
- The same pinned scan also runs in CI and the security workflow, and is available locally as `scripts/check-vulnerabilities.sh`.

## v0.4.7 - 2026-11-12

### Security

- Release builds now use Go 1.26.11, which fixes GO-2026-6859, an HTTP/1 server crash caused by a `MaxBytesReader` header race in `net/http`. `govulncheck` reported the vulnerable `net/http@go1.26.10` standard library as reachable from the CLI's HTTP client, WAPI header handling, and formatting paths.

## v0.4.6 - 2026-11-12

### Performance

- Styled table output renders large DNS, IPAM, VLAN, and DHCP results with in-house layout that keeps the same borders, colors, alignment, and wrapping while removing the previous per-cell Lipgloss overhead.
- DNS record sorting derives name, value, and reverse-IP sort keys once per result set instead of on every comparison. Nested detail fields are normalized before keys are captured, so enriched records sort the same way as flat rows.
- Command settings are read once per command and shared by search workers; configuration writes invalidate the snapshot and later commands see external edits. Cache freshness still uses the current `cache_ttl` without rewriting cached payloads.

### DNS Reliability and Auditing

- Typed `ib dns edit` and `ib dns delete` lookups query the requested record type first, avoiding unnecessary WAPI scans; the broader lookup is retained only to report an actionable record-type mismatch.
- Optional DNS audit logging now records failed create, edit, and delete WAPI attempts, including explicit PTR operations, as redacted JSON Lines events with `result: "failure"`. A forward success followed by a PTR sync failure remains represented by separate events.

## v0.4.5 - 2026-10-13

### Packaging

- Removed the legacy `test do` block from the generated Homebrew cask so current Homebrew versions can load and install it.

## v0.4.4 - 2026-10-13

### Packaging

- Tagged releases now publish the macOS Homebrew cask from Darwin amd64 and arm64 archives.

## v0.4.3 - 2026-08-08

### Reliability and Safety

- WAPI transport now applies consistent request timeouts, validates response content, and avoids unsafe handling of malformed or unexpected responses.
- DNS and network workflows add safer request handling and clearer operator-facing failures.

### Search and Cache Performance

- Detached DNS record-cache revalidation now releases Badger before slow WAPI serial and record requests, reducing lock contention for repeated global DNS searches.
- Background refresh plans verify that the cached snapshot has not changed before writing, so foreground cache updates are not overwritten by delayed refresh results.

### Network Output

- Network list and detail output now uses clearer, consistent headers for operator readability.

## v0.4.2 - 2026-07-28

### DNS and Cache Behavior

- `ib dns create host` now invalidates and refreshes the matching reverse-zone record cache after a successful HOST write.
- `ib dns delete` matches forward DNS record names case-insensitively, including mixed-case names and zones. PTR cleanup also matches PTR targets case-insensitively; direct PTR deletion remains IP-based.

### Search Performance

- Multi-zone search submits the active DNS zone first when it is in scope. Recursive searches submit their resolved root zone first.
- Remaining zone jobs are submitted by descending cached record count, with a lexical zone-name tie-breaker. Search result ordering is unchanged.

### Packaging

- Source builds, the RPM spec, and the manual page now report version `0.4.2`.
