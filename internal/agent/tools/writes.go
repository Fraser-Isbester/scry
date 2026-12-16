// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/dynamic"
)

const (
	fieldManager = "bosun-agent"
	restartedAt  = "kubectl.kubernetes.io/restartedAt"

	patchMerge     = "merge"
	patchStrategic = "strategic"
	patchJSON      = "json"
)

var dryRunAll = []string{metav1.DryRunAll}

// plan is a change that passed its server-side dry run and waits for approval.
type plan struct {
	summary string
	detail  string
	// masked is the detail the gatekeeper is shown, if it is not the same.
	masked string
	// hidden are the new values that masked does not show.
	hidden []HiddenValue
	// targets are the objects changed, to tell two changes to one object.
	targets []string
	// noop, if set, says why there is nothing to change: no approval is asked.
	noop string
	// noTrust keeps the trust in a context from covering the change.
	noTrust bool
	// askUser bypasses the gatekeeper in auto mode so the user is asked directly.
	askUser bool
	// timeout bounds run. DefaultTimeout if zero.
	timeout time.Duration
	// run makes the change. It keeps no object: only what is sent, and a digest
	// of what was shown. It returns a failedRun for a command that failed.
	run func(ctx context.Context) (string, error)
}

// failedRun is the output of a command that ran and failed. It is a result like
// any other, but what depends on it must not go on.
type failedRun struct{ text string }

func (failedRun) Error() string { return "the command failed" }

func writeTools() []*tool {
	return []*tool{
		{
			name: toolApply,
			desc: "Create or update objects of a cluster from a YAML or JSON manifest (one or several documents), by server-side apply, like kubectl apply. " +
				"The change is checked with a dry run, and approved, before anything is changed.",
			required: []string{argCluster, "manifest"},
			props: withCluster(props{
				"manifest":       sStr("The manifest: YAML (documents separated by ---) or JSON."),
				argNamespace:     sStr("Namespace for the namespaced objects that do not name one."),
				"forceConflicts": sBool("Take over fields owned by other managers."),
			}),
			mutating:   true,
			clusterArg: true,
			describe: func(a *args) (string, string) {
				n := strings.Count(a.Manifest, "\nkind:") + strings.Count(a.Manifest, "\"kind\"")
				if strings.HasPrefix(strings.TrimSpace(a.Manifest), "kind:") {
					n++
				}

				return "apply", fmt.Sprintf("manifest (%s)", plural(max(n, 1), "object"))
			},
			plan: planApply,
		},
		{
			name:     toolDelete,
			desc:     "Delete one object of a cluster, like kubectl delete.",
			required: []string{argCluster, argResource, argName},
			props: withCluster(props{
				argResource:          sStr(resourceHint),
				argName:              sStr("Object name."),
				argNamespace:         sStr(namespacedHint),
				"propagation":        sEnum("How dependents are deleted. Default background.", "background", "foreground", "orphan"),
				"gracePeriodSeconds": sInt("Seconds to wait before the object is killed. Default: the object's own.", 0, 0),
			}),
			mutating:   true,
			clusterArg: true,
			describe:   func(a *args) (string, string) { return "delete", objectOf(a) },
			plan:       planDelete,
		},
		{
			name:     toolScale,
			desc:     "Set the replica count of a Deployment, StatefulSet, ReplicaSet or any resource with a scale subresource, like kubectl scale.",
			required: []string{argCluster, argResource, argName, argNamespace, "replicas"},
			props: withCluster(props{
				argResource:  sStr(resourceHint),
				argName:      sStr("Object name."),
				argNamespace: sStr("Namespace of the object."),
				"replicas":   sInt("The number of replicas wanted.", 0, 0),
			}),
			mutating:   true,
			clusterArg: true,
			describe: func(a *args) (string, string) {
				n := "?"
				if a.Replicas != nil {
					n = fmt.Sprint(*a.Replicas)
				}

				return "scale", objectOf(a) + " → " + n
			},
			plan: planScale,
		},
		{
			name:     toolRestart,
			desc:     "Restart the pods of a Deployment, StatefulSet or DaemonSet with a rolling update, like kubectl rollout restart.",
			required: []string{argCluster, argResource, argName, argNamespace},
			props: withCluster(props{
				argResource:  sEnum("Workload type.", "deployments", "statefulsets", "daemonsets"),
				argName:      sStr("Workload name."),
				argNamespace: sStr("Namespace of the workload."),
			}),
			mutating:   true,
			clusterArg: true,
			describe:   func(a *args) (string, string) { return "restart", objectOf(a) },
			plan:       planRestart,
		},
		{
			name: toolPatch,
			desc: "Patch one object of a cluster, like kubectl patch. The patch is a JSON document. " +
				"The change is checked with a dry run, and approved, before anything is changed.",
			required: []string{argCluster, argResource, argName, argPatch},
			props: withCluster(props{
				argResource:  sStr(resourceHint),
				argName:      sStr("Object name."),
				argNamespace: sStr(namespacedHint),
				argType:      sEnum("Patch type. Default merge (JSON merge patch).", patchMerge, patchStrategic, patchJSON),
				argPatch:     sStr("The patch, as JSON text."),
			}),
			mutating:   true,
			clusterArg: true,
			describe:   func(a *args) (string, string) { return argPatch, objectOf(a) },
			plan:       planPatch,
		},
		{
			name:     toolLabel,
			desc:     "Add, change or remove labels of one object of a cluster, like kubectl label.",
			required: []string{argCluster, argResource, argName},
			props: withCluster(props{
				argResource:  sStr(resourceHint),
				argName:      sStr("Object name."),
				argNamespace: sStr(namespacedHint),
				"set":        sStrMap("Labels to set, name to value."),
				"remove":     sStrs("Names of the labels to remove.", 0),
			}),
			mutating:   true,
			clusterArg: true,
			describe:   func(a *args) (string, string) { return "label", objectOf(a) },
			plan:       func(cc *callCtx) (*plan, error) { return planMeta(cc, "labels") },
		},
		{
			name:     toolAnnotate,
			desc:     "Add, change or remove annotations of one object of a cluster, like kubectl annotate.",
			required: []string{argCluster, argResource, argName},
			props: withCluster(props{
				argResource:  sStr(resourceHint),
				argName:      sStr("Object name."),
				argNamespace: sStr(namespacedHint),
				"set":        sStrMap("Annotations to set, name to value."),
				"remove":     sStrs("Names of the annotations to remove.", 0),
			}),
			mutating:   true,
			clusterArg: true,
			describe:   func(a *args) (string, string) { return "annotate", objectOf(a) },
			plan:       func(cc *callCtx) (*plan, error) { return planMeta(cc, "annotations") },
		},
		{
			name:     toolExec,
			desc:     "Run a command in a container of a pod and return its output, like kubectl exec. The command is an argument list run without a shell.",
			required: []string{argCluster, argNamespace, argPod, argCommand},
			props: withCluster(props{
				argNamespace:     sStr("Namespace of the pod."),
				argPod:           sStr("Pod name."),
				"container":      sStr("Container name. Required when the pod has several."),
				argCommand:       sStrs("The command and its arguments, such as [\"ls\", \"-l\", \"/tmp\"].", 1),
				"timeoutSeconds": sInt("Seconds to wait for the command. Default 30.", 1, maxExecSecond),
			}),
			mutating:   true,
			needsExec:  true,
			clusterArg: true,
			describe: func(a *args) (string, string) {
				return "exec", fmt.Sprintf("%s/%s: %s", a.Namespace, a.Pod, shellLine(a.Command))
			},
			audited: func(a *args) string {
				return fmt.Sprintf("%s/%s: %s", a.Namespace, a.Pod, shellLine(a.Command[:min(len(a.Command), 1)]))
			},
			plan: planExec,
		},
	}
}

func shellLine(argv []string) string {
	q := make([]string, len(argv))
	for i, s := range argv {
		q[i] = s
		if s == "" || strings.ContainsAny(s, " \t\n\"'\\$`") {
			q[i] = "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
	}

	return strings.Join(q, " ")
}

// kindName names an object as kind ns/name.
func kindName(kind, ns, name string) string {
	if ns == "" {
		return strings.ToLower(kind) + " " + name
	}

	return fmt.Sprintf("%s %s/%s", strings.ToLower(kind), ns, name)
}

// target finds the resource a call names and its client.
func (cc *callCtx) target(verbs ...string) (kubeResource, dynamic.ResourceInterface, error) {
	k, err := findResource(cc.sess, cc.a.Resource, verbs...)
	if err != nil {
		return k, nil, err
	}
	if nerr := needNamespace(k, cc.a.Namespace); nerr != nil {
		return k, nil, nerr
	}
	ri, err := cc.resourceClient(k, cc.a.Namespace)

	return k, ri, err
}

func (cc *callCtx) nsOf(k kubeResource) string {
	if !k.meta.Namespaced {
		return ""
	}

	return cc.a.Namespace
}

// patchPlan checks a patch with a dry run and prepares it.
func (cc *callCtx) patchPlan(k kubeResource, ri dynamic.ResourceInterface, pt types.PatchType, body []byte, summary string) (*plan, error) {
	name := cc.a.Name
	e, err := effectOf(func() (*unstructured.Unstructured, error) {
		return ri.Get(cc.ctx, name, metav1.GetOptions{})
	}, func() (*unstructured.Unstructured, error) {
		after, err := ri.Patch(cc.ctx, name, pt, body, metav1.PatchOptions{FieldManager: fieldManager, DryRun: dryRunAll})
		if err != nil {
			return nil, fmt.Errorf("dry run: %w", err)
		}

		return after, nil
	})
	if err != nil {
		return nil, err
	}
	obj := kindName(k.meta.Kind, cc.nsOf(k), name)
	if _, err = heldTo(pt, body, e.live.GetResourceVersion()); err != nil {
		return nil, err
	}
	shown, err := seenOf(e.live, e.status)
	if err != nil {
		return nil, err
	}
	p := &plan{
		summary: summary,
		detail:  e.show(cc.r.o.RevealSecrets),
		masked:  e.show(false),
		hidden:  e.newHidden(obj, cc.r.said()),
		targets: []string{k.key(cc.nsOf(k), name)},
		noTrust: k.alwaysAsks(),
		run: func(ctx context.Context) (string, error) {
			if err := patchShown(ctx, ri, name, obj, shown, pt, body, &metav1.PatchOptions{FieldManager: fieldManager}); err != nil {
				return "", err
			}

			return "changed " + obj, nil
		},
	}
	if e.none() {
		p.noop = obj + " already is as asked: nothing to change"
	}

	return p, nil
}

func planPatch(cc *callCtx) (*plan, error) {
	k, ri, err := cc.target("get", argPatch)
	if err != nil {
		return nil, err
	}
	if !json.Valid([]byte(cc.a.Patch)) {
		return nil, errors.New("patch is not valid JSON")
	}
	pt := types.MergePatchType
	switch cc.a.PatchType {
	case patchStrategic:
		pt = types.StrategicMergePatchType
	case patchJSON:
		pt = types.JSONPatchType
	}

	return cc.patchPlan(k, ri, pt, []byte(cc.a.Patch), "patch "+kindName(k.meta.Kind, cc.nsOf(k), cc.a.Name))
}

// planMeta changes the labels or the annotations of an object.
func planMeta(cc *callCtx, field string) (*plan, error) {
	k, ri, err := cc.target("get", argPatch)
	if err != nil {
		return nil, err
	}
	if len(cc.a.Set) == 0 && len(cc.a.Remove) == 0 {
		return nil, fmt.Errorf("nothing to do: pass set or remove")
	}
	entries := make(map[string]any, len(cc.a.Set)+len(cc.a.Remove))
	for key, v := range cc.a.Set {
		entries[key] = v
	}
	for _, key := range cc.a.Remove {
		if _, both := cc.a.Set[key]; both {
			return nil, fmt.Errorf("%q is both set and removed", key)
		}
		entries[key] = nil
	}
	body, err := json.Marshal(map[string]any{keyMetadata: map[string]any{field: entries}})
	if err != nil {
		return nil, err
	}
	// The names only: a summary is not redacted, and the detail has the values.
	parts := sortedKeys(cc.a.Set)
	for _, key := range cc.a.Remove {
		parts = append(parts, key+"-")
	}
	verb := strings.TrimSuffix(field, "s")

	return cc.patchPlan(k, ri, types.MergePatchType, body, fmt.Sprintf("%s %s: %s", verb, kindName(k.meta.Kind, cc.nsOf(k), cc.a.Name), strings.Join(parts, " ")))
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	return keys
}

func planRestart(cc *callCtx) (*plan, error) {
	k, ri, err := cc.target("get", argPatch)
	if err != nil {
		return nil, err
	}
	switch k.meta.Kind {
	case "Deployment", "StatefulSet", "DaemonSet":
	default:
		return nil, fmt.Errorf("%s cannot be restarted: use a Deployment, StatefulSet or DaemonSet", k.meta.Kind)
	}
	body, err := json.Marshal(map[string]any{"spec": map[string]any{"template": map[string]any{keyMetadata: map[string]any{"annotations": map[string]string{
		restartedAt: cc.r.o.Now().UTC().Format(time.RFC3339),
	}}}}})
	if err != nil {
		return nil, err
	}

	return cc.patchPlan(k, ri, types.MergePatchType, body, "rolling restart of "+kindName(k.meta.Kind, cc.nsOf(k), cc.a.Name))
}

func planScale(cc *callCtx) (*plan, error) {
	k, ri, err := cc.target("get")
	if err != nil {
		return nil, err
	}
	if cc.a.Replicas == nil || *cc.a.Replicas < 0 {
		return nil, errors.New("replicas must be zero or more")
	}
	want, name := int64(*cc.a.Replicas), cc.a.Name
	sc, err := ri.Get(cc.ctx, name, metav1.GetOptions{}, "scale")
	if err != nil {
		return nil, fmt.Errorf("reading the scale of %s: %w", kindName(k.meta.Kind, cc.nsOf(k), name), err)
	}
	have, _, _ := unstructured.NestedInt64(sc.Object, "spec", "replicas")
	if err := unstructured.SetNestedField(sc.Object, want, "spec", "replicas"); err != nil {
		return nil, err
	}
	if _, err := ri.Update(cc.ctx, sc, metav1.UpdateOptions{FieldManager: fieldManager, DryRun: dryRunAll}, "scale"); err != nil {
		return nil, fmt.Errorf("dry run: %w", err)
	}
	obj := kindName(k.meta.Kind, cc.nsOf(k), name)
	p := &plan{
		summary: fmt.Sprintf("%s: replicas %d → %d", obj, have, want),
		detail:  fmt.Sprintf("%s\nspec.replicas: %d → %d", obj, have, want),
		targets: []string{k.key(cc.nsOf(k), name)},
		run: func(ctx context.Context) (string, error) {
			// As in recheck, the version seen by the dry run would not do.
			now, err := ri.Get(ctx, name, metav1.GetOptions{}, "scale")
			if err != nil {
				return "", err
			}
			if n, _, _ := unstructured.NestedInt64(now.Object, "spec", "replicas"); n != have || now.GetUID() != sc.GetUID() {
				return "", errChanged(obj)
			}
			sc.SetResourceVersion(now.GetResourceVersion())
			if _, err := ri.Update(ctx, sc, metav1.UpdateOptions{FieldManager: fieldManager}, "scale"); err != nil {
				if apierrors.IsConflict(err) {
					return "", errChanged(obj)
				}

				return "", err
			}

			return fmt.Sprintf("scaled %s from %d to %d replicas", obj, have, want), nil
		},
	}
	if have == want {
		p.noop = fmt.Sprintf("%s already has %d replicas: nothing to change", obj, want)
	}

	return p, nil
}

func planDelete(cc *callCtx) (*plan, error) {
	k, ri, err := cc.target("get", "delete")
	if err != nil {
		return nil, err
	}
	name := cc.a.Name
	live, err := ri.Get(cc.ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	uid := live.GetUID()
	opts := metav1.DeleteOptions{GracePeriodSeconds: cc.a.GracePeriodSeconds, Preconditions: &metav1.Preconditions{UID: &uid}}
	switch cc.a.Propagation {
	case "foreground":
		pp := metav1.DeletePropagationForeground
		opts.PropagationPolicy = &pp
	case "orphan":
		pp := metav1.DeletePropagationOrphan
		opts.PropagationPolicy = &pp
	default:
		pp := metav1.DeletePropagationBackground
		opts.PropagationPolicy = &pp
	}
	dry := opts
	dry.DryRun = dryRunAll
	if err := ri.Delete(cc.ctx, name, dry); err != nil {
		return nil, fmt.Errorf("dry run: %w", err)
	}

	obj := kindName(k.meta.Kind, cc.nsOf(k), name)
	var detail strings.Builder
	fmt.Fprintf(&detail, "delete %s\npropagation: %s\n", obj, *opts.PropagationPolicy)
	if opts.GracePeriodSeconds != nil {
		fmt.Fprintf(&detail, "grace period: %ds\n", *opts.GracePeriodSeconds)
	}
	if k.meta.Kind == "Namespace" {
		detail.WriteString("this deletes everything in the namespace\n")
	}
	if owners := live.GetOwnerReferences(); len(owners) > 0 {
		fmt.Fprintf(&detail, "owned by %s %s: it may be created again\n", strings.ToLower(owners[0].Kind), owners[0].Name)
	}

	return &plan{
		summary: "delete " + obj,
		detail:  strings.TrimRight(detail.String(), "\n"),
		targets: []string{k.key(cc.nsOf(k), name)},
		noTrust: true,
		run: func(ctx context.Context) (string, error) {
			if err := ri.Delete(ctx, name, opts); err != nil {
				if apierrors.IsConflict(err) {
					return "", errChanged(obj)
				}

				return "", err
			}

			return "deleted " + obj, nil
		},
	}, nil
}

// applyItem is one object of a manifest.
type applyItem struct {
	ri   dynamic.ResourceInterface
	id   string // the name of the object
	name string // with its kind and namespace
	body []byte // what is sent
	key  string
	asks bool // see kubeResource.alwaysAsks
	// status tells that the manifest has one.
	status bool
	// shown is the object as it was planned on.
	shown seen
}

func planApply(cc *callCtx) (*plan, error) {
	items, err := cc.manifestItems()
	if err != nil {
		return nil, err
	}
	force := cc.a.ForceConflicts
	var (
		detail  strings.Builder
		masked  strings.Builder
		changed int
		asks    bool
		hidden  []HiddenValue
		said    = cc.r.said()
		names   = make([]string, 0, len(items))
		targets = make([]string, 0, len(items))
	)
	for i := range items {
		it := &items[i]
		names, targets = append(names, it.name), append(targets, it.key)
		asks = asks || it.asks
		e, err := it.effect(cc.ctx, force)
		if err != nil {
			return nil, err
		}
		if it.shown, err = seenOf(e.live, e.status); err != nil {
			return nil, fmt.Errorf("%s: %w", it.name, err)
		}
		fmt.Fprintf(&detail, "== %s ==\n", it.name)
		fmt.Fprintf(&masked, "== %s ==\n", it.name)
		if e.none() {
			detail.WriteString("no change\n")
			masked.WriteString("no change\n")
		} else {
			changed++
			detail.WriteString(e.show(cc.r.o.RevealSecrets) + "\n")
			masked.WriteString(e.show(false) + "\n")
			hidden = append(hidden, e.newHidden(it.name, said)...)
		}
	}

	p := &plan{
		// The summary is never cut, so it names every object the apply touches.
		summary: fmt.Sprintf("apply %s: %s", plural(len(items), "object"), strings.Join(names, ", ")),
		detail:  strings.TrimRight(detail.String(), "\n"),
		masked:  strings.TrimRight(masked.String(), "\n"),
		hidden:  hidden,
		targets: targets,
		noTrust: asks,
		run: func(ctx context.Context) (string, error) {
			// All are looked at first, so as not to stop halfway for what can be seen now.
			for i := range items {
				it := &items[i]
				if _, err := recheck(ctx, it.ri, it.id, it.name, it.shown); err != nil {
					return "", err
				}
			}
			var done []string
			for i := range items {
				it := &items[i]
				if !it.shown.exists {
					note, err := createShown(ctx, it.ri, it)
					if err != nil {
						return "", fmt.Errorf("applied %d of %d objects, then %s failed: %w", i, len(items), it.name, err)
					}
					done = append(done, "applied "+it.name+note)
					continue
				}
				opts := &metav1.PatchOptions{FieldManager: fieldManager, Force: &force}
				if err := patchShown(ctx, it.ri, it.id, it.name, it.shown, types.ApplyPatchType, it.body, opts); err != nil {
					return "", fmt.Errorf("applied %d of %d objects, then %s failed: %w", i, len(items), it.name, err)
				}
				done = append(done, "applied "+it.name)
			}

			return strings.Join(done, "\n"), nil
		},
	}
	if changed == 0 {
		p.noop = "the cluster already is as the manifest says: nothing to change"
	}

	return p, nil
}

// effect is what applying the object would do.
func (it *applyItem) effect(ctx context.Context, force bool) (effect, error) {
	e, err := effectOf(func() (*unstructured.Unstructured, error) {
		live, err := it.ri.Get(ctx, it.id, metav1.GetOptions{})
		switch {
		case apierrors.IsNotFound(err):
			return nil, nil
		case err != nil:
			return nil, fmt.Errorf("reading %s: %w", it.name, err)
		}

		return live, nil
	}, func() (*unstructured.Unstructured, error) {
		after, err := it.ri.Patch(ctx, it.id, types.ApplyPatchType, it.body, metav1.PatchOptions{FieldManager: fieldManager, Force: &force, DryRun: dryRunAll})
		if err != nil {
			return nil, fmt.Errorf("dry run of %s: %w", it.name, err)
		}

		return after, nil
	})
	if e.live == nil {
		e.status = it.status
	}

	return e, err
}

// manifestItems decodes the manifest of a call and resolves each of its objects.
func (cc *callCtx) manifestItems() ([]applyItem, error) {
	dec := yaml.NewYAMLOrJSONDecoder(strings.NewReader(cc.a.Manifest), 4096)
	var items []applyItem
	seen := map[string]bool{}
	for {
		var doc map[string]any
		if err := dec.Decode(&doc); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}

			return nil, fmt.Errorf("the manifest is not valid YAML or JSON: %w", err)
		}
		if len(doc) == 0 {
			continue
		}
		if len(items) == maxManifests {
			return nil, fmt.Errorf("the manifest holds more than %d objects: apply them in several calls", maxManifests)
		}
		o := &unstructured.Unstructured{Object: doc}
		if o.GetAPIVersion() == "" || o.GetKind() == "" || o.GetName() == "" {
			return nil, fmt.Errorf("object %d of the manifest needs apiVersion, kind and metadata.name", len(items)+1)
		}
		k, err := findKind(cc.sess, o.GetAPIVersion(), o.GetKind())
		if err != nil {
			return nil, err
		}
		ns := ""
		if k.meta.Namespaced {
			if ns = o.GetNamespace(); ns == "" {
				ns = cc.a.Namespace
			}
			if ns == "" {
				return nil, fmt.Errorf("%s needs a namespace: set metadata.namespace or pass namespace", kindName(o.GetKind(), "", o.GetName()))
			}
		}
		o.SetNamespace(ns)
		ri, err := cc.resourceClient(k, ns)
		if err != nil {
			return nil, err
		}
		body, err := o.MarshalJSON()
		if err != nil {
			return nil, err
		}
		if seen[k.key(ns, o.GetName())] {
			return nil, fmt.Errorf("%s is twice in the manifest: merge the two", kindName(o.GetKind(), ns, o.GetName()))
		}
		seen[k.key(ns, o.GetName())] = true
		_, status := o.Object[keyStatus]
		items = append(items, applyItem{
			ri: ri, id: o.GetName(), name: kindName(o.GetKind(), ns, o.GetName()), body: body, key: k.key(ns, o.GetName()), asks: k.alwaysAsks(), status: status,
		})
	}
	if len(items) == 0 {
		return nil, errors.New("the manifest holds no object")
	}

	return items, nil
}

func planExec(cc *callCtx) (*plan, error) {
	a := &cc.a
	if len(a.Command) == 0 || a.Command[0] == "" {
		return nil, errors.New("command is required")
	}
	if _, err := cc.sess.Conn().DynDial(); err != nil {
		return nil, err
	}
	pods, err := findResource(cc.sess, "pods", "get")
	if err != nil {
		return nil, err
	}
	ri, err := cc.resourceClient(pods, a.Namespace)
	if err != nil {
		return nil, err
	}
	if _, err := ri.Get(cc.ctx, a.Pod, metav1.GetOptions{}); err != nil {
		return nil, err
	}
	secs := a.TimeoutSeconds
	if secs < 1 {
		secs = defaultExecSecond
	}
	timeout := time.Duration(secs) * time.Second
	where := a.Namespace + "/" + a.Pod
	if a.Container != "" {
		where += "/" + a.Container
	}
	argv, conn, ns, pod, container := slices.Clone(a.Command), cc.sess.Conn(), a.Namespace, a.Pod, a.Container
	exe, limitBytes := cc.r.executor(), cc.r.o.MaxResultBytes

	return &plan{
		summary: fmt.Sprintf("exec in %s: %s", where, shellLine(argv)),
		detail:  fmt.Sprintf("pod: %s\ncommand: %s\ntimeout: %ds\nrun without a shell", where, strings.ReplaceAll(shellLine(argv), "\n", "\n    "), secs),
		noTrust: true,
		timeout: timeout + 5*time.Second,
		run: func(ctx context.Context) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			var out, errOut capBuffer
			out.max, errOut.max = limitBytes/2, limitBytes/4
			code, err := exe.Exec(ctx, conn, ns, pod, container, argv, &out, &errOut)
			if err != nil {
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					return "", fmt.Errorf("the command did not end within %ds", secs)
				}

				return "", err
			}

			text := fmt.Sprintf("exit code: %d\nstdout:\n%s\nstderr:\n%s", code, out.text(), errOut.text())
			if code != 0 {
				return "", failedRun{text}
			}

			return text, nil
		},
	}, nil
}

// capBuffer keeps the start of what is written to it.
type capBuffer struct {
	buf bytes.Buffer
	max int
	cut bool
}

func (c *capBuffer) Write(p []byte) (int, error) {
	room := max(c.max-c.buf.Len(), 0)
	c.buf.Write(p[:min(len(p), room)])
	if len(p) > room {
		c.cut = true
	}

	return len(p), nil
}

func (c *capBuffer) text() string {
	if c.cut {
		return c.buf.String() + "\n[output cut]"
	}

	return c.buf.String()
}
