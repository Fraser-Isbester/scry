// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartFleet(t *testing.T) {
	var out bytes.Buffer
	sess, err := startFleet(t, 3, 5, &out)
	require.NoError(t, err)
	assert.FileExists(t, sess.kubeconfig)
	assert.DirExists(t, sess.configDir)

	banner := out.String()
	assert.Contains(t, banner, "SCRY_CONFIG_DIR=")
	assert.Contains(t, banner, "SCRY_LOGS_DIR=")
	assert.Contains(t, banner, "scry --kubeconfig "+sess.kubeconfig+" --contexts alpha,bravo,charlie")
}

func TestStartShop(t *testing.T) {
	var out bytes.Buffer
	sess, err := startShop(t, time.Now(), &out)
	require.NoError(t, err)

	raw, err := os.ReadFile(filepath.Join(sess.configDir, "config.yaml"))
	require.NoError(t, err)
	assert.Contains(t, string(raw), "contexts: [prod-use1, prod-usw2, prod-euw1, prod-apse2]")
	assert.Contains(t, out.String(), "scry --kubeconfig "+sess.kubeconfig+" --fleet prod -A -c deployments")
}

func TestStartGPU(t *testing.T) {
	var out bytes.Buffer
	sess, err := startGPU(t, time.Now(), &out)
	require.NoError(t, err)
	assert.FileExists(t, sess.kubeconfig)

	cfgPath := filepath.Join(sess.configDir, "config.yaml")
	raw, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	cfg := string(raw)
	assert.Contains(t, cfg, "scry:\n")
	assert.Contains(t, cfg, "gpu-sim:\n")
	assert.Contains(t, cfg, "nvl72-east")
	assert.Contains(t, cfg, "gke-infer-west")
	assert.Contains(t, cfg, "eks-train-eu")

	banner := out.String()
	assert.Contains(t, banner, "Scry Multi-Cluster GPU + vLLM Simulator")
	assert.Contains(t, banner, "SCRY_CONFIG_DIR=")
	assert.Contains(t, banner, "SCRY_LOGS_DIR=")
	assert.Contains(t, banner, "scry --kubeconfig "+sess.kubeconfig+" --fleet gpu-sim -c gpu")
}
