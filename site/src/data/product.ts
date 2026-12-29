export const PRODUCT = {
  project: "gib",
  command: "ib",
  description:
    "A shell-first CLI for Infoblox DNS and IPAM work, built for operators and automation teams.",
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
      label: "Read records",
      command: "ib dns list",
    },
  ],
  capabilities: [
    {
      id: "dns",
      title: "DNS records",
      body:
        "Use profile, view, and zone context to list, search, create, edit, and delete records. `ib dns ensure` idempotently reconciles A, AAAA, CNAME, or PTR records.",
      example: "ib dns ensure a app 192.0.2.10",
      note: "DNS record delete prompts for confirmation by default.",
    },
    {
      id: "ipam",
      title: "IPAM",
      body:
        "Read IPv4 networks, containers, named ranges, addresses, and VLAN assignments; ask the primary server for next-IP results.",
      example: "ib net next-ip 192.0.2.0/24 -n 3",
      note: "A next-IP lookup checks availability; it does not reserve an address.",
    },
    {
      id: "dhcp",
      title: "DHCP",
      body:
        "Manage fixed-address reservations and inspect live DHCP lease data.",
      example:
        "ib dhcp reservation create 00:11:22:33:44:66 --next-ip 192.0.2.0/24",
      note: "Reservation writes and next-IP allocation use the primary server.",
    },
    {
      id: "grid",
      title: "Grid inspection",
      body:
        "Read Grid status, members, restart information, upgrade state, and license inventory.",
      example: "ib grid status",
      note: "Grid commands only read WAPI data.",
    },
    {
      id: "automation",
      title: "Automation output",
      body:
        "Keep compact tables for people and emit plain JSON or CSV for scripts.",
      example: "ib net range search SDDCProd -o json",
      note: "Dynamic shell completion covers profiles, views, zones, records, networks, and more.",
    },
    {
      id: "routing",
      title: "Routing and cache",
      body:
        "Validated read-endpoint routing and Badger-backed caches keep reads organized while write calls stay on the primary Grid Master.",
      example: "ib dns list",
      note: "Read-only GETs may use a validated Grid Master Candidate; writes and next-IP function calls stay on the primary Grid Master.",
    },
  ],
  output: {
    human: "Readable terminal tables",
    machine: "Plain JSON and CSV",
  },
} as const;
