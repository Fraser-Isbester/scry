// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package cmd

import (
	"testing"

	"github.com/fraser-isbester/scry/internal/config"
	"github.com/stretchr/testify/assert"
)

func Test_getScreenDumpDirForInfo(t *testing.T) {
	tests := map[string]struct {
		scryConfigFile        string
		expectedScreenDumpDir string
	}{
		"withScryConfigFile": {
			scryConfigFile:        "testdata/scry.yaml",
			expectedScreenDumpDir: "/tmp",
		},
		"withEmptyScryConfigFile": {
			scryConfigFile:        "",
			expectedScreenDumpDir: config.AppDumpsDir,
		},
		"withInvalidScryConfigFilePath": {
			scryConfigFile:        "invalid",
			expectedScreenDumpDir: config.AppDumpsDir,
		},
		"withScreenDumpDirEmptyInScryConfigFile": {
			scryConfigFile:        "testdata/scry1.yaml",
			expectedScreenDumpDir: config.AppDumpsDir,
		},
	}
	for k := range tests {
		u := tests[k]
		t.Run(k, func(t *testing.T) {
			initScryConfigFile := config.AppConfigFile
			config.AppConfigFile = u.scryConfigFile

			assert.Equal(t, u.expectedScreenDumpDir, getScreenDumpDirForInfo())

			config.AppConfigFile = initScryConfigFile
		})
	}
}
