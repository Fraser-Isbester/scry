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

// nameArgs are the slash commands whose argument is a context, and so is completed.
var nameArgs = []string{"/trust ", "/untrust "}

// wordMatch returns the last word of text and the first of words it begins,
// whatever its case. A slash command, but for the context of nameArgs, a word
// shorter than wordMin or one already whole matches nothing.
func wordMatch(words []string, text string) (word, name string) {
	if text == "" {
		return "", ""
	}
	if strings.HasPrefix(text, "/") && !slices.ContainsFunc(nameArgs, func(a string) bool {
		return strings.HasPrefix(strings.ToLower(text), a)
	}) {
		return "", ""
	}
	if r, _ := utf8.DecodeLastRuneInString(text); wordStop(r) {
		return "", ""
	}
	w := text
	if i := strings.LastIndexFunc(text, wordStop); i >= 0 {
		_, size := utf8.DecodeRuneInString(text[i:])
		w = text[i+size:]
	}
	if utf8.RuneCountInString(w) < wordMin {
		return "", ""
	}
	for _, c := range words {
		if len(c) > len(w) && utf8.ValidString(c[:len(w)]) && strings.EqualFold(c[:len(w)], w) {
			return w, c
		}
	}

	return "", ""
}

// wordGhost returns what is shown after the cursor: the rest of the name the
// last word of text begins.
func wordGhost(words []string, text string) string {
	w, n := wordMatch(words, text)

	return n[len(w):]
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

// agentWords gathers the names the input completes: the fleet's contexts and
// aliases, the fleets and the namespaces, and hands them to done on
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
	// Not the resource aliases: they are words of every sentence, help,
	// user, watch and status among them, and the agent knows the kinds.
	local = append(local, a.fleetNames()...)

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
