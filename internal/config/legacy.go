// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/adrg/xdg"
	"github.com/fraser-isbester/bosun/internal/config/data"
	"github.com/fraser-isbester/bosun/internal/slogs"
)

// legacyAppName is the directory name earlier releases used under the XDG
// config and data homes.
const legacyAppName = "k9s"

// copyLegacyDirs seeds the bosun config and data dirs from the ones the
// previous app name left behind. It never fails: a partial copy only costs the
// user some settings, so problems are logged and startup goes on.
func copyLegacyDirs() {
	if isEnvSet(EnvConfigDir) {
		return
	}
	copyLegacyDirsFrom(xdg.ConfigHome, xdg.DataHome)
}

func copyLegacyDirsFrom(configHome, dataHome string) {
	// Each dir is seeded on its own: the marker is what the new app creates
	// first in it, so its absence means the dir was never set up.
	for _, d := range []struct{ home, marker string }{
		{configHome, data.MainConfigFile},
		{dataHome, "clusters"},
	} {
		from := filepath.Join(d.home, legacyAppName)
		to := filepath.Join(d.home, AppName)
		if _, err := os.Lstat(filepath.Join(to, d.marker)); err == nil {
			continue
		}
		n, err := copyLegacyTree(from, to)
		if err != nil {
			slog.Warn("Unable to copy legacy configuration",
				slogs.Dir, from,
				slogs.Path, to,
				slogs.Count, n,
				slogs.Error, err,
			)
			continue
		}
		if n > 0 {
			slog.Info("Copied legacy configuration", slogs.Dir, from, slogs.Path, to, slogs.Count, n)
		}
	}
}

// copyLegacyTree copies the regular files under from into to and reports how
// many it wrote. from is only read. Symlinks and other special files are
// skipped, existing files in to are kept, and screen dumps and logs are left
// out as they are state, not configuration.
func copyLegacyTree(from, to string) (int, error) {
	root, err := os.Lstat(from)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	if !root.IsDir() {
		return 0, nil
	}

	var n int
	err = filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return mkdirLike(to, root)
		}
		if (d.IsDir() && d.Name() == "screen-dumps") || strings.HasSuffix(d.Name(), ".log") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return mkdirLike(filepath.Join(to, rel), info)
		case d.Type().IsRegular():
			copied, err := copyFileNoClobber(path, filepath.Join(to, rel), info.Mode().Perm())
			if copied {
				n++
			}
			return err
		}

		return nil
	})
	if err != nil {
		return n, fmt.Errorf("copy %q to %q: %w", from, to, err)
	}

	return n, nil
}

func mkdirLike(dir string, src fs.FileInfo) error {
	return os.MkdirAll(dir, src.Mode().Perm()|0o700)
}

func copyFileNoClobber(from, to string, mode fs.FileMode) (bool, error) {
	in, err := os.Open(from)
	if err != nil {
		return false, err
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return false, nil
		}
		return false, err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return false, err
	}
	if err := out.Close(); err != nil {
		return false, err
	}
	// The create mode is masked by the umask.
	return true, os.Chmod(to, mode)
}
