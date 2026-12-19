// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package json_test

import (
	"testing"

	"github.com/fraser-isbester/scry/internal/config/json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateScryMetrics(t *testing.T) {
	uu := map[string]struct {
		yaml string
		err  string
	}{
		"happy": {yaml: `
scry:
  metrics:
    default: thanos
    discover: true
    sources:
      thanos:
        type: prometheus
        service: {namespace: monitoring, name: thanos-query, port: 9090, scheme: http}
        pathPrefix: /prom
        profile: cadvisor
        matchers: 'cluster="${context}"'
        timeout: 3s
        wait: 1s
        ttl: 15s
        staleAfter: 30s
        rateWindow: 4m
        fallback: none
        queries:
          podCPU: rate(x[${window}])
        labels: {node: kubernetes_node}
        gpu:
          metrics: {util: gpu_gfx_activity, memUnit: bytes}
      direct:
        url: https://prom.example.com
        insecureSkipVerify: true
    contexts:
      prod-eu: {source: thanos}
      lab: {source: direct, matchers: 'cluster="lab-1"'}
    gpu:
      metrics: {util: DCGM_FI_DEV_GPU_UTIL, memUnit: MiB}
      labels: {node: [node, Hostname], pod: [exported_pod, pod]}
      idle: {threshold: 5, window: 10m}
      temp: {warn: 80, critical: 90}
    traffic:
      interval: 5s
      window: 1m
      timeout: 4s
      lookback: 1h
      history: 120
      metrics: {requests: istio_requests_total, duration: istio_request_duration_milliseconds_bucket}
      labels: {pod: [pod, kubernetes_pod_name]}
  fleets:
    gpu-fleet:
      contexts: [a, b]
      metrics: {source: thanos}
`},
		"port is a name": {yaml: `
scry:
  metrics:
    sources:
      p: {service: {namespace: m, name: p, port: web}}
`},
		"no target": {err: "url is required", yaml: `
scry:
  metrics:
    sources:
      thanos: {type: prometheus}
`},
		"both targets": {err: "Must validate one and only one schema", yaml: `
scry:
  metrics:
    sources:
      thanos:
        type: prometheus
        url: https://p
        service: {namespace: m, name: p, port: 9090}
`},
		"bad url": {err: "Does not match pattern", yaml: `
scry:
  metrics:
    sources:
      thanos: {url: prom.example.com}
`},
		"reserved name": {err: "Must not validate the schema (not)", yaml: `
scry:
  metrics:
    sources:
      metrics-server: {url: https://p}
`},
		"bad fallback": {err: "fallback must be one of", yaml: `
scry:
  metrics:
    sources:
      thanos: {url: https://p, fallback: elsewhere}
`},
		"bad profile": {err: "profile must be one of", yaml: `
scry:
  metrics:
    sources:
      thanos: {url: https://p, profile: x}
`},
		"extra key": {err: "Additional property token is not allowed", yaml: `
scry:
  metrics:
    sources:
      thanos: {url: https://p, token: abc}
`},
		"service without port": {err: "port is required", yaml: `
scry:
  metrics:
    sources:
      thanos: {service: {namespace: m, name: p}}
`},
		"binding without source": {err: "source is required", yaml: `
scry:
  metrics:
    contexts:
      prod-eu: {matchers: 'cluster="x"'}
`},
		"fleet binding without source": {err: "source is required", yaml: `
scry:
  fleets:
    f:
      contexts: [a]
      metrics: {matchers: 'x="y"'}
`},
		"bad memory unit": {err: "memUnit must be one of", yaml: `
scry:
  metrics:
    gpu:
      metrics: {memUnit: GiB}
`},
		"empty label list": {err: "Array must have at least 1 items", yaml: `
scry:
  metrics:
    gpu:
      labels: {node: []}
`},
		"traffic extra key": {err: "Additional property pods is not allowed", yaml: `
scry:
  metrics:
    traffic: {pods: 3}
`},
		"traffic history": {err: "Must be greater than or equal to 1", yaml: `
scry:
  metrics:
    traffic: {history: 0}
`},
		"traffic metric name": {err: "Does not match pattern", yaml: `
scry:
  metrics:
    traffic:
      metrics: {requests: 'a{b}'}
`},
		"traffic empty label list": {err: "Array must have at least 1 items", yaml: `
scry:
  metrics:
    traffic:
      labels: {pod: []}
`},
		"idle threshold": {err: "Must be less than or equal to 100", yaml: `
scry:
  metrics:
    gpu:
      idle: {threshold: 101}
`},
	}

	v := json.NewValidator()
	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			err := v.Validate(json.ScrySchema, []byte(u.yaml))
			if u.err == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), u.err)
		})
	}
}

func TestValidateContextMetrics(t *testing.T) {
	uu := map[string]struct {
		yaml string
		err  string
	}{
		"happy": {yaml: `
scry:
  cluster: kind
  metrics:
    source: thanos
    matchers: 'cluster="lab-1"'
`},
		"no source": {err: "source is required", yaml: `
scry:
  metrics:
    matchers: 'cluster="lab-1"'
`},
		"extra key": {err: "Additional property url is not allowed", yaml: `
scry:
  metrics:
    source: thanos
    url: https://p
`},
	}

	v := json.NewValidator()
	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			err := v.Validate(json.ContextSchema, []byte(u.yaml))
			if u.err == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), u.err)
		})
	}
}
