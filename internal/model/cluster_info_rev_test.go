// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLatestRev(t *testing.T) {
	uu := map[string]struct {
		listing string
		want    string
		err     bool
	}{
		"newest of this tool": {
			listing: `[{"tag_name":"bosun-v0.2.0"},{"tag_name":"bosun-v0.1.0"}]`,
			want:    "v0.2.0",
		},
		"other tools of the tap are passed over": {
			listing: `[{"tag_name":"other-v9.0.0"},{"tag_name":"v3.0.0"},{"tag_name":"bosun-v0.1.0"}]`,
			want:    "v0.1.0",
		},
		"drafts and pre-releases are passed over": {
			listing: `[{"tag_name":"bosun-v0.3.0","draft":true},{"tag_name":"bosun-v0.2.0-rc.1","prerelease":true},{"tag_name":"bosun-v0.1.0"}]`,
			want:    "v0.1.0",
		},
		"none of this tool": {
			listing: `[{"tag_name":"other-v1.0.0"}]`,
			err:     true,
		},
		"no releases": {
			listing: `[]`,
			err:     true,
		},
		"not a listing": {
			listing: `{"message":"Not Found"}`,
			err:     true,
		},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			v, err := latestRev([]byte(u.listing))
			if u.err {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, u.want, v)
		})
	}
}
