// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/view"
	"github.com/stretchr/testify/assert"
)

func TestLogIndicatorRefresh(t *testing.T) {
	defaults := config.NewStyles()
	uu := map[string]struct {
		li *view.LogIndicator
		e  string
	}{
		"all-containers": {
			view.NewLogIndicator(config.NewConfig(nil), defaults, true), "[::b]AllContainers:[#717171::d]Off[-::]     [::b]Autoscroll:[#72b58e::b]On[-::]      [::b]ColumnLock:[#717171::d]Off[-::]     [::b]FullScreen:[#717171::d]Off[-::]     [::b]Timestamps:[#717171::d]Off[-::]     [::b]Wrap:[#717171::d]Off[-::]\n",
		},
		"plain": {
			view.NewLogIndicator(config.NewConfig(nil), defaults, false), "[::b]Autoscroll:[#72b58e::b]On[-::]      [::b]ColumnLock:[#717171::d]Off[-::]     [::b]FullScreen:[#717171::d]Off[-::]     [::b]Timestamps:[#717171::d]Off[-::]     [::b]Wrap:[#717171::d]Off[-::]\n",
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			u.li.Refresh()
			assert.Equal(t, u.e, u.li.GetText(false))
		})
	}
}

func BenchmarkLogIndicatorRefresh(b *testing.B) {
	defaults := config.NewStyles()
	v := view.NewLogIndicator(config.NewConfig(nil), defaults, true)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		v.Refresh()
	}
}
