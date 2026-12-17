// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package dialog

import (
	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/ui"
)

// SelectAction is called with the index of the option chosen.
type SelectAction func(index int)

// ShowSelection pops a dialog to pick one of options.
func ShowSelection(styles *config.Dialog, pages *ui.Pages, title string, options []string, action SelectAction) {
	list := tview.NewList()
	list.ShowSecondaryText(false)
	list.SetSelectedTextColor(styles.ButtonFocusFgColor.Color())
	list.SetSelectedBackgroundColor(styles.ButtonFocusBgColor.Color())

	for _, option := range options {
		list.AddItem(option, "", 0, nil)
	}

	modal := ui.NewModalList("<"+title+">", list)
	modal.SetDoneFunc(func(i int, _ string) {
		dismiss(pages)
		action(i)
	})

	pages.AddPage(dialogKey, modal, false, false)
	pages.ShowPage(dialogKey)
}
