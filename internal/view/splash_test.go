// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/config/mock"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/stretchr/testify/assert"
)

func newSplashApp(t *testing.T, splashless bool) *App {
	t.Helper()
	a := NewApp(mock.NewMockConfig(t))
	a.Config.Bosun.UI.Splashless = splashless
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a.layout(ctx)

	return a
}

func currentPage(a *App) string {
	name, _ := a.Main.GetFrontPage()

	return name
}

func TestSplashShownByDefault(t *testing.T) {
	a := newSplashApp(t, false)
	assert.Equal(t, "splash", currentPage(a))
	assert.True(t, a.splashUp)
}

func TestSplashlessHasNoSplash(t *testing.T) {
	a := newSplashApp(t, true)
	assert.False(t, a.splashUp)
	assert.False(t, a.Main.HasPage("splash"))
}

func TestSplashKeySkipsAndIsSwallowed(t *testing.T) {
	a := newSplashApp(t, false)
	called := 0
	a.AddActions(ui.NewKeyActionsFromMap(ui.KeyMap{
		tcell.KeyCtrlA: ui.NewKeyAction("Count", func(*tcell.EventKey) *tcell.EventKey {
			called++

			return nil
		}, false),
	}))

	evt := tcell.NewEventKey(tcell.KeyCtrlA, 0, tcell.ModNone)
	assert.Nil(t, a.keyboard(evt), "key must be swallowed")
	assert.Equal(t, 0, called, "key must not reach an action")
	assert.Equal(t, "main", currentPage(a))
	assert.False(t, a.splashUp)

	// The next key is handled normally.
	a.keyboard(evt)
	assert.Equal(t, 1, called)
}

func TestCtrlCDuringTheSplashQuits(t *testing.T) {
	a := newSplashApp(t, false)
	quit := 0
	a.AddActions(ui.NewKeyActionsFromMap(ui.KeyMap{
		tcell.KeyCtrlC: ui.NewKeyAction("Quit", func(*tcell.EventKey) *tcell.EventKey {
			quit++

			return nil
		}, false),
	}))

	a.keyboard(tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone))

	assert.Equal(t, 1, quit, "the first Ctrl-C quits")
	assert.False(t, a.splashUp)
	assert.Equal(t, "main", currentPage(a))
}

func TestSplashTimerAfterSkipIsNoop(t *testing.T) {
	a := newSplashApp(t, false)
	a.keyboard(tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone))
	assert.Equal(t, "main", currentPage(a))

	// The user moves on to another page; the late timer must not pull back.
	a.Main.AddPage("other", a.Main.GetPrimitive("main"), true, true)
	a.dismissSplash()
	assert.Equal(t, "other", currentPage(a))
}

func TestSplashTimerDismisses(t *testing.T) {
	a := newSplashApp(t, false)
	a.dismissSplash()
	assert.Equal(t, "main", currentPage(a))
	a.dismissSplash()
	assert.Equal(t, "main", currentPage(a))
}
