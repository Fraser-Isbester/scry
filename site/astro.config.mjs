import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  site: 'https://fraser.isbester.com',
  base: '/labs/scry',
  vite: {
    server: {
      headers: {
        'Cross-Origin-Opener-Policy': 'same-origin',
        'Cross-Origin-Embedder-Policy': 'require-corp',
      },
    },
    preview: {
      headers: {
        'Cross-Origin-Opener-Policy': 'same-origin',
        'Cross-Origin-Embedder-Policy': 'require-corp',
      },
    },
  },
  integrations: [
    starlight({
      title: 'scry',
      description: 'A terminal UI for operating Kubernetes clusters and multi-cluster fleets, with a built-in operator agent.',
      social: [
        { icon: 'github', label: 'GitHub', href: 'https://github.com/Fraser-Isbester/scry' },
      ],
      sidebar: [
        {
          label: 'Getting Started',
          items: [
            { label: 'Installation', slug: 'getting-started/installation' },
            { label: 'Quickstart', slug: 'getting-started/quickstart' },
          ],
        },
        {
          label: 'Core Kubernetes',
          items: [
            { label: 'Browsing & Navigation', slug: 'kubernetes/navigation' },
            { label: 'Logs, Shell & Port-Forwarding', slug: 'kubernetes/logs-and-shell' },
            { label: 'Workloads & XRay', slug: 'kubernetes/workloads-and-xray' },
          ],
        },
        {
          label: 'Multi-Cluster & Fleet',
          items: [
            { label: 'Fleets', slug: 'fleet/fleets' },
            { label: 'Service Mesh & Traffic', slug: 'fleet/mesh-and-traffic' },
            { label: 'Metrics & GPUs', slug: 'fleet/metrics-and-gpus' },
          ],
        },
        {
          label: 'Agent & Daemon',
          items: [
            { label: 'Built-in Agent', slug: 'agent/built-in-agent' },
            { label: 'MCP Server', slug: 'agent/mcp-server' },
            { label: 'Local Daemon', slug: 'agent/daemon' },
          ],
        },
        {
          label: 'Configuration & Security',
          items: [
            { label: 'Configuration', slug: 'reference/configuration' },
            { label: 'Customization', slug: 'reference/customization' },
            { label: 'Skins', slug: 'reference/skins' },
            { label: 'RBAC & Security', slug: 'reference/rbac-and-security' },
          ],
        },
      ],
    }),
  ],
});
