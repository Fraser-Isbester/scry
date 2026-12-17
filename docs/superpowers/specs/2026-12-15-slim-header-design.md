# Slim header, splash, pane focus, mark colour, design doc

## Why

The redesign is a calmer skin, but it hides what makes Bosun different (fleets
and the agent) and which keys are available. It must hold up at 100+ clusters.

## Goals

- A three-line header that takes the same space for 1 cluster or 500.
- It is obvious which pane has the keyboard.
- Orange only ever means broken or destructive.

Non-goals: a fleet overview as the opening screen, a side pane for the selected
row, and fleet-wide pod health. They may follow.

Anti-goals: anything per cluster in the header; showing partial data as if it
were complete; calling a cluster healthy when all we know is that it answers.

## 1. Header

```
 prod-east [RW] · ns default                             cpu   ━━━━────────  41%   mem ━━━━━━━─────  63%          BOSUN
 118/124 reachable · 4 syncing · 2 offline               nodes ━━━━━━━━━━━─ 2391/2410 ready                 ⇣ 42/s live
 <l> logs  <s> shell  <d> describe  <y> yaml  <e> edit  <ctrl-y> ask agent  <ctrl-e> more                   agent: idle
```

- **Line 1:** fleet or context, `[RW]`/`[RO]`, namespace; CPU and memory meters;
  the BOSUN wordmark at the right edge.
  Read-only is per context, so a fleet with both kinds shows `[MIXED]`.
- **Line 2:** cluster counts by connection state. Zero counts are left out, and
  stale clusters are counted on their own. Then ready nodes over all nodes.
  A single cluster shows its state and Kubernetes version instead of counts.
  At the right edge, the inbound feed (below).
- **Line 3:** about five keys chosen for the view, then `ask agent` and `more`,
  then the agent's state: idle, working or needs approval. Each view
  names its header keys in order. A view that names none shows its first visible
  hints, leaving out the namespace digits and destructive actions. While the agent has the keyboard, the
  line shows the agent's keys, as the full header does today.
- A figure that leaves clusters out says so (`110/124 reporting`). With no data
  at all, the figure is hidden. Unreachable clusters are not in the node count.
- Meters sit together at the right. They replaced trend lines, which drew a low,
  steady figure as a flat blob.
- When width runs out, meters become plain numbers first, then the wordmark
  goes, then keys are dropped from the right. `more` is never dropped.
- `ctrl-e` switches between these three lines and the full header. The version is
  only in the full header.
- `headless: true` now means the three-line header. A new `ui.oneLine: true`
  keeps today's one-line bar. Existing configs need no change.
- A key opens the Contexts view with unreachable clusters first.

**Inbound feed.** The rate of changes arriving from the clusters for what Bosun
already watches, summed over the fleet: `⇣ 42/s live`. It reads `quiet` when
nothing is changing and all watched clusters are reachable, and `stale` when
some are not, so silence is never mistaken for calm. It opens no new watches. It is not a
count of Kubernetes Warning events, which would mean watching events everywhere.

**Wordmark animation.** When something notable happens, random characters flutter
through BOSUN for a bit over half a second and settle back into the name:

```
BOSUN → B#S%N → ▓O/U& → BO$UN → BOSUN
```

- Triggers: a cluster goes offline or comes back, the agent needs approval or
  finishes, a change the user made succeeds or fails. Ordinary updates do not
  trigger it; on a large fleet it would never stop.
- It takes the colour of the event (orange broken, yellow needs attention, green
  good), then returns to normal. Bursts merge into one run every few seconds.
- It never carries information found nowhere else, redraws nothing while idle,
  and is turned off with `ui.animations: false`.

**Scale.** Usage is read every 15 seconds, four clusters at a time, and a
refresh waits at most two seconds. Measure this with 100+ simulated clusters,
then set the concurrency from the result. Node readiness needs no new reads
where there is a usage source: that refresh already lists the cluster's nodes.
Clusters without one have their nodes counted too, which takes one watch of
nodes on each and the permission for it; without it the count is left out.
Nothing new may block drawing.

## 2. Splash

On by default: large block-letter BOSUN, centred both ways, version underneath,
for one second. Any key skips it. The small art is used where the large does not
fit. `--splashless` and `ui.splashless` still turn it off. A saved
`splashless: true` is respected.

## 3. Pane focus

While the agent and the main view are both showing, the one with the keyboard
gets a double-line border (`╔═╗`) in the highlight colour, instead of its single
grey one. The other keeps its single grey border. No extra space is used, titles
stay as they are, and it follows focus by key or click. With one pane showing,
borders are unchanged.

The TUI library defines double-line focus borders but never draws them, so the
split that holds both panes restyles the focused pane's border after drawing it.
Views draw their border on the pane's outer edge, so one place covers
them. A full-screen log or detail view has no border and stays that way.

## 4. Mark colour

A marked row keeps its status colour and gets a blue `▌` at its left edge and a
dark blue background. A marked failing row therefore still reads as failing.
Blue text was rejected: the palette's blue already colours whole rows, such as
the current context, so it would repeat the clash. Errors and kills stay
`#e25817`. The cursor must stay distinct from a mark. Other skins keep their own
mark colour, which now fills the edge and tints the background.

## 5. Design doc

Rewrite `assets/design/DESIGN.md`, `tokens.json` and `theme.css` around the
charcoal palette. Pixel art is for the logo and README only. Add the orange rule.

## Approaches

- **Header:** (a) three lines with fleet-wide totals, **picked**; (b) name each
  cluster with its health, rejected because it fails at 100+ clusters; (c) one
  line with more keys, rejected because fleet and agent stay hidden.
- **Right-hand signal:** (a) usage plus ready nodes, **picked**; (b) unhealthy
  pods, later, because it means reading every pod in every cluster.
- **Focus:** (a) double border in place, **picked**; (b) a second border around
  the first, rejected as more than is needed.

## Order

Small PRs: mark colour, pane focus, splash, design doc, then the header. The
header goes last because it is the only large one.

## Testing

Unit tests for header text at 80, 120 and 200 columns, with 1, 3 and 124
clusters, including missing, partial and stale data. Focus tests by key and by
click. End-to-end goldens change because the header does; each PR says so. Goldens run with
animations off, and the inbound rate is replaced with fixed text,
as ages are today. Animation is tested with an injected clock and random source.

## Left to the builder

The exact keys per view, the key that opens the unreachable clusters, and the
widths at which graphs collapse.
