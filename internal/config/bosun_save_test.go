// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/config/data"
	"github.com/fraser-isbester/bosun/internal/config/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBosunSaveUnreadContext(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	path := filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath("cl-1", "ct-1-2"), data.MainConfigFile)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	original := []byte("legacy:\n  cluster: cl-1\n  readOnly: true\n")
	require.NoError(t, os.WriteFile(path, original, 0o600))

	_, err := cfg.Bosun.ActivateContext("ct-1-2")
	require.Error(t, err)

	err = cfg.Bosun.Save("ct-1-2", "cl-1", true)
	require.Error(t, err)

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, original, got)

	// Repair the file, reload, and verify saving succeeds again.
	repaired := []byte("bosun:\n  cluster: cl-1\n  readOnly: false\n")
	require.NoError(t, os.WriteFile(path, repaired, 0o600))
	require.NoError(t, cfg.Bosun.Reload())
	require.NoError(t, cfg.Bosun.Save("ct-1-2", "cl-1", true))
}

func TestBosunSaveOtherContextConfig(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	_, err := cfg.Bosun.ActivateContext("ct-1-1")
	require.NoError(t, err)

	otherPath := filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath("cl-1", "ct-1-2"), data.MainConfigFile)
	err = cfg.Bosun.Save("ct-1-2", "cl-1", true)
	require.Error(t, err)
	assert.NoFileExists(t, otherPath)

	activePath := filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath("cl-1", "ct-1-1"), data.MainConfigFile)
	require.NoError(t, cfg.Bosun.Save("ct-1-1", "cl-1", true))
	assert.FileExists(t, activePath)
}
