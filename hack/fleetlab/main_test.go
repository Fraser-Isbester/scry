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
	assert.Contains(t, banner, "BOSUN_CONFIG_DIR=")
	assert.Contains(t, banner, "BOSUN_LOGS_DIR=")
	assert.Contains(t, banner, "bosun --kubeconfig "+sess.kubeconfig+" --contexts alpha,bravo,charlie")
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
	assert.Contains(t, cfg, "bosun:\n")
	assert.Contains(t, cfg, "gpu-sim:\n")
	assert.Contains(t, cfg, "nvl72-east")
	assert.Contains(t, cfg, "gke-infer-west")
	assert.Contains(t, cfg, "eks-train-eu")

	banner := out.String()
	assert.Contains(t, banner, "Bosun Multi-Cluster GPU + vLLM Simulator")
	assert.Contains(t, banner, "BOSUN_CONFIG_DIR=")
	assert.Contains(t, banner, "BOSUN_LOGS_DIR=")
	assert.Contains(t, banner, "bosun --kubeconfig "+sess.kubeconfig+" --fleet gpu-sim -c gpu")
}
