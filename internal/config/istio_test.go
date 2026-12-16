// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
)

func TestIstioRootNamespace(t *testing.T) {
	k := new(config.Bosun)
	assert.Equal(t, "istio-system", k.IstioRootNamespace())

	k.Istio = &config.Istio{RootNamespace: "  "}
	assert.Equal(t, "istio-system", k.IstioRootNamespace())

	k.Istio = &config.Istio{RootNamespace: "mesh-root"}
	assert.Equal(t, "mesh-root", k.IstioRootNamespace())

	other := new(config.Bosun)
	other.Merge(k)
	assert.Equal(t, "mesh-root", other.IstioRootNamespace())
}
