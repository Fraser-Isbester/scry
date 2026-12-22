import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  site: 'https://fraser.isbester.com',
  base: '/labs/scry',
  integrations: [
    starlight({
      title: 'scry',
      description: 'Terminal UI for operating single Kubernetes clusters and multi-cluster fleets, with a built-in operator agent.',
      social: [
        { icon: 'github', label: 'GitHub', href: 'https://github.com/Fraser-Isbester/scry' },
      ],
      sidebar: [
        {
          label: 'Getting Started',
          items: [
            { label: 'Install & Quickstart', slug: 'getting-started' },
          ],
        },
        {
          label: 'Documentation',
          items: [
            { label: 'Key Bindings, Logs & Port-Forwarding', slug: 'guides/key-bindings' },
            { label: 'Configuration', slug: 'guides/configuration' },
            { label: 'Multi-Cluster, Istio, Flow, Metrics & GPU', slug: 'guides/multi-cluster' },
            { label: 'Agent & MCP Server', slug: 'guides/agent-and-mcp' },
            { label: 'Customization', slug: 'guides/customization' },
            { label: 'Skins', slug: 'guides/skins' },
            { label: 'RBAC', slug: 'guides/rbac' },
          ],
        },
      ],
    }),
  ],
});
