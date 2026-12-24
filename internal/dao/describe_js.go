// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js

package dao

import (
	"fmt"

	"github.com/fraser-isbester/scry/internal/client"
)

// Describe returns a summary string in js/wasm builds where kubectl describers are unavailable.
func Describe(_ client.Connection, gvr *client.GVR, path string) (string, error) {
	return fmt.Sprintf("Resource: %s\nPath:     %s\n\n(Press 'y' for full YAML manifest)", gvr.String(), path), nil
}
