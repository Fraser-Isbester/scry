// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"strings"

	"github.com/pmezard/go-difflib/difflib"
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
}

// preview returns a redacted object as YAML.
func preview(o map[string]any) string {
	raw, err := yaml.Marshal(o)
	if err != nil {
		return ""
	}

	return scrubText(string(raw))
}

// diffObjects shows what a change does to an object, from its redacted states.
// A nil live object is a creation. See effect.show for what redaction hides.
func diffObjects(live, after map[string]any) string {
	if live == nil {
		return "new object:\n" + preview(after)
	}
	text, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A:        difflib.SplitLines(preview(live)),
		B:        difflib.SplitLines(preview(after)),
		FromFile: "live",
		ToFile:   "after",
		Context:  3,
	})
	if err != nil {
		return ""
	}

	return strings.TrimRight(text, "\n")
}
