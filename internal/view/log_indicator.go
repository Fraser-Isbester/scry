// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/config"
)

const spacer = "     "

// LogIndicator represents a log view indicator.
type LogIndicator struct {
	*tview.TextView

	styles                     *config.Styles
	scroll                     atomic.Bool
	fullScreen                 bool
	textWrap                   bool
	showTime                   bool
	allContainers              bool
	shouldDisplayAllContainers bool
	columnLock                 bool
}

// NewLogIndicator returns a new indicator.
func NewLogIndicator(cfg *config.Config, styles *config.Styles, allContainers bool) *LogIndicator {
	l := LogIndicator{
		styles:                     styles,
		TextView:                   tview.NewTextView(),
		fullScreen:                 cfg.Bosun.UI.DefaultsToFullScreen,
		textWrap:                   cfg.Bosun.Logger.TextWrap,
		showTime:                   cfg.Bosun.Logger.ShowTime,
		shouldDisplayAllContainers: allContainers,
		columnLock:                 cfg.Bosun.Logger.ColumnLock,
	}

	l.scroll.Store(!cfg.Bosun.Logger.DisableAutoscroll)

	l.StylesChanged(styles)
	styles.AddListener(&l)
	l.SetTextAlign(tview.AlignCenter)
	l.SetDynamicColors(true)

	return &l
}

// StylesChanged notifies listener the skin changed.
func (l *LogIndicator) StylesChanged(styles *config.Styles) {
	l.SetBackgroundColor(styles.Bosun.Views.Log.Indicator.BgColor.Color())
	l.SetTextColor(styles.Bosun.Views.Log.Indicator.FgColor.Color())
	l.Refresh()
}

// AutoScroll reports the current scrolling status.
func (l *LogIndicator) AutoScroll() bool {
	return l.scroll.Load()
}

// ColumnLock reports the current column lock mode.
func (l *LogIndicator) ColumnLock() bool {
	return l.columnLock
}

// Timestamp reports the current timestamp mode.
func (l *LogIndicator) Timestamp() bool {
	return l.showTime
}

// TextWrap reports the current wrap mode.
func (l *LogIndicator) TextWrap() bool {
	return l.textWrap
}

// FullScreen reports the current screen mode.
func (l *LogIndicator) FullScreen() bool {
	return l.fullScreen
}

// ToggleColumnLock toggles the current column lock mode.
func (l *LogIndicator) ToggleColumnLock() {
	l.columnLock = !l.columnLock
}

// ToggleTimestamp toggles the current timestamp mode.
func (l *LogIndicator) ToggleTimestamp() {
	l.showTime = !l.showTime
}

// ToggleFullScreen toggles the screen mode.
func (l *LogIndicator) ToggleFullScreen() {
	l.fullScreen = !l.fullScreen
	l.Refresh()
}

// ToggleTextWrap toggles the wrap mode.
func (l *LogIndicator) ToggleTextWrap() {
	l.textWrap = !l.textWrap
	l.Refresh()
}

// ToggleAutoScroll toggles the scroll mode.
func (l *LogIndicator) ToggleAutoScroll() {
	l.scroll.Store(!l.scroll.Load())
	l.Refresh()
}

// ToggleAllContainers toggles the all-containers mode.
func (l *LogIndicator) ToggleAllContainers() {
	l.allContainers = !l.allContainers
	l.Refresh()
}

// Refresh updates the view.
func (l *LogIndicator) Refresh() {
	l.Clear()

	var (
		toggleFmt    = "[::b]%s:["
		toggleOnFmt  = toggleFmt + string(l.styles.Bosun.Views.Log.Indicator.ToggleOnColor) + "::b]On[-::] %s"
		toggleOffFmt = toggleFmt + string(l.styles.Bosun.Views.Log.Indicator.ToggleOffColor) + "::d]Off[-::]%s"
		b            strings.Builder
	)
	toggle := func(label string, on bool, tail string) {
		if on {
			fmt.Fprintf(&b, toggleOnFmt, label, tail)
		} else {
			fmt.Fprintf(&b, toggleOffFmt, label, tail)
		}
	}

	if l.shouldDisplayAllContainers {
		toggle("AllContainers", l.allContainers, spacer)
	}
	toggle("Autoscroll", l.AutoScroll(), spacer)
	toggle("ColumnLock", l.ColumnLock(), spacer)
	toggle("FullScreen", l.FullScreen(), spacer)
	toggle("Timestamps", l.Timestamp(), spacer)
	toggle("Wrap", l.TextWrap(), "")

	_, _ = l.Write([]byte(b.String()))
}
