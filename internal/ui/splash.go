// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"fmt"
	"strings"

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
	`  ____   ___  ____  _   _ _   _  `,
	` | __ ) / _ \/ ___|| | | | \ | | `,
	` |  _ \| | | \___ \| | | |  \| | `,
	` | |_) | |_| |___) | |_| | |\  | `,
	` |____/ \___/|____/ \___/|_| \_| `,
	`                                 `,
}

// Splash represents a splash screen.
type Splash struct {
	*tview.Flex
}

// NewSplash instantiates a new splash screen with product and company info.
func NewSplash(styles *config.Styles, version string) *Splash {
	s := Splash{Flex: tview.NewFlex()}
	s.SetBackgroundColor(styles.BgColor())

	logo := tview.NewTextView()
	logo.SetDynamicColors(true)
	logo.SetBackgroundColor(styles.BgColor())
	logo.SetTextAlign(tview.AlignCenter)
	s.layoutLogo(logo, styles)

	vers := tview.NewTextView()
	vers.SetDynamicColors(true)
	vers.SetBackgroundColor(styles.BgColor())
	vers.SetTextAlign(tview.AlignCenter)
	s.layoutRev(vers, version, styles)

	s.SetDirection(tview.FlexRow)
	s.AddItem(logo, 10, 1, false)
	s.AddItem(vers, 1, 1, false)

	return &s
}

func (*Splash) layoutLogo(t *tview.TextView, styles *config.Styles) {
	logo := strings.Join(LogoBig, fmt.Sprintf("\n[%s::b]", styles.Body().LogoColor))
	_, _ = fmt.Fprintf(t, "%s[%s::b]%s\n",
		strings.Repeat("\n", 2),
		styles.Body().LogoColor,
		logo)
}

func (*Splash) layoutRev(t *tview.TextView, rev string, styles *config.Styles) {
	_, _ = fmt.Fprintf(t, "[%s::]Revision [%s::b]%s",
		styles.Frame().Title.CounterColor,
		styles.Body().FgColor,
		rev,
	)
}
