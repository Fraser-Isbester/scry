// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js

package dao

import (
	"errors"
	"io"
)

// ToggleCordon is not supported in browser builds.
func (*Node) ToggleCordon(string, bool) error {
	return errors.New("cordon is not supported in browser builds")
}

// Drain is not supported in browser builds.
func (*Node) Drain(string, DrainOptions, io.Writer) error {
	return errors.New("drain is not supported in browser builds")
}
