# Bosun — Design Pack (Agent Handoff)

**Project:** Bosun — Kubernetes Ops Harness (terminal UI + open-source agent harness)
**Visual Style:** calm charcoal terminal UI. Pixel art is for the logo and the README only.

## 1. Color System

The stock skin (`skins/stock.yaml`) is the source of truth. Values here follow it.

| Role | Name | Hex | Usage |
| :--- | :--- | :--- | :--- |
| Background | Ink | `#141414` | Canvas, table and header background |
| Surface | Surface | `#262626` | Active crumb, dialogs |
| Selection | Selection | `#2e2e2e` | Cursor row |
| Control | Button | `#3a3a3a` | Buttons |
| Border | Border | `#444444` | Pane borders |
| Graphic | Graphic | `#585858` | Chart and xray lines |
| Faint | Faint | `#717171` | Suggestions, completed states |
| Muted | Muted | `#a8a8a8` | Table headers, metadata, hints |
| Text | Text | `#e6e6e6` | Primary readable text |
| Bright | White | `#ffffff` | Titles, cursor text |
| Info / Mark | Steel | `#7aa2cc` | Titles, current context, YAML keys, marked rows |
| Good | Sage | `#72b58e` | Healthy, new and added |
| Attention | Golden Yellow | `#ffc21a` | Active sort, filters, warnings, pending, the logo |
| Alert | Burnt Orange | `#e25817` | Broken and destructive only |

## 2. Rules

### The orange rule
Orange (`#e25817`) means broken or destructive, and nothing else: errors, kills
and the like. Never use it for focus, selection, marks, decoration or branding.
Yellow asks for attention. Blue informs. Green is good.

### Marks
A marked row keeps its status colour, so a marked failing row still reads as
failing. The mark is a `▌` in Steel at the row's left edge and a dark
background tinted from the mark colour and the table background. Blue is not
used for text, since the palette's blue already colours whole rows.

### Do
- Keep the workspace calm: `#141414` canvas, `#e6e6e6` text, `#a8a8a8` metadata.
- Let colour carry meaning only. Everything else stays neutral grey.
- Use hard edges: zero-radius geometry and no soft shadows in docs and web pages.

### Don't
- Do not use orange for anything but broken or destructive.
- Do not use soft drop shadows, glassmorphism or blurred backdrops.
- Do not use pixel art in the TUI or docs pages. It is for the logo and README.
- Do not scale pixel-art assets with bilinear smoothing (`image-rendering: pixelated;`).

## 3. Typography
- **TUI / Code / Data:** `JetBrains Mono` or `Fira Code`.
- **Docs Body:** `Inter` or system sans-serif.
- **Display (logo and README banner only):** `Press Start 2P` or `Silkscreen`.

## 4. Included Files
- `DESIGN.md` — This specification for coding agents.
- `tokens.json` — Machine-readable design tokens.
- `theme.css` — CSS custom properties for docs, web UI, or landing pages.
- `skins/stock.yaml` — Drop-in Bosun TUI color skin (also the built-in stock skin).

## 5. Assets Checklist
Transparent-background PNGs are bundled in `assets/`, for the logo and README:
- `assets/bosun-wordmark.png` — Isolated arched `BOSUN` pixel lettering.
- `assets/bosun-emblem.png` — Crow's nest intense storm emblem.
