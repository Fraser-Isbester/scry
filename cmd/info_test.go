// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package cmd

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
)

func Test_getScreenDumpDirForInfo(t *testing.T) {
	tests := map[string]struct {
		bosunConfigFile       string
		expectedScreenDumpDir string
	}{
		"withBosunConfigFile": {
			bosunConfigFile:       "testdata/bosun.yaml",
			expectedScreenDumpDir: "/tmp",
		},
		"withEmptyBosunConfigFile": {
			bosunConfigFile:       "",
			expectedScreenDumpDir: config.AppDumpsDir,
		},
		"withInvalidBosunConfigFilePath": {
			bosunConfigFile:       "invalid",
			expectedScreenDumpDir: config.AppDumpsDir,
		},
		"withScreenDumpDirEmptyInBosunConfigFile": {
			bosunConfigFile:       "testdata/bosun1.yaml",
			expectedScreenDumpDir: config.AppDumpsDir,
		},
	}
	for k := range tests {
		u := tests[k]
		t.Run(k, func(t *testing.T) {
			initBosunConfigFile := config.AppConfigFile
			config.AppConfigFile = u.bosunConfigFile

			assert.Equal(t, u.expectedScreenDumpDir, getScreenDumpDirForInfo())

			config.AppConfigFile = initBosunConfigFile
		})
	}
}
