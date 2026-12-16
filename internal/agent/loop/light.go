// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package loop

import (
	"context"
	"log/slog"
	"sync"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/provider"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/slogs"
)

// lightModel is the model the gatekeeper runs on: a light one at the endpoint
// of the conversation, else the conversation's own.
type lightModel struct {
	ctx    context.Context
	cancel context.CancelFunc

	mx   sync.Mutex
	cfg  *config.Agent
	own  agent.Provider
	find func(context.Context) (string, error)
	got  agent.Provider
	gen  int
}

func newLightModel(cfg *config.Agent, own agent.Provider, find func(context.Context) (string, error)) *lightModel {
	ctx, cancel := context.WithCancel(context.Background())

	return &lightModel{cfg: cfg, own: own, find: find, ctx: ctx, cancel: cancel}
}

// switchTo moves the gatekeeper to a new provider and light-model finder.
func (l *lightModel) switchTo(cfg *config.Agent, own agent.Provider, find func(context.Context) (string, error)) {
	l.mx.Lock()
	l.cfg, l.own, l.find = cfg, own, find
	l.got = nil
	l.gen++
	l.mx.Unlock()
}

// warm looks the model up in the background, for the first decision not to wait.
func (l *lightModel) warm() {
	go func() { _, _ = l.provider(l.ctx) }()
}

func (l *lightModel) close() { l.cancel() }

// provider returns the model, looking it up the first time. A lookup that fails
// is tried again the next time: who finds models remembers failures for a while.
func (l *lightModel) provider(ctx context.Context) (agent.Provider, error) {
	l.mx.Lock()
	got, own, find, cfg, gen := l.got, l.own, l.find, l.cfg, l.gen
	l.mx.Unlock()
	if got != nil {
		return got, nil
	}
	if find == nil {
		return own, nil
	}
	id, err := find(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		slog.Warn("No light model for the agent's gatekeeper: using the conversation's", slogs.Error, agent.ErrorKind(err))

		return own, nil
	}
	p := own
	if id != "" && cfg != nil && id != cfg.Model {
		cp := *cfg
		cp.Model = id
		if p, err = provider.New(&cp, nil); err != nil {
			return nil, err
		}
	}
	l.mx.Lock()
	if l.gen == gen {
		l.got = p
	}
	l.mx.Unlock()

	return p, nil
}
