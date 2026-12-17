// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeNavigator struct {
	got []agent.NavTarget
	err error
}

func (f *fakeNavigator) Navigate(_ context.Context, target *agent.NavTarget) error {
	f.got = append(f.got, *target)
	return f.err
}

func TestNavigateToolsNil(t *testing.T) {
	assert.Nil(t, tools.NewNavigateTools(nil))
}

func TestNavigateToolsSpecsAndDescribe(t *testing.T) {
	nav := &fakeNavigator{}
	nt := tools.NewNavigateTools(nav)
	require.NotNil(t, nt)

	specs := nt.Specs()
	require.Len(t, specs, 1)
	assert.Equal(t, "navigate_view", specs[0].Name)
	assert.False(t, specs[0].Mutating)
	assert.True(t, json.Valid(specs[0].InputSchema))

	act := nt.Describe(agent.ToolCall{
		Name: "navigate_view",
		Args: json.RawMessage(`{"view":"logs","cluster":"east","namespace":"prod","resource":"api-0","filter":"error"}`),
	})
	assert.Equal(t, "navigate", act.Verb)
	assert.Equal(t, "east", act.Cluster)
	assert.Equal(t, "logs prod/api-0 /error", act.Object)
}

func TestNavigateToolsCall(t *testing.T) {
	nav := &fakeNavigator{}
	nt := tools.NewNavigateTools(nav)

	res := nt.Call(context.Background(), agent.ToolCall{
		ID:   "c1",
		Name: "navigate_view",
		Args: json.RawMessage(`{"view":"pods","cluster":"east","namespace":"default","filter":"web"}`),
	})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "view=pods")
	assert.Contains(t, res.Text, "cluster=east")
	assert.Contains(t, res.Text, "namespace=default")
	assert.Contains(t, res.Text, "filter=web")
	require.Len(t, nav.got, 1)
	assert.Equal(t, agent.NavTarget{
		View:      "pods",
		Cluster:   "east",
		Namespace: "default",
		Filter:    "web",
	}, nav.got[0])

	// Empty arguments are an error.
	res = nt.Call(context.Background(), agent.ToolCall{
		ID:   "c2",
		Name: "navigate_view",
		Args: json.RawMessage(`{}`),
	})
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "at least one navigation action is required")

	// Standalone fleet/cluster adjustment, filter clear, sort, wide, grouped, and back are valid.
	res = nt.Call(context.Background(), agent.ToolCall{
		ID:   "c3",
		Name: "navigate_view",
		Args: json.RawMessage(`{"cluster":"+dev","clear_filter":true,"sort_column":"AGE","sort_asc":false,"wide":true,"grouped":false,"back":true}`),
	})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "back")
	assert.Contains(t, res.Text, "cluster=+dev")
	assert.Contains(t, res.Text, "clear_filter=true")
	assert.Contains(t, res.Text, "sort=AGE:desc")
	assert.Contains(t, res.Text, "wide=true")
	assert.Contains(t, res.Text, "grouped=false")
	require.Len(t, nav.got, 2)
	assert.True(t, nav.got[1].Back)
	assert.True(t, nav.got[1].ClearFilter)
	assert.Equal(t, "+dev", nav.got[1].Cluster)
	assert.Equal(t, "AGE", nav.got[1].SortColumn)
	require.NotNil(t, nav.got[1].SortAsc)
	assert.False(t, *nav.got[1].SortAsc)
	require.NotNil(t, nav.got[1].Wide)
	assert.True(t, *nav.got[1].Wide)
	require.NotNil(t, nav.got[1].Grouped)
	assert.False(t, *nav.got[1].Grouped)

	act := nt.Describe(agent.ToolCall{
		Name: "navigate_view",
		Args: json.RawMessage(`{"cluster":"@a,b","clear_filter":true,"sort_column":"CPU","sort_asc":false,"wide":true,"grouped":true,"back":true}`),
	})
	assert.Equal(t, "navigate", act.Verb)
	assert.Equal(t, "@a,b", act.Cluster)
	assert.Equal(t, "back clear-filter sort=CPU:desc wide=true grouped=true", act.Object)

	// Navigator error is surfaced.
	nav.err = errors.New("unknown view")
	res = nt.Call(context.Background(), agent.ToolCall{
		ID:   "c4",
		Name: "navigate_view",
		Args: json.RawMessage(`{"view":"bogus"}`),
	})
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "unknown view")
}

func TestNavigateToolsNamespaceAllNormalization(t *testing.T) {
	for _, raw := range []string{"all", "ALL", "-", "*", "all-namespaces"} {
		t.Run(raw, func(t *testing.T) {
			nav := &fakeNavigator{}
			nt := tools.NewNavigateTools(nav)

			args, err := json.Marshal(map[string]string{"view": "pods", "namespace": raw})
			require.NoError(t, err)

			res := nt.Call(context.Background(), agent.ToolCall{
				ID:   "ns-" + raw,
				Name: "navigate_view",
				Args: args,
			})
			require.False(t, res.IsError, res.Text)
			assert.Contains(t, res.Text, "view=pods")
			assert.Contains(t, res.Text, "namespace=all")
			require.Len(t, nav.got, 1)
			assert.Equal(t, "pods", nav.got[0].View)
			assert.Equal(t, "all", nav.got[0].Namespace)

			act := nt.Describe(agent.ToolCall{Name: "navigate_view", Args: args})
			assert.Equal(t, "pods all", act.Object)
		})
	}
}

func TestNavigateToolsFaultsOnlyAndSchema(t *testing.T) {
	nav := &fakeNavigator{}
	nt := tools.NewNavigateTools(nav)

	specs := nt.Specs()
	require.Len(t, specs, 1)
	schema := string(specs[0].InputSchema)
	assert.Contains(t, schema, "faults_only")
	assert.Contains(t, schema, "Ctrl-Z")
	assert.Contains(t, schema, "status!=Running")
	assert.Contains(t, schema, "deployment/account-linking")

	// Standalone faults_only: true is a valid action.
	res := nt.Call(context.Background(), agent.ToolCall{
		ID:   "f1",
		Name: "navigate_view",
		Args: json.RawMessage(`{"faults_only":true}`),
	})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "faults_only=true")
	require.Len(t, nav.got, 1)
	require.NotNil(t, nav.got[0].FaultsOnly)
	assert.True(t, *nav.got[0].FaultsOnly)

	act := nt.Describe(agent.ToolCall{
		Name: "navigate_view",
		Args: json.RawMessage(`{"view":"pods","faults_only":true}`),
	})
	assert.Equal(t, "pods faults_only=true", act.Object)
}
