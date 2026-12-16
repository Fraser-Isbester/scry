// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
)

func TestWordGhost(t *testing.T) {
	words := completionWords([]string{"production", "prod-use1", "kube-system", "Staging-EU"})
	for name, u := range map[string]struct{ text, want string }{
		"empty":                  {"", ""},
		"the nearest name":       {"scale api on pro", "d-use1"},
		"a longer prefix":        {"scale api on produ", "ction"},
		"whatever the case":      {"logs in KUBE-s", "ystem"},
		"its own case":           {"on stag", "ing-EU"},
		"too short to guess":     {"on pr", ""},
		"already whole":          {"on production", ""},
		"after a space":          {"on prod ", ""},
		"no name begins so":      {"why is api down", ""},
		"after a quote":          {`in "kube-sy`, "stem"},
		"after a comma":          {"on prod-use1,produ", "ction"},
		"a slash command":        {"/mode prod", ""},
		"the context to trust":   {"/trust pro", "d-use1"},
		"the context to untrust": {"/UNTRUST kube", "-system"},
		"a command being typed":  {"/trus", ""},
		"on the last line":       {"first line\nthen kube", "-system"},
		"a word, not a sentence": {"kube-system and prod", "-use1"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, u.want, wordGhost(words, u.text))
		})
	}
}

func TestCompletionWordsLeaveOutWhatCannotBeTyped(t *testing.T) {
	got := completionWords(
		[]string{"prod-use1", "prod", "prod-use1", "abc"},
		[]string{"esc\x1b[2Jape", "two words", "tab\there", "bell\a", "rtl\u202ename", "kube-system"},
	)
	assert.Equal(t, []string{"prod", "prod-use1", "kube-system"}, got, "once each, shortest first, nothing a user could not type or a terminal would act on")
}

func TestPanelGhostsANameAndTabTakesIt(t *testing.T) {
	var fetches int
	e := newPanelEnv(t, func(h *agentHost) {
		h.words = func(done func([]string)) {
			fetches++
			done(completionWords([]string{"prod-use1", "kube-system", "Staging-EU"}))
		}
	})
	e.typ("restart api in kube-sy")
	assert.Contains(t, joined(e.screen(80, 12)), "❯ restart api in kube-system", "the rest is shown after the cursor")
	assert.Equal(t, "restart api in kube-sy", e.p.in.Text(), "shown, not typed")

	e.key(tcell.KeyTab)
	assert.Equal(t, "restart api in kube-system", e.p.in.Text())

	e.typ(" on prod")
	e.key(tcell.KeyRight)
	assert.Equal(t, "restart api in kube-system on prod-use1", e.p.in.Text(), "Right at the end takes it too")

	e.typ(" STAG")
	e.key(tcell.KeyTab)
	assert.Equal(t, "restart api in kube-system on prod-use1 Staging-EU", e.p.in.Text(), "the name as it is spelled, not as it was typed")

	e.typ(" kub")
	e.key(tcell.KeyEnter)
	assert.Equal(t, []string{"restart api in kube-system on prod-use1 Staging-EU kub"}, e.conv.Submitted(), "Enter sends what was typed, never the ghost")
	assert.LessOrEqual(t, fetches, 3, "the names are not fetched on every key")
}

func TestPanelTabWithNothingToCompleteIndents(t *testing.T) {
	e := newPanelEnv(t, func(h *agentHost) {
		h.words = func(done func([]string)) { done(completionWords([]string{"kube-system"})) }
	})
	e.typ("why")
	e.key(tcell.KeyTab)
	assert.Equal(t, "why    ", e.p.in.Text())
}

func TestPanelGhostsNoNameMidText(t *testing.T) {
	e := newPanelEnv(t, func(h *agentHost) {
		h.words = func(done func([]string)) { done(completionWords([]string{"kube-system"})) }
	})
	e.typ("kub here")
	for range len(" here") {
		e.key(tcell.KeyLeft)
	}
	assert.Empty(t, e.p.in.ghostWord(), "only at the end of the text")
}

func TestTheAppOffersItsFleetsNames(t *testing.T) {
	e := newWireEnv(t, true)
	e.app.Config.SetFleetSelection(config.FleetSelection{
		Contexts: []string{"gke_prod_us-east1_api", "gke_prod_eu-west1_api"},
		Current:  "gke_prod_us-east1_api",
		Aliases:  map[string]string{"gke_prod_us-east1_api": "prod-use1"},
	})
	ch := make(chan func(), 1)
	e.app.agentQueue = func(f func()) { ch <- f }
	var got []string
	e.app.agentWords(func(ww []string) { got = ww })
	(<-ch)()
	for _, want := range []string{"gke_prod_us-east1_api", "gke_prod_eu-west1_api", "prod-use1"} {
		assert.Contains(t, got, want)
	}
	assert.Equal(t, "e1", wordGhost(got, "restart api on prod-us"), "an alias completes like a context")
}
