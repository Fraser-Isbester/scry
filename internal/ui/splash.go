// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"fmt"
	"unicode/utf8"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/config"
)

// LogoSmall is the header art.
var LogoSmall = []string{
	`                          `,
	` ___  ___  ___ _   _ _  _ `,
	`| _ )/ _ \/ __| | | | \| |`,
	`| _ \ (_) \__ \ |_| | |\ |`,
	`|___/\___/|___/\___/|_|\_|`,
	`                          `,
}

// LogoBig is the splash art.
var LogoBig = []string{
	`██████╗  ██████╗ ███████╗██╗   ██╗███╗   ██╗`,
	`██╔══██╗██╔═══██╗██╔════╝██║   ██║████╗  ██║`,
	`██████╔╝██║   ██║███████╗██║   ██║██╔██╗ ██║`,
	`██╔══██╗██║   ██║╚════██║██║   ██║██║╚██╗██║`,
	`██████╔╝╚██████╔╝███████║╚██████╔╝██║ ╚████║`,
	`╚═════╝  ╚═════╝ ╚══════╝ ╚═════╝ ╚═╝  ╚═══╝`,
}

// Splash represents a splash screen.
type Splash struct {
	*tview.Box

	styles  *config.Styles
	version string
}

// NewSplash instantiates a new splash screen with product and revision info.
func NewSplash(styles *config.Styles, version string) *Splash {
	s := Splash{Box: tview.NewBox(), styles: styles, version: version}
	s.SetBackgroundColor(styles.BgColor())

	return &s
}

// Draw centers the art and the revision, both ways. The big art is used when
// it fits, otherwise the small one, otherwise the revision alone.
func (s *Splash) Draw(screen tcell.Screen) {
	s.Box.Draw(screen)
	x, y, w, h := s.GetInnerRect()
	if w <= 0 || h <= 0 {
		return
	}

	rev := fmt.Sprintf("[%s::]Revision [%s::b]%s",
		s.styles.Frame().Title.CounterColor,
		s.styles.Body().FgColor,
		s.version,
	)
	// One blank row between the art and the revision.
	art := LogoBig
	if !fits(art, w, h) {
		art = LogoSmall
	}
	if !fits(art, w, h) {
		art = nil
	}

	rows := len(art) + 1
	if len(art) > 0 {
		rows++
	}
	top := y + max(0, (h-rows)/2)
	for i, l := range art {
		tview.Print(screen, fmt.Sprintf("[%s::b]%s", s.styles.Body().LogoColor, l),
			x, top+i, w, tview.AlignCenter, tcell.ColorDefault)
	}
	if len(art) > 0 {
		top += len(art) + 1
	}
	tview.Print(screen, rev, x, top, w, tview.AlignCenter, tcell.ColorDefault)
}

// fits tells if the art, a blank row and the revision fit in w by h.
func fits(art []string, w, h int) bool {
	if len(art)+2 > h {
		return false
	}
	for _, l := range art {
		if utf8.RuneCountInString(l) > w {
			return false
		}
	}

	return true
}
