// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/agent/discover"
	"github.com/fraser-isbester/bosun/internal/agent/provider"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/fraser-isbester/bosun/internal/ui/dialog"
)

const (
	configCandidate = "config"
	maxReason       = 80
)

// agentListWait is how long the picker waits for a provider. Tests shorten it.
var agentListWait = 5 * time.Second

// catalog is what is known of the models of this run. It is used on the UI
// goroutine; what it returns is safe anywhere.
func (a *App) catalog() *discover.Catalog {
	if a.agentCatalog == nil {
		e := discover.System()
		e.Key, e.Check = provider.Key, provider.Check
		a.agentCatalog = discover.NewCatalog(e)
	}

	return a.agentCatalog
}

// modelEntry is a line of the model picker: a model, or why there is none.
type modelEntry struct {
	cand  *discover.Candidate
	model string
	isDef bool
	err   string
}

func (e *modelEntry) title() string {
	switch {
	case e.err != "":
		return e.cand.Label + " · unavailable: " + shortReason(e.err)
	case e.isDef:
		return e.cand.Label + " · " + e.model + " (default)"
	}

	return e.cand.Label + " · " + e.model
}

func shortReason(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxReason {
		return string(r[:maxReason-1]) + "…"
	}

	return s
}

// agentPickModel lets the user choose among the models of every provider there
// are credentials for. The providers are asked off the UI goroutine.
func (a *App) agentPickModel() {
	if a.agentListing {
		return
	}
	a.agentListing = true
	a.agentFlash(model.FlashInfo, "agent: looking for models…")

	find, list := a.agentFind, a.agentModels
	if find == nil {
		find = func(ctx context.Context) []discover.Candidate { return discover.Find(ctx, discover.System()) }
	}
	if list == nil {
		cat := a.catalog()
		list = func(ctx context.Context, c *discover.Candidate) (discover.Listing, error) {
			return cat.Models(ctx, c, true)
		}
	}
	var own *config.Agent
	if a.Config.Bosun.AgentError() == nil {
		own = a.Config.Bosun.AgentConfig()
	}
	go func() {
		cc := withConfigured(find(context.Background()), own)
		ee := listModels(cc, list)
		a.agentOnUI(func() {
			a.agentListing = false
			a.agentChoose(ee)
		})
	}()
}

// withConfigured puts the endpoint of config.yaml first, in the place of the
// credentials of the environment that are the same.
func withConfigured(cc []discover.Candidate, own *config.Agent) []discover.Candidate {
	if own == nil {
		return cc
	}
	label := configCandidate
	if u, err := url.Parse(endpointOf(own).BaseURL); err == nil && u.Host != "" {
		label = u.Host
	}
	out := []discover.Candidate{{ID: configCandidate, Label: label, Via: "config.yaml", Config: *own}}
	for i := range cc {
		if !sameEndpoint(&cc[i].Config, own) {
			out = append(out, cc[i])
		}
	}

	return out
}

// endpointOf fills in the defaults of a configuration that has no model yet.
func endpointOf(c *config.Agent) *config.Agent {
	cp := *c
	if c.Vertex != nil {
		v := *c.Vertex
		cp.Vertex = &v
	}
	_ = cp.Validate() // a bad section shows when it is used

	return &cp
}

func sameEndpoint(x, y *config.Agent) bool {
	a, b := endpointOf(x), endpointOf(y)

	return a.Provider == b.Provider && strings.TrimRight(a.BaseURL, "/") == strings.TrimRight(b.BaseURL, "/") &&
		a.APIKeyEnv == b.APIKeyEnv && a.APIKeyCommand == b.APIKeyCommand
}

// listModels asks every candidate at once, and gives up on the slow ones.
func listModels(cc []discover.Candidate, list func(context.Context, *discover.Candidate) (discover.Listing, error)) []modelEntry {
	ctx, cancel := context.WithTimeout(context.Background(), agentListWait)
	defer cancel()

	per := make([][]modelEntry, len(cc))
	var wg sync.WaitGroup
	for i := range cc {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := &cc[i]
			l, err := list(ctx, c)
			per[i] = entriesOf(c, l, err)
		}()
	}
	wg.Wait()

	return slices.Concat(per...)
}

func entriesOf(c *discover.Candidate, l discover.Listing, err error) []modelEntry {
	def := l.Default
	if err != nil {
		reason := err.Error()
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "no answer yet"
		}
		// The label is already on the line.
		reason = strings.TrimPrefix(reason, "listing the models of "+c.Label+": ")

		return []modelEntry{{cand: c, err: reason}}
	}
	var out []modelEntry
	if set := c.Config.Model; set != "" {
		def = set
		if !slices.Contains(l.Models, set) {
			out = append(out, modelEntry{cand: c, model: set, isDef: true})
		}
	}
	for _, id := range l.Models {
		out = append(out, modelEntry{cand: c, model: id, isDef: id == def})
	}

	return out
}

// questionOpen tells whether the user is being asked something, such as to
// approve a change. Another question must not cover it or take its keys.
func (a *App) questionOpen() bool {
	return a.Main.HasPage(dialogPage) || dialog.ApprovalOpen(a.Main) ||
		(a.agentPanel != nil && a.agentPanel.pendingApproval != nil)
}

// withOwnSettings puts an endpoint and its model in config.yaml's agent
// section, if there is one: the rest of the section, such as writes: false,
// holds whichever provider is picked.
func (a *App) withOwnSettings(cfg *config.Agent) *config.Agent {
	c := a.Config.Bosun.AgentConfig()
	if c == nil {
		cp := *cfg
		return &cp
	}
	c.Provider, c.Model, c.BaseURL, c.Vertex = cfg.Provider, cfg.Model, cfg.BaseURL, cfg.Vertex
	c.APIKeyEnv, c.APIKeyCommand = cfg.APIKeyEnv, cfg.APIKeyCommand
	c.AuthHeader, c.AuthScheme = cfg.AuthHeader, cfg.AuthScheme
	c.Headers, c.QueryParams, c.MaxTokensParam = cfg.Headers, cfg.QueryParams, cfg.MaxTokensParam

	return c
}

// agentChoose shows the picker. It runs on the UI goroutine.
func (a *App) agentChoose(ee []modelEntry) {
	if len(ee) == 0 {
		msg := "agent: " + agentNoCredentials
		if err := a.Config.Bosun.AgentError(); err != nil {
			msg = err.Error()
		}
		a.agentFlash(model.FlashErr, msg)

		return
	}
	if a.questionOpen() {
		a.agentFlash(model.FlashInfo, "agent: answer the open question first, then type /model again")

		return
	}
	titles := make([]string, 0, len(ee))
	for i := range ee {
		titles = append(titles, tview.Escape(ee[i].title()))
	}
	before := a.GetFocus()
	d := a.Styles.Dialog()
	dialog.ShowSelection(&d, a.Main, "Agent model", titles, func(i int) {
		a.restoreFocus(before)
		if i < 0 || i >= len(ee) {
			return
		}
		e := &ee[i]
		if e.err != "" {
			a.agentFlash(model.FlashErr, "agent: "+e.cand.Label+": "+e.err)

			return
		}
		cfg := e.cand.Config
		cfg.Model = e.model
		a.agentStart(&cfg, e.cand.Label)
	})
	if dlg := a.Main.GetPrimitive(dialogPage); dlg != nil {
		a.SetFocus(dlg)
	}
}
