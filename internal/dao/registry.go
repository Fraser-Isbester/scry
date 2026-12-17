// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package dao

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/slogs"
	apiext "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/sets"
)

const (
	crdCat   = "crd"
	bosunCat = "bosun"
	helmCat  = "helm"
	scaleCat = "scale"

	verbDelete = "delete"
)

var stdGroups = sets.New[string](
	"apps/v1",
	"autoscaling/v1",
	"autoscaling/v2",
	"autoscaling/v2beta1",
	"autoscaling/v2beta2",
	"batch/v1",
	"batch/v1beta1",
	"extensions/v1beta1",
	"policy/v1beta1",
	"policy/v1",
	"v1",
)

var scalableRes = sets.New(client.DpGVR, client.StsGVR, client.RsGVR)

// ResourceMetas represents a collection of resource metadata.
type ResourceMetas map[*client.GVR]*metav1.APIResource

var (
	metas   = make(map[Factory]*Meta)
	metasMx sync.Mutex
)

// MetaFor returns the resource metadata bound to f, creating it on first use.
// A nil factory yields a shared Meta holding only the static (non discovered)
// entries.
func MetaFor(f Factory) *Meta {
	metasMx.Lock()
	defer metasMx.Unlock()

	if m, ok := metas[f]; ok {
		return m
	}
	m := NewMeta()
	loadNonResource(m.resMetas)
	metas[f] = m

	return m
}

// ReleaseMeta drops the metadata bound to f.
func ReleaseMeta(f Factory) {
	metasMx.Lock()
	defer metasMx.Unlock()

	delete(metas, f)
}

// Meta represents available resource metas.
type Meta struct {
	resMetas ResourceMetas
	// gvRank is the place of each group version in discovery, which the API
	// server orders by group priority, then by version priority.
	gvRank map[string]int
	// crdsKnown is true once the cluster's CRDs were listed. Until then a
	// CRD in a group named like a built-in one carries no crd category.
	crdsKnown bool
	mx        sync.RWMutex
	loadMx    sync.Mutex // serializes loads, which are not safe on a shared discovery cache.
}

// NewMeta returns a resource meta.
func NewMeta() *Meta {
	return &Meta{resMetas: make(ResourceMetas)}
}

func (m *Meta) Lookup(cmd string) *client.GVR {
	m.mx.RLock()
	defer m.mx.RUnlock()
	for gvr, meta := range m.resMetas {
		if slices.Contains(meta.ShortNames, cmd) {
			return gvr
		}
		if meta.Name == cmd || meta.SingularName == cmd || meta.Kind == cmd {
			return gvr
		}
	}

	return client.NoGVR
}

// RegisterMeta registers a new resource meta object.
func (m *Meta) RegisterMeta(gvr string, res *metav1.APIResource) {
	m.mx.Lock()
	defer m.mx.Unlock()

	m.resMetas[client.NewGVR(gvr)] = res
}

// AllGVRs returns all sorted cluster resources.
func (m *Meta) AllGVRs() client.GVRs {
	m.mx.RLock()
	defer m.mx.RUnlock()
	kk := slices.Collect(maps.Keys(m.resMetas))

	return client.GVRs(kk)
}

// GVK2GVR convert gvk to gvr
func (m *Meta) GVK2GVR(gv schema.GroupVersion, kind string) (*client.GVR, bool, bool) {
	m.mx.RLock()
	defer m.mx.RUnlock()

	for gvr, meta := range m.resMetas {
		if gv.Group == meta.Group && gv.Version == meta.Version && kind == meta.Kind {
			return gvr, meta.Namespaced, true
		}
	}

	return client.NoGVR, false, false
}

// VersionRank tells where discovery placed a group version ("v1",
// "apps/v1"): the lower, the more the API server prefers it. It is false for
// a group version the last discovery did not list.
func (m *Meta) VersionRank(gv string) (int, bool) {
	m.mx.RLock()
	defer m.mx.RUnlock()
	r, ok := m.gvRank[gv]

	return r, ok
}

// CRDsKnown tells if the cluster's CRDs were ever listed, so that the crd
// category can be trusted.
func (m *Meta) CRDsKnown() bool {
	m.mx.RLock()
	defer m.mx.RUnlock()

	return m.crdsKnown
}

// IsNamespaced checks if a given resource is namespaced.
func (m *Meta) IsNamespaced(gvr *client.GVR) (bool, error) {
	res, err := m.MetaFor(gvr)
	if err != nil {
		return false, err
	}

	return res.Namespaced, nil
}

// MetaFor returns a resource metadata for a given gvr.
func (m *Meta) MetaFor(gvr *client.GVR) (*metav1.APIResource, error) {
	m.mx.RLock()
	defer m.mx.RUnlock()

	if meta, ok := m.resMetas[gvr]; ok {
		return meta, nil
	}

	return new(metav1.APIResource), fmt.Errorf("no resource meta defined for\n %q", gvr)
}

// IsCRD checks if resource represents a CRD
func IsCRD(r *metav1.APIResource) bool {
	return slices.Contains(r.Categories, crdCat)
}

// IsK8sMeta checks for non resource meta.
func IsK8sMeta(m *metav1.APIResource) bool {
	return !slices.ContainsFunc(m.Categories, func(category string) bool {
		return category == bosunCat || category == helmCat
	})
}

// fleetWide are the resources bosun makes up that a fleet lists from every
// cluster: what they show is held by the cluster's own session.
var fleetWide = []*client.GVR{client.PfGVR, client.HmGVR, client.HmhGVR}

// IsFleetWide checks if a resource bosun makes up is listed across the clusters of a fleet.
func IsFleetWide(gvr *client.GVR) bool {
	return slices.Contains(fleetWide, gvr)
}

// IsBosunMeta checks for non resource meta.
func IsBosunMeta(m *metav1.APIResource) bool {
	return slices.Contains(m.Categories, bosunCat)
}

// IsScalable check if the resource can be scaled
func IsScalable(m *metav1.APIResource) bool {
	return slices.Contains(m.Categories, scaleCat)
}

// LoadResources hydrates server preferred+CRDs resource metadata.
// Discovery happens outside of the lock so readers are not blocked on the
// network; the result is swapped in atomically.
func (m *Meta) LoadResources(f Factory) error {
	m.loadMx.Lock()
	defer m.loadMx.Unlock()

	m.mx.RLock()
	prev := m.resMetas
	m.mx.RUnlock()

	rm := make(ResourceMetas)
	rank := make(map[string]int)
	partial, err := loadPreferred(f, rm, rank)
	if err != nil {
		if slices.ContainsFunc(slices.Collect(maps.Values(prev)), IsK8sMeta) {
			// Keep what was last known rather than forget the cluster's resources.
			// Only discovered resources count: MetaFor seeds bosun's own.
			return err
		}
		if !errors.Is(err, errNoConnection) {
			return err
		}
	}
	if partial {
		// Some groups did not answer: what they served before still stands.
		for gvr, meta := range prev {
			if _, ok := rm[gvr]; !ok && IsK8sMeta(meta) {
				rm[gvr] = meta
			}
		}
	}
	loadNonResource(rm)

	// We've actually loaded all the CRDs in loadPreferred, and we're now adding
	// some additional CRD properties on top of that.
	known := loadCRDs(f, rm)
	if !known {
		keepCRDProperties(prev, rm)
		m.mx.RLock()
		known = m.crdsKnown
		m.mx.RUnlock()
	}

	m.mx.Lock()
	m.resMetas, m.gvRank, m.crdsKnown = rm, rank, known
	m.mx.Unlock()

	return nil
}

// BOZO!! Need countermeasures for direct commands!
func loadNonResource(m ResourceMetas) {
	loadBosun(m)
	loadRBAC(m)
	loadHelm(m)
}

func loadBosun(m ResourceMetas) {
	m[client.WkGVR] = &metav1.APIResource{
		Name:         "workloads",
		Kind:         "Workload",
		SingularName: "workload",
		Namespaced:   true,
		ShortNames:   []string{"wk"},
		Categories:   []string{bosunCat},
	}
	m[client.AliGVR] = &metav1.APIResource{
		Name:         "aliases",
		Kind:         "Aliases",
		SingularName: "alias",
		Verbs:        []string{},
		Categories:   []string{bosunCat},
	}
	m[client.CtGVR] = &metav1.APIResource{
		Name:         client.CtGVR.String(),
		Kind:         "Contexts",
		SingularName: "context",
		ShortNames:   []string{"ctx"},
		Verbs:        []string{},
		Categories:   []string{bosunCat},
	}
	m[client.FlGVR] = &metav1.APIResource{
		Name:         client.FlGVR.String(),
		Kind:         "Fleets",
		SingularName: "fleet",
		ShortNames:   []string{"fleet"},
		Verbs:        []string{},
		Categories:   []string{bosunCat},
	}
	m[client.MeshGVR] = &metav1.APIResource{
		Name:         "mesh",
		Kind:         "Mesh",
		SingularName: "mesh",
		ShortNames:   []string{"istio"},
		Verbs:        []string{},
		Categories:   []string{bosunCat},
	}
	m[client.DriftGVR] = &metav1.APIResource{
		Name:         "drift",
		Kind:         "Drift",
		SingularName: "drift",
		Namespaced:   true,
		Verbs:        []string{},
		Categories:   []string{bosunCat},
	}
	m[client.TrafficGVR] = &metav1.APIResource{
		Name:         "traffic",
		Kind:         "Traffic",
		SingularName: "traffic",
		ShortNames:   []string{"tf"},
		Namespaced:   true,
		Verbs:        []string{},
		Categories:   []string{bosunCat},
	}
	m[client.FlowGVR] = &metav1.APIResource{
		Name:         "flow",
		Kind:         "Flow",
		SingularName: "flow",
		ShortNames:   []string{"inbound"},
		Namespaced:   true,
		Verbs:        []string{},
		Categories:   []string{bosunCat},
	}
	m[client.GpuGVR] = &metav1.APIResource{
		Name:         "gpu",
		Kind:         "GPU",
		SingularName: "gpu",
		ShortNames:   []string{"gpus"},
		Verbs:        []string{},
		Categories:   []string{bosunCat},
	}
	m[client.WatchGVR] = &metav1.APIResource{
		Name:         "watches",
		Kind:         "Watches",
		SingularName: "watch",
		ShortNames:   []string{"watch"},
		Verbs:        []string{verbDelete},
		Categories:   []string{bosunCat},
	}
	m[client.PermGVR] = &metav1.APIResource{
		Name:         "perms",
		Kind:         "Permissions",
		SingularName: "perm",
		ShortNames:   []string{"perm", "permissions"},
		Verbs:        []string{},
		Categories:   []string{bosunCat},
	}
	m[client.AgentGVR] = &metav1.APIResource{
		Name:         "agents",
		Kind:         "Agents",
		SingularName: "agent",
		ShortNames:   []string{"agent-sessions"},
		Verbs:        []string{verbDelete},
		Categories:   []string{bosunCat},
	}
	m[client.PfGVR] = &metav1.APIResource{
		Name:         "portforwards",
		Namespaced:   true,
		Kind:         "PortForwards",
		SingularName: "portforward",
		ShortNames:   []string{"pf"},
		Verbs:        []string{verbDelete},
		Categories:   []string{bosunCat},
	}
	m[client.CoGVR] = &metav1.APIResource{
		Name:         "containers",
		Kind:         "Containers",
		SingularName: "container",
		Verbs:        []string{},
		Categories:   []string{bosunCat},
	}
}

func loadHelm(m ResourceMetas) {
	m[client.HmGVR] = &metav1.APIResource{
		Name:       "helm",
		Kind:       "Helm",
		Namespaced: true,
		Verbs:      []string{verbDelete},
		Categories: []string{helmCat},
	}
	m[client.HmhGVR] = &metav1.APIResource{
		Name:       "history",
		Kind:       "History",
		Namespaced: true,
		Verbs:      []string{verbDelete},
		Categories: []string{helmCat},
	}
}

func loadRBAC(m ResourceMetas) {
	m[client.RbacGVR] = &metav1.APIResource{
		Name:       "rbacs",
		Kind:       "Rules",
		Categories: []string{bosunCat},
	}
	m[client.PolGVR] = &metav1.APIResource{
		Name:       "policies",
		Kind:       "Rules",
		Namespaced: true,
		Categories: []string{bosunCat},
	}
	m[client.UsrGVR] = &metav1.APIResource{
		Name:       "users",
		Kind:       "User",
		Categories: []string{bosunCat},
	}
	m[client.GrpGVR] = &metav1.APIResource{
		Name:       "groups",
		Kind:       "Group",
		Categories: []string{bosunCat},
	}
}

// errNoConnection indicates discovery was not attempted.
var errNoConnection = errors.New("no API server connection")

// keepCRDProperties carries the CRD and scale categories over from the
// previous metadata when the CRDs could not be listed again.
func keepCRDProperties(prev, m ResourceMetas) {
	for gvr, meta := range m {
		old, ok := prev[gvr]
		if !ok {
			continue
		}
		for _, c := range []string{crdCat, scaleCat} {
			if slices.Contains(old.Categories, c) && !slices.Contains(meta.Categories, c) {
				meta.Categories = append(meta.Categories, c)
			}
		}
	}
}

// loadPreferred loads what the API server serves, and ranks its group versions
// in the order discovery lists them. It tells if only part of it could be
// discovered.
func loadPreferred(f Factory, m ResourceMetas, rank map[string]int) (partial bool, err error) {
	if f == nil || f.Client() == nil || !f.Client().ConnectionOK() {
		// Only log as error if we have a context configured
		if f != nil && f.Client() != nil && f.Client().ActiveContext() != "" {
			slog.Error("Load cluster resources - No API server connection")
		}
		return false, errNoConnection
	}

	dial, err := f.Client().CachedDiscovery()
	if err != nil {
		return false, err
	}
	rr, err := dial.ServerPreferredResources()
	if err != nil {
		slog.Debug("Failed to load preferred resources", slogs.Error, err)
		if len(rr) == 0 {
			return false, err
		}
		partial = true
	}
	for _, r := range rr {
		if _, ok := rank[r.GroupVersion]; !ok {
			rank[r.GroupVersion] = len(rank)
		}
		for i := range r.APIResources {
			res := r.APIResources[i]
			gvr := client.FromGVAndR(r.GroupVersion, res.Name)
			if isDeprecated(gvr) {
				continue
			}
			res.Group, res.Version = gvr.G(), gvr.V()
			if res.SingularName == "" {
				res.SingularName = strings.ToLower(res.Kind)
			}
			if !isStandardGroup(r.GroupVersion) {
				res.Categories = append(res.Categories, crdCat)
			}
			if isScalable(gvr) {
				res.Categories = append(res.Categories, scaleCat)
			}
			m[gvr] = &res
		}
	}

	return partial, nil
}

func isStandardGroup(gv string) bool {
	return stdGroups.Has(gv) || strings.Contains(gv, ".k8s.io")
}

func isScalable(gvr *client.GVR) bool {
	return scalableRes.Has(gvr)
}

var deprecatedGVRs = sets.New(
	client.NewGVR("v1/events"),
	client.NewGVR("extensions/v1beta1/ingresses"),
)

func isDeprecated(gvr *client.GVR) bool {
	return deprecatedGVRs.Has(gvr) || gvr.V() == ""
}

// loadCRDs Wait for the cache to synced and then add some additional properties to CRD.
// loadCRDs tells if the CRDs could be read.
func loadCRDs(f Factory, m ResourceMetas) bool {
	if f == nil || f.Client() == nil || !f.Client().ConnectionOK() {
		return false
	}

	oo, err := f.List(client.CrdGVR, client.ClusterScope, true, labels.Everything())
	if err != nil {
		slog.Warn("CRDs load Fail", slogs.Error, err)
		return false
	}

	for _, o := range oo {
		var crd apiext.CustomResourceDefinition
		err = runtime.DefaultUnstructuredConverter.FromUnstructured(o.(*unstructured.Unstructured).Object, &crd)
		if err != nil {
			slog.Error("CRD conversion failed", slogs.Error, err)
			continue
		}
		addCRDProperties(m, &crd)
	}

	return true
}

func addCRDProperties(m ResourceMetas, crd *apiext.CustomResourceDefinition) {
	for gvr, version := range client.NewGVRFromCRD(crd) {
		meta, ok := m[gvr]
		if !ok {
			continue
		}
		if !slices.Contains(meta.Categories, crdCat) {
			meta.Categories = append(meta.Categories, crdCat)
		}
		if version.Subresources != nil && version.Subresources.Scale != nil && !slices.Contains(meta.Categories, scaleCat) {
			meta.Categories = append(meta.Categories, scaleCat)
		}
		m[gvr] = meta
	}
}
