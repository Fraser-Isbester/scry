// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveYAMLReportsOpenFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if f, err := os.Create(filepath.Join(dir, "probe")); err == nil {
		_ = f.Close()
		t.Skip("directory is writable despite mode (running as root?)")
	}

	if _, err := saveYAML(dir, "x", "a: b"); err == nil {
		t.Fatal("expected an error saving into an unwritable directory")
	}
}
