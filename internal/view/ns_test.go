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

func TestNamespaceNew(t *testing.T) {
	ns := view.NewNamespace(client.NsGVR)

	require.NoError(t, ns.Init(makeCtx(t)))
	assert.Equal(t, "Namespaces", ns.Name())
	assert.Len(t, ns.Hints(), 8)
}
