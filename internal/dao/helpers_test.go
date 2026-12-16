// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package dao

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestContinuousRanges(t *testing.T) {
	tests := []struct {
		Indexes []int
		Ranges  [][]int
	}{
		{
			Indexes: []int{0},
			Ranges:  [][]int{{0, 1}},
		},
		{
			Indexes: []int{1},
			Ranges:  [][]int{{1, 2}},
		},
		{
			Indexes: []int{0, 1, 2},
			Ranges:  [][]int{{0, 3}},
		},
		{
			Indexes: []int{4, 5, 6},
			Ranges:  [][]int{{4, 7}},
		},
		{
			Indexes: []int{0, 2, 4, 5, 6},
			Ranges:  [][]int{{0, 1}, {2, 3}, {4, 7}},
		},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.Ranges, ContinuousRanges(tt.Indexes))
	}
}
