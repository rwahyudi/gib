export const PRODUCT = {
  project: "gib",
  command: "ib",
  description:
    "gib installs ib, a shell-first Go CLI for Infoblox DNS, IPAM, and DHCP workflows.",
  repository: "https://github.com/rwahyudi/gib",
  releases: "https://github.com/rwahyudi/gib/releases/latest",
  readme: "https://github.com/rwahyudi/gib#readme",
  demo: {
    animated: "/ib-demo.gif",
    poster: "/ib-demo-poster.png",
    alt: "Animated terminal demonstration of the ib Infoblox CLI",
  },
  install: {
    label: "macOS · Homebrew",
    command: "brew install --cask rwahyudi/tap/ib",
    note: "Other install paths are available in the README.",
  },
  quickstartInstall: [
    {
      id: "linux",
      label: "Linux",
      methods: [
        {
          id: "tarball",
          label: "Tarball",
          title: "Latest release tarball (amd64)",
          command: [
            "curl -fL https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.tar.gz | tar -xz ib",
            "sudo install -m 0755 ib /usr/local/bin/ib",
            "ib -v",
            "ib --help",
          ].join("\n"),
        },
        {
          id: "debian",
          label: "Debian",
          title: "Debian package (amd64)",
          command: [
            "curl -fLO https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.deb",
            "sudo apt install ./ib_linux_amd64.deb",
            "ib -v",
          ].join("\n"),
        },
        {
          id: "rpm",
          label: "RPM",
          title: "Release RPM (amd64)",
          command: [
            "curl -fLO https://github.com/rwahyudi/gib/releases/latest/download/ib_linux_amd64.rpm",
            "sudo dnf install ./ib_linux_amd64.rpm",
            "ib -v",
          ].join("\n"),
          note: "Fedora or EPEL users can also use the distro-built Copr package; see all installation instructions below.",
        },
        {
          id: "source",
          label: "From source",
          title: "Build from source · Go 1.26.12+ and Git",
          command: [
            "git clone https://github.com/rwahyudi/gib.git",
            "cd gib",
            "env GOCACHE=/tmp/go-build GOMODCACHE=/tmp/go-mod go test ./...",
            "env GOCACHE=/tmp/go-build GOMODCACHE=/tmp/go-mod go build -buildvcs=false -o ib ./cmd/ib",
            "sudo install -m 0755 ib /usr/local/bin/ib",
            "ib --help",
          ].join("\n"),
        },
      ],
      note: "Release packages install ib to /usr/local/bin/ib.",
    },
    {
      id: "windows",
      label: "Windows",
      method: "Latest release ZIP (amd64) · PowerShell",
      command: String.raw`New-Item -ItemType Directory -Force "$HOME\bin" | Out-Null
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
}`,
      note: "Open a new PowerShell window to load your updated PATH.",
    },
    {
      id: "macos",
      label: "macOS",
      method: "Homebrew cask",
      command: ["brew install --cask rwahyudi/tap/ib", "ib -v", "ib --help"].join("\n"),
    },
  ],
  firstRun: [
    {
      label: "Create a profile for your Grid",
      command: "ib config new --default",
    },
    {
      label: "Choose your DNS view (example)",
      command: 'ib dns view use "DNS Zone View"',
    },
    {
      label: "Choose your zone (example)",
      command: "ib dns zone use example.com",
    },
    {
      label: "List DNS records",
      command: "ib dns list",
    },
  ],
  capabilities: [
    {
      id: "dns",
      title: "DNS records",
      body:
        "Find records across a zone or across views, reconcile common record types, and export selected results for review or automation.",
      example: "ib dns ensure a app 192.0.2.10",
      examples: [
        {
          label: "Search all searchable zones",
          command: "ib dns search app --global",
        },
        {
          label: "Reconcile an address and inspect the change result",
          command: "ib dns ensure a app 192.0.2.10 -o json",
        },
        {
          label: "Compare a zone across internal and external views",
          command: "ib dns view diff example.com internal external --details -o json",
        },
        {
          label: "Export matching records",
          command:
            "ib dns search app --global --sort zone --columns zone,name,value -o csv > records.csv",
        },
      ],
      note:
        "`ensure` supports A, AAAA, CNAME, and PTR records, not host-record objects. Host records use `create` and `edit`; deletes prompt for confirmation by default.",
    },
    {
      id: "ipam",
      title: "IPAM",
      body:
        "Inspect IPv4 networks, containers, named ranges, addresses, and VLAN assignments, then check live next-IP availability.",
      example: "ib net next-ip 192.0.2.0/24 -n 3",
      examples: [
        {
          label: "Find a network",
          command: "ib net search 192.0.2.0/24",
        },
        {
          label: "Look up an address",
          command: "ib net address 192.0.2.10",
        },
        {
          label: "Find a named range and its network",
          command: "ib net range search SDDCProd -C name,network,network_view",
        },
        {
          label: "Check several available addresses",
          command: "ib net next-ip 192.0.2.0/24 -n 3",
        },
      ],
      note:
        "A next-IP lookup checks availability; it does not reserve an address. Use a DHCP reservation create with `--next-ip` when you want to create a reservation.",
    },
    {
      id: "dhcp",
      title: "DHCP",
      body:
        "Create and maintain fixed-address reservations, or inspect live leases to investigate active clients.",
      example:
        "ib dhcp reservation create 00:11:22:33:44:66 --next-ip 192.0.2.0/24",
      examples: [
        {
          label: "Create a reservation at a known address",
          command:
            'ib dhcp reservation create 192.0.2.25 00:11:22:33:44:55 --name printer -c "Lab printer"',
        },
        {
          label: "Create a reservation using the next available address",
          command:
            "ib dhcp reservation create 00:11:22:33:44:66 --next-ip 192.0.2.0/24",
        },
        {
          label: "Inspect active leases for a network and client MAC",
          command:
            "ib dhcp lease list --network 192.0.2.0/24 --state ACTIVE --mac 00:11:22:33:44:55",
        },
        {
          label: "Export active leases for a spreadsheet or script",
          command: "ib dhcp lease list --state ACTIVE -o csv > active-leases.csv",
        },
      ],
      note:
        "Lease data is read live and never cached. Reservation writes and next-IP allocation use the primary server.",
    },
    {
      id: "grid",
      title: "Grid inspection",
      body:
        "Review Grid health, restart readiness, upgrade progress, and license inventory without changing Grid configuration.",
      example: "ib grid status",
      examples: [
        {
          label: "Check Grid status and member health",
          command: "ib grid status",
        },
        {
          label: "Read the last reported restart-needed state",
          command: "ib grid restart-status",
        },
        {
          label: "Inspect virtual-node upgrade status",
          command: "ib grid upgrades status --type VNODE",
        },
        {
          label: "Review member license inventory",
          command: "ib grid licenses members",
        },
      ],
      note:
        "Grid commands only read WAPI data. Available fields depend on the profile's WAPI version and permissions.",
    },
    {
      id: "automation",
      title: "Automation output",
      body:
        "Use readable tables at the terminal and plain JSON or CSV when a workflow needs structured output.",
      example: "ib net range search SDDCProd -o json",
      examples: [
        {
          label: "Send a DNS inventory to CSV",
          command:
            "ib dns search app --global --sort zone --columns zone,name,value -o csv > records.csv",
        },
        {
          label: "Return named-range details as JSON",
          command: "ib net range search SDDCProd -o json",
        },
        {
          label: "Use the JSON change bit for idempotent automation",
          command: "ib dns ensure a app 192.0.2.10 -o json",
        },
        {
          label: "Export currently active DHCP leases",
          command: "ib dhcp lease list --state ACTIVE -o csv > active-leases.csv",
        },
      ],
      note:
        "CSV and JSON export the selected CLI results; this is not the Infoblox WAPI `fileop` bulk-export workflow. Dynamic completion covers profiles, views, zones, records, networks, and more.",
    },
    {
      id: "routing",
      title: "Routing and cache",
      body:
        "Use cached data for responsive reads, request a fresh read when needed, and keep write operations on the primary Grid Master.",
      example: "ib dns list",
      examples: [
        {
          label: "Refresh a reservation list from WAPI",
          command: "ib dhcp reservation list --refresh",
        },
        {
          label: "Fetch both DNS views live before comparing",
          command: "ib dns view diff example.com internal external --refresh",
        },
        {
          label: "Keep debug details on stderr while exporting CSV",
          command: "ib dns list --debug -o csv > records.csv",
        },
      ],
      note:
        "Read-only GET requests may use a validated Grid Master Candidate. Writes and next-IP function calls use the primary Grid Master.",
    },
  ],
  communitySources: [
    {
      title: "Update a host record, or create it if it does not exist",
      url: "https://community.infoblox.com/discussion/34289/wapi-update-host-record-create-if-it-does-not-exist/p1",
      takeaway:
        "A community request for an upsert workflow; `ib dns ensure` covers selected DNS record types, while host-record objects use create/edit commands.",
    },
    {
      title: "Optimizing bulk retrieval of IPAM data",
      url: "https://community.infoblox.com/discussion/34382/optimizing-bulk-retrieval-of-ipam-data-ipv4-ipv6-addresses-leases-and-host-records",
      takeaway:
        "A discussion about retrieving address, lease, and host-record data at scale; `ib` can export supported list results as JSON or CSV.",
    },
    {
      title: "List zones and find an available IP",
      url: "https://community.infoblox.com/discussion/2957/list-all-zones-and-lock-free-ip",
      takeaway:
        "An example of the everyday inventory and free-address lookup tasks covered by the DNS and IPAM examples above.",
    },
  ],
  output: {
    human: "Readable terminal tables",
    machine: "Plain JSON and CSV",
  },
} as const;
