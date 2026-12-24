// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build !js

package config

import (
	"errors"
	"log/slog"

	"github.com/fraser-isbester/scry/internal/slogs"
	"github.com/karrick/godirwalk"
)

func walkPluginDir(dir string, onFile func(string) error) error {
	var errs error
	errs = errors.Join(errs, godirwalk.Walk(dir, &godirwalk.Options{
		FollowSymbolicLinks: true,
		Callback: func(path string, de *godirwalk.Dirent) error {
			if de.IsDir() || !isYamlFile(de.Name()) {
				return nil
			}
			errs = errors.Join(errs, onFile(path))
			return nil
		},
		ErrorCallback: func(osPathname string, err error) godirwalk.ErrorAction {
			slog.Warn("Unable to read plugin dir entry, skipping", slogs.Path, osPathname, slogs.Error, err)
			return godirwalk.SkipNode
		},
	}))

	return errs
}
