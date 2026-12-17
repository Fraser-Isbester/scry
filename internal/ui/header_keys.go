// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"regexp"
	"strings"

	"github.com/fraser-isbester/bosun/internal/model"
)

// HeaderKeyCount is the number of keys the header offers for a view.
const HeaderKeyCount = 5

var digitRX = regexp.MustCompile(`^\d$`)

// PickHeaderKeys resolves the keys a view names, in its order, against the
// hints it really binds. A name that is not bound is skipped, so a key never
// shows where it does nothing, and nor does a hidden helper that happens to
// share the mnemonic of a key the view could not bind. In a read-only context
// a key that changes something is left out as well, though a view should not
// bind one there.
func PickHeaderKeys(hh model.MenuHints, names []string, readOnly bool) []HeaderKey {
	out := make([]HeaderKey, 0, len(names))
	for _, n := range names {
		for i := range hh {
			h := &hh[i]
			if !strings.EqualFold(h.Mnemonic, n) || h.Description == "" || !h.Visible || (readOnly && h.Dangerous) {
				continue
			}
			out = append(out, headerKey(h))

			break
		}
		if len(out) == HeaderKeyCount {
			break
		}
	}

	return out
}

// FallbackHeaderKeys is for a view that names no keys: its first hints that
// are shown in the menu, without the digits that pick a namespace and without
// what changes or removes something.
func FallbackHeaderKeys(hh model.MenuHints) []HeaderKey {
	out := make([]HeaderKey, 0, HeaderKeyCount)
	for i := range hh {
		h := &hh[i]
		if !h.Visible || h.Dangerous || h.Description == "" || digitRX.MatchString(h.Mnemonic) || h.Mnemonic == "?" {
			continue
		}
		out = append(out, headerKey(h))
		if len(out) == HeaderKeyCount {
			break
		}
	}

	return out
}

// HintKeys writes hints as header keys, as many as the header offers: for
// panels that pin their own.
func HintKeys(hh model.MenuHints) []HeaderKey {
	out := make([]HeaderKey, 0, len(hh))
	for i := range hh {
		if hh[i].Visible && hh[i].Description != "" {
			out = append(out, headerKey(&hh[i]))
		}
	}

	return out
}

func headerKey(h *model.MenuHint) HeaderKey {
	return HeaderKey{Key: ToMnemonic(h.Mnemonic), Label: strings.ToLower(h.Description)}
}
