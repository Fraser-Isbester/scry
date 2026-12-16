// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"

	"github.com/fraser-isbester/bosun/internal/config/data"
	"github.com/fraser-isbester/bosun/internal/config/json"
	"github.com/fraser-isbester/bosun/internal/slogs"
	"gopkg.in/yaml.v3"
)

// HotKeys is a collection of hotkeys.
type HotKeys struct {
	HotKey map[string]HotKey `yaml:"hotKeys"`
}

// HotKey describes a Bosun hotkey.
type HotKey struct {
	ShortCut    string `yaml:"shortCut"`
	Override    bool   `yaml:"override"`
	Description string `yaml:"description"`
	Command     string `yaml:"command"`
	KeepHistory bool   `yaml:"keepHistory"`
}

// NewHotKeys returns an empty set of hotkeys.
func NewHotKeys() HotKeys {
	return HotKeys{
		HotKey: make(map[string]HotKey),
	}
}

// Load reads the global hotkeys file, then the context one.
func (h HotKeys) Load(path string) error {
	if err := h.LoadHotKeys(AppHotKeysFile); err != nil {
		return err
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return h.LoadHotKeys(path)
}

// LoadHotKeys merges the hotkeys of a file.
func (h HotKeys) LoadHotKeys(path string) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	bb, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := data.JSONValidator.Validate(json.HotkeysSchema, bb); err != nil {
		slog.Warn("Validation failed. Please update your config and restart.",
			slogs.Path, path,
			slogs.Error, err,
		)
	}

	var hh HotKeys
	if err := yaml.Unmarshal(bb, &hh); err != nil {
		return err
	}
	for k, v := range hh.HotKey {
		h.HotKey[k] = v
	}

	return nil
}
