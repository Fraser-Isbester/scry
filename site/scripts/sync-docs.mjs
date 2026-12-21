import { cpSync, existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const repoRoot = resolve(root, '..');
const docsDir = resolve(repoRoot, 'docs');
const outDir = resolve(root, 'src', 'content', 'docs', 'guides');
const skinsAssetsSrc = resolve(repoRoot, 'assets', 'skins');
const skinsAssetsOut = resolve(root, 'public', 'assets', 'skins');

if (existsSync(skinsAssetsSrc)) {
  mkdirSync(skinsAssetsOut, { recursive: true });
  cpSync(skinsAssetsSrc, skinsAssetsOut, { recursive: true });
}

const guides = [
  {
    src: join(docsDir, 'key-bindings.md'),
    out: 'key-bindings.md',
    title: 'Key Bindings, Logs & Port-Forwarding',
    description: 'Navigation keys, debug logs, node shell, WebSocket port-forwarding, and FastForwards.',
  },
  {
    src: join(docsDir, 'configuration.md'),
    out: 'configuration.md',
    title: 'Configuration',
    description: 'config.yaml (scry: root key), XDG paths, SCRY_* environment variables, and CLI flags.',
  },
  {
    src: join(docsDir, 'multi-cluster.md'),
    out: 'multi-cluster.md',
    title: 'Multi-Cluster, Istio, Flow, Metrics & GPU',
    description: 'Fleets, grouped rows, @istio, :mesh, :drift, :flow, Prometheus/Thanos, and GPU views.',
  },
  {
    src: join(docsDir, 'agent-and-mcp.md'),
    out: 'agent-and-mcp.md',
    title: 'Agent & MCP Server',
    description: 'Provider setup, slash commands, approval modes, redaction guarantees, and scry mcp.',
  },
  {
    src: join(docsDir, 'customization.md'),
    out: 'customization.md',
    title: 'Customization',
    description: 'Command aliases, hotkeys, custom views, resource jumps, and plugins.',
  },
  {
    src: join(repoRoot, 'SKINS.md'),
    out: 'skins.md',
    title: 'Skins',
    description: 'Color themes, skin resolution order, and bundled skins.',
  },
  {
    src: join(docsDir, 'rbac.md'),
    out: 'rbac.md',
    title: 'RBAC',
    description: 'Minimum cluster-scoped and namespace-scoped RBAC manifests for scry.',
  },
];

mkdirSync(outDir, { recursive: true });

for (const g of guides) {
  let body = readFileSync(g.src, 'utf8');
  // Strip leading H1 since Starlight renders the frontmatter title as H1.
  body = body.replace(/^#\s+[^\n]+\n+/, '');
  // Rewrite relative links to sibling docs and SKINS.md into Starlight routes.
  body = body
    .replace(/\(\.\.\/SKINS\.md\)/g, '(/labs/scry/guides/skins/)')
    .replace(/\(SKINS\.md\)/g, '(/labs/scry/guides/skins/)')
    .replace(/\(docs\/([a-z0-9-]+)\.md\)/g, '(/labs/scry/guides/$1/)')
    .replace(/\(([a-z0-9-]+)\.md\)/g, '(/labs/scry/guides/$1/)')
    .replace(/\(assets\/skins\//g, '(/labs/scry/assets/skins/')
    .replace(/src="assets\/skins\//g, 'src="/labs/scry/assets/skins/');
  const frontmatter = [
    '---',
    `title: ${JSON.stringify(g.title)}`,
    `description: ${JSON.stringify(g.description)}`,
    '---',
    '',
  ].join('\n');
  writeFileSync(join(outDir, g.out), frontmatter + body, 'utf8');
}
