// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ranks is discovery's order of group versions, as a test states it.
type ranks map[string]int

func (r ranks) VersionRank(gv string) (int, bool) {
	n, ok := r[gv]

	return n, ok
}

func (ranks) CRDsKnown() bool { return true }

// unlistedCRDs is discovery's order on a cluster whose CRDs could not be listed.
type unlistedCRDs struct{ ranks }

func (unlistedCRDs) CRDsKnown() bool { return false }

// res is a served resource. CRDs carry the category discovery gives them.
func res(gvr, kind string, crd bool, short ...string) kubeResource {
	g := client.NewGVR(gvr)
	m := &metav1.APIResource{
		Name: g.R(), Kind: kind, Group: g.G(), Version: g.V(), Namespaced: true,
		ShortNames: short, Verbs: metav1.Verbs{"get", "list", "delete"},
	}
	if crd {
		m.Categories = []string{"crd"}
	}

	return kubeResource{gvr: g, meta: m}
}

func TestMatchResourceTieBreak(t *testing.T) {
	var (
		pods        = res("v1/pods", "Pod", false, "po")
		podMetrics  = res("metrics.k8s.io/v1beta1/pods", "PodMetrics", false)
		hpaV2       = res("autoscaling/v2/horizontalpodautoscalers", "HorizontalPodAutoscaler", false, "hpa")
		hpaV1       = res("autoscaling/v1/horizontalpodautoscalers", "HorizontalPodAutoscaler", false, "hpa")
		netpol      = res("networking.k8s.io/v1/networkpolicies", "NetworkPolicy", false, "netpol")
		calicoPol   = res("crd.projectcalico.org/v1/networkpolicies", "NetworkPolicy", true)
		certA       = res("cert-manager.io/v1/certificates", "Certificate", true, "cert")
		certB       = res("certs.example.com/v1/certificates", "Certificate", true, "cert")
		aggWidgets  = res("widgets.example.com/v1/widgets", "Widget", false)
		crdWidgets  = res("acme.io/v1/widgets", "Widget", true)
		svc         = res("v1/services", "Service", false, "svc")
		crdServices = res("mesh.example.com/v1/services", "Service", true)
		widgetsBeta = res("acme.io/v1beta1/widgets", "Widget", true)
	)
	all := ranks{
		"v1": 0, "autoscaling/v2": 1, "autoscaling/v1": 2, "networking.k8s.io/v1": 3, "metrics.k8s.io/v1beta1": 4,
		"acme.io/v1": 5, "cert-manager.io/v1": 6, "certs.example.com/v1": 7, "crd.projectcalico.org/v1": 8,
		"mesh.example.com/v1": 9, "widgets.example.com/v1": 10,
	}

	uu := map[string]struct {
		rr      []kubeResource
		rank    versionRanker
		input   string
		verbs   []string
		want    string
		note    string
		wantErr string
	}{
		"core pods over metrics pods": {
			rr: []kubeResource{podMetrics, pods}, rank: all, input: "pods",
			want: "v1/pods", note: `resource "pods" is v1/pods (also served: metrics.k8s.io/v1beta1/pods)`,
		},
		"core wins with no ranks at all": {
			rr: []kubeResource{podMetrics, pods}, rank: ranks{}, input: "Pods", verbs: []string{"delete"},
			want: "v1/pods",
		},
		"one candidate needs no note": {
			rr: []kubeResource{pods, netpol}, rank: all, input: "po", want: "v1/pods",
		},
		"one group at several versions takes the preferred": {
			rr: []kubeResource{hpaV1, hpaV2}, rank: ranks{"autoscaling/v1": 0, "autoscaling/v2": 1}, input: "hpa",
			want: "autoscaling/v1/horizontalpodautoscalers",
		},
		"unranked versions go by version order": {
			rr: []kubeResource{widgetsBeta, crdWidgets}, rank: ranks{}, input: "widgets", want: "acme.io/v1/widgets",
		},
		"a ranked version over one left from before": {
			rr: []kubeResource{widgetsBeta, crdWidgets}, rank: ranks{"acme.io/v1beta1": 3}, input: "widgets", want: "acme.io/v1beta1/widgets",
		},
		"a CRD ranked first does not win over another CRD ranked lower": {
			rr:   []kubeResource{crdWidgets, aggWidgets, res("zeta.io/v1/widgets", "Widget", true)},
			rank: ranks{"acme.io/v1": 0, "widgets.example.com/v1": 1, "zeta.io/v1": 2}, input: "widgets", wantErr: "is ambiguous",
		},
		"built-in group over a CRD by discovery order": {
			rr: []kubeResource{calicoPol, netpol}, rank: all, input: "NetworkPolicy", want: "networking.k8s.io/v1/networkpolicies",
		},
		"a CRD over an API the server ranks lower": {
			rr: []kubeResource{aggWidgets, crdWidgets}, rank: all, input: "widgets", want: "acme.io/v1/widgets",
		},
		"two CRD groups by plural stay ambiguous": {
			rr: []kubeResource{certA, certB}, rank: all, input: "certificates",
			wantErr: `resource "certificates" is ambiguous: pass one of cert-manager.io/v1/certificates, certs.example.com/v1/certificates`,
		},
		"two CRD groups by short name stay ambiguous": {
			rr: []kubeResource{certA, certB}, rank: all, input: "cert", wantErr: "is ambiguous",
		},
		"two CRD groups by kind stay ambiguous": {
			rr: []kubeResource{certA, certB}, rank: all, input: "Certificate", wantErr: "is ambiguous",
		},
		"groups discovery did not rank stay ambiguous": {
			rr: []kubeResource{calicoPol, netpol}, rank: ranks{"networking.k8s.io/v1": 0}, input: "networkpolicies", wantErr: "is ambiguous",
		},
		"a full name picks its group": {
			rr: []kubeResource{certA, certB}, rank: all, input: "certificates.certs.example.com", want: "certs.example.com/v1/certificates",
		},
		"an exact GVR beats a suffix": {
			rr: []kubeResource{crdServices, svc}, rank: ranks{}, input: "v1/services", want: "v1/services",
		},
		"a suffix shared by two CRD groups stays ambiguous": {
			rr: []kubeResource{certA, certB}, rank: all, input: "v1/certificates", wantErr: "is ambiguous",
		},
		"a closer tier wins before any tie-break": {
			rr: []kubeResource{podMetrics, res("example.com/v1/podmetrics", "Pods", true)}, rank: all, input: "pods",
			want: "metrics.k8s.io/v1beta1/pods",
		},
		"without the CRD list, a CRD named like a built-in group is not picked": {
			// Gateway API's gateways is a CRD in a *.k8s.io group, so it carries
			// no crd category until the CRDs are listed.
			rr: []kubeResource{
				res("networking.istio.io/v1/gateways", "Gateway", true, "gw"),
				res("gateway.networking.k8s.io/v1/gateways", "Gateway", false),
			},
			rank:  unlistedCRDs{ranks{"gateway.networking.k8s.io/v1": 0, "networking.istio.io/v1": 1}},
			input: "gateways", wantErr: "is ambiguous",
		},
		"without the CRD list, core still wins": {
			rr: []kubeResource{podMetrics, pods}, rank: unlistedCRDs{all}, input: "pods", want: "v1/pods",
		},
		"without the CRD list, versions of one group are still told apart": {
			rr: []kubeResource{hpaV1, hpaV2}, rank: unlistedCRDs{all}, input: "hpa", want: "autoscaling/v2/horizontalpodautoscalers",
		},
		"verbs leave out what cannot be done": {
			rr: []kubeResource{pods, podMetrics}, rank: all, input: "pods", verbs: []string{"patch"},
			wantErr: "not served",
		},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			got, note, err := matchResource(u.rr, u.rank, u.input, u.verbs...)
			if u.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), u.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, u.want, got.gvr.String())
			if u.note != "" {
				assert.Equal(t, u.note, note)
			}
		})
	}
}

func TestPreferredVersionRefusesEqualRanks(t *testing.T) {
	a := res("acme.io/v1/widgets", "Widget", true)
	b := res("acme.io/v1/gadgets", "Widget", true)
	_, ok := preferredVersion([]kubeResource{a, b}, ranks{"acme.io/v1": 0})
	assert.False(t, ok)
	_, ok = preferredVersion([]kubeResource{a, b}, ranks{})
	assert.False(t, ok)
}
