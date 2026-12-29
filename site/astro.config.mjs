import { defineConfig } from "astro/config";
import sitemap from "@astrojs/sitemap";

export default defineConfig({
  output: "static",
  site: "https://ib.rwahyudi.com",
  trailingSlash: "always",
  integrations: [
    sitemap({
      // Only the selected homepage is indexable; the design gallery stays out.
      filter: (page) => page === "https://ib.rwahyudi.com/",
    }),
  ],
});
