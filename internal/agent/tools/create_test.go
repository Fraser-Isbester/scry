// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func manifest(data string) map[string]any {
	return map[string]any{"cluster": "east", "manifest": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: made\n  namespace: default\ndata:\n" + data}
}

func (e *env) made() map[string]string {
	o, ok := e.cl["east"].Get(cmGVR, "default", "made")
	require.True(e.t, ok)
	d, _, _ := unstructured.NestedStringMap(o.Object, "data")

	return d
}

func isWrite(r fakecluster.Request) bool {
	return r.Method != "GET" && strings.Contains(r.Path, "/configmaps") && !strings.Contains(r.RawQuery, "dryRun")
}

// What was shown as new is created, never merged into what somebody else made
// in the instant before.
func TestAnObjectMadeMeanwhileIsNotApplied(t *testing.T) {
	e := modeEnv(t, agent.ModeDanger, nil)
	theirs := fakecluster.NewObject("v1", "ConfigMap", "default", "made")
	require.NoError(t, unstructured.SetNestedField(theirs.Object, "theirs", "data", "k"))
	writes := 0
	e.cl["east"].OnRequest(func(r fakecluster.Request) {
		if isWrite(r) {
			writes++
			if writes == 1 {
				e.cl["east"].Add(theirs)
			}
		}
	})
	res := e.call("apply_manifest", manifest("  k: ours\n"))
	assert.True(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, changedSince)
	assert.Equal(t, map[string]string{"k": "theirs"}, e.made())
	assert.Equal(t, 1, writes, "not retried")
}

func TestWhatWasCreatedCanBeAppliedAgain(t *testing.T) {
	e := modeEnv(t, agent.ModeDanger, nil)
	require.False(t, e.call("apply_manifest", manifest("  k: one\n  gone: x\n")).IsError)
	res := e.call("apply_manifest", manifest("  k: two\n"))
	require.False(t, res.IsError, res.Text)
	assert.Equal(t, map[string]string{"k": "two"}, e.made(), "changed, and dropped with the manifest, without forceConflicts")

	o, _ := e.cl["east"].Get(cmGVR, "default", "made")
	require.Len(t, o.GetManagedFields(), 1)
	assert.Equal(t, "bosun-agent", o.GetManagedFields()[0].Manager)
	assert.Equal(t, metav1.ManagedFieldsOperationApply, o.GetManagedFields()[0].Operation)
}

// A controller may write the new object at once.
func TestOwnershipIsRecordedOnABusyObject(t *testing.T) {
	e := modeEnv(t, agent.ModeDanger, nil)
	busy := 0
	e.cl["east"].OnRequest(func(r fakecluster.Request) {
		if o, ok := e.cl["east"].Get(cmGVR, "default", "made"); ok && isWrite(r) && busy < 2 {
			busy++
			_ = unstructured.SetNestedField(o.Object, int64(busy), "status", "n")
			e.cl["east"].Update(o)
		}
	})
	res := e.call("apply_manifest", manifest("  k: one\n"))
	require.False(t, res.IsError, res.Text)
	e.cl["east"].OnRequest(nil)
	res = e.call("apply_manifest", manifest("  k: two\n"))
	require.False(t, res.IsError, res.Text)
	assert.Equal(t, map[string]string{"k": "two"}, e.made())
}
