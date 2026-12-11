// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view_test

import (
	"testing"

	"github.com/fraser-isbester/k9r/internal/client"
	"github.com/fraser-isbester/k9r/internal/view"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeploy(t *testing.T) {
	v := view.NewDeploy(client.DpGVR)

	require.NoError(t, v.Init(makeCtx(t)))
	assert.Equal(t, "Deployments", v.Name())
	assert.Len(t, v.Hints(), 15)
}
