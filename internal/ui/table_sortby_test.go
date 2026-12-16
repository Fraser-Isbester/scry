// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/model1"
	"github.com/stretchr/testify/assert"
)

func TestSortByIsManualAndKeepsTheOrderWhenAskedAgain(t *testing.T) {
	v := NewTable(client.NewGVR("fred"))

	v.SortBy("REACH", true)
	assert.True(t, v.getMSort(), "a view default must not take the sort back")
	assert.Equal(t, model1.SortColumn{Name: "REACH", ASC: true}, v.getSortCol())

	v.SortBy("REACH", true)
	assert.True(t, v.getSortCol().ASC, "asking again must not flip the order")
}
