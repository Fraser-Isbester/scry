// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/model"
	runewidth "github.com/mattn/go-runewidth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fleetOf is a fleet of n members, with how many of them are in each state:
// whatever is left is live.
func fleetOf(n, connecting, syncing, stale, offline int) *model.FleetMeta {
	f := &model.FleetMeta{Name: "prod-east"}
	for i := range n {
		h := fleet.Live
		switch {
		case i < offline:
			h = fleet.Offline
		case i < offline+stale:
			h = fleet.Stale
		case i < offline+stale+syncing:
			h = fleet.Syncing
		case i < offline+stale+syncing+connecting:
			h = fleet.Connecting
		}
		f.Members = append(f.Members, model.FleetMember{Name: fmt.Sprintf("c%03d", i), Health: h})
	}

	return f
}

// metaOf is what n clusters tell: all the data there is.
func metaOf(n int) *model.ClusterMeta {
	m := &model.ClusterMeta{
		Context: "prod", K8sVer: "v1.30.2", State: fleet.Live,
		Cpu: 41, Mem: 63, MetricsAvailable: true,
		Nodes:   model.NodeMeta{Ready: 2391, Total: 2410, Reporting: n, Clusters: n},
		Inbound: model.InboundMeta{Changes: 840, Window: 20 * time.Second, State: model.InboundLive},
	}
	if n > 1 {
		m.Fleet = fleetOf(n, 0, 0, 0, 0)
		m.Fleet.Cpu, m.Fleet.Mem, m.Fleet.Measured = 41, 63, n
		m.Fleet.Nodes, m.Fleet.Inbound = m.Nodes, m.Inbound
	}

	return m
}

func testKeys() []HeaderKey {
	return []HeaderKey{
		{"<l>", "logs"}, {"<s>", "shell"}, {"<d>", "describe"}, {"<y>", "yaml"}, {"<e>", "edit"},
	}
}

func baseData(m *model.ClusterMeta) *HeaderData {
	return &HeaderData{
		Meta: m, Context: "prod", Namespace: "default", Access: AccessRW,
		Keys: testKeys(), AskAgent: true, Agent: AgentIdle, Wordmark: tagged("#ffffff", "b", WordmarkText),
	}
}

// rows draws the header on a screen of width columns and reads the cells back:
// what a user sees, not what was meant.
func rows(t *testing.T, d *HeaderData, width int) [HeaderLines]string {
	t.Helper()
	h := NewHeader(nil, config.NewStyles(), func() HeaderData { return *d })
	h.setMeta(d.Meta)
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	defer screen.Fini()
	screen.SetSize(width, 6)
	h.SetRect(0, 0, width, HeaderLines)
	h.Draw(screen)

	var out [HeaderLines]string
	for y := range HeaderLines {
		var b strings.Builder
		for x := range width {
			r, _, _, _ := screen.GetContent(x, y)
			b.WriteRune(r)
		}
		out[y] = strings.TrimRight(b.String(), " ")
	}
	// Nothing may spill below the three lines.
	for x := range width {
		r, _, _, _ := screen.GetContent(x, HeaderLines)
		assert.Equal(t, ' ', r, "spill at column %d", x)
	}

	return out
}

func TestHeaderFitsEveryWidthEveryFleet(t *testing.T) {
	datas := map[string]func(n int) *HeaderData{
		"full":    func(n int) *HeaderData { return baseData(metaOf(n)) },
		"missing": func(int) *HeaderData { return baseData(nil) },
		"partial": func(n int) *HeaderData {
			m := metaOf(n)
			if m.Fleet != nil {
				m.Fleet.Measured = n - 2
			}
			m.Nodes.Reporting, m.Nodes.Late = max(1, n-2), 1
			m.Inbound.State = model.InboundStale

			return baseData(m)
		},
		"stale": func(n int) *HeaderData {
			m := metaOf(n)
			m.Fleet = fleetOf(max(n, 2), 2, 4, 3, 2)
			m.Fleet.Cpu, m.Fleet.Mem, m.Fleet.Measured, m.Fleet.Late = 41, 63, n, 2

			return baseData(m)
		},
		"approval": func(n int) *HeaderData {
			d := baseData(metaOf(n))
			d.Agent = AgentApproval
			d.Access = AccessMixed
			d.Context = strings.Repeat("a-very-long-context-name-", 3)
			d.Meta.Context = d.Context

			return d
		},
	}
	for name, mk := range datas {
		for _, w := range []int{80, 120, 200} {
			for _, n := range []int{1, 3, 124} {
				t.Run(fmt.Sprintf("%s/%d/%d", name, w, n), func(t *testing.T) {
					d := mk(n)
					lines := layoutHeader(config.NewStyles(), d, w)
					for i, l := range lines {
						assert.LessOrEqual(t, textWidth(l), w, "line %d is wider than the screen: %q", i+1, l)
						assert.NotContains(t, l, "\n")
					}
					screen := rows(t, d, w)
					for i, r := range screen {
						assert.LessOrEqual(t, runewidth.StringWidth(r), w, "row %d: %q", i+1, r)
					}
					assert.Contains(t, screen[2], "<ctrl-e> more", "more is never dropped")
					assert.Contains(t, screen[2], "<ctrl-y> ask agent")
					assert.Contains(t, screen[0], "[")
					if d.Agent == AgentApproval {
						assert.Contains(t, screen[2], "needs approval")
					}
				})
			}
		}
	}
}

func TestHeaderThreeLinesAt120(t *testing.T) {
	d := baseData(metaOf(124))
	d.Meta.Fleet = fleetOf(124, 0, 4, 0, 2)
	d.Meta.Fleet.Cpu, d.Meta.Fleet.Mem, d.Meta.Fleet.Measured = 41, 63, 118
	d.Meta.Fleet.Nodes = d.Meta.Nodes
	d.Meta.Nodes.Reporting = 118
	d.Meta.Fleet.Nodes.Reporting = 118
	d.Meta.Nodes.Clusters, d.Meta.Fleet.Nodes.Clusters = 124, 124
	d.Meta.Fleet.Inbound = d.Meta.Inbound
	d.Meta.Fleet.Name = "prod"
	d.Access = AccessMixed
	s := rows(t, d, 120)
	t.Log("\n" + strings.Join(s[:], "\n"))

	assert.Contains(t, s[0], "prod [MIXED] · ns default")
	assert.Contains(t, s[0], "cpu")
	assert.Contains(t, s[0], "41%")
	assert.Contains(t, s[0], "118/124 reporting")
	assert.True(t, strings.HasSuffix(s[0], "BOSUN"), "wordmark at the right edge: %q", s[0])
	assert.Contains(t, s[1], "118/124 reachable · 4 syncing · 2 offline")
	assert.NotContains(t, s[1], "connecting", "zero counts are left out")
	assert.NotContains(t, s[1], "stale ·")
	assert.Contains(t, s[1], "2391/2410 ready")
	assert.Contains(t, s[1], "118/124 reporting")
	assert.Contains(t, s[1], "⇣ 42/s live")
	assert.Contains(t, s[2], "<l> logs")
	assert.True(t, strings.HasSuffix(s[2], "agent: idle"), s[2])
	// The middle of the first two lines starts in the same column.
	col := func(l, sub string) int {
		before, _, _ := strings.Cut(l, sub)

		return len([]rune(before))
	}
	assert.Equal(t, col(s[0], "cpu"), col(s[1], "nodes"))
}

func TestHeaderBadgesAreOnTheScreenNotTags(t *testing.T) {
	for acc, want := range map[Access]string{AccessRW: "[RW]", AccessRO: "[RO]", AccessMixed: "[MIXED]"} {
		d := baseData(metaOf(1))
		d.Access = acc
		assert.Contains(t, rows(t, d, 120)[0], "prod "+want, "badge of %v", acc)
	}
	d := baseData(metaOf(1))
	d.Access = AccessUnknown
	assert.NotContains(t, rows(t, d, 120)[0], "[")
}

func TestHeaderNamesThatLookLikeTagsAreShownAsTheyAre(t *testing.T) {
	d := baseData(metaOf(1))
	d.Meta.Context = "[red]prod[-]"
	d.Namespace = "[green:b]ns"
	d.Keys = []HeaderKey{{"<x>", "[yellow]boom"}}
	s := rows(t, d, 120)
	assert.Contains(t, s[0], "[red]prod[-]")
	assert.Contains(t, s[0], "ns [green:b]ns")
	assert.Contains(t, s[2], "<x> [yellow]boom")
}

func TestHeaderHidesWhatIsNotKnown(t *testing.T) {
	d := baseData(metaOf(3))
	d.Meta.MetricsAvailable = false
	d.Meta.Fleet.Measured = 0
	d.Meta.Nodes = model.NodeMeta{}
	d.Meta.Fleet.Nodes = model.NodeMeta{}
	d.Meta.Inbound, d.Meta.Fleet.Inbound = model.InboundMeta{}, model.InboundMeta{}
	s := rows(t, d, 200)
	assert.NotContains(t, s[0], "cpu")
	assert.NotContains(t, s[0], "0%")
	assert.NotContains(t, s[1], "nodes")
	assert.NotContains(t, s[1], "0/0")
	assert.NotContains(t, s[1], "⇣")
	assert.Contains(t, s[1], "3/3 reachable")
}

func TestHeaderWithNoDataStillSaysWhereAndWhichKeys(t *testing.T) {
	s := rows(t, baseData(nil), 80)
	assert.Contains(t, s[0], "prod [RW] · ns default")
	assert.Contains(t, s[1], "connecting")
	assert.Contains(t, s[2], "<l> logs")
	assert.NotContains(t, s[1], "reachable", "nothing is known: nothing is called healthy")
}

func TestHeaderSingleClusterTellsStateAndVersion(t *testing.T) {
	m := metaOf(1)
	s := rows(t, baseData(m), 120)
	assert.Contains(t, s[1], "live · v1.30.2")
	assert.NotContains(t, s[1], "reachable")

	m.State = fleet.Offline
	s = rows(t, baseData(m), 120)
	assert.Contains(t, s[1], "offline")
}

func TestHeaderMeterIsFullOnlyWhenAllIs(t *testing.T) {
	p := newHeaderPalette(config.NewStyles())
	for _, u := range []struct{ v, total, want int }{
		{0, 100, 0}, {1, 100, 1}, {50, 100, barWidth / 2}, {99, 100, barWidth - 1}, {100, 100, barWidth},
		{130, 100, barWidth}, {2409, 2410, barWidth - 1},
	} {
		m := meter(&p, p.good, u.v, u.total)
		assert.Equal(t, u.want, strings.Count(m, meterFull), "%d of %d", u.v, u.total)
		assert.Equal(t, barWidth, textWidth(m))
	}
}

func TestHeaderMetersAreOnTheRight(t *testing.T) {
	for _, w := range []int{160, 200, 250} {
		s := rows(t, baseData(metaOf(3)), w)
		for i, sub := range []string{"cpu", "nodes"} {
			before, _, ok := strings.Cut(s[i], sub)
			require.True(t, ok, s[i])
			assert.Greater(t, len([]rune(before)), w/2, "width %d: %q", w, s[i])
		}
	}
}

func TestHeaderNarrowsInOrder(t *testing.T) {
	// From wide to narrow: graphs become numbers, then the wordmark goes, then
	// keys go from the right; "more" is never dropped.
	d := baseData(metaOf(124))
	var sawNoMark, sawCut bool
	graph := func(l string) bool { return strings.ContainsAny(l, meterFull+meterRest) }
	for w := 200; w >= 60; w-- {
		s := rows(t, d, w)
		hasGraph, hasMark := graph(s[0]), strings.Contains(s[0], "BOSUN")
		keys := strings.Count(s[2], "<") - 2
		cut := keys < len(d.Keys)
		if cut {
			assert.False(t, hasMark, "keys are cut only after the wordmark went (width %d)", w)
			assert.False(t, hasGraph, "keys are cut only after graphs became numbers (width %d)", w)
			sawCut = true
		}
		if !hasMark && hasGraph {
			t.Fatalf("width %d: the wordmark went before the graphs: %q", w, s[0])
		}
		sawNoMark = sawNoMark || !hasMark
		assert.Contains(t, s[2], "<ctrl-e> more", "width %d", w)
	}
	assert.True(t, sawNoMark, "the wordmark went")
	assert.True(t, sawCut, "keys were cut")
}

func TestHeaderAgentStates(t *testing.T) {
	for ph, want := range map[AgentPhase]string{
		AgentIdle: "agent: idle", AgentWorking: "agent: working", AgentApproval: "agent: needs approval",
	} {
		d := baseData(metaOf(1))
		d.Agent = ph
		assert.Contains(t, rows(t, d, 120)[2], want)
	}
	d := baseData(metaOf(1))
	d.Agent, d.AgentMode = AgentIdle, "auto"
	assert.Contains(t, rows(t, d, 120)[2], "agent: idle · auto")
	d.AgentMode, d.AgentDanger = "danger", true
	assert.Contains(t, rows(t, d, 120)[2], "agent: idle · danger", "in sight with the panel hidden")
	assert.Contains(t, line3(&headerPalette{bad: "red", muted: "gray"}, d)[0].r, "[red::b]danger")

	d = baseData(metaOf(1))
	d.Agent, d.AskAgent = AgentNone, false
	s := rows(t, d, 120)[2]
	assert.NotContains(t, s, "agent")
	assert.Contains(t, s, "<ctrl-e> more")
}

func TestHeaderMessageIsVisibleAndFitted(t *testing.T) {
	d := baseData(metaOf(1))
	d.Message, d.MessageColor = "[red]Dial K8s Toast [1/3]", "red"
	s := rows(t, d, 80)[2]
	assert.Contains(t, s, "[red]Dial K8s Toast [1/3]")
	assert.Contains(t, s, "agent: idle")
}

func TestHeaderMessagesComeAndGo(t *testing.T) {
	d := baseData(metaOf(1))
	h := NewHeader(nil, config.NewStyles(), func() HeaderData { return *d })
	h.Err("it broke")
	assert.Equal(t, "it broke", h.Data().Message)
	h.Info("fine")
	assert.Equal(t, "fine", h.Data().Message)
	h.Reset()
	assert.Empty(t, h.Data().Message)
}

func TestHeaderAccessIsToldWhenTheInfoComesNotWhileDrawing(t *testing.T) {
	calls := 0
	h := NewHeader(nil, config.NewStyles(), func() HeaderData { return HeaderData{} })
	h.SetAccessFn(func(*model.ClusterMeta) Access { calls++; return AccessMixed })
	h.ClusterInfoUpdated(metaOf(3))
	assert.Equal(t, 1, calls)
	for range 5 {
		assert.Equal(t, AccessMixed, h.Data().Access)
	}
	assert.Equal(t, 1, calls, "drawing never asks")
}

func TestPickHeaderKeys(t *testing.T) {
	hh := model.MenuHints{
		{Mnemonic: "l", Description: "Logs", Visible: true},
		{Mnemonic: "Ctrl-K", Description: "Kill", Visible: true, Dangerous: true},
		{Mnemonic: "d", Description: "Describe", Visible: true},
		{Mnemonic: "e", Description: "Edit", Visible: true, Dangerous: true},
	}
	names := []string{"l", "nope", "d", "e", "ctrl-k"}

	rw := PickHeaderKeys(hh, names, false)
	assert.Equal(t, []HeaderKey{{"<l>", "logs"}, {"<d>", "describe"}, {"<e>", "edit"}, {"<ctrl-k>", "kill"}}, rw, "unbound names are skipped")

	ro := PickHeaderKeys(hh, names, true)
	assert.Equal(t, []HeaderKey{{"<l>", "logs"}, {"<d>", "describe"}}, ro, "no write keys when read-only")

	assert.Len(t, PickHeaderKeys(model.MenuHints{
		{Mnemonic: "a", Description: "A", Visible: true}, {Mnemonic: "b", Description: "B", Visible: true}, {Mnemonic: "c", Description: "C", Visible: true},
		{Mnemonic: "d", Description: "D", Visible: true}, {Mnemonic: "e", Description: "E", Visible: true}, {Mnemonic: "f", Description: "F", Visible: true},
	}, []string{"a", "b", "c", "d", "e", "f"}, false), HeaderKeyCount)
}

func TestPickHeaderKeysSkipsAHiddenHelperOfTheSameMnemonic(t *testing.T) {
	// A read-only node binds no cordon, but its hidden copy is on "c".
	hh := model.MenuHints{
		{Mnemonic: "d", Description: "Describe", Visible: true},
		{Mnemonic: "c", Description: "Copy"},
	}

	assert.Equal(t, []HeaderKey{{"<d>", "describe"}}, PickHeaderKeys(hh, []string{"d", "c"}, true))
}

func TestFallbackHeaderKeys(t *testing.T) {
	hh := model.MenuHints{
		{Mnemonic: "0", Description: "all", Visible: true},
		{Mnemonic: "1", Description: "default", Visible: true},
		{Mnemonic: "Ctrl-D", Description: "Delete", Visible: true, Dangerous: true},
		{Mnemonic: "?", Description: "Help", Visible: true},
		{Mnemonic: "Shift-A", Description: "Sort Age"},
		{Mnemonic: "a", Description: "Attach", Visible: true},
		{Mnemonic: "b", Description: "B", Visible: true},
		{Mnemonic: "c", Description: "C", Visible: true},
		{Mnemonic: "d", Description: "D", Visible: true},
		{Mnemonic: "e", Description: "E", Visible: true},
		{Mnemonic: "f", Description: "F", Visible: true},
	}
	got := FallbackHeaderKeys(hh)
	var keys []string
	for _, k := range got {
		keys = append(keys, k.Key)
	}
	assert.Equal(t, []string{"<a>", "<b>", "<c>", "<d>", "<e>"}, keys)
}

func TestHeaderGraphsBecomeNumbersThenTheWordmarkGoes(t *testing.T) {
	d := baseData(metaOf(124))
	d.Keys = d.Keys[:1] // the line of keys is the narrowest: it never forces anything
	var order []string
	last := ""
	for w := 200; w >= 50; w-- {
		l := rows(t, d, w)[0]
		state := "full"
		switch {
		case !strings.ContainsAny(l, meterFull+meterRest) && strings.Contains(l, "BOSUN"):
			state = "numbers"
		case !strings.ContainsAny(l, meterFull+meterRest):
			state = "no wordmark"
		}
		if state != last {
			order = append(order, state)
			last = state
		}
	}
	assert.Equal(t, []string{"full", "numbers", "no wordmark"}, order)
}
