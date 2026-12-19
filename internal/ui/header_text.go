// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"fmt"
	"strings"

	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/model"
	runewidth "github.com/mattn/go-runewidth"
)

// HeaderLines is the number of rows of the slim header.
const HeaderLines = 3

// Access is what the user may do with the cluster, or the clusters, of the view.
type Access int

const (
	// AccessUnknown shows no badge.
	AccessUnknown Access = iota
	// AccessRW is a context that may be written to.
	AccessRW
	// AccessRO is a read-only context.
	AccessRO
	// AccessMixed is a fleet of both kinds: read-only is per context.
	AccessMixed
)

// AgentPhase is what the agent does, as far as the user must know.
type AgentPhase int

const (
	// AgentNone is no agent: nothing is shown of it.
	AgentNone AgentPhase = iota
	// AgentIdle waits for the user.
	AgentIdle
	// AgentWorking runs a turn.
	AgentWorking
	// AgentApproval waits for the user to approve a change.
	AgentApproval
)

// HeaderKey is a key the header offers: how it is written, and what it does.
type HeaderKey struct {
	Key, Label string
}

// HeaderData is all the three lines tell. It is what the layout reads, so the
// layout can be tested for any width and any fleet.
type HeaderData struct {
	// Meta is what the clusters tell. It is nil until they have.
	Meta *model.ClusterMeta
	// Context names the context before Meta tells.
	Context string
	// Namespace is shown as given, blank for none.
	Namespace string
	Access    Access
	// Keys are those of the view, or the agent's while it has the keyboard.
	Keys []HeaderKey
	// AskAgent is set if there is an agent to ask.
	AskAgent bool
	Agent    AgentPhase
	// AgentMode names the approval mode when it is not the default one, so
	// that it stays in sight with the panel hidden. Blank for none.
	AgentMode string
	// AgentDanger shows AgentMode as a warning: nothing asks before a change.
	AgentDanger bool
	// AgentOpen is set while the agent drawer is shown. The agent panel pins
	// more shortcut hints than a resource table, so cutting keys on line 3
	// must not force line 1 to drop the BOSUN wordmark when row 0 has room.
	AgentOpen bool
	// Message replaces the keys for a while, in MessageColor.
	Message, MessageColor string
	// Wordmark is the tagged text of the name at the right edge, five columns
	// wide, blank to leave it out.
	Wordmark string
}

const (
	// barWidth is the number of cells of a meter.
	barWidth  = 12
	meterFull = "━"
	meterRest = "─"
	gap       = 2
	// rightGap sets the meters apart from what is at the right edge.
	rightGap = 4
	// Texts shown as they are, never as part of a tag.
	ellipsis = "…"
)

// headerPalette holds the colors of the skin as tags.
type headerPalette struct {
	fg, muted, key, label, section string
	cpu, mem, meter                string
	good, warn, bad, info          string
}

func newHeaderPalette(s *config.Styles) headerPalette {
	st := s.Frame().Status
	menu := s.Frame().Menu

	return headerPalette{
		fg:      s.Body().FgColor.String(),
		muted:   s.Bosun.Info.FgColor.String(),
		key:     menu.KeyColor.String(),
		label:   menu.FgColor.String(),
		section: s.Bosun.Info.SectionColor.String(),
		cpu:     s.Bosun.Info.CPUColor.String(),
		mem:     s.Bosun.Info.MEMColor.String(),
		meter:   st.HighlightColor.String(),
		good:    st.NewColor.String(),
		warn:    st.PendingColor.String(),
		bad:     st.ErrorColor.String(),
		info:    s.Bosun.Info.SectionColor.String(),
	}
}

func tagged(color, style, text string) string {
	if text == "" {
		return ""
	}

	return fmt.Sprintf("[%s::%s]%s[-::-]", color, style, text)
}

// textWidth is the number of columns a tagged text takes.
func textWidth(s string) int { return tview.TaggedStringWidth(s) }

// layoutHeader lays the three lines out for width columns. Each line is as
// wide as width at most: what does not fit is left out, by order of worth, and
// never wrapped.
func layoutHeader(s *config.Styles, d *HeaderData, width int) [HeaderLines]string {
	p := newHeaderPalette(s)
	// Each line takes the richest form that fits. Keys are the last to go: they
	// are cut only once the graphs are numbers and the wordmark is gone.
	l3 := pick(line3(&p, d), width, 0)
	from1, from2 := 0, 0
	if l3.cut && !d.AgentOpen {
		from1, from2 = 2, 1
	}
	l1 := pick(line1(&p, d, width), width, from1)
	l2 := pick(line2(&p, d), width, from2)

	// The meters of the first two lines are one block at the right, starting in
	// the same column, next to what is at the right edge.
	mw := max(textWidth(l1.m), textWidth(l2.m))
	rw := max(textWidth(l1.r), textWidth(l2.r))
	col := max(0, width-mw)
	if rw > 0 {
		col = max(0, width-mw-rw-rightGap)
	}
	// Short of room, the block moves as one for as long as both lines allow.
	for _, l := range []*cand{&l1, &l2} {
		if l.m != "" {
			col = max(col, textWidth(l.l)+gap)
		}
	}
	for _, l := range []*cand{&l1, &l2} {
		if l.m != "" {
			col = min(col, width-textWidth(l.m)-rightNeed(textWidth(l.r)))
		}
	}

	return [HeaderLines]string{
		place(l1, width, col), place(l2, width, col), place(l3, width, 0),
	}
}

// cand is a line in one of its forms: what is left, in the middle and right.
type cand struct {
	l, m, r string
	// cut is set for a line of keys that has lost some.
	cut bool
}

func (c *cand) need() int {
	n := textWidth(c.l)
	if c.m != "" {
		n += gap + textWidth(c.m)
	}
	if c.r != "" {
		n += gap + textWidth(c.r)
	}

	return n
}

// pick returns the first form that fits. The last is the form of last resort,
// and is clipped by the screen if it does not.
func pick(cc []cand, width, from int) cand {
	from = min(from, len(cc)-1)
	for i := from; i < len(cc); i++ {
		if cc[i].need() <= width {
			return cc[i]
		}
	}

	return cc[len(cc)-1]
}

// place sets the three parts of a line apart: the left at the left edge, the
// right at the right one, and the middle at col if it fits there.
func place(c cand, width, col int) string {
	lw, mw, rw := textWidth(c.l), textWidth(c.m), textWidth(c.r)
	var b strings.Builder
	b.WriteString(c.l)
	at := lw
	if c.m != "" {
		start := max(lw+gap, col)
		if start+mw+rightNeed(rw) > width {
			start = max(lw+gap, width-mw-rightNeed(rw))
		}
		b.WriteString(strings.Repeat(" ", max(0, start-at)))
		b.WriteString(c.m)
		at = start + mw
	}
	if c.r != "" {
		b.WriteString(strings.Repeat(" ", max(0, width-rw-at)))
		b.WriteString(c.r)
	}

	return b.String()
}

func rightNeed(rw int) int {
	if rw == 0 {
		return 0
	}

	return gap + rw
}

// ----------------------------------------------------------------- line 1

func line1(p *headerPalette, d *HeaderData, width int) []cand {
	full, nums := usageText(p, d, true), usageText(p, d, false)
	mark := d.Wordmark
	name := d.Context
	if d.Meta != nil {
		switch {
		case d.Meta.Fleet != nil:
			name = d.Meta.Fleet.Label()
		case d.Meta.Context != "":
			name = d.Meta.Context
		}
	}
	tail := identityTail(p, d)
	id := tagged(p.section, "b", tview.Escape(nameOr(name))) + tail
	cc := []cand{
		{l: id, m: full, r: mark},
		{l: id, m: nums, r: mark},
		{l: id, m: nums},
		{l: id},
	}

	// A name that does not fit is cut, last of all.
	room := max(6, width-textWidth(tail))
	cut := runewidth.Truncate(nameOr(name), room, ellipsis)

	return append(cc, cand{l: tagged(p.section, "b", tview.Escape(cut)) + tail})
}

func nameOr(name string) string {
	if name == "" {
		return "?"
	}

	return name
}

// identityTail is what follows the name: its access and the namespace.
func identityTail(p *headerPalette, d *HeaderData) string {
	var tail strings.Builder
	switch d.Access {
	case AccessRW:
		tail.WriteString(" " + tagged(p.muted, "", tview.Escape("[RW]")))
	case AccessRO:
		tail.WriteString(" " + tagged(p.good, "b", tview.Escape("[RO]")))
	case AccessMixed:
		tail.WriteString(" " + tagged(p.warn, "b", tview.Escape("[MIXED]")))
	}
	if d.Namespace != "" {
		fmt.Fprintf(&tail, " %s %s %s", tagged(p.muted, "", "·"), tagged(p.muted, "", "ns"), tagged(p.fg, "", tview.Escape(d.Namespace)))
	}

	return tail.String()
}

// hasUsage tells if the usage is known: with none read, the figure is hidden
// and not shown as 0%.
func hasUsage(m *model.ClusterMeta) bool {
	if m == nil {
		return false
	}
	if m.Fleet != nil {
		return m.Fleet.Measured > 0
	}
	if m.Metrics.Custom && m.Metrics.State == client.MetricsFailed {
		return false
	}

	return m.MetricsAvailable && !m.Metrics.Unread
}

// usageText is the usage of the processor and the memory, with their meters if
// meters is set.
func usageText(p *headerPalette, d *HeaderData, meters bool) string {
	m := d.Meta
	if !hasUsage(m) {
		return ""
	}
	one := func(label, color string, v int) string {
		var b strings.Builder
		b.WriteString(tagged(p.muted, "", label) + " ")
		if meters {
			b.WriteString(meter(p, p.meter, v, 100) + " ")
		}
		b.WriteString(tagged(color, "", fmt.Sprintf("%3d%%", v)))

		return b.String()
	}
	out := one("cpu  ", p.cpu, m.Cpu) + "   " + one("mem", p.mem, m.Mem)
	if f := m.Fleet; f != nil {
		if total := len(f.Members); f.Measured < total {
			if meters {
				out += " " + tagged(p.warn, "", fmt.Sprintf("%d/%d reporting", f.Measured, total))
			} else {
				out += " " + tagged(p.warn, "", fmt.Sprintf("(%d/%d)", f.Measured, total))
			}
		}
		if f.MetricsStale() || f.Late > 0 {
			out += " " + tagged(p.warn, "b", "stale")
		}
	}

	return out
}

// meter draws how much v is of total. It is full only at the total and empty
// only at zero, so that a little left, or a little used, is never hidden.
func meter(p *headerPalette, color string, v, total int) string {
	v = min(max(v, 0), total)
	n := v * barWidth / total
	if v > 0 {
		n = max(n, 1)
	}
	if v < total {
		n = min(n, barWidth-1)
	}

	return tagged(color, "b", strings.Repeat(meterFull, n)) + tagged(p.muted, "", strings.Repeat(meterRest, barWidth-n))
}

// ----------------------------------------------------------------- line 2

func line2(p *headerPalette, d *HeaderData) []cand {
	m := d.Meta
	if m == nil {
		return []cand{{l: tagged(p.muted, "", "connecting…")}}
	}
	long, short := connectionText(p, m, false), connectionText(p, m, true)
	bar, num := nodesText(p, m, true), nodesText(p, m, false)
	in := inboundText(p, m)

	return []cand{
		{l: long, m: bar, r: in},
		{l: long, m: num, r: in},
		{l: long, m: num},
		{l: short, m: num},
		{l: short},
	}
}

// connectionText is how many clusters can be reached, and how many are not,
// state by state. Zeros are left out. A single cluster tells its state and
// the version it runs.
func connectionText(p *headerPalette, m *model.ClusterMeta, short bool) string {
	if m.Fleet == nil {
		st := fleetHealthText(p, m.State)
		if m.K8sVer != "" {
			st += " " + tagged(p.muted, "", "·") + " " + tagged(p.muted, "", tview.Escape(m.K8sVer))
		}

		return st
	}
	c := m.Fleet.Counts()
	if c.Total == 0 {
		return tagged(p.muted, "", "no clusters")
	}
	color := p.good
	if c.Live < c.Total {
		color = p.warn
	}
	if c.Live == 0 {
		color = p.bad
	}
	word := " reachable"
	if short {
		word = " up"
	}
	var b strings.Builder
	b.WriteString(tagged(color, "b", fmt.Sprintf("%d/%d", c.Live, c.Total)) + tagged(p.muted, "", word))
	for _, s := range []struct {
		n           int
		long, short string
		color       string
	}{
		{c.Connecting, "connecting", "conn", p.warn},
		{c.Syncing, "syncing", "sync", p.warn},
		{c.Stale, "stale", "stale", p.warn},
		{c.Offline, "offline", "off", p.bad},
	} {
		if s.n == 0 {
			continue
		}
		w := s.long
		if short {
			w = s.short
		}
		b.WriteString(" " + tagged(p.muted, "", "·") + " " + tagged(s.color, "", fmt.Sprintf("%d %s", s.n, w)))
	}

	return b.String()
}

func fleetHealthText(p *headerPalette, h fleet.Health) string {
	switch h {
	case fleet.Live:
		return tagged(p.good, "b", "live")
	case fleet.Offline:
		return tagged(p.bad, "b", "offline")
	default:
		return tagged(p.warn, "b", h.String())
	}
}

// nodesText is how many nodes are ready, with a bar if bar is set. It is empty
// if the nodes are not known, and says how many clusters it is of if that is
// not all of them.
func nodesText(p *headerPalette, m *model.ClusterMeta, bar bool) string {
	n := m.Nodes
	if !n.Known() || n.Total <= 0 {
		return ""
	}
	color := p.good
	if n.Ready < n.Total {
		color = p.warn
	}
	var b strings.Builder
	b.WriteString(tagged(p.muted, "", "nodes") + " ")
	if bar {
		b.WriteString(meter(p, color, n.Ready, n.Total) + " ")
	}
	b.WriteString(tagged(color, "", fmt.Sprintf("%d/%d", n.Ready, n.Total)) + tagged(p.muted, "", " ready"))
	if n.Clusters > n.Reporting {
		b.WriteString(" " + tagged(p.warn, "", fmt.Sprintf("%d/%d reporting", n.Reporting, n.Clusters)))
	}
	if n.Late > 0 {
		b.WriteString(" " + tagged(p.warn, "", fmt.Sprintf("%d late", n.Late)))
	}

	return b.String()
}

// inboundText is the feed of changes from the clusters. Quiet and stale are
// words of their own: silence of a cluster that is not reached is not calm.
func inboundText(p *headerPalette, m *model.ClusterMeta) string {
	in := m.Inbound
	if m.Fleet != nil {
		in = m.Fleet.Inbound
	}
	if in.Window <= 0 {
		return ""
	}
	arrow := tagged(p.muted, "", "⇣")
	switch in.State {
	case model.InboundLive:
		rate := in.PerSec()
		text := fmt.Sprintf("%.0f/s", rate)
		if rate < 10 {
			text = fmt.Sprintf("%.1f/s", rate)
		}

		return arrow + " " + tagged(p.fg, "", text) + " " + tagged(p.good, "", "live")
	case model.InboundStale:
		return arrow + " " + tagged(p.warn, "b", "stale")
	default:
		return arrow + " " + tagged(p.muted, "", "quiet")
	}
}

// ----------------------------------------------------------------- line 3

func line3(p *headerPalette, d *HeaderData) []cand {
	agent := agentText(p, d.Agent)
	if agent != "" && d.AgentMode != "" {
		st, attr := p.muted, ""
		if d.AgentDanger {
			st, attr = p.bad, "b"
		}
		agent += " " + tagged(p.muted, "", "·") + " " + tagged(st, attr, tview.Escape(d.AgentMode))
	}
	if d.Message != "" {
		return []cand{
			{l: tagged(d.MessageColor, "b", tview.Escape(d.Message)), r: agent},
			{l: tagged(d.MessageColor, "b", tview.Escape(d.Message))},
		}
	}
	tail := make([]string, 0, 2)
	if d.AskAgent {
		tail = append(tail, keyText(p, HeaderKey{Key: "<ctrl-y>", Label: "ask agent"}))
	}
	tail = append(tail, keyText(p, HeaderKey{Key: "<ctrl-e>", Label: "more"}))

	keysLine := func(n int) string {
		parts := make([]string, 0, n+2)
		for _, k := range d.Keys[:n] {
			parts = append(parts, keyText(p, k))
		}

		return strings.Join(append(parts, tail...), "  ")
	}

	var cc []cand
	// Keys go from the right; "more" stays.
	for n := len(d.Keys); n >= 0; n-- {
		cc = append(cc, cand{l: keysLine(n), r: agent, cut: n < len(d.Keys)})
	}
	// Without room for the agent's state, its phase is told by the keys alone.
	for n := len(d.Keys); n >= 0; n-- {
		cc = append(cc, cand{l: keysLine(n), cut: true})
	}
	// Last of all, "ask agent" goes and "more" stays.
	return append(cc, cand{l: keyText(p, HeaderKey{Key: "<ctrl-e>", Label: "more"}), cut: true})
}

func keyText(p *headerPalette, k HeaderKey) string {
	return tagged(p.key, "b", tview.Escape(k.Key)) + " " + tagged(p.label, "", tview.Escape(k.Label))
}

func agentText(p *headerPalette, a AgentPhase) string {
	label := tagged(p.muted, "", "agent:") + " "
	switch a {
	case AgentIdle:
		return label + tagged(p.muted, "", "idle")
	case AgentWorking:
		return label + tagged(p.info, "", "working")
	case AgentApproval:
		return label + tagged(p.warn, "b", "needs approval")
	default:
		return ""
	}
}
