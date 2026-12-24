// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package model

import (
	"testing"

	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/model1"
	"github.com/stretchr/testify/assert"
)

// numbered listeners are told apart: pointers to empty structs may not be.
type numberedListener struct{ n int }

func (*numberedListener) TableNoData(*model1.TableData)      {}
func (*numberedListener) TableDataChanged(*model1.TableData) {}
func (*numberedListener) TableLoadFailed(error)              {}

// The updater goes through the listeners without the lock, while a view that
// is started or stopped changes them.
func TestTableRemoveListenerLeavesWhatWasHandedOut(t *testing.T) {
	a, b, c := &numberedListener{1}, &numberedListener{2}, &numberedListener{3}
	ta := NewTable(client.PodGVR)
	ta.AddListener(a)
	ta.AddListener(b)

	handed := ta.getListeners()
	ta.RemoveListener(a)
	ta.AddListener(c)
	ta.RemoveListener(a)

	assert.Equal(t, []TableListener{a, b}, handed)
	assert.Equal(t, []TableListener{b, c}, ta.getListeners())
}
