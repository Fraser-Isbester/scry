// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package provider

import (
	"context"
	"encoding/json"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/config"
)

// checkTokens is the output limit of an access check.
const checkTokens = 16

// Key reads the credential of a configuration, blank if it needs none.
func Key(ctx context.Context, cfg *config.Agent) (string, error) {
	return (&keySource{cfg: cfg}).get(ctx)
}

// Check tells whether the model of a configuration can be used: nil once it
// starts to answer a minimal request. The request takes the path conversations
// take, with a tool, because an endpoint may list a model, or count its tokens,
// and still refuse to run it. It is sent once, without retries.
func Check(ctx context.Context, cfg *config.Agent) error {
	c := *cfg
	if err := c.Validate(); err != nil {
		return err
	}
	b, err := newBase(&c, nil)
	if err != nil {
		return err
	}
	b.retries = 0
	p, err := b.provider()
	if err != nil {
		return err
	}
	s, err := p.Stream(ctx, agent.Request{
		Messages:  []agent.Message{{Role: agent.RoleUser, Blocks: []agent.Block{{Kind: agent.BlockText, Text: "hi"}}}},
		Tools:     []agent.ToolSpec{{Name: "noop", Description: "Does nothing.", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}},
		MaxTokens: checkTokens,
	})
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	_, err = s.Recv()

	return err
}
