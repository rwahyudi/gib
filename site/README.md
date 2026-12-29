# `ib` homepage and design gallery

This Astro project serves the selected Quickstart as the primary `ib` homepage
at `/` and keeps the 24 exploratory visual directions in a separate gallery.
The homepage is indexable; gallery pages remain `noindex`. Pages use the same
README-backed product facts and CLI demonstration.

## Run locally

```sh
npm install
npm run dev
```

Open `http://127.0.0.1:4321/` for the homepage or
`http://127.0.0.1:4321/designs/` to compare the concepts. Each design has its
own route under `/designs/<slug>/`.

## Build

```sh
npm run build
npm run preview
```

The static output is written to `dist/`. The sitemap includes only the
homepage; the gallery and its concept pages are marked `noindex`.

## Content source

The CLI descriptions, first-run commands, repository/release links, and demo
asset are grounded in the repository `README.md`. Update the shared content in
`src/data/product.ts` rather than editing each design page independently.
