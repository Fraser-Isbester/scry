// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_newStyle(t *testing.T) {
	s := newStyle()

	assert.Equal(t, Color("#0b2034"), s.Body.BgColor)
	assert.Equal(t, Color("#f0f4f8"), s.Body.FgColor)
	assert.Equal(t, Color("#34c8da"), s.Frame.Status.NewColor)
	assert.Equal(t, NewStyles().Bosun, s)
}
