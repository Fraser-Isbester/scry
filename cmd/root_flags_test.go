// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package cmd

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFleetFlagsParsing(t *testing.T) {
	uu := map[string]struct {
		args     []string
		contexts []string
		fleet    string
	}{
		"none": {contexts: []string{}},
		"repeatable-and-comma": {
			args:     []string{"--contexts", "a,b", "--contexts", "c"},
			contexts: []string{"a", "b", "c"},
		},
		"fleet": {
			args:     []string{"--fleet", "prod"},
			contexts: []string{},
			fleet:    "prod",
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			// Build a private command so the global one isn't polluted.
			oldFlags, oldRoot := bosunFlags, rootCmd
			defer func() { bosunFlags, rootCmd = oldFlags, oldRoot }()
			bosunFlags = config.NewFlags()
			rootCmd = &cobra.Command{Use: "bosun", Run: func(*cobra.Command, []string) {}}
			initBosunFlags()

			rootCmd.SetArgs(u.args)
			require.NoError(t, rootCmd.Execute())
			if len(u.contexts) == 0 {
				assert.Empty(t, *bosunFlags.Contexts)
			} else {
				assert.Equal(t, u.contexts, *bosunFlags.Contexts)
			}
			assert.Equal(t, u.fleet, *bosunFlags.Fleet)
		})
	}
}
