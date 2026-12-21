import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const docsDir = resolve(root, '..', 'docs');
const outDir = resolve(root, 'src', 'content', 'docs', 'guides');

const guides = [
  {
    file: 'key-bindings.md',
    title: 'Key Bindings, Logs & Port-Forwarding',
    description: 'Navigation keys, debug logs, node shell, WebSocket port-forwarding, and FastForwards.',
  },
  {
    file: 'configuration.md',
    title: 'Configuration',
    description: 'config.yaml (scry: root key), XDG paths, SCRY_* environment variables, and CLI flags.',
  },
  {
    file: 'multi-cluster.md',
    title: 'Multi-Cluster, Istio, Flow, Metrics & GPU',
    description: 'Fleets, grouped rows, @istio, :mesh, :drift, :flow, Prometheus/Thanos, and GPU views.',
  },
  {
    file: 'agent-and-mcp.md',
    title: 'Agent & MCP Server',
    description: 'Provider setup, slash commands, approval modes, redaction guarantees, and scry mcp.',
  },
  {
    file: 'customization.md',
    title: 'Customization & Skins',
    description: 'Command aliases, hotkeys, custom views, resource jumps, plugins, and skins.',
  },
  {
    file: 'rbac.md',
    title: 'RBAC',
    description: 'Minimum cluster-scoped and namespace-scoped RBAC manifests for scry.',
  },
];

mkdirSync(outDir, { recursive: true });

for (const g of guides) {
  let body = readFileSync(join(docsDir, g.file), 'utf8');
  // Strip leading H1 since Starlight renders the frontmatter title as H1.
  body = body.replace(/^#\s+[^\n]+\n+/, '');
  const frontmatter = [
    '---',
    `title: ${JSON.stringify(g.title)}`,
    `description: ${JSON.stringify(g.description)}`,
    '---',
    '',
  ].join('\n');
  writeFileSync(join(outDir, g.file), frontmatter + body, 'utf8');
}
