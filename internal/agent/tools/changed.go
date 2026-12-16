// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/yaml"
)

const (
	keyResourceVersion = "resourceVersion"
	keyStatus          = "status"
)

// content is an object without the fields that change by themselves, and without
// its status unless that is asked for. It holds the real values, Secrets
// included: compare it, never show or keep it.
func content(o *unstructured.Unstructured, status bool) map[string]any {
	if o == nil {
		return nil
	}
	c := o.DeepCopy()
	dropNoise(c, status)

	return c.Object
}

func dropNoise(o *unstructured.Unstructured, status bool) {
	unstructured.RemoveNestedField(o.Object, keyMetadata, "managedFields")
	for _, path := range noisyFields {
		unstructured.RemoveNestedField(o.Object, path...)
	}
	if !status {
		delete(o.Object, keyStatus)
	}
	if anns, found, _ := unstructured.NestedMap(o.Object, keyMetadata, "annotations"); found && len(anns) == 0 {
		unstructured.RemoveNestedField(o.Object, keyMetadata, "annotations")
	}
}

// seen is what is kept of an object while a question about it is open: enough
// to tell whether it is still the same, and none of its values, which may be
// those of a Secret. The zero value is an object that does not exist.
type seen struct {
	exists bool
	status bool
	uid    types.UID
	digest [sha256.Size]byte
}

// seenOf leaves the status out unless the proposed change writes status:
// otherwise status changes by itself while the user reads.
func seenOf(o *unstructured.Unstructured, status bool) (seen, error) {
	if o == nil {
		return seen{}, nil
	}
	raw, err := json.Marshal(content(o, status))
	if err != nil {
		return seen{}, errors.New("the object cannot be encoded")
	}

	return seen{exists: true, status: status, uid: o.GetUID(), digest: sha256.Sum256(raw)}, nil
}

// effect is what a change does to an object, by its dry run.
type effect struct {
	live, after *unstructured.Unstructured // live is nil if there is none
	// status tells that the request itself changes the status, as it can where
	// that is not a subresource.
	status bool
}

// maxPlanTries bounds how often a plan looks again at an object that is being
// written meanwhile.
const maxPlanTries = 3

// effectOf compares an object with its dry run. If the object moved between the
// two, what differs is not all the request's doing: it looks again.
func effectOf(get, dryRun func() (*unstructured.Unstructured, error)) (e effect, err error) {
	for try := 1; ; try++ {
		if e.live, err = get(); err != nil {
			return effect{}, err
		}
		if e.after, err = dryRun(); err != nil {
			return effect{}, err
		}
		if e.live == nil {
			return e, nil
		}
		if v := e.after.GetResourceVersion(); v == "" || v == e.live.GetResourceVersion() || try == maxPlanTries {
			e.status = !reflect.DeepEqual(e.live.Object[keyStatus], e.after.Object[keyStatus])

			return e, nil
		}
	}
}

// none tells whether the change has no effect, from the real values.
func (e *effect) none() bool {
	return e.live != nil && reflect.DeepEqual(content(e.live, e.status), content(e.after, e.status))
}

// masked is an object as it may be shown.
func (e *effect) masked(o *unstructured.Unstructured, reveal bool) map[string]any {
	if o == nil {
		return nil
	}
	c := o.DeepCopy()
	redactObject(c, false, reveal)
	dropNoise(c, e.status)

	return c.Object
}

// show is the diff of a change, and the names of the values that change where
// redaction makes the diff show nothing.
func (e *effect) show(reveal bool) string {
	if e.none() {
		return ""
	}
	shownLive, shownAfter := e.masked(e.live, reveal), e.masked(e.after, reveal)
	text := diffObjects(shownLive, shownAfter)
	hidden := hiddenChanges("", asAny(content(e.live, e.status)), content(e.after, e.status), asAny(shownLive), shownAfter)
	if len(hidden) == 0 && text != "" {
		return text
	}
	note := "values that are not shown change"
	if e.after.GetKind() == kindSecret {
		note = "values of a Secret change, not shown"
	}
	if len(hidden) > 0 {
		note += ": " + scrubText(strings.Join(hidden, ", "))
	}

	return strings.TrimLeft(text+"\n"+note, "\n")
}

func asAny(m map[string]any) any {
	if m == nil {
		return nil
	}

	return m
}

// asMaps returns two values as maps if one is a map and the other is too, or is missing.
func asMaps(a, b any) (ma, mb map[string]any, ok bool) {
	ma, okA := a.(map[string]any)
	mb, okB := b.(map[string]any)

	return ma, mb, (okA || a == nil) && (okB || b == nil) && (okA || okB)
}

func keysOf(a, b map[string]any) []string {
	keys := slices.AppendSeq(slices.Collect(maps.Keys(a)), maps.Keys(b))
	slices.Sort(keys)

	return slices.Compact(keys)
}

func joinPath(path, k string) string {
	name := strings.Join(strings.Fields(k), " ")
	if path != "" {
		name = path + "." + name
	}

	return name
}

// hiddenChanges lists the paths whose values differ and are shown alike.
func hiddenChanges(path string, a, b, shownA, shownB any) []string {
	if reflect.DeepEqual(a, b) {
		return nil
	}
	if ma, mb, ok := asMaps(a, b); ok {
		sa, _ := shownA.(map[string]any)
		sb, _ := shownB.(map[string]any)
		var out []string
		for _, k := range keysOf(ma, mb) {
			out = append(out, hiddenChanges(joinPath(path, k), ma[k], mb[k], sa[k], sb[k])...)
		}

		return out
	}
	la, okA := a.([]any)
	lb, okB := b.([]any)
	sa, _ := shownA.([]any)
	sb, _ := shownB.([]any)
	if okA && okB && len(la) == len(lb) && len(sa) == len(la) && len(sb) == len(lb) {
		var out []string
		for i := range la {
			out = append(out, hiddenChanges(path+"["+strconv.Itoa(i)+"]", la[i], lb[i], sa[i], sb[i])...)
		}

		return out
	}
	if asShown(path, shownA) == asShown(path, shownB) {
		return []string{path}
	}

	return nil
}

// asShown is a value as the diff has it: the text is scrubbed after the object is.
func asShown(path string, v any) string {
	return scrubText(asYAML(path, v))
}

func asYAML(path string, v any) string {
	raw, err := yaml.Marshal(map[string]any{path[strings.LastIndexByte(path, '.')+1:]: v})
	if err != nil {
		return ""
	}

	return string(raw)
}

// errChanged says that an object is not the one that was shown any more. It
// does not say what changed: that may be the value of a Secret.
func errChanged(obj string) error {
	return fmt.Errorf("%s changed since it was shown: it was left as it is. Look at it again, then ask for the change again", obj)
}

// recheck looks at an object right before a write. The write goes ahead only if
// the object is still the one that was shown. It returns the version that the
// server must hold the write to, blank if there is no object, as shown.
//
// The version seen by the dry run would not do for that: it changes with every
// update of the status, so a Deployment could not be patched during a rollout.
func recheck(ctx context.Context, ri dynamic.ResourceInterface, name, obj string, shown seen) (string, error) {
	now, err := ri.Get(ctx, name, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
		if !shown.exists {
			return "", nil
		}

		return "", errChanged(obj)
	case err != nil:
		return "", fmt.Errorf("looking at %s before the change: %w", obj, err)
	}
	is, err := seenOf(now, shown.status)
	if err != nil {
		return "", fmt.Errorf("looking at %s before the change: %w", obj, err)
	}
	if is != shown {
		return "", errChanged(obj)
	}

	return now.GetResourceVersion(), nil
}

// heldTo makes a patch fail if the object is at another version.
func heldTo(pt types.PatchType, body []byte, version string) ([]byte, error) {
	if version == "" {
		return body, nil
	}
	if pt == types.JSONPatchType {
		var ops []json.RawMessage
		if err := json.Unmarshal(body, &ops); err != nil {
			return nil, errors.New("the patch is not a list of operations")
		}
		test, err := json.Marshal(map[string]string{"op": "test", "path": "/metadata/resourceVersion", "value": version})
		if err != nil {
			return nil, err
		}

		return json.Marshal(append([]json.RawMessage{test}, ops...))
	}
	doc, meta := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	if err := json.Unmarshal(body, &doc); err != nil || doc == nil {
		return nil, errors.New("the patch is not an object")
	}
	if raw, ok := doc[keyMetadata]; ok {
		if err := json.Unmarshal(raw, &meta); err != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil, errors.New("the metadata of the patch is not an object")
		}
	}
	v, err := json.Marshal(version)
	if err != nil {
		return nil, err
	}
	meta[keyResourceVersion] = v
	if doc[keyMetadata], err = json.Marshal(meta); err != nil {
		return nil, err
	}

	return json.Marshal(doc)
}

// refusedVersion turns the server's refusal of a version into errChanged.
func refusedVersion(ctx context.Context, ri dynamic.ResourceInterface, pt types.PatchType, name, obj, version string, err error) error {
	switch {
	case err == nil:
		return nil
	case apierrors.IsConflict(err) && !apierrors.HasStatusCause(err, metav1.CauseTypeFieldManagerConflict):
		return errChanged(obj)
	case pt == types.JSONPatchType && statusCode(err) == http.StatusUnprocessableEntity:
		// A test operation that fails says no more than that the patch is invalid.
		if now, gerr := ri.Get(ctx, name, metav1.GetOptions{}); gerr == nil && now.GetResourceVersion() != version {
			return errChanged(obj)
		}
	}

	return err
}

func statusCode(err error) int32 {
	var s apierrors.APIStatus
	if errors.As(err, &s) {
		return s.Status().Code
	}

	return 0
}

// patchShown patches an object if it is still the one that was shown.
func patchShown(
	ctx context.Context, ri dynamic.ResourceInterface, name, obj string, shown seen,
	pt types.PatchType, body []byte, opts *metav1.PatchOptions,
) error {
	version, err := recheck(ctx, ri, name, obj, shown)
	if err != nil {
		return err
	}
	held, err := heldTo(pt, body, version)
	if err != nil {
		return err
	}
	_, err = ri.Patch(ctx, name, pt, held, *opts)

	return refusedVersion(ctx, ri, pt, name, obj, version, err)
}
