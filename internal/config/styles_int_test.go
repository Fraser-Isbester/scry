// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_newStyle(t *testing.T) {
	s := newStyle()

	assert.Equal(t, Color("#141414"), s.Body.BgColor)
	assert.Equal(t, Color("#e6e6e6"), s.Body.FgColor)
	assert.Equal(t, Color("#72b58e"), s.Frame.Status.NewColor)
	assert.Equal(t, NewStyles().Bosun, s)
}
