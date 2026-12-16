// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/fraser-isbester/bosun/internal/agent"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// The fleet is the scope of a read: an object is its kind, namespace and name,
// and the same one on several clusters is one object in several places. A read
// tool given no cluster reads every cluster of the fleet, and says of each
// what it found, so that a cluster it could not read is never taken for one
// without the object.

// What a cluster of a fleet-wide read tells.
const (
	statusOK       = "ok"
	statusNone     = "none"      // it answered, and has nothing that matches
	statusNotFound = "not found" // it answered, and has no such object
)

// scopeProp is the cluster of a read tool: optional, the fleet being the default.
var scopeProp = sStr("Kube context name, exactly as list_clusters returns it, to read only that cluster. " +
	"Omit it to read every cluster of the fleet.")

// clustersProp narrows a read tool to some clusters.
var clustersProp = sStrs("Kube context names of the clusters to read, when not all of them. Omit to read every cluster of the fleet.", 1)

// withScope gives a read tool its cluster, and the clusters it may be narrowed to.
func withScope(p props) props {
	p[argCluster] = scopeProp
	p[argClusters] = clustersProp

	return p
}

// fleetWide says whether a call of a cluster tool is about more than one cluster.
func fleetWide(t *tool, a *args) bool {
	return t.clusterArg && !t.mutating && a.Cluster == ""
}

// scopeNames returns the clusters a fleet-wide call reads: those it names, or
// all of the fleet, sorted.
func (r *Registry) scopeNames(a *args) ([]string, error) {
	sessions, err := r.resolveTargetSessions("", a.Clusters)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(sessions))
	for _, s := range sessions {
		names = append(names, s.Context())
	}
	slices.Sort(names)
	if len(names) == 0 {
		return nil, errors.New("there are no clusters in this session")
	}

	return names, nil
}

// clusterRead is what one cluster of a fleet-wide read answered.
type clusterRead struct {
	cluster, status, text string
	notes                 []string
}

// readFleet runs a read tool on every cluster of its scope at once. The result
// starts with a line per cluster, found, absent or unknown and why, then gives
// what each one answered, each capped to its share so that a long answer
// cannot hide the clusters after it.
func (r *Registry) readFleet(t *tool, cc *callCtx, rec *Record, names []string) agent.ToolResult {
	ctx, cancel := context.WithTimeout(cc.ctx, DefaultTimeout)
	defer cancel()

	reads := make([]clusterRead, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reads[i] = r.readOne(ctx, t, &cc.a, name)
		}()
	}
	wg.Wait()
	if cc.ctx.Err() != nil {
		return errResult("canceled")
	}

	// Each answer is redacted before it is cut: a cut through a secret
	// could leave a piece the redaction no longer knows.
	withText := 0
	for _, cr := range reads {
		if cr.text != "" {
			withText++
		}
	}
	share := max(r.o.MaxResultBytes/max(withText, 1)-256, 512)
	var head, body strings.Builder
	found, truncated := 0, false
	fmt.Fprintf(&head, "%s on %d clusters:\n", t.name, len(reads))
	for _, cr := range reads {
		status := cr.status
		if cr.status == statusOK {
			found++
		}
		if cr.text != "" {
			text, cut := capText(scrubText(withNotes(cr.text, "\nnote: ", cr.notes)), share)
			if cut {
				status, truncated = status+" (answer cut: narrow, or read this cluster alone)", true
			}
			fmt.Fprintf(&body, "\n== %s ==\n%s\n", cr.cluster, text)
		}
		fmt.Fprintf(&head, "- %s: %s\n", cr.cluster, status)
	}
	rec.Cluster = strings.Join(names, ", ")
	rec.Outcome = OutcomeOK
	agent.Report(cc.ctx, agent.ToolDone, fmt.Sprintf("%d of %s", found, plural(len(reads), "cluster")))
	res := r.result(head.String() + body.String())
	res.Truncated = res.Truncated || truncated

	return res
}

// readOne reads one cluster of a fleet-wide call, and says how it went.
func (r *Registry) readOne(ctx context.Context, t *tool, shared *args, name string) clusterRead {
	cr := clusterRead{cluster: name}
	sess, notes, err := r.resolve(name, false)
	if err != nil {
		cr.status = "unknown: " + firstLine(scrubText(err.Error()))

		return cr
	}
	a := *shared
	a.Cluster, a.Clusters = name, nil
	one := &callCtx{ctx: agent.WithReporter(ctx, nil), r: r, a: a, sess: sess, notes: notes}
	out, err := t.read(one)
	switch {
	case apierrors.IsNotFound(err):
		cr.status = statusNotFound
	case err != nil:
		cr.status = "unknown: " + firstLine(scrubText(err.Error()))
	case out.text == noResources:
		cr.status = statusNone
	default:
		cr.status, cr.text, cr.notes = statusOK, out.text, one.notes
	}

	return cr
}
