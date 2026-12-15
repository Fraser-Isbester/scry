// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
)

func TestYaml(t *testing.T) {
	uu := []struct {
		s, e string
	}{
		{
			`api: fred
		   version: v1`,
			`[#34c8da::b]api[#829ab1::-]: [#f0f4f8::]fred
		   [#34c8da::b]version[#829ab1::-]: [#f0f4f8::]v1`,
		},
		{
			`api: <<<"search_0">>>fred<<<"">>>
		   version: v1`,
			`[#34c8da::b]api[#829ab1::-]: [#f0f4f8::]["search_0"]fred[""]
		   [#34c8da::b]version[#829ab1::-]: [#f0f4f8::]v1`,
		},
		{
			`api:
			version: v1`,
			`[#34c8da::b]api[#829ab1::-]:
			[#34c8da::b]version[#829ab1::-]: [#f0f4f8::]v1`,
		},
		{
			"      fred:blee",
			"[#f0f4f8::]      fred:blee",
		},
		{
			"fred blee: blee",
			"[#34c8da::b]fred blee[#829ab1::-]: [#f0f4f8::]blee",
		},
		{
			"Node-Selectors:  <none>",
			"[#34c8da::b]Node-Selectors[#829ab1::-]: [#f0f4f8::] <none>",
		},
		{
			"fred.blee:  <none>",
			"[#34c8da::b]fred.blee[#829ab1::-]: [#f0f4f8::] <none>",
		},
		{
			"certmanager.k8s.io/cluster-issuer: nameOfClusterIssuer",
			"[#34c8da::b]certmanager.k8s.io/cluster-issuer[#829ab1::-]: [#f0f4f8::]nameOfClusterIssuer",
		},
		{
			"Message: Pod The node was low on resource: [DiskPressure].",
			"[#34c8da::b]Message[#829ab1::-]: [#f0f4f8::]Pod The node was low on resource: [DiskPressure[].",
		},
		{
			`data: "<<<"`,
			`[#34c8da::b]data[#829ab1::-]: [#f0f4f8::]"<<<"`,
		},
	}

	s := config.NewStyles()
	for _, u := range uu {
		assert.Equal(t, u.e, colorizeYAML(s.Views().Yaml, u.s))
	}
}
