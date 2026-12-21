import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  site: 'https://fraser.isbester.com',
  base: '/labs/scry',
  integrations: [
    starlight({
      title: 'scry',
      description: 'Kubernetes fleet terminal UI with a built-in operator agent and persistent local daemon.',
      social: [
        { icon: 'github', label: 'GitHub', href: 'https://github.com/Fraser-Isbester/scry' },
      ],
      customCss: ['./src/styles/custom.css'],
      sidebar: [
        {
          label: 'Overview',
          items: [
            { label: 'Introduction', slug: '' },
            { label: 'Getting Started', slug: 'getting-started' },
          ],
        },
        {
          label: 'Guides',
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
