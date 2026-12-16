// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"encoding/base64"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// newHidden lists the new values of a change that the gatekeeper is not shown,
// and whether the user typed each. The values are compared here, where they are
// known: only the answer leaves.
func (e *effect) newHidden(obj string, said []string) []HiddenValue {
	var out []HiddenValue
	secret := e.after.GetKind() == kindSecret
	walkHidden("", asAny(content(e.live, e.status)), content(e.after, e.status), e.masked(e.after, false), func(path, v string) {
		forms := []string{v}
		if secret && strings.HasPrefix(path, "data.") {
			if raw, err := base64.StdEncoding.DecodeString(v); err == nil {
				forms = append(forms, string(raw))
			}
		}
		out = append(out, HiddenValue{Path: scrubText(obj + ": " + path), Typed: typed(said, forms)})
	})

	return out
}

// walkHidden calls f with each text of b that is not in a and not shown as it is.
func walkHidden(path string, a, b, shown any, f func(path, v string)) {
	switch t := b.(type) {
	case map[string]any:
		was, _ := a.(map[string]any)
		as, _ := shown.(map[string]any)
		for _, k := range keysOf(t, nil) {
			walkHidden(joinPath(path, k), was[k], t[k], as[k], f)
		}
	case []any:
		was, _ := a.([]any)
		as, _ := shown.([]any)
		for i := range t {
			var w, s any
			if i < len(was) {
				w = was[i]
			}
			if i < len(as) {
				s = as[i]
			}
			walkHidden(path+"["+strconv.Itoa(i)+"]", w, t[i], s, f)
		}
	case string:
		if a != b && (shown != b || scrubbed(path, t)) {
			f(path, t)
		}
	}
}

// scrubbed tells whether the text of a diff hides a value that the object shows.
func scrubbed(path, v string) bool {
	return asShown(path, v) != asYAML(path, v)
}

// typed tells whether the user typed one of the forms of a value, and not only
// something that holds it: a value cut short must not pass for the one asked for.
func typed(said, forms []string) bool {
	for _, form := range forms {
		if form == "" {
			continue
		}
		for _, text := range said {
			for at := 0; ; {
				i := strings.Index(text[at:], form)
				if i < 0 {
					break
				}
				i += at
				if opens(text[:i]) && closes(text[i+len(form):]) {
					return true
				}
				_, n := utf8.DecodeRuneInString(text[i:])
				at = i + n
			}
		}
	}

	return false
}

// opens tells whether a value can start after a text.
func opens(before string) bool {
	r, _ := utf8.DecodeLastRuneInString(before)

	return before == "" || unicode.IsSpace(r) || strings.ContainsRune("\"'`([{<=:,", r)
}

// closes tells whether a value can end before a text: what follows up to the
// next space may only be what ends a quote or a sentence.
func closes(after string) bool {
	rest := strings.TrimLeft(after, "\"'`)]}>.,;:")
	r, _ := utf8.DecodeRuneInString(rest)

	return rest == "" || unicode.IsSpace(r)
}
