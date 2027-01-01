# Release Process

Use this runbook to publish a new `gib` release and the `ib` binaries. The
GitHub release is driven by a pushed `v*` tag, and GoReleaser owns the final
GitHub release assets.

## Release Outputs

The release pipeline publishes stable asset names so install commands can point
at `/releases/latest/download/...` without embedding the version:

- `ib_linux_amd64.tar.gz`
- `ib_linux_amd64.rpm`
- `ib_linux_amd64.deb`
- `ib_darwin_amd64.tar.gz`
- `ib_darwin_arm64.tar.gz`
- `ib_windows_amd64.zip`
- `checksums.txt`

GoReleaser builds Linux and Windows amd64 binaries plus Darwin amd64 and arm64
binaries from `./cmd/ib`. Release
builds inject the version and build date into `internal/ibcli` with ldflags, so
`ib -v` should show the tag version and an AEST build time.

Linux and Windows release artifacts are built with `CGO_ENABLED=0` using the
cgo-free Badger cache, so they do not link against the build host's glibc or
need MinGW-w64 for cache support.

Tagged releases also update the Homebrew cask in the `rwahyudi/homebrew-tap`
repository. The release automation requires a repository secret named
`HOMEBREW_TAP_TOKEN`; its token must have cross-repository `contents: write`
access to `rwahyudi/homebrew-tap`. Keep this token out of source files and
logs. Without it, the GitHub release can succeed while the Homebrew cask
remains stale.

## Step 1: Choose and Prepare the Version

1. Choose the next semantic version as `VERSION` and tag it as `vVERSION`.
2. Create or update `docs/release-notes.md` with the release version, date, and operator-facing changes before tagging.
3. Update versioned source files before tagging:

```bash
rg -n 'gib [0-9]+\.[0-9]+\.[0-9]+|Version:' internal packaging gib.spec README.md docs
```

Common files to check are:

- `gib.spec`: `Version:` and `%changelog`
- `packaging/man/ib.1`: manual page version string
- `internal/ibcli/app.go`: source-build fallback `Version`
- `docs/release-notes.md`: release version, date, and change summary

4. Keep README install commands on stable latest-release URLs unless a release
   intentionally pins a version.
5. Confirm the README asset names match `.goreleaser.yaml`:

```bash
rg 'releases/latest/download|ib_linux_amd64|ib_darwin_(amd64|arm64)|ib_windows_amd64|ib_[0-9]+\.[0-9]+\.[0-9]+|releases/download/v[0-9]' README.md
rg 'name_template|file_name_template|formats|package_name|bindir' .goreleaser.yaml
```

## Step 2: Validate Locally

Run the normal local checks from a clean worktree:

```bash
env GOCACHE=/tmp/go-build GOMODCACHE=/tmp/go-mod go test ./...
env GOCACHE=/tmp/go-build GOMODCACHE=/tmp/go-mod go vet ./...
scripts/check-licenses.sh
scripts/check-vulnerabilities.sh
env GOCACHE=/tmp/go-build GOMODCACHE=/tmp/go-mod go build -buildvcs=false -o /tmp/ib ./cmd/ib
/tmp/ib -v
/tmp/ib --help
```

`scripts/check-vulnerabilities.sh` is the release gate for reachable
vulnerabilities in imported modules and the Go standard library. It installs a
pinned `govulncheck` version, so local runs match the release workflow. A
finding or an unavailable scanner stops the release before publishing.

When release packaging changed, also run a GoReleaser snapshot build before
tagging:

```bash
goreleaser release --snapshot --clean --skip=publish
ls -lh dist/
```

The snapshot should produce the same kinds of archives and packages as the real
release, but with snapshot metadata and no GitHub upload.

## Step 3: Commit, Tag, and Push

Commit all version, docs, and packaging changes first:

```bash
git status --short
git add <changed-files>
git commit -m "Prepare release vVERSION"
```

Push `main`, then push the tag:

```bash
git push origin main
git tag -a vVERSION -m "Release vVERSION"
git push origin vVERSION
```

The tag push is what starts the GitHub release workflow. Do not create the
GitHub release manually first; let GoReleaser create or update it from the tag.

## Step 4: What GitHub Actions Does

The release workflow is `.github/workflows/release.yml`.

Trigger:

- Runs only when a tag matching `v*` is pushed.
- Uses `contents: write` so GoReleaser can create the GitHub release and upload
  assets.

Job flow:

1. Check out the repository with `fetch-depth: 0` so GoReleaser can inspect tags
   and changelog data.
2. Set up Go from `go.mod` with the GitHub Actions Go cache.
3. Install Linux package tooling: `rpm`.
4. Run `go mod download`.
5. Run `go test ./...`.
   For `v0.4.11` only, the step has a 15-minute timeout and is non-blocking
   because of known baseline test failures and a hanging test. Other release
   tags keep the normal blocking test gate.
6. Run `scripts/check-licenses.sh`, which regenerates third-party notices in
   check mode and rejects blocked or review-required license text.
7. Run `scripts/check-vulnerabilities.sh`, which scans imported modules and the
   Go standard library with a pinned `govulncheck`. This runs before GoReleaser,
   so a reachable vulnerability blocks the release before any asset is created.
8. Smoke-test the Windows build with `GOOS=windows`, `GOARCH=amd64`, and
   `CGO_ENABLED=0`.
9. Run `goreleaser/goreleaser-action@v7` with `goreleaser release --clean`.

GoReleaser then:

1. Builds `ib` for Linux amd64 with CGO disabled.
2. Builds `ib.exe` for Windows amd64 with CGO disabled.
3. Injects `.Version` and `.Date` into `internal/ibcli.Version` and
   `internal/ibcli.BuildDate`.
4. Creates the Linux and Darwin tarballs plus the Windows ZIP with README and license files.
5. Creates Linux RPM and DEB packages with nFPM. These install `ib` to
   `/usr/local/bin/ib` and package Bash completion under
   `/etc/bash_completion.d/ib`, plus the manual page under
   `/usr/share/man/man1/ib.1`.
6. Writes `checksums.txt`.
7. Publishes the GitHub release under `rwahyudi/gib`.

Other workflows are separate gates:

- `.github/workflows/security.yml` runs on `main`, pull requests, a weekly
  schedule, and manual dispatch. It runs tests, `govulncheck`, `gosec`, and
  Trivy filesystem scans.
- `.github/workflows/license.yml` runs on `main`, pull requests, and manual
  dispatch. It runs the same license policy check used by the release workflow.
- Dependabot updates Go modules and GitHub Actions separately; it does not
  publish releases.

## Step 5: Monitor the Release Workflow

After pushing the tag:

```bash
gh run list --workflow Release --limit 5
gh run watch
```

If the workflow fails before publishing assets, fix the issue on `main`, delete
the failed local and remote `vVERSION` tag, recreate it on the fixed commit, and
push it again:

```bash
git tag -d vVERSION
git push origin :refs/tags/vVERSION
git tag -a vVERSION -m "Release vVERSION"
git push origin vVERSION
```

If assets were already published, inspect the release before deleting anything.
Avoid leaving a partial release marked as latest.

## Step 6: Verify the Published Release

Check the live release metadata and asset names:

```bash
gh release view vVERSION --json tagName,isDraft,isPrerelease,publishedAt,url,assets
gh release view --json tagName,isDraft,isPrerelease,publishedAt,url,assets
```

Confirm the latest stable URLs resolve:

```bash
curl -fI https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.tar.gz
curl -fI https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.rpm
curl -fI https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.deb
curl -fI https://github.com/rwahyudi/gib/releases/latest/download/ib_darwin_amd64.tar.gz
curl -fI https://github.com/rwahyudi/gib/releases/latest/download/ib_darwin_arm64.tar.gz
curl -fI https://github.com/rwahyudi/gib/releases/latest/download/ib_windows_amd64.zip
```

Verify the Homebrew update from a macOS workstation after the tagged release:

```bash
brew update
brew info --cask rwahyudi/tap/ib
brew upgrade --cask rwahyudi/tap/ib  # or: brew install --cask rwahyudi/tap/ib
ib -v
ib --help
```

Confirm that `brew info --cask` shows the new version and that the installed
binary's version matches the release tag.

Smoke-test the tarball without installing it globally:

```bash
tmp=$(mktemp -d)
curl -fL https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.tar.gz | tar -xz -C "$tmp" ib
"$tmp/ib" -v
"$tmp/ib" --help
```

Check that the Linux binary does not require glibc before publishing when
release packaging changes:

```bash
readelf --version-info "$tmp/ib" | rg 'GLIBC_[0-9]' || true
```

No `GLIBC_*` versions should be reported.

Inspect package metadata when package tools are available:

```bash
curl -fLO https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.rpm
rpm -qpi ib_linux_amd64.rpm
rpm -qlp ib_linux_amd64.rpm
```

For Windows ZIP verification from Linux:

```bash
tmp=$(mktemp -d)
curl -fL -o "$tmp/ib_windows_amd64.zip" https://github.com/rwahyudi/gib/releases/latest/download/ib_windows_amd64.zip
unzip -l "$tmp/ib_windows_amd64.zip"
```

## Step 7: Publish Copr RPM Follow-up

The GitHub RPM is built by GoReleaser and installs `ib` to `/usr/local/bin/ib`.
Copr uses `gib.spec` and a vendored Go source archive instead; its RPM installs
`ib` to `/usr/bin/ib`.

From a Fedora packaging workstation:

```bash
spectool -g -R gib.spec
go_vendor_archive create -c go-vendor-tools.toml gib.spec
go_vendor_license -c go-vendor-tools.toml -C gib.spec report --update-spec --prompt --autofill=auto
go_vendor_license -c go-vendor-tools.toml -C gib.spec report --verify-spec
rpmbuild -bs gib.spec
rpmlint gib.spec ~/rpmbuild/SRPMS/gib-*.src.rpm
mock -r epel-10-x86_64 --rebuild ~/rpmbuild/SRPMS/gib-*.src.rpm
copr-cli build gib ~/rpmbuild/SRPMS/gib-*.src.rpm
```

Do not commit generated SRPM, RPM, or vendor archive artifacts unless the
packaging workflow explicitly changes. Commit only intentional updates to
`gib.spec`, `go-vendor-tools.toml`, docs, or source files.

## Final Checklist

- Versioned source files and changelog are updated.
- Release notes document the release changes.
- README install commands use stable latest-release URLs and asset names match
  `.goreleaser.yaml`.
- Local tests, vet, license check, vulnerability gate, and optional snapshot
  release pass.
- `scripts/check-vulnerabilities.sh` reports no reachable vulnerabilities in
  imported modules or the Go standard library.
- `main` is pushed before the `v*` tag.
- Release workflow passes.
- GitHub release is latest and contains all expected assets.
- `ib -v` reports the release version and AEST build time.
- Linux binary reports no required `GLIBC_*` symbol versions.
- Linux tarball, RPM, DEB, and Windows ZIP links resolve.
- Copr package is rebuilt after the GitHub release.
