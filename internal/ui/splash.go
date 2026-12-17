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
	// water is the animation, nil for a still splash.
	water *splashWater
}

// NewSplash instantiates a new splash screen with product and revision info.
func NewSplash(styles *config.Styles, version string) *Splash {
	s := Splash{Box: tview.NewBox(), styles: styles, version: version}
	s.SetBackgroundColor(styles.BgColor())

	return &s
}

// Draw shows the art and the revision, still or coming out of the water.
func (s *Splash) Draw(screen tcell.Screen) {
	if _, _, w, h := s.GetRect(); w <= 0 || h <= 0 {
		return
	}
	if s.water != nil {
		s.drawWater(screen)

		return
	}
	s.drawStill(screen)
}

func (s *Splash) drawStill(screen tcell.Screen) {
	s.Box.Draw(screen)
	x, y, w, h := s.GetRect()
	l := layoutSplash(w, h)
	for i, a := range l.art {
		tview.Print(screen, fmt.Sprintf("[%s::b]%s", s.styles.Body().LogoColor, a),
			x, y+l.top+i, w, tview.AlignCenter, tcell.ColorDefault)
	}
	s.drawRevision(screen, l.rev)
}

func (s *Splash) drawRevision(screen tcell.Screen, row int) {
	x, y, w, _ := s.GetRect()
	rev := fmt.Sprintf("[%s::]Revision [%s::b]%s",
		s.styles.Frame().Title.CounterColor,
		s.styles.Body().FgColor,
		s.version,
	)
	tview.Print(screen, rev, x, y+row, w, tview.AlignCenter, tcell.ColorDefault)
}

// splashLayout is the art and the rows it and the revision go on.
type splashLayout struct {
	art      []string
	top, rev int
}

// layoutSplash centers the art and the revision, both ways. The big art is used
// when it fits, otherwise the small one, otherwise the revision alone.
func layoutSplash(w, h int) splashLayout {
	for _, art := range [][]string{LogoBig, LogoSmall} {
		if fits(art, w, h) {
			// One blank row between the art and the revision.
			top := max(0, (h-len(art)-2)/2)

			return splashLayout{art: art, top: top, rev: top + len(art) + 1}
		}
	}
	mid := max(0, (h-1)/2)

	return splashLayout{top: mid, rev: mid}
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
