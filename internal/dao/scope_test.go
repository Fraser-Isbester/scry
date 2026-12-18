// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package dao_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/dao"
	"github.com/stretchr/testify/assert"
)

func TestFleetScope(t *testing.T) {
	uu := map[string]struct {
		gvr  *client.GVR
		want dao.Scope
	}{
		"pods":         {gvr: client.PodGVR, want: dao.Merged},
		"deployments":  {gvr: client.DpGVR, want: dao.Merged},
		"nodes":        {gvr: client.NoGVR, want: dao.Merged},
		"custom-crd":   {gvr: client.NewGVR("example.com/v1/widgets"), want: dao.Merged},
		"portforwards": {gvr: client.PfGVR, want: dao.Merged},
		"helm":         {gvr: client.HmGVR, want: dao.Merged},
		"helm-history": {gvr: client.HmhGVR, want: dao.PerCluster},
		"workloads":    {gvr: client.WkGVR, want: dao.PerCluster},
		"policies":     {gvr: client.PolGVR, want: dao.PerCluster},
		"contexts":     {gvr: client.CtGVR, want: dao.PrimaryOnly},
		"aliases":      {gvr: client.AliGVR, want: dao.PrimaryOnly},
		"perms":        {gvr: client.PermGVR, want: dao.PrimaryOnly},
		"watches":      {gvr: client.WatchGVR, want: dao.PrimaryOnly},
		"agents":       {gvr: client.AgentGVR, want: dao.PrimaryOnly},
		"rbacs":        {gvr: client.RbacGVR, want: dao.PrimaryOnly},
		"containers":   {gvr: client.CoGVR, want: dao.PrimaryOnly},
		"gpu":          {gvr: client.GpuGVR, want: dao.PrimaryOnly},
	}

	for name, u := range uu {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, u.want, dao.FleetScope(u.gvr))
		})
	}
}

func TestScopeString(t *testing.T) {
	assert.Equal(t, "merged", dao.Merged.String())
	assert.Equal(t, "per-cluster", dao.PerCluster.String())
	assert.Equal(t, "primary-only", dao.PrimaryOnly.String())
	assert.Equal(t, "unknown", dao.Scope(99).String())
}
