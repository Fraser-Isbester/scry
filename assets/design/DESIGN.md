# Bosun — Design Pack (Agent Handoff)

**Project:** Bosun — Kubernetes Ops Harness (terminal UI + open-source agent harness)  
**Visual Style:** 8-bit/16-bit retro arcade pixel art, nautical storm theme.

## 1. Color System

| Role | Name | Hex | Usage |
| :--- | :--- | :--- | :--- |
| Primary | Golden Yellow | `#FFC21A` | Wordmark top gradient, active focus, active sort, warnings |
| Secondary | Burnt Orange | `#E25817` | Wordmark bottom gradient, errors, alerts, destructive actions |
| Background / Outline | Deep Navy | `#0B2034` | App/TUI background, pixel outlines, dark canvas |
| Surface | Navy Surface | `#102A43` | Table headers, modal dialogs, cards |
| Accent | Ocean Teal | `#176078` | 3D block shading, inactive borders, secondary accents |
| Highlight / Info | Electric Cyan | `#34C8DA` | Lightning accents, active borders, healthy/ok states, agent telemetry |
| Text Primary | Ice White | `#F0F4F8` | Primary readable text on Deep Navy |
| Text Muted | Slate Steel | `#829AB1` | Timestamps, secondary metadata, completed states |

## 2. Visual Rules

### Do
- Use crisp, zero-radius (`0px`) geometry, hard pixel borders, and hard offset shadows (`4px 4px 0px`).
- Keep the default workspace calm and dark (`#0B2034` canvas, `#102A43` surfaces, `#F0F4F8` primary text, `#829AB1` muted metadata).
- Use Golden Yellow (`#FFC21A`) and Burnt Orange (`#E25817`) sparingly to draw attention only when necessary (focus, active sort, warnings, errors, marks, destructive ops).
- Use `image-rendering: pixelated;` on all raster pixel-art logos and icons.

### Don't
- Do not use soft drop shadows, glassmorphism, blurred backdrops, or smooth rounded pills.
- Do not mix low-contrast pastel palettes into the core nautical/arcade theme.
- Do not scale pixel-art assets with bilinear smoothing.

## 3. Typography
- **Display / Headers:** `Press Start 2P` or `Silkscreen` (sparingly for titles, banners, README headers).
- **TUI / Code / Data:** `JetBrains Mono` or `Fira Code`.
- **Docs Body:** `Inter` or system sans-serif.

## 4. Included Files
- `DESIGN.md` — This specification for coding agents.
- `tokens.json` — Machine-readable design tokens.
- `theme.css` — CSS custom properties for docs, web UI, or landing pages.
- `skins/bosun.yaml` — Drop-in Bosun TUI color skin (also the default built-in stock skin).

## 5. Assets Checklist
Transparent-background PNGs are bundled in `assets/`:
- `assets/bosun-wordmark.png` — Isolated arched `BOSUN` pixel lettering.
- `assets/bosun-emblem.png` — Crow's nest intense storm emblem.
