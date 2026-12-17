// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package watch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/slogs"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	di "k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/tools/cache"
)

const (
	defaultResync         = 10 * time.Minute
	defaultWaitTime       = 500 * time.Millisecond
	defaultMaxNSFactories = 16
)

// gvrInformer tracks a single per-(ns, gvr) dynamic informer with its own stop
// channel so it can be stopped individually when no view needs it.
type gvrInformer struct {
	inf    informers.GenericInformer
	stopCh chan struct{}
	closed bool
}

func (g *gvrInformer) stop() {
	if !g.closed {
		g.closed = true
		close(g.stopCh)
	}
}

// Factory tracks various resource informers.
type Factory struct {
	factories    map[string]di.DynamicSharedInformerFactory
	gvrInformers map[readKey]*gvrInformer
	nsStops      map[string]chan struct{}
	nsLRU        []string
	maxNS        int
	rbac         *rbacCache
	client       client.Connection
	stopChan     chan struct{}
	forwarders   Forwarders
	mx           sync.RWMutex
	// metas are the watches of metadata, see SubscribeMeta.
	mmx   sync.Mutex
	metas map[string]*metaWatch
	// reads holds the informers List read from, by resource and namespace:
	// what was read of one that had not synced was not all of it.
	reads map[readKey]informers.GenericInformer
	// informers holds list-authorized informers by requested (gvr, ns),
	// under mx: CachedInformer reads from it without an access check.
	informers map[readKey]cachedInformer
	// stops counts terminations, under mx: a dial that one overtakes must not
	// leave informers behind it.
	stops uint64
	// gen counts terminations, subs the live subscriptions, see Subscribe.
	gen  atomic.Uint64
	subs atomic.Int64
	// meter counts the changes the informers see, see Changes. counted holds
	// the informers it was asked to count and their keys, under cmx, so that each is counted
	// once. now is the clock, nil for the time.
	meter   changeMeter
	cmx     sync.Mutex
	counted map[cache.SharedIndexInformer]string
	now     func() time.Time
}

// NewFactory returns a new informers factory.
func NewFactory(clt client.Connection) *Factory {
	return &Factory{
		client:       clt,
		factories:    make(map[string]di.DynamicSharedInformerFactory),
		gvrInformers: make(map[readKey]*gvrInformer),
		nsStops:      make(map[string]chan struct{}),
		maxNS:        defaultMaxNSFactories,
		rbac:         newRBACCache(defaultRBACTtl),
		forwarders:   NewForwarders(),
	}
}

// factoryEntry is a factory with the channel that stops its informers.
type factoryEntry struct {
	ns     string
	fac    di.DynamicSharedInformerFactory
	stopCh chan struct{}
}

// factoriesSnapshotLocked lists the factories so they can be started or waited
// on without holding f.mx. The caller holds f.mx for writing.
func (f *Factory) factoriesSnapshotLocked() []factoryEntry {
	entries := make([]factoryEntry, 0, len(f.factories))
	for ns, fac := range f.factories {
		entries = append(entries, factoryEntry{
			ns:     ns,
			fac:    fac,
			stopCh: f.stopChanForLocked(ns),
		})
	}

	return entries
}

// Start initializes the informers until caller terminates the factory.
func (f *Factory) Start(ns string) {
	f.mx.Lock()
	slog.Debug("Factory started", slogs.Namespace, ns)
	if f.stopChan == nil {
		f.stopChan = make(chan struct{})
	}
	entries := f.factoriesSnapshotLocked()
	f.mx.Unlock()

	for _, e := range entries {
		slog.Debug("Starting factory for ns", slogs.Namespace, e.ns)
		e.fac.Start(e.stopCh)
	}
}

// Terminate terminates all watchers and forwards.
func (f *Factory) Terminate() {
	f.mx.Lock()
	defer f.mx.Unlock()

	f.gen.Add(1)
	f.stops++
	f.stopMetas()
	f.rbac.clear()
	f.cmx.Lock()
	clear(f.counted)
	f.cmx.Unlock()
	if f.stopChan != nil {
		close(f.stopChan)
		f.stopChan = nil
	}
	for k, ch := range f.nsStops {
		close(ch)
		delete(f.nsStops, k)
	}
	for k, g := range f.gvrInformers {
		g.stop()
		delete(f.gvrInformers, k)
	}
	f.nsLRU = nil
	clear(f.reads)
	clear(f.informers)
	clear(f.factories)
	f.forwarders.DeleteAll()
}

func (f *Factory) canI(ns string, gvr *client.GVR, name string, verbs []string) (bool, error) {
	k := makeRBACKey(ns, gvr, name, verbs)
	if allowed, ok := f.rbac.get(k); ok {
		return allowed, nil
	}
	allowed, err := f.client.CanI(ns, gvr, name, verbs)
	if err != nil {
		return false, err
	}
	f.rbac.set(k, allowed)
	if !allowed && name == "" && slices.Contains(verbs, "list") {
		reqNS := ns
		if client.IsAllNamespace(reqNS) || client.IsClusterWide(reqNS) || gvr == client.NsGVR {
			reqNS = client.BlankNamespace
		}
		f.mx.Lock()
		delete(f.informers, readKey{gvr: gvr.String(), ns: reqNS})
		f.mx.Unlock()
	}
	return allowed, nil
}

// List returns a resource collection.
func (f *Factory) List(gvr *client.GVR, ns string, wait bool, lbls labels.Selector) ([]runtime.Object, error) {
	if client.IsAllNamespace(ns) {
		ns = client.BlankNamespace
	}
	var (
		inf informers.GenericInformer
		err error
	)
	if !wait {
		inf = f.cachedReadInformer(gvr, ns)
	}
	if inf == nil {
		inf, err = f.readInformer(gvr, ns)
		if err != nil {
			return nil, err
		}
	}

	// Sampled before reading: a cache that syncs meanwhile has not been read
	// whole, and its answer must not pass for the synced one.
	synced := inf.Informer().HasSynced()
	var oo []runtime.Object
	if client.IsClusterScoped(ns) {
		oo, err = inf.Lister().List(lbls)
	} else {
		oo, err = inf.Lister().ByNamespace(ns).List(lbls)
	}
	if !wait || synced {
		return oo, err
	}

	waitForInformer(inf)
	if client.IsClusterScoped(ns) {
		return inf.Lister().List(lbls)
	}
	return inf.Lister().ByNamespace(ns).List(lbls)
}

// readKey names what a List read.
type readKey struct{ gvr, ns string }

// readTries bounds how often a read is taken again after its informer was
// stopped under it.
const readTries = 3

// readInformer returns the informer a listing of ns reads, noted as read. An
// informer that a termination or an eviction stopped between its making and
// its noting is not noted: it would never sync, and hold every later listing
// back. The read is taken again, from an informer that lives.
func (f *Factory) readInformer(gvr *client.GVR, ns string) (informers.GenericInformer, error) {
	for range readTries {
		gen := f.gen.Load()
		inf, err := f.CanForResource(ns, gvr, client.ListAccess)
		if err != nil {
			return nil, err
		}
		if f.noteRead(gvr, ns, inf, gen) {
			return inf, nil
		}
	}

	return nil, errTerminated
}

// noteRead records the informer a listing read, unless informers were stopped
// since gen was taken. Both happen under mx, so the two cannot interleave.
func (f *Factory) noteRead(gvr *client.GVR, ns string, inf informers.GenericInformer, gen uint64) bool {
	f.mx.Lock()
	defer f.mx.Unlock()
	if f.gen.Load() != gen {
		return false
	}
	if f.reads == nil {
		f.reads = make(map[readKey]informers.GenericInformer)
	}
	f.reads[readKey{gvr: gvr.String(), ns: ns}] = inf

	return true
}

// ReadState names the cache the last List of the resource in ns read from,
// nil when there is none, and tells if it is synced now. The name is the same
// for as long as the cache is: one made anew has another. Other namespaces are
// not asked: one that cannot fill says nothing of this one. It creates no
// informer, unlike HasSynced, and so can be asked of a resource that has none.
func (f *Factory) ReadState(gvr *client.GVR, ns string) (read any, synced bool) {
	if client.IsAllNamespace(ns) {
		ns = client.BlankNamespace
	}
	f.mx.RLock()
	defer f.mx.RUnlock()
	inf, ok := f.reads[readKey{gvr: gvr.String(), ns: ns}]
	if !ok {
		return nil, false
	}

	return inf, inf.Informer().HasSynced()
}

type cachedInformer struct {
	inf     informers.GenericInformer
	scopeNS string
}

func (f *Factory) noteListInformer(gvr *client.GVR, reqNS string, inf informers.GenericInformer, fact di.DynamicSharedInformerFactory, scopeNS string) {
	f.mx.Lock()
	defer f.mx.Unlock()
	if f.factories[scopeNS] != fact {
		return
	}
	if f.informers == nil {
		f.informers = make(map[readKey]cachedInformer)
	}
	f.informers[readKey{gvr: gvr.String(), ns: reqNS}] = cachedInformer{
		inf:     inf,
		scopeNS: scopeNS,
	}
}

// CachedInformer returns the list-authorized informer already made for ns and
// gvr, without an access check or creating one. It reports false when none has
// been authorized for this scope yet.
func (f *Factory) CachedInformer(ns string, gvr *client.GVR) (informers.GenericInformer, bool) {
	if client.IsAllNamespace(ns) || client.IsClusterWide(ns) || gvr == client.NsGVR {
		ns = client.BlankNamespace
	}
	f.mx.RLock()
	defer f.mx.RUnlock()
	entry, ok := f.informers[readKey{gvr: gvr.String(), ns: ns}]
	if !ok {
		return nil, false
	}
	return entry.inf, true
}

// cachedReadInformer returns a list-authorized cached informer for (gvr, ns)
// and notes it as read, without an access check. Returns nil if none is cached.
func (f *Factory) cachedReadInformer(gvr *client.GVR, ns string) informers.GenericInformer {
	lookupNS := ns
	if client.IsAllNamespace(lookupNS) || client.IsClusterWide(lookupNS) || gvr == client.NsGVR {
		lookupNS = client.BlankNamespace
	}
	f.mx.Lock()
	defer f.mx.Unlock()
	entry, ok := f.informers[readKey{gvr: gvr.String(), ns: lookupNS}]
	if !ok {
		return nil
	}
	if entry.scopeNS != client.BlankNamespace {
		f.touchLRULocked(entry.scopeNS)
	}
	if f.reads == nil {
		f.reads = make(map[readKey]informers.GenericInformer)
	}
	f.reads[readKey{gvr: gvr.String(), ns: ns}] = entry.inf
	return entry.inf
}

// HasSynced checks if given informer is up to date.
func (f *Factory) HasSynced(gvr *client.GVR, ns string) (bool, error) {
	inf, err := f.CanForResource(ns, gvr, client.ListAccess)
	if err != nil {
		return false, err
	}

	return inf.Informer().HasSynced(), nil
}

// Get retrieves a given resource.
func (f *Factory) Get(gvr *client.GVR, fqn string, wait bool, _ labels.Selector) (runtime.Object, error) {
	fqn, err := client.LocalPath(f.client, fqn)
	if err != nil {
		return nil, err
	}
	ns, n := namespaced(fqn)
	if client.IsAllNamespace(ns) {
		ns = client.BlankNamespace
	}

	inf, err := f.CanForInstance(fqn, gvr, []string{client.GetVerb})
	if err != nil {
		return nil, err
	}
	fromCache := func() (runtime.Object, error) {
		if client.IsClusterScoped(ns) {
			return inf.Lister().Get(n)
		}

		return inf.Lister().ByNamespace(ns).Get(n)
	}
	synced := inf.Informer().HasSynced() // Sampled before reading, as in List.
	o, err := fromCache()
	if synced || (!wait && err == nil) {
		return o, err
	}
	if wait {
		waitForInformer(inf)
		if inf.Informer().HasSynced() {
			return fromCache()
		}
	}

	// A cache that is still filling can't tell an object is missing: ask the
	// api server.
	dial, err := f.client.DynDial()
	if err != nil {
		return nil, err
	}
	if client.IsClusterScoped(ns) {
		return dial.Resource(gvr.GVR()).Get(context.Background(), n, metav1.GetOptions{})
	}

	return dial.Resource(gvr.GVR()).Namespace(ns).Get(context.Background(), n, metav1.GetOptions{})
}

// WaitForCacheSyncContext waits for the informer cache for ns (or the
// cluster-wide cache backing it) to sync, returning early when ctx is
// canceled or the factory is terminated. It never holds f.mx while waiting.
func (f *Factory) WaitForCacheSyncContext(ctx context.Context, ns string) bool {
	if client.IsClusterWide(ns) {
		ns = client.BlankNamespace
	}

	f.mx.Lock()
	var (
		syncFns  []cache.InformerSynced
		infStops []chan struct{}
		actualNS = ns
	)
	for k, g := range f.gvrInformers {
		if k.ns == ns {
			syncFns = append(syncFns, g.inf.Informer().HasSynced)
			infStops = append(infStops, g.stopCh)
		}
	}
	if len(syncFns) == 0 && ns != client.BlankNamespace {
		actualNS = client.BlankNamespace
		for k, g := range f.gvrInformers {
			if k.ns == client.BlankNamespace {
				syncFns = append(syncFns, g.inf.Informer().HasSynced)
				infStops = append(infStops, g.stopCh)
			}
		}
	}
	var stopCh chan struct{}
	if len(syncFns) > 0 {
		stopCh = f.stopChanForLocked(actualNS)
	}
	f.mx.Unlock()

	if len(syncFns) == 0 {
		return false
	}

	done := make(chan struct{})
	exited := make(chan struct{})
	var closeOnce sync.Once
	closeDone := func() { closeOnce.Do(func() { close(done) }) }
	go func() {
		defer closeDone()
		select {
		case <-ctx.Done():
		case <-stopCh:
		case <-exited:
		}
	}()
	for _, ch := range infStops {
		go func(c chan struct{}) {
			select {
			case <-c:
				closeDone()
			case <-done:
			case <-exited:
			}
		}(ch)
	}
	synced := cache.WaitForCacheSync(done, syncFns...)
	close(exited)

	if ctx.Err() != nil {
		return false
	}
	return synced
}

// waitForInformer gives the informer that is read a moment to sync. It is the
// informer that is waited for, not a factory of its namespace: resources of a
// namespace may be on different factories, and another one being synced says
// nothing of this one.
func waitForInformer(inf informers.GenericInformer) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultWaitTime)
	defer cancel()
	cache.WaitForCacheSync(ctx.Done(), inf.Informer().HasSynced)
}

// WaitForCacheSync waits for all informers to update their cache.
func (f *Factory) WaitForCacheSync() {
	type item struct {
		key    readKey
		inf    informers.GenericInformer
		stopCh chan struct{}
	}
	f.mx.RLock()
	items := make([]item, 0, len(f.gvrInformers))
	for k, g := range f.gvrInformers {
		items = append(items, item{key: k, inf: g.inf, stopCh: g.stopCh})
	}
	f.mx.RUnlock()

	for _, it := range items {
		synced := cache.WaitForCacheSync(it.stopCh, it.inf.Informer().HasSynced)
		slog.Debug("Cache synced",
			slogs.Namespace, it.key.ns,
			slogs.GVR, it.key.gvr,
			slogs.Synced, synced,
		)
	}
}

// Client return the factory connection.
func (f *Factory) Client() client.Connection {
	return f.client
}

// FactoryFor returns a factory for a given namespace.
func (f *Factory) FactoryFor(ns string) di.DynamicSharedInformerFactory {
	f.mx.RLock()
	defer f.mx.RUnlock()

	return f.factories[ns]
}

// SetActiveNS sets the active namespace.
func (f *Factory) SetActiveNS(ns string) error {
	if f.isClusterWide() {
		return nil
	}
	return f.ensureFactory(ns)
}

func (f *Factory) isClusterWide() bool {
	f.mx.RLock()
	defer f.mx.RUnlock()
	_, ok := f.factories[client.BlankNamespace]

	return ok
}

// CanForResource returns an informer if the user has access.
func (f *Factory) CanForResource(ns string, gvr *client.GVR, verbs []string) (informers.GenericInformer, error) {
	var resName string
	if gvr == client.NsGVR {
		resName = ns
	}
	auth, err := f.canI(ns, gvr, resName, verbs)
	if err != nil {
		return nil, err
	}
	if !auth {
		return nil, fmt.Errorf("%v access denied on resource %q:%q", verbs, ns, gvr)
	}

	// Namespaces are cluster-scoped; always use cluster scope for the informer.
	origNS := ns
	if gvr == client.NsGVR {
		ns = client.ClusterScope
	}
	reqNS := ns
	if client.IsAllNamespace(reqNS) || client.IsClusterWide(reqNS) || gvr == client.NsGVR {
		reqNS = client.BlankNamespace
	}
	inf, fact, scopeNS, err := f.forResource(ns, gvr)
	if err != nil {
		return nil, err
	}
	canCache := gvr != client.NsGVR || client.IsAllNamespace(origNS) || client.IsClusterWide(origNS)
	if inf != nil && canCache && slices.Contains(verbs, "list") {
		f.noteListInformer(gvr, reqNS, inf, fact, scopeNS)
	}
	return inf, nil
}

// CanForInstance returns an informer if the user has access.
func (f *Factory) CanForInstance(fqn string, gvr *client.GVR, verbs []string) (informers.GenericInformer, error) {
	fqn, err := client.LocalPath(f.client, fqn)
	if err != nil {
		return nil, err
	}
	ns, n := namespaced(fqn)
	if client.IsAllNamespace(ns) {
		ns = client.BlankNamespace
	}

	// For namespace resources, use the resource name as the namespace for RBAC
	// (RoleBindings within that namespace can grant permissions),
	// but keep the original ns for the informer since namespaces are cluster-scoped.
	authNs := ns
	if gvr == client.NsGVR {
		authNs = n
	}

	auth, err := f.canI(authNs, gvr, n, verbs)
	if err != nil {
		return nil, err
	}
	if !auth {
		return nil, fmt.Errorf("%v access denied on resource %q:%q", verbs, authNs, gvr)
	}

	return f.ForResource(ns, gvr)
}

// ForResource returns an informer for a given resource, scoped to ns.
// Namespace-scoped requests stay scoped to ns rather than upgrading to a
// cluster-wide watch, bounding memory and API traffic across fleets.
func (f *Factory) ForResource(ns string, gvr *client.GVR) (informers.GenericInformer, error) {
	inf, _, _, err := f.forResource(ns, gvr)
	return inf, err
}

func (f *Factory) forResource(ns string, gvr *client.GVR) (informers.GenericInformer, di.DynamicSharedInformerFactory, string, error) {
	if client.IsClusterWide(ns) {
		ns = client.BlankNamespace
	}

	f.mx.RLock()
	stops := f.stops
	f.mx.RUnlock()

	if err := f.ensureFactory(ns); err != nil {
		return nil, nil, ns, err
	}

	key := readKey{gvr: gvr.String(), ns: ns}
	f.mx.RLock()
	if f.stops != stops {
		f.mx.RUnlock()
		return nil, nil, ns, errTerminated
	}
	fact, hasFac := f.factories[ns]
	if !hasFac {
		f.mx.RUnlock()
		return nil, nil, ns, errTerminated
	}
	if g, ok := f.gvrInformers[key]; ok {
		f.mx.RUnlock()
		return g.inf, fact, ns, nil
	}
	f.mx.RUnlock()

	dial, err := f.client.DynDial()
	if err != nil {
		return nil, nil, ns, err
	}

	f.mx.Lock()
	if f.stops != stops || f.factories[ns] != fact {
		f.mx.Unlock()
		return nil, nil, ns, errTerminated
	}
	if g, ok := f.gvrInformers[key]; ok {
		f.mx.Unlock()
		return g.inf, fact, ns, nil
	}
	if f.gvrInformers == nil {
		f.gvrInformers = make(map[readKey]*gvrInformer)
	}
	inf := di.NewFilteredDynamicInformer(
		dial,
		gvr.GVR(),
		ns,
		defaultResync,
		cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc},
		nil,
	)
	stopCh := make(chan struct{})
	f.gvrInformers[key] = &gvrInformer{inf: inf, stopCh: stopCh}
	f.mx.Unlock()

	// One handler per informer counts what it sees, whoever else subscribes.
	f.countChanges(countKey(ns, gvr), inf.Informer())
	go inf.Informer().Run(stopCh)

	return inf, fact, ns, nil
}

// deleteReadsForLocked removes every f.reads entry pointing to inf (including
// cluster-scoped reads keyed by "-"). Caller holds f.mx for writing.
func (f *Factory) deleteReadsForLocked(inf informers.GenericInformer) {
	for k, v := range f.reads {
		if v == inf {
			delete(f.reads, k)
		}
	}
}

// StopResource stops the informer for (ns, gvr) if one is running and removes
// it from the factory so its cache and watch can be reclaimed.
func (f *Factory) StopResource(ns string, gvr *client.GVR) bool {
	if client.IsClusterWide(ns) {
		ns = client.BlankNamespace
	}
	key := readKey{gvr: gvr.String(), ns: ns}

	f.mx.Lock()
	g, ok := f.gvrInformers[key]
	if !ok {
		f.mx.Unlock()
		return false
	}
	g.stop()
	delete(f.gvrInformers, key)
	f.deleteReadsForLocked(g.inf)
	f.gen.Add(1)
	f.mx.Unlock()

	f.cmx.Lock()
	delete(f.counted, g.inf.Informer())
	f.cmx.Unlock()

	return true
}

// StopUnusedResources stops every running informer whose GVR string is not in
// keep, returning how many informers were stopped.
func (f *Factory) StopUnusedResources(keep map[string]bool) int {
	var stopped []*gvrInformer

	f.mx.Lock()
	for k, g := range f.gvrInformers {
		if keep[k.gvr] {
			continue
		}
		g.stop()
		delete(f.gvrInformers, k)
		f.deleteReadsForLocked(g.inf)
		stopped = append(stopped, g)
	}
	if len(stopped) > 0 {
		f.gen.Add(1)
	}
	f.mx.Unlock()

	if len(stopped) > 0 {
		f.cmx.Lock()
		for _, g := range stopped {
			delete(f.counted, g.inf.Informer())
		}
		f.cmx.Unlock()
	}

	return len(stopped)
}

// InformerCount returns the number of active per-(ns, gvr) informers.
func (f *Factory) InformerCount() int {
	f.mx.RLock()
	defer f.mx.RUnlock()

	return len(f.gvrInformers)
}

// stopChanForLocked returns the channel that stops the informers of ns. The
// caller holds f.mx for writing: a factory read before Start still gets a
// channel, so that its informers run and Terminate can stop them.
func (f *Factory) stopChanForLocked(ns string) chan struct{} {
	if ns != client.BlankNamespace {
		if ch, ok := f.nsStops[ns]; ok {
			return ch
		}
	}
	if f.stopChan == nil {
		f.stopChan = make(chan struct{})
	}
	return f.stopChan
}

func (f *Factory) touchLRULocked(ns string) {
	if i := slices.Index(f.nsLRU, ns); i >= 0 {
		f.nsLRU = slices.Delete(f.nsLRU, i, i+1)
	}
	f.nsLRU = append(f.nsLRU, ns)
}

// errTerminated is returned to a read that a termination overtook.
var errTerminated = errors.New("watch factory was terminated")

func (f *Factory) ensureFactory(ns string) error {
	if client.IsClusterWide(ns) {
		ns = client.BlankNamespace
	}

	f.mx.Lock()
	if _, ok := f.factories[ns]; ok {
		if ns != client.BlankNamespace {
			f.touchLRULocked(ns)
		}
		f.mx.Unlock()
		return nil
	}
	stops := f.stops
	f.mx.Unlock()

	dial, err := f.client.DynDial()
	if err != nil {
		return err
	}

	f.mx.Lock()
	defer f.mx.Unlock()
	if f.stops != stops {
		// Terminated while dialing: informers started now would outlive the
		// session they were asked for.
		return errTerminated
	}
	if _, ok := f.factories[ns]; ok {
		if ns != client.BlankNamespace {
			f.touchLRULocked(ns)
		}
		return nil
	}
	if ns != client.BlankNamespace {
		if f.maxNS > 0 && len(f.nsLRU) >= f.maxNS && f.subs.Load() == 0 {
			evict := f.nsLRU[0]
			f.nsLRU = f.nsLRU[1:]
			if ch, ok := f.nsStops[evict]; ok {
				close(ch)
				delete(f.nsStops, evict)
			}
			delete(f.factories, evict)
			for k, g := range f.gvrInformers {
				if k.ns == evict {
					g.stop()
					delete(f.gvrInformers, k)
				}
			}
			// Its informers are stopped, and will not sync.
			for k := range f.reads {
				if k.ns == evict {
					delete(f.reads, k)
				}
			}
			for k, entry := range f.informers {
				if entry.scopeNS == evict {
					delete(f.informers, k)
				}
			}
			f.forgetCounted(evict)
			// Its subscriptions went with it: whoever watches rebinds.
			f.gen.Add(1)
		}
		f.nsStops[ns] = make(chan struct{})
		f.nsLRU = append(f.nsLRU, ns)
	}

	f.factories[ns] = di.NewFilteredDynamicSharedInformerFactory(
		dial,
		defaultResync,
		ns,
		nil,
	)

	return nil
}

// AddForwarder registers a new portforward for a given container.
func (f *Factory) AddForwarder(pf Forwarder) {
	f.mx.Lock()
	defer f.mx.Unlock()

	f.forwarders[pf.ID()] = pf
}

// DeleteForwarder deletes portforward for a given container. A path qualified
// for another cluster is refused: this factory's forwards are its cluster's.
func (f *Factory) DeleteForwarder(path string) error {
	path, err := client.LocalPath(f.client, path)
	if err != nil {
		slog.Warn("Refusing to delete portforward", slogs.Error, err)
		return err
	}
	f.mx.Lock()
	count := f.forwarders.Kill(path)
	f.mx.Unlock()
	slog.Warn("Deleted portforward",
		slogs.Count, count,
		slogs.GVR, path,
	)

	return nil
}

// ForwarderHolding returns the forward that holds a local port on an address, if any.
func (f *Factory) ForwarderHolding(localPort, address string) (Forwarder, bool) {
	f.mx.RLock()
	defer f.mx.RUnlock()

	return f.forwarders.Holding(localPort, address)
}

// Forwarders returns a snapshot of all portforwards. The snapshot is the
// caller's: forwards added or removed later don't show in it.
func (f *Factory) Forwarders() Forwarders {
	f.mx.RLock()
	defer f.mx.RUnlock()

	return maps.Clone(f.forwarders)
}

// ForwarderFor returns a portforward for a given container or nil if none exists.
func (f *Factory) ForwarderFor(path string) (Forwarder, bool) {
	path, err := client.LocalPath(f.client, path)
	if err != nil {
		return nil, false
	}
	f.mx.RLock()
	defer f.mx.RUnlock()

	fwd, ok := f.forwarders[path]

	return fwd, ok
}

// ValidatePortForwards check if pods are still around for portforwards.
func (f *Factory) ValidatePortForwards() {
	f.mx.RLock()
	snapshot := maps.Clone(f.forwarders)
	f.mx.RUnlock()

	for k, fwd := range snapshot {
		tokens := strings.Split(k, ":")
		if len(tokens) != 2 {
			slog.Error("Invalid port-forward key", slogs.Key, k)
			return
		}
		paths := strings.Split(tokens[0], "|")
		o, err := f.Get(client.PodGVR, paths[0], false, labels.Everything())
		if err != nil {
			fwd.Stop()
			f.mx.Lock()
			delete(f.forwarders, k)
			f.mx.Unlock()
			continue
		}
		var pod v1.Pod
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(o.(*unstructured.Unstructured).Object, &pod); err != nil {
			continue
		}
		if pod.GetCreationTimestamp().Unix() > fwd.Age().Unix() {
			fwd.Stop()
			f.mx.Lock()
			delete(f.forwarders, k)
			f.mx.Unlock()
		}
	}
}
