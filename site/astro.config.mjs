import { site } from "labs/theme";
import { defineConfig } from "astro/config";

export default defineConfig(
  site("scry", {
    branch: "master",
    sidebar: [
      { label: "Guides", items: ["start", "browse", "logs", "fleets", "agent", "mcp"] },
      { label: "Concepts", items: ["safety", "mesh", "metrics", "gpus", "daemon"] },
      { label: "Reference", items: ["keys", "config", "customize", "plugins", "skins", "rbac", "cli"] },
    ],
  }),
);
