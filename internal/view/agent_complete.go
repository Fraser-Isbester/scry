// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/ui"
)

const (
	// wordMin is the fewest runes of a word that are completed. Fewer would
	// ghost a name after most words of a sentence.
	wordMin = 3
	// wordsEvery is how old the names may get before typing fetches them again.
	wordsEvery = 30 * time.Second
)

// wordStop reports whether r ends a word that could be a name: a name may
// follow a quote, a bracket or a comma as well as a space.
func wordStop(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("\"'`(,", r)
}

// wordGhost returns what Tab adds to text: the rest of the first of words that
// the last word of text begins, whatever its case. A slash command, a word
// shorter than wordMin or one already whole gets nothing.
func wordGhost(words []string, text string) string {
	if text == "" || strings.HasPrefix(text, "/") {
		return ""
	}
	if r, _ := utf8.DecodeLastRuneInString(text); wordStop(r) {
		return ""
	}
	w := text
	if i := strings.LastIndexFunc(text, wordStop); i >= 0 {
		_, size := utf8.DecodeRuneInString(text[i:])
		w = text[i+size:]
	}
	if utf8.RuneCountInString(w) < wordMin {
		return ""
	}
	for _, c := range words {
		if len(c) > len(w) && utf8.ValidString(c[:len(w)]) && strings.EqualFold(c[:len(w)], w) {
			return c[len(w):]
		}
	}

	return ""
}

// completionWords merges lists of names into what wordGhost takes: each once,
// the shortest first so that a prefix ghosts the nearest name. A name that
// could not be typed as one word, or that holds what a terminal would act on,
// is left out: names come from kubeconfigs and clusters, not from bosun. The
// ghost is drawn as it is, so tview markup in a name is only text.
func completionWords(lists ...[]string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, l := range lists {
		for _, n := range l {
			if utf8.RuneCountInString(n) <= wordMin || ui.PlainText(n) != n || strings.IndexFunc(n, func(r rune) bool {
				return wordStop(r) || unicode.IsControl(r)
			}) >= 0 {
				continue
			}
			if _, ok := seen[n]; ok {
				continue
			}
			seen[n] = struct{}{}
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	})

	return out
}

// agentWords gathers the names the input completes and hands them to done on
// the UI goroutine. What the config knows is read here, on the UI goroutine;
// the namespaces of the ready clusters are asked for off it, from the cache
// the command prompt fills, so a keystroke never waits on a cluster.
func (a *App) agentWords(done func([]string)) {
	sel := a.currentSelection()
	local := slices.Clone(sel.Contexts)
	for _, c := range sel.Contexts {
		if al := sel.Aliases[c]; al != "" {
			local = append(local, al)
		}
	}
	local = append(local, a.fleetNames()...)
	if a.command != nil && a.command.alias != nil {
		for k := range a.command.alias.Alias {
			local = append(local, k)
		}
	}

	var conns []client.Connection
	switch {
	case a.fleet != nil:
		for _, s := range a.fleet.Ready() {
			if c := s.Conn(); c != nil {
				conns = append(conns, c)
			}
		}
	case a.factory != nil && a.factory.Client() != nil:
		conns = append(conns, a.factory.Client())
	}

	go func() {
		var nss []string
		for _, c := range conns {
			nn, err := c.ValidNamespaceNames()
			if err != nil {
				continue
			}
			for n := range nn {
				nss = append(nss, n)
			}
		}
		ww := completionWords(local, nss)
		a.agentQ(func() { done(ww) })
	}()
}

// refreshWords fetches the names to complete again, when they are old and
// no fetch is under way.
func (p *agentPanel) refreshWords() {
	if p.host.words == nil || p.wordsBusy {
		return
	}
	now := p.in.clock()
	if !p.wordsAt.IsZero() && now.Sub(p.wordsAt) < wordsEvery {
		return
	}
	p.wordsBusy, p.wordsAt = true, now
	p.host.words(func(ww []string) {
		p.in.words, p.wordsBusy = ww, false
	})
}
