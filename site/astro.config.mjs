import { site } from "labs/theme";
import { defineConfig } from "astro/config";

export default defineConfig(
  site("scry", {
    branch: "master",
    sidebar: [
      { label: "Use it", items: ["start", "browse", "logs", "fleets", "agent", "mcp"] },
      { label: "Understand it", items: ["safety", "mesh", "metrics", "gpus", "daemon"] },
      { label: "Look it up", items: ["keys", "config", "customize", "plugins", "skins", "rbac", "cli"] },
    ],
  }),
);
