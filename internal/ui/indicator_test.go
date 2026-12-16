// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/config/mock"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/stretchr/testify/assert"
)

func TestIndicatorReset(t *testing.T) {
	i := ui.NewStatusIndicator(ui.NewApp(mock.NewMockConfig(t), ""), config.NewStyles())
	i.SetPermanent("Blee")
	i.Info("duh")
	i.Reset()

	assert.Equal(t, "Blee\n", i.GetText(false))
}

func TestIndicatorInfo(t *testing.T) {
	styles := config.NewStyles()
	i := ui.NewStatusIndicator(ui.NewApp(mock.NewMockConfig(t), ""), styles)
	i.Info("Blee")

	assert.Equal(t, "["+styles.Frame().Status.NewColor.String()+"::b]Blee[-::-]\n", i.GetText(false))
}

func TestIndicatorWarn(t *testing.T) {
	styles := config.NewStyles()
	i := ui.NewStatusIndicator(ui.NewApp(mock.NewMockConfig(t), ""), styles)
	i.Warn("Blee")

	assert.Equal(t, "["+styles.Frame().Status.PendingColor.String()+"::b]Blee[-::-]\n", i.GetText(false))
}

func TestIndicatorErr(t *testing.T) {
	styles := config.NewStyles()
	i := ui.NewStatusIndicator(ui.NewApp(mock.NewMockConfig(t), ""), styles)
	i.Err("Blee")

	assert.Equal(t, "["+styles.Frame().Status.ErrorColor.String()+"::b]Blee[-::-]\n", i.GetText(false))
}
