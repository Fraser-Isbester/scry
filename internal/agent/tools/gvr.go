// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"fmt"
	"slices"
	"strings"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/dao"
	"github.com/fraser-isbester/bosun/internal/fleet"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// kubeResource is a resource a cluster serves.
type kubeResource struct {
	gvr  *client.GVR
	meta *metav1.APIResource
}

// alwaysAsks tells whether a change to objects of this kind must be approved
// every time, whatever was trusted: access control, credentials, and objects
// that are not in a namespace.
func (k kubeResource) alwaysAsks() bool {
	if !k.meta.Namespaced {
		return true
	}
	if k.gvr != nil && k.gvr.G() == "rbac.authorization.k8s.io" {
		return true
	}
	switch k.meta.Kind {
	case "Secret", "ServiceAccount", "Role", "RoleBinding":
		return true
	}

	return false
}

// key names an object of this kind, whichever version it is asked for in.
func (k kubeResource) key(ns, name string) string {
	return strings.Join([]string{k.gvr.G(), k.meta.Kind, ns, name}, "/")
}

func (k kubeResource) can(verb string) bool {
	return slices.Contains(k.meta.Verbs, verb)
}

// resources lists what a cluster serves, discovering it first if needed.
// Resources bosun makes up (pulses, helm, rbac views) are left out.
func resources(sess *fleet.Session) ([]kubeResource, error) {
	list := func() []kubeResource {
		meta := sess.Meta()
		var out []kubeResource
		for _, gvr := range meta.AllGVRs() {
			m, err := meta.MetaFor(gvr)
			if err != nil || !dao.IsK8sMeta(m) || strings.Contains(m.Name, "/") || gvr.V() == "" {
				continue
			}
			out = append(out, kubeResource{gvr: gvr, meta: m})
		}
		slices.SortFunc(out, func(a, b kubeResource) int { return strings.Compare(a.gvr.String(), b.gvr.String()) })

		return out
	}
	if rr := list(); len(rr) > 0 {
		return rr, nil
	}
	if err := sess.Meta().LoadResources(sess.Factory()); err != nil {
		return nil, fmt.Errorf("discovering the resources of the cluster: %w", err)
	}

	return list(), nil
}

// findResource resolves what the model calls a resource: a plural, a
// singular, a short name, a kind or a full group/version/resource, in any case.
// The closest kind of match wins. Equally close ones are told apart as kubectl
// does (see preferred); if they cannot be, it says which there are.
func findResource(sess *fleet.Session, input string, verbs ...string) (kubeResource, error) {
	k, _, err := resolveResource(sess, input, verbs...)

	return k, err
}

// resolveResource is findResource that also returns, when one of several
// resources was picked, a note naming it and the others.
func resolveResource(sess *fleet.Session, input string, verbs ...string) (kubeResource, string, error) {
	rr, err := resources(sess)
	if err != nil {
		return kubeResource{}, "", err
	}

	return matchResource(rr, sess.Meta(), input, verbs...)
}

// resource resolves the resource the call names. Which one was picked from
// several goes into the notes of the result.
func (cc *callCtx) resource(verbs ...string) (kubeResource, error) {
	k, note, err := resolveResource(cc.sess, cc.a.Resource, verbs...)
	if note != "" {
		cc.notes = append(cc.notes, note)
	}

	return k, err
}

func matchResource(rr []kubeResource, rank versionRanker, input string, verbs ...string) (kubeResource, string, error) {
	in := strings.ToLower(strings.TrimSpace(input))
	if in == "" {
		return kubeResource{}, "", fmt.Errorf("resource is required")
	}

	tiers := make([][]kubeResource, 5)
	for _, k := range rr {
		if !allows(k, verbs) {
			continue
		}
		gvr := strings.ToLower(k.gvr.String())
		switch {
		case gvr == in:
			tiers[0] = append(tiers[0], k)
		case strings.Contains(in, "/") && strings.HasSuffix(gvr, "/"+in):
			tiers[1] = append(tiers[1], k)
		case strings.EqualFold(k.meta.Name, in):
			tiers[2] = append(tiers[2], k)
		case strings.EqualFold(k.meta.SingularName, in) || slices.Contains(lowered(k.meta.ShortNames), in):
			tiers[3] = append(tiers[3], k)
		case strings.EqualFold(k.meta.Kind, in) || strings.EqualFold(k.meta.Name+"."+k.meta.Group, in):
			tiers[4] = append(tiers[4], k)
		}
	}
	for _, tier := range tiers {
		switch len(tier) {
		case 0:
		case 1:
			return tier[0], "", nil
		default:
			names := make([]string, 0, len(tier))
			for _, k := range tier {
				names = append(names, k.gvr.String())
			}
			k, ok := preferred(tier, rank)
			if !ok {
				return kubeResource{}, "", fmt.Errorf("resource %q is ambiguous: pass one of %s", input, strings.Join(names, ", "))
			}
			others := slices.DeleteFunc(names, func(n string) bool { return n == k.gvr.String() })

			return k, fmt.Sprintf("resource %q is %s (also served: %s)", input, k.gvr, strings.Join(others, ", ")), nil
		}
	}

	return kubeResource{}, "", fmt.Errorf("resource %q is not served by the cluster (see list_api_resources)", input)
}

func allows(k kubeResource, verbs []string) bool {
	for _, v := range verbs {
		if !k.can(v) {
			return false
		}
	}

	return true
}

func lowered(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = strings.ToLower(s)
	}

	return out
}

// findKind resolves an apiVersion and kind, as found in a manifest.
func findKind(sess *fleet.Session, apiVersion, kind string) (kubeResource, error) {
	rr, err := resources(sess)
	if err != nil {
		return kubeResource{}, err
	}
	for _, k := range rr {
		if k.meta.Kind == kind && k.gvr.GV().String() == apiVersion {
			return k, nil
		}
	}

	return kubeResource{}, fmt.Errorf("the cluster serves no %s of version %s", kind, apiVersion)
}
