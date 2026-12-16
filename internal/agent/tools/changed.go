// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

const keyResourceVersion = "resourceVersion"

// content is an object without the fields that change by themselves. It holds
// the real values, Secrets included: compare it, never show it.
func content(o *unstructured.Unstructured) map[string]any {
	c := o.DeepCopy()
	dropNoise(c)

	return c.Object
}

func dropNoise(o *unstructured.Unstructured) {
	unstructured.RemoveNestedField(o.Object, keyMetadata, "managedFields")
	for _, path := range noisyFields {
		unstructured.RemoveNestedField(o.Object, path...)
	}
	if anns, found, _ := unstructured.NestedMap(o.Object, keyMetadata, "annotations"); found && len(anns) == 0 {
		unstructured.RemoveNestedField(o.Object, keyMetadata, "annotations")
	}
}

// sameContent tells whether two states of an object are the same, but for what
// changes by itself. Nil is an object that does not exist.
func sameContent(a, b *unstructured.Unstructured) bool {
	if a == nil || b == nil {
		return a == b
	}

	return reflect.DeepEqual(content(a), content(b))
}

// showChange is the diff of a change, and the names of the values that change
// where redaction makes the diff show nothing.
func showChange(live, after *unstructured.Unstructured, reveal bool) string {
	text := diffObjects(live, after, reveal)
	if live == nil || after == nil || sameContent(live, after) {
		return text
	}
	shownLive, shownAfter := live.DeepCopy(), after.DeepCopy()
	redactObject(shownLive, false, reveal)
	redactObject(shownAfter, false, reveal)
	dropNoise(shownLive)
	dropNoise(shownAfter)
	hidden := hiddenChanges("", content(live), content(after), shownLive.Object, shownAfter.Object)
	if len(hidden) == 0 && text != "" {
		return text
	}
	note := "values that are not shown change"
	if live.GetKind() == kindSecret {
		note = "values of a Secret change, not shown"
	}
	if len(hidden) > 0 {
		note += ": " + scrubText(strings.Join(hidden, ", "))
	}

	return strings.TrimLeft(text+"\n"+note, "\n")
}

// hiddenChanges lists the paths whose values differ and are shown alike.
func hiddenChanges(path string, a, b, shownA, shownB any) []string {
	if reflect.DeepEqual(a, b) {
		return nil
	}
	ma, okA := a.(map[string]any)
	mb, okB := b.(map[string]any)
	if okA && okB {
		sa, _ := shownA.(map[string]any)
		sb, _ := shownB.(map[string]any)
		keys := make([]string, 0, len(ma)+len(mb))
		for k := range ma {
			keys = append(keys, k)
		}
		for k := range mb {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var out []string
		for _, k := range slices.Compact(keys) {
			name := strings.Join(strings.Fields(k), " ")
			if path != "" {
				name = path + "." + name
			}
			out = append(out, hiddenChanges(name, ma[k], mb[k], sa[k], sb[k])...)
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
	raw, err := yaml.Marshal(map[string]any{path[strings.LastIndexByte(path, '.')+1:]: v})
	if err != nil {
		return ""
	}

	return scrubText(string(raw))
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
func recheck(ctx context.Context, ri dynamic.ResourceInterface, name, obj string, shown *unstructured.Unstructured) (string, error) {
	now, err := ri.Get(ctx, name, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
		if shown == nil {
			return "", nil
		}

		return "", errChanged(obj)
	case err != nil:
		return "", fmt.Errorf("looking at %s before the change: %w", obj, err)
	case shown == nil || now.GetUID() != shown.GetUID() || !sameContent(shown, now):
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
	ctx context.Context, ri dynamic.ResourceInterface, name, obj string, shown *unstructured.Unstructured,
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
