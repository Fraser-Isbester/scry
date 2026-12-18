// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package remote

import (
	"context"
	"errors"
	"fmt"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/workspace"
)

var _ agent.Navigator = (*StoreNavigator)(nil)

// StoreNavigator implements agent.Navigator directly against an in-process
// *workspace.Store using the same NavTarget-to-Command translation as
// WorkspaceNavigator.
type StoreNavigator struct {
	store *workspace.Store
}

// NewStoreNavigator returns a StoreNavigator backed by store.
func NewStoreNavigator(store *workspace.Store) *StoreNavigator {
	return &StoreNavigator{store: store}
}

// Navigate implements agent.Navigator by translating target into typed
// workspace.Command inputs and dispatching them to the backing *workspace.Store.
func (n *StoreNavigator) Navigate(ctx context.Context, target *agent.NavTarget) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if n == nil || n.store == nil {
		return errors.New("store navigator: workspace store is nil")
	}

	cmds, err := TranslateNavTarget(target, n.store.Snapshot())
	if err != nil {
		return err
	}

	for _, cmd := range cmds {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if _, _, err := n.store.Dispatch(cmd); err != nil {
			return fmt.Errorf("store navigator: %w", err)
		}
	}

	return nil
}

// WorkspaceContext returns a formatted summary of the store's current ViewState
// and exact legal Capabilities for the <bosun> prompt block.
func (n *StoreNavigator) WorkspaceContext(_ context.Context) string {
	if n == nil || n.store == nil {
		return ""
	}
	return FormatWorkspaceContext(n.store.Snapshot(), n.store.Capabilities())
}
