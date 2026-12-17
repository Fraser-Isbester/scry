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
			`[#7aa2cc::b]api[#717171::-]: [#e6e6e6::]fred
		   [#7aa2cc::b]version[#717171::-]: [#e6e6e6::]v1`,
		},
		{
			`api: <<<"search_0">>>fred<<<"">>>
		   version: v1`,
			`[#7aa2cc::b]api[#717171::-]: [#e6e6e6::]["search_0"]fred[""]
		   [#7aa2cc::b]version[#717171::-]: [#e6e6e6::]v1`,
		},
		{
			`api:
			version: v1`,
			`[#7aa2cc::b]api[#717171::-]:
			[#7aa2cc::b]version[#717171::-]: [#e6e6e6::]v1`,
		},
		{
			"      fred:blee",
			"[#e6e6e6::]      fred:blee",
		},
		{
			"fred blee: blee",
			"[#7aa2cc::b]fred blee[#717171::-]: [#e6e6e6::]blee",
		},
		{
			"Node-Selectors:  <none>",
			"[#7aa2cc::b]Node-Selectors[#717171::-]: [#e6e6e6::] <none>",
		},
		{
			"fred.blee:  <none>",
			"[#7aa2cc::b]fred.blee[#717171::-]: [#e6e6e6::] <none>",
		},
		{
			"certmanager.k8s.io/cluster-issuer: nameOfClusterIssuer",
			"[#7aa2cc::b]certmanager.k8s.io/cluster-issuer[#717171::-]: [#e6e6e6::]nameOfClusterIssuer",
		},
		{
			"Message: Pod The node was low on resource: [DiskPressure].",
			"[#7aa2cc::b]Message[#717171::-]: [#e6e6e6::]Pod The node was low on resource: [DiskPressure[].",
		},
		{
			`data: "<<<"`,
			`[#7aa2cc::b]data[#717171::-]: [#e6e6e6::]"<<<"`,
		},
	}

	s := config.NewStyles()
	for _, u := range uu {
		assert.Equal(t, u.e, colorizeYAML(s.Views().Yaml, u.s))
	}
}
