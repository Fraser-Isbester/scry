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

func TestPVCNew(t *testing.T) {
	v := view.NewPersistentVolumeClaim(client.PvcGVR)

	require.NoError(t, v.Init(makeCtx(t)))
	assert.Equal(t, "PersistentVolumeClaims", v.Name())
	assert.Len(t, v.Hints(), 9)
}
