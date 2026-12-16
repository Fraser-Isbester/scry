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
	cfg  *config.Agent
	own  agent.Provider
	find func(context.Context) (string, error)

	ctx    context.Context
	cancel context.CancelFunc

	mx  sync.Mutex
	got agent.Provider
}

func newLightModel(cfg *config.Agent, own agent.Provider, find func(context.Context) (string, error)) *lightModel {
	ctx, cancel := context.WithCancel(context.Background())

	return &lightModel{cfg: cfg, own: own, find: find, ctx: ctx, cancel: cancel}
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
	got := l.got
	l.mx.Unlock()
	if got != nil {
		return got, nil
	}
	if l.find == nil {
		return l.own, nil
	}
	id, err := l.find(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		slog.Warn("No light model for the agent's gatekeeper: using the conversation's", slogs.Error, agent.ErrorKind(err))

		return l.own, nil
	}
	p := l.own
	if id != "" && id != l.cfg.Model {
		cfg := *l.cfg
		cfg.Model = id
		if p, err = provider.New(&cfg, nil); err != nil {
			return nil, err
		}
	}
	l.mx.Lock()
	l.got = p
	l.mx.Unlock()

	return p, nil
}
