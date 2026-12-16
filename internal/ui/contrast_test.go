// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
)

func TestCursorIsReadableOnEveryRowColor(t *testing.T) {
	s := config.NewStyles()
	st, tb := s.Frame().Status, s.Table()
	for name, c := range map[string]config.Color{
		"healthy": tb.FgColor, "new": st.NewColor, "pending": st.PendingColor,
		"error": st.ErrorColor, "highlight": st.HighlightColor, "completed": st.CompletedColor,
	} {
		fg := readableOn(c.Color(), tb.CursorFgColor.Color(), tb.BgColor.Color())
		got, ok := contrast(c.Color(), fg)
		assert.True(t, ok, name)
		assert.GreaterOrEqual(t, got, 3.8, name)
	}
}

func TestReadableOnKeepsWhatCanBeRead(t *testing.T) {
	white, black := tcell.NewRGBColor(255, 255, 255), tcell.NewRGBColor(0, 0, 0)
	assert.Equal(t, white, readableOn(black, white, black))
	assert.Equal(t, black, readableOn(white, white, black))
	assert.Equal(t, white, readableOn(tcell.ColorDefault, white, black), "an unknown color changes nothing")
}
