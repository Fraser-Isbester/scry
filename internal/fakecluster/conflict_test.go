// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fakecluster_test

import (
	"context"
	"testing"

	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

func TestWritesHoldToTheVersionTheyName(t *testing.T) {
	c := fakecluster.New(t, fakecluster.Options{Name: "east"})
	c.Add(fakecluster.NewObject("v1", "ConfigMap", "default", "cm"))
	cfg, err := clientcmd.BuildConfigFromFlags("", fakecluster.Kubeconfig(t, c))
	require.NoError(t, err)
	dyn, err := dynamic.NewForConfig(cfg)
	require.NoError(t, err)
	cm := dyn.Resource(schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}).Namespace("default")
	ctx := context.Background()
	live, err := cm.Get(ctx, "cm", metav1.GetOptions{})
	require.NoError(t, err)
	merge := func(v string) error {
		_, perr := cm.Patch(ctx, "cm", types.MergePatchType, []byte(`{"metadata":{"resourceVersion":"`+v+`"},"data":{"k":"`+v+`"}}`), metav1.PatchOptions{})
		return perr
	}
	ops := func(v string) error {
		_, perr := cm.Patch(ctx, "cm", types.JSONPatchType,
			[]byte(`[{"op":"test","path":"/metadata/resourceVersion","value":"`+v+`"},{"op":"add","path":"/data/j","value":"v"}]`), metav1.PatchOptions{})
		return perr
	}
	require.NoError(t, merge(live.GetResourceVersion()))
	assert.True(t, apierrors.IsConflict(merge(live.GetResourceVersion())), "the first patch made a new version")
	assert.True(t, apierrors.IsInvalid(ops(live.GetResourceVersion())))
	live, err = cm.Get(ctx, "cm", metav1.GetOptions{})
	require.NoError(t, err)
	require.NoError(t, ops(live.GetResourceVersion()))

	other, uid := types.UID("other"), live.GetUID()
	assert.True(t, apierrors.IsConflict(cm.Delete(ctx, "cm", metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &other}})))
	require.NoError(t, cm.Delete(ctx, "cm", metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}))
}
