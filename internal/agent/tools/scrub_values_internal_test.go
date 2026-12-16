// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestScrubValuesRedactsPrivateKeysInLists(t *testing.T) {
	key := "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----"
	v := map[string]any{
		"key":  key,
		"keys": []any{"plain", key, []any{key}},
	}
	scrubValues(v)

	assert.Equal(t, "<redacted: private key>", v["key"])
	keys := v["keys"].([]any)
	assert.Equal(t, "plain", keys[0])
	assert.Equal(t, "<redacted: private key>", keys[1])
	assert.Equal(t, []any{"<redacted: private key>"}, keys[2])
}
