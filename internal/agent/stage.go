// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package agent

import "context"

// Staged is a call that was planned and waits for a decision. Only the tool
// layer that staged it knows what is in it.
type Staged interface {
	// Staged marks the type.
	Staged()
}

// Stager is a tool set that can plan a call before running it, so that the
// user is asked once about all the changes of a step.
type Stager interface {
	// Stages tells whether a call can be staged. A call that asks nobody need not be.
	Stages(c ToolCall) bool
	// Stage plans a call for which Stages is true. It changes nothing.
	Stage(ctx context.Context, c ToolCall) Staged
}

// Stages tells whether a tool set can stage a call.
func Stages(set ToolSet, c ToolCall) bool {
	s, ok := set.(Stager)

	return ok && s.Stages(c)
}

// Stage plans a call of a tool set that Stages says it can.
func Stage(ctx context.Context, set ToolSet, c ToolCall) Staged {
	return set.(Stager).Stage(ctx, c)
}

// Stages implements Stager.
func (j *joined) Stages(c ToolCall) bool {
	_, byName := j.index()
	o, ok := byName[c.Name]
	c.Name = o.name

	return ok && Stages(o.set, c)
}

// Stage implements Stager.
func (j *joined) Stage(ctx context.Context, c ToolCall) Staged {
	_, byName := j.index()
	o := byName[c.Name]
	c.Name = o.name

	return Stage(ctx, o.set, c)
}
