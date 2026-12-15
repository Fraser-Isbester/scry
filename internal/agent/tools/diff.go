// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"strings"

	"github.com/pmezard/go-difflib/difflib"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

// noisyFields change on every write and say nothing about the change itself.
var noisyFields = [][]string{
	{keyMetadata, "resourceVersion"},
	{keyMetadata, "generation"},
	{keyMetadata, "uid"},
	{keyMetadata, "creationTimestamp"},
	{keyMetadata, "selfLink"},
	{keyMetadata, "annotations", "deployment.kubernetes.io/revision"},
	{"status"},
}

// preview returns an object as redacted YAML without the fields that always differ.
func preview(o *unstructured.Unstructured, reveal bool) string {
	c := o.DeepCopy()
	redactObject(c, false, reveal)
	for _, path := range noisyFields {
		unstructured.RemoveNestedField(c.Object, path...)
	}
	if anns, found, _ := unstructured.NestedMap(c.Object, keyMetadata, "annotations"); found && len(anns) == 0 {
		unstructured.RemoveNestedField(c.Object, keyMetadata, "annotations")
	}
	raw, err := yaml.Marshal(c.Object)
	if err != nil {
		return ""
	}

	return scrubText(string(raw))
}

// diffObjects shows what a change does to an object. A nil live object is a
// creation. The result is empty if nothing changes.
func (r *Registry) diffObjects(live, after *unstructured.Unstructured) string {
	return diffObjects(live, after, r.o.RevealSecrets)
}

// maskedDiff is diffObjects without the values of Secrets, whatever the
// registry reveals.
func maskedDiff(live, after *unstructured.Unstructured) string {
	if d := diffObjects(live, after, false); d != "" {
		return d
	}

	return "the values of a Secret change"
}

func diffObjects(live, after *unstructured.Unstructured, reveal bool) string {
	if after == nil {
		return ""
	}
	if live == nil {
		return "new object:\n" + preview(after, reveal)
	}
	text, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A:        difflib.SplitLines(preview(live, reveal)),
		B:        difflib.SplitLines(preview(after, reveal)),
		FromFile: "live",
		ToFile:   "after",
		Context:  3,
	})
	if err != nil {
		return ""
	}

	return strings.TrimRight(text, "\n")
}
