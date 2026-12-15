// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/view"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPriorityClassNew(t *testing.T) {
	s := view.NewPriorityClass(client.PcGVR)

	require.NoError(t, s.Init(makeCtx(t)))
	assert.Equal(t, "PriorityClass", s.Name())
	assert.Len(t, s.Hints(), 7)
}
