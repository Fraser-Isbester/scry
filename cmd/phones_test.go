// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServeRefusesUnsafePhoneFlags(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for name, f := range map[string]serveFlags{
		"cleartext to the network": {phoneAddr: "0.0.0.0:0"},
		"certificate without key":  {phoneAddr: "127.0.0.1:0", phoneCert: "c.pem"},
		"certificate alone":        {phoneCert: "c.pem", phoneKey: "k.pem"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			f.socketPath, f.sessionsDir = filepath.Join(dir, "s.sock"), filepath.Join(dir, "sessions")
			require.ErrorContains(t, runServe(context.Background(), &f), "--phone-")
		})
	}
}

func TestDevicesCommand(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	run := func(args ...string) (string, error) {
		var buf bytes.Buffer
		c := devicesCmd()
		c.SetOut(&buf)
		c.SetErr(&buf)
		c.SetArgs(args)
		err := c.Execute()
		return buf.String(), err
	}

	got, err := run()
	require.NoError(t, err)
	assert.Contains(t, got, "No phones are paired")

	got, err = run("pair", "--viewer")
	require.NoError(t, err)
	assert.Regexp(t, `Pairing code: [A-Z2-9]{5}-[A-Z2-9]{5}\n`, got)
	assert.Contains(t, got, "viewer")

	home := os.Getenv("XDG_STATE_HOME")
	_, err = run("pair", "--socket", "/tmp/other.sock")
	require.NoError(t, err)
	stores, err := os.ReadDir(filepath.Join(home, "scry", "gateway"))
	require.NoError(t, err)
	assert.Len(t, stores, 2, "daemons do not share their phones")

	_, err = run("revoke", "../../etc")
	require.Error(t, err)
}

// The daemon once started without looking for the config file, so a readOnly in
// it did not reach the agent.
func TestServeHonoursReadOnlyConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SCRY_CONFIG_DIR", dir)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("scry:\n  readOnly: true\n"), 0o600))
	kubeconfig := filepath.Join(dir, "kubeconfig")
	require.NoError(t, os.WriteFile(kubeconfig, []byte(`apiVersion: v1
kind: Config
current-context: prod
contexts: [{name: prod, context: {cluster: prod, user: prod}}]
clusters: [{name: prod, cluster: {server: "http://127.0.0.1:1"}}]
users: [{name: prod, user: {}}]
`), 0o600))
	t.Setenv("KUBECONFIG", kubeconfig)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sock := filepath.Join(dir, "s.sock")
	done := make(chan error, 1)
	go func() {
		done <- runServe(ctx, &serveFlags{socketPath: sock, sessionsDir: filepath.Join(dir, "sessions")})
	}()

	client, err := waitForDaemon(ctx, sock, "", daemonStartTimeout)
	require.NoError(t, err)
	stream, err := client.Fleet().WatchFleetStatus(ctx, &scryv1.WatchFleetStatusRequest{IncludeInitial: true})
	require.NoError(t, err)
	for {
		ev, err := stream.Recv()
		require.NoError(t, err)
		if cc := ev.GetClusters(); len(cc) > 0 {
			assert.Equal(t, "prod", cc[0].GetContext())
			assert.True(t, cc[0].GetReadOnly())
			break
		}
	}
	require.NoError(t, client.Close())
	cancel()
	require.NoError(t, <-done)
}

func TestServeRefusesAnUnreadableKubeconfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SCRY_CONFIG_DIR", dir)
	kubeconfig := filepath.Join(dir, "kubeconfig")
	require.NoError(t, os.WriteFile(kubeconfig, []byte("contexts: ["), 0o600))
	t.Setenv("KUBECONFIG", kubeconfig)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := runServe(ctx, &serveFlags{socketPath: filepath.Join(dir, "s.sock"), sessionsDir: filepath.Join(dir, "sessions")})
	require.ErrorContains(t, err, "kubeconfig")
}
