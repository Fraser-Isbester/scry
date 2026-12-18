// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/dao"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/fraser-isbester/bosun/internal/view/cmd"
)

const (
	ageCol    = "AGE"
	nameCol   = "NAME"
	statusCol = "STATUS"
	cpuCol    = "CPU"
	memCol    = "MEM"
)

type (
	// EnvFunc represent the current view exposed environment. It fails if the
	// cluster the selected row belongs to can't be resolved: an environment
	// never mixes the identity of one cluster with the row of another.
	EnvFunc func() (Env, error)

	// EnterFunc represents an enter key action.
	EnterFunc func(app *App, model ui.Tabular, gvr *client.GVR, path string)

	// LogOptionsFunc returns the log options of a row path.
	LogOptionsFunc func(path string, prev bool) (*dao.LogOptions, error)

	// ContextFunc enhances a given context.
	ContextFunc func(context.Context) context.Context

	// BindKeysFunc adds new menu actions.
	BindKeysFunc func(*ui.KeyActions)
)

// Viewer represents a component viewer.
type Viewer interface {
	model.Component

	// Actions returns active menu bindings.
	Actions() *ui.KeyActions

	// App returns an app handle.
	App() *App

	// Refresh updates the viewer
	Refresh()
}

// TableViewer represents a tabular viewer.
type TableViewer interface {
	Viewer

	// GetTable returns a table component.
	GetTable() *Table
}

// ResourceViewer represents a generic resource viewer.
type ResourceViewer interface {
	TableViewer

	// SetEnvFn sets a function to pull viewer env vars for plugins.
	SetEnvFn(EnvFunc)

	// GVR returns a resource descriptor.
	GVR() *client.GVR

	// SetContextFn provision a custom context.
	SetContextFn(ContextFunc)

	// GetContextFn retrieves the current context function.
	GetContextFn() ContextFunc

	// AddBindKeysFn provision additional key bindings.
	AddBindKeysFn(BindKeysFunc)

	// SetInstance sets a parent FQN
	SetInstance(string)

	// SetOwnNamespace has the view list in a namespace of its own, leaving the
	// active namespace, which the user alone switches, as it is.
	SetOwnNamespace(string)

	// SwitchNamespace updates the viewer to list resources in ns and refreshes it.
	SwitchNamespace(string)

	// SetCommand sets the current command.
	SetCommand(*cmd.Interpreter)
}

// ViewerFunc returns a viewer matching a given gvr.
type ViewerFunc func(*client.GVR) ResourceViewer

// MetaViewer represents a registered meta viewer.
type MetaViewer struct {
	viewerFn ViewerFunc
	enterFn  EnterFunc
}

// MetaViewers represents a collection of meta viewers.
type MetaViewers map[*client.GVR]MetaViewer
