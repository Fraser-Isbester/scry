// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"context"
	"testing"

	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// serveAlso makes east serve one more resource, as metrics-server and CRDs
// do, and dials it again so that it is discovered after what it served before.
func (e *env) serveAlso(gv schema.GroupVersion, r *metav1.APIResource) {
	e.t.Helper()

	e.cl["east"].AddResource(*r, gv)
	require.NoError(e.t, e.fleet.Redial(context.Background(), "east"))
}

func TestPodsNextToMetricsPods(t *testing.T) {
	e := setup(t, writable, []string{"east"})
	e.serveAlso(schema.GroupVersion{Group: "metrics.k8s.io", Version: "v1beta1"},
		&metav1.APIResource{Name: "pods", Kind: "PodMetrics", Namespaced: true, Verbs: metav1.Verbs{"get", "list"}})
	note := `note: resource "pods" is v1/pods (also served: metrics.k8s.io/v1beta1/pods)`

	res := e.call("describe_resource", map[string]any{"cluster": "east", "resource": "pods", "name": "web-east", "namespace": "default"})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, note)

	res = e.call("get_resource", map[string]any{"cluster": "east", "resource": "pods", "name": "web-east", "namespace": "default"})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "kind: Pod")
	assert.Contains(t, res.Text, note)

	res = e.call("delete_resource", map[string]any{"cluster": "east", "resource": "pods", "name": "web-east", "namespace": "default"})
	require.False(t, res.IsError, res.Text)
	assert.NotContains(t, res.Text, "note:", "metrics pods cannot be deleted: there was nothing to choose from")
}

func TestBuiltInGroupOverACRD(t *testing.T) {
	e := setup(t, writable, []string{"east"})
	widget := metav1.APIResource{Name: "widgets", Kind: "Widget", Namespaced: true}
	// Discovery lists the built-in group first although it sorts after the CRD's.
	e.serveAlso(schema.GroupVersion{Group: "widgets.k8s.io", Version: "v1"}, &widget)
	e.serveAlso(schema.GroupVersion{Group: "acme.example.com", Version: "v1"}, &widget)
	e.cl["east"].Add(fakecluster.NewObject("widgets.k8s.io/v1", "Widget", "default", "w1"))

	res := e.call("delete_resource", map[string]any{"cluster": "east", "resource": "widgets", "name": "w1", "namespace": "default"})
	require.False(t, res.IsError, res.Text)
	picked := `resource "widgets" is widgets.k8s.io/v1/widgets (also served: acme.example.com/v1/widgets)`
	assert.Contains(t, res.Text, "note: "+picked)
	require.Len(t, e.asked, 1)
	assert.Contains(t, e.asked[0].Summary, picked, "the approval says which was picked")
}

func TestTwoCRDGroupsStayAmbiguous(t *testing.T) {
	e := setup(t, nil, []string{"east"})
	cert := metav1.APIResource{Name: "certificates", Kind: "Certificate", Namespaced: true}
	e.serveAlso(schema.GroupVersion{Group: "cert-manager.io", Version: "v1"}, &cert)
	e.serveAlso(schema.GroupVersion{Group: "certs.example.com", Version: "v1"}, &cert)

	res := e.call("list_resources", map[string]any{"cluster": "east", "resource": "certificates", "namespace": "default"})
	require.True(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, `resource "certificates" is ambiguous: pass one of cert-manager.io/v1/certificates, certs.example.com/v1/certificates`)
}
