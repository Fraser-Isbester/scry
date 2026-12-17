// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fleetgroup

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRowKeyRoundTrip(t *testing.T) {
	sk := SingleRowKey("east", "default", "web")
	assert.Equal(t, "default/web", sk.FQN())
	assert.Equal(t, sk, ParseRowKey(sk.String()))

	gk := GroupRowKey("default", "web")
	assert.Equal(t, "default/web", gk.FQN())
	assert.Equal(t, gk, ParseRowKey(gk.String()))

	plain := ParseRowKey("kube-system/coredns")
	assert.Empty(t, plain.Cluster)
	assert.Equal(t, "kube-system", plain.NS)
	assert.Equal(t, "coredns", plain.Name)
}
