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
	{keyMetadata, keyResourceVersion},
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
	dropNoise(c)
	raw, err := yaml.Marshal(c.Object)
	if err != nil {
		return ""
	}

	return scrubText(string(raw))
}

// diffObjects shows what a change does to an object, redacted. A nil live
// object is a creation. See showChange for what redaction hides.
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
