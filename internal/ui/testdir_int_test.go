// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"fmt"
	"os"
	"path/filepath"
)

// testDir is the directory of the files these tests write, see the external
// tests.
var testDir = filepath.Join(os.TempDir(), fmt.Sprintf("bosun-test-%d", os.Getpid()))
