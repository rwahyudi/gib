# `ib` design gallery

This Astro project is an exploratory gallery of 14 visual directions for the
`gib` project and its `ib` Infoblox DNS/IPAM CLI. Every page uses the same
README-backed product facts and the same CLI demonstration; only the visual
system and page composition change.

## Run locally

```sh
npm install
npm run dev
```

Open `http://127.0.0.1:4321/designs/` to compare the concepts. Each design has
its own route under `/designs/<slug>/`.

## Build

```sh
npm run build
npm run preview
```

The static output is written to `dist/`. Pages are marked `noindex` because
these are design options, not the selected production page yet. Choose one
design before removing that flag and connecting the custom domain.

## Content source

The CLI descriptions, first-run commands, repository/release links, and demo
asset are grounded in the repository `README.md`. Update the shared content in
`src/data/product.ts` rather than editing each design page independently.
