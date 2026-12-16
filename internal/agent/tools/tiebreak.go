// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"slices"

	"github.com/fraser-isbester/bosun/internal/dao"
	"k8s.io/apimachinery/pkg/version"
)

// versionRanker tells where discovery placed a group version: the lower, the
// more the API server prefers it.
type versionRanker interface {
	VersionRank(gv string) (int, bool)
	// CRDsKnown is false when the CRDs could not be listed: a CRD then
	// cannot be told from a built-in resource.
	CRDsKnown() bool
}

// preferred picks among resources that match a name equally well, the way
// kubectl does: the core group wins; one group served at several versions
// gives its preferred version; otherwise the group the API server ranks first.
// It is false when nothing tells them apart.
func preferred(cands []kubeResource, rank versionRanker) (kubeResource, bool) {
	if core := slices.DeleteFunc(slices.Clone(cands), func(k kubeResource) bool { return k.gvr.G() != "" }); len(core) > 0 {
		cands = core
	}
	groups := make(map[string][]kubeResource)
	var order []string
	for _, k := range cands {
		g := k.gvr.G()
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], k)
	}
	if len(order) == 1 {
		return preferredVersion(groups[order[0]], rank)
	}
	if !rank.CRDsKnown() {
		return kubeResource{}, false
	}

	type ranked struct {
		k    kubeResource
		rank int
	}
	best := make([]ranked, 0, len(order))
	for _, g := range order {
		k, ok := preferredVersion(groups[g], rank)
		if !ok {
			return kubeResource{}, false
		}
		r, ok := rank.VersionRank(k.gvr.GV().String())
		if !ok {
			return kubeResource{}, false
		}
		best = append(best, ranked{k: k, rank: r})
	}
	slices.SortFunc(best, func(a, b ranked) int { return a.rank - b.rank })
	// Every CRD group has the same priority, so the order discovery lists them
	// in is only alphabetical: it says nothing about which was meant.
	if dao.IsCRD(best[0].k.meta) && slices.ContainsFunc(best[1:], func(r ranked) bool { return dao.IsCRD(r.k.meta) }) {
		return kubeResource{}, false
	}

	return best[0].k, true
}

// preferredVersion picks among versions of one group: the one discovery ranks
// first, as a version it did not list was left over from before; or, if it
// ranked none, the highest by Kubernetes version order (v1 above v1beta1
// above v1alpha1).
func preferredVersion(cands []kubeResource, rank versionRanker) (kubeResource, bool) {
	if len(cands) == 1 {
		return cands[0], true
	}
	best, low, ties := -1, 0, 0
	for i, k := range cands {
		r, ok := rank.VersionRank(k.gvr.GV().String())
		switch {
		case !ok:
		case best < 0 || r < low:
			best, low, ties = i, r, 0
		case r == low:
			ties++
		}
	}
	if best >= 0 {
		if ties > 0 {
			return kubeResource{}, false
		}

		return cands[best], true
	}
	cands = slices.Clone(cands)
	slices.SortFunc(cands, func(a, b kubeResource) int {
		return version.CompareKubeAwareVersionStrings(b.gvr.V(), a.gvr.V())
	})
	if cands[0].gvr.V() == cands[1].gvr.V() {
		return kubeResource{}, false
	}

	return cands[0], true
}
