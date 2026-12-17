// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/fraser-isbester/bosun/internal/model1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMarkTint(t *testing.T) {
	bg := tcell.NewRGBColor(20, 20, 20)
	mark := tcell.NewRGBColor(122, 162, 204)

	tint := markTint(mark, bg)
	r, g, b := tint.RGB()
	assert.Greater(t, b, int32(20), "carries the hue of the mark")
	assert.Greater(t, b, r)
	assert.Less(t, b, int32(122), "stays dark")
	assert.Greater(t, g, int32(20))
	assert.NotEqual(t, bg, tint)

	// A light table gets a light tint.
	light := markTint(mark, tcell.NewRGBColor(250, 250, 250))
	lr, _, _ := light.RGB()
	assert.Greater(t, lr, int32(180))

	// No known background: still a tint, never the default.
	assert.NotEqual(t, tcell.ColorDefault, markTint(mark, tcell.ColorDefault))
	// No usable mark: the background is left alone.
	assert.Equal(t, bg, markTint(tcell.ColorDefault, bg))
}

func markedTable(t *testing.T, eager int) (*Table, tcell.SimulationScreen) {
	t.Helper()
	old := eagerRows
	eagerRows = eager
	t.Cleanup(func() { eagerRows = old })

	rnd := rand.New(rand.NewSource(7)) //nolint:gosec // reproducible.
	master := model1.NewTableData(client.PodGVR)
	master.SetHeader(client.NamespaceAll, winHeader())
	rows := make(model1.Rows, 0, 50)
	for i := range 50 {
		rows = append(rows, winRow(i, rnd))
	}
	master.UpdateAt(rows, time.Now(), 0)
	m := &winModel{data: master}
	v := newWinTable(t, m, 100, 20)
	v.SetSortCol("NAME", true)
	v.ShowData(m.Peek(), model.TableChange{Reset: true})

	scr := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, scr.Init())
	scr.SetSize(100, 20)

	return v, scr
}

func screenRow(scr tcell.SimulationScreen, y int) string {
	var sb strings.Builder
	for x := range 100 {
		c, _, _, _ := scr.GetContent(x, y)
		sb.WriteRune(c)
	}

	return sb.String()
}

func TestMarkedRowKeepsColumnsAndGlyphStaysOutOfText(t *testing.T) {
	for name, eager := range map[string]int{"eager": 500, "virtual": 0} {
		t.Run(name, func(t *testing.T) {
			v, scr := markedTable(t, eager)
			v.Select(1, 0)
			v.Draw(scr)
			x, y, _, _ := v.GetInnerRect()
			line := y + 3 // Row 3: the header is the first line.
			before := screenRow(scr, line)

			v.Select(3, 0)
			id := v.GetSelectedItem()
			v.ToggleMark()
			v.Restyle()
			v.Select(1, 0)
			v.Draw(scr)
			scr.Show()

			ch, _, st, _ := scr.GetContent(x-1, line)
			assert.Equal(t, '▌', ch)
			fg, bg, _ := st.Decompose()
			styles := v.styles.Table()
			assert.Equal(t, styles.MarkColor.Color(), fg)
			assert.Equal(t, markTint(styles.MarkColor.Color(), styles.BgColor.Color()), bg)

			// Nothing else moved, and the status color is kept.
			after := screenRow(scr, line)
			assert.Equal(t, []rune(before)[x:], []rune(after)[x:])
			cell := v.GetCell(3, 0)
			assert.NotContains(t, cell.Text, "▌")
			assert.Equal(t, id, cell.GetReference())
			// The status color is kept: the mark does not take the text color.
			assert.NotEqual(t, styles.MarkColor.Color(), cell.Color)
			assert.Equal(t, markTint(styles.MarkColor.Color(), styles.BgColor.Color()), cell.BackgroundColor)
			assert.Equal(t, []string{id}, v.GetSelectedItems())
			rid, ok := v.GetRowID(3)
			assert.True(t, ok)
			assert.Equal(t, id, rid)

			// Unmarking removes both.
			v.Select(3, 0)
			v.ToggleMark()
			v.Restyle()
			v.Select(1, 0)
			v.Draw(scr)
			scr.Show()
			ch, _, _, _ = scr.GetContent(x-1, line)
			assert.NotEqual(t, '▌', ch)
			assert.Equal(t, before, screenRow(scr, line))
			assert.NotEqual(t, markTint(v.styles.Table().MarkColor.Color(), v.styles.Table().BgColor.Color()), v.GetCell(3, 0).BackgroundColor)
		})
	}
}

func TestMarkedCursorRowShowsGlyph(t *testing.T) {
	v, scr := markedTable(t, 500)
	v.Select(3, 0)
	v.ToggleMark()
	v.Restyle()
	v.Draw(scr)
	scr.Show()

	x, y, _, _ := v.GetInnerRect()
	ch, _, st, _ := scr.GetContent(x-1, y+3)
	assert.Equal(t, '▌', ch)
	fg, bg, _ := st.Decompose()
	assert.NotEqual(t, fg, bg, "the glyph can be told from the cursor bar")
	_, _, cst, _ := scr.GetContent(x, y+3)
	_, cbg, _ := cst.Decompose()
	// The cursor row is not the tint of a plain marked row.
	assert.NotEqual(t, markTint(v.styles.Table().MarkColor.Color(), v.styles.Table().BgColor.Color()), cbg)
}
