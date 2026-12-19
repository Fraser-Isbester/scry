// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package cmd

import (
	"testing"
	"time"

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

func TestRootRegistersServeSubcommandAndDaemonFlags(t *testing.T) {
	serve, _, err := rootCmd.Find([]string{"serve"})
	require.NoError(t, err)
	require.NotNil(t, serve)
	assert.Equal(t, "serve", serve.Name())

	ephemeralFlag := rootCmd.Flags().Lookup("ephemeral")
	require.NotNil(t, ephemeralFlag)
	assert.Equal(t, "false", ephemeralFlag.DefValue)

	socketFlag := rootCmd.Flags().Lookup("socket")
	require.NotNil(t, socketFlag)
	assert.Equal(t, "", socketFlag.DefValue)

	sessionsDirFlag := rootCmd.Flags().Lookup("sessions-dir")
	require.NotNil(t, sessionsDirFlag)
	assert.Equal(t, "", sessionsDirFlag.DefValue)

	workspaceFlag := rootCmd.Flags().Lookup("workspace")
	require.NotNil(t, workspaceFlag)
	assert.Equal(t, defaultWorkspaceName, workspaceFlag.DefValue)

	idleFlag := rootCmd.Flags().Lookup("idle-timeout")
	require.NotNil(t, idleFlag)
	assert.Equal(t, defaultIdleTimeout.String(), idleFlag.DefValue)
}

func TestDaemonFlagsParsingAndEnv(t *testing.T) {
	uu := map[string]struct {
		env  string
		args []string
		want DaemonOptions
	}{
		"defaults": {
			want: DaemonOptions{
				IdleTimeout: defaultIdleTimeout,
				Workspace:   defaultWorkspaceName,
			},
		},
		"explicit-flags": {
			args: []string{
				"--ephemeral",
				"--socket", "/tmp/custom.sock",
				"--sessions-dir", "/tmp/custom-sessions",
				"--workspace", "prod-ops",
				"--idle-timeout", "5m",
			},
			want: DaemonOptions{
				Ephemeral:   true,
				SocketPath:  "/tmp/custom.sock",
				SessionsDir: "/tmp/custom-sessions",
				Workspace:   "prod-ops",
				IdleTimeout: 5 * time.Minute,
			},
		},
		"env-ephemeral": {
			env: "1",
			want: DaemonOptions{
				Ephemeral:   true,
				IdleTimeout: defaultIdleTimeout,
				Workspace:   defaultWorkspaceName,
			},
		},
		"explicit-false-overrides-env": {
			env:  "1",
			args: []string{"--ephemeral=false"},
			want: DaemonOptions{
				Ephemeral:   false,
				IdleTimeout: defaultIdleTimeout,
				Workspace:   defaultWorkspaceName,
			},
		},
		"empty-workspace-falls-back-to-default": {
			args: []string{"--workspace", ""},
			want: DaemonOptions{
				IdleTimeout: defaultIdleTimeout,
				Workspace:   defaultWorkspaceName,
			},
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			t.Setenv(envBosunEphemeral, u.env)

			oldDaemon, oldRoot := daemonFlags, rootCmd
			defer func() { daemonFlags, rootCmd = oldDaemon, oldRoot }()

			var resolved DaemonOptions
			rootCmd = &cobra.Command{
				Use: "bosun",
				Run: func(c *cobra.Command, _ []string) {
					resolved = resolveDaemonOptions(c, daemonFlags)
				},
			}
			initDaemonFlags()

			rootCmd.SetArgs(u.args)
			require.NoError(t, rootCmd.Execute())
			assert.Equal(t, u.want, resolved)
		})
	}
}
