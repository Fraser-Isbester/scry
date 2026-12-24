// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js

package config

import (
	"errors"
	"io/fs"
	"path/filepath"
)

func walkPluginDir(dir string, onFile func(string) error) error {
	var errs error
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isYamlFile(d.Name()) {
			return nil
		}
		errs = errors.Join(errs, onFile(path))
		return nil
	})
	return errs
}
