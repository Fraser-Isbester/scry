// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/fleetgroup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubGroupModel struct {
	members map[string][]fleetgroup.Member
}

func (s stubGroupModel) GroupMembers(id string) ([]fleetgroup.Member, bool) {
	mm, ok := s.members[id]
	return mm, ok
}

func TestExpandGroupSelections(t *testing.T) {
	e := newRouteEnv(t)
	id := groupIDOf("default/api")
	tm := stubGroupModel{
		members: map[string][]fleetgroup.Member{
			id: {
				{Cluster: cA, ID: pathOf(cA, "default/api"), State: fleetgroup.Present},
				{Cluster: cB, ID: pathOf(cB, "default/api"), State: fleetgroup.Present},
			},
		},
	}

	expanded, clusters, ok := e.app.expandGroupSelections(tm, []string{id})
	require.True(t, ok)
	assert.Equal(t, []string{pathOf(cA, "default/api"), pathOf(cB, "default/api")}, expanded)
	assert.Equal(t, []string{cA, cB}, clusters)

	// Confirmation message names every affected cluster.
	msg := groupConfirmMsg("Delete", "deployment", []string{id}, expanded, clusters)
	assert.Equal(t, "Delete deployment default/api on 2 clusters ("+cA+", "+cB+")?", msg)
}

func TestExpandGroupSelectionsReadOnlyGatedPerCluster(t *testing.T) {
	e := newRouteEnv(t)
	e.app.Config.Bosun.ReadOnly = true

	id := groupIDOf("default/api")
	tm := stubGroupModel{
		members: map[string][]fleetgroup.Member{
			id: {
				{Cluster: cA, ID: pathOf(cA, "default/api"), State: fleetgroup.Present},
				{Cluster: cB, ID: pathOf(cB, "default/api"), State: fleetgroup.Present},
			},
		},
	}

	expanded, _, ok := e.app.expandGroupSelections(tm, []string{id})
	require.True(t, ok)
	assert.True(t, e.app.refuseReadOnly("delete", expanded...), "read-only context must be refused after expansion")
}

func TestExpandGroupSelectionsEmptyGroup(t *testing.T) {
	e := newRouteEnv(t)
	id := groupIDOf("default/gone")
	tm := stubGroupModel{
		members: map[string][]fleetgroup.Member{
			id: {
				{Cluster: cA, ID: pathOf(cA, "default/gone"), State: fleetgroup.Absent},
			},
		},
	}

	_, _, ok := e.app.expandGroupSelections(tm, []string{id})
	assert.False(t, ok)
}

func TestExpandGroupSelectionsRefusesUnresolvedMembers(t *testing.T) {
	e := newRouteEnv(t)
	id := groupIDOf("default/api")
	tm := stubGroupModel{
		members: map[string][]fleetgroup.Member{
			id: {
				{Cluster: cA, ID: pathOf(cA, "default/api"), State: fleetgroup.Present},
				{Cluster: cB, ID: pathOf(cB, "default/api"), State: fleetgroup.Unknown},
			},
		},
	}

	_, _, ok := e.app.expandGroupSelections(tm, []string{id})
	assert.False(t, ok, "unresolved member must refuse mutation")
}

func TestPickGroupCluster(t *testing.T) {
	e := newRouteEnv(t)
	id := groupIDOf("default/api")

	t.Run("single cluster invokes directly", func(t *testing.T) {
		tm := stubGroupModel{
			members: map[string][]fleetgroup.Member{
				id: {
					{Cluster: cA, ID: pathOf(cA, "default/api"), State: fleetgroup.Present},
					{Cluster: cB, ID: pathOf(cB, "default/api"), State: fleetgroup.Absent},
				},
			},
		}
		var picked string
		e.app.pickGroupCluster(tm, "port-forward", id, func(p string) { picked = p })
		assert.Equal(t, pathOf(cA, "default/api"), picked)
		assert.False(t, e.app.Content.HasPage(clusterPickerKey))
	})

	t.Run("multiple clusters opens picker modal", func(t *testing.T) {
		tm := stubGroupModel{
			members: map[string][]fleetgroup.Member{
				id: {
					{Cluster: cA, ID: pathOf(cA, "default/api"), State: fleetgroup.Present},
					{Cluster: cB, ID: pathOf(cB, "default/api"), State: fleetgroup.Present},
				},
			},
		}
		e.app.pickGroupCluster(tm, "port-forward", id, func(string) {})
		assert.True(t, e.app.Content.HasPage(clusterPickerKey))
		e.app.Content.RemovePage(clusterPickerKey)
	})

	t.Run("non-group helper", func(t *testing.T) {
		assert.False(t, hasGroupSelection([]string{"default/api"}))
		assert.True(t, hasGroupSelection([]string{client.GroupFQN("default/api")}))
	})
}
