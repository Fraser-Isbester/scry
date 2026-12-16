// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fakecluster

import (
	"net/http"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// HandleProxy serves what the API server would proxy to a service; service is the
// URL segment, e.g. "http:prometheus-operated:9090". The handler sees the path
// that follows /proxy. Denied "get services/proxy" answers 403, and a service
// nobody handles answers 503, as one without ready endpoints does.
func (c *Cluster) HandleProxy(ns, service string, h http.Handler) {
	c.mx.Lock()
	defer c.mx.Unlock()

	if c.proxies == nil {
		c.proxies = make(map[string]http.Handler)
	}
	c.proxies[key(ns, service)] = h
}

// resPods names the pods resource of the metrics API.
const resPods = "pods"

// serveProxy answers /api/v1/namespaces/<ns>/services/<service>/proxy/<path>.
// Pods are not proxied: nothing may need pods/proxy.
func (c *Cluster) serveProxy(w http.ResponseWriter, r *http.Request, segs []string) bool {
	if len(segs) < 7 || segs[0] != keyAPI || segs[1] != verV1 || segs[2] != "namespaces" || segs[4] != "services" || segs[6] != "proxy" {
		return false
	}
	const resource = "services"
	ns, name := segs[3], segs[5]

	verb := strings.ToLower(r.Method)

	c.mx.Lock()
	denied := c.deniedLocked(verb, resource+"/proxy")
	h := c.proxies[key(ns, name)]
	c.mx.Unlock()

	switch {
	case denied:
		status(w, http.StatusForbidden, metav1.StatusReasonForbidden, resource+"/proxy is forbidden in namespace "+ns)
	case h == nil:
		status(w, http.StatusServiceUnavailable, metav1.StatusReasonServiceUnavailable, "no endpoints available for "+resource+" "+name)
	default:
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + strings.Join(segs[7:], "/")
		h.ServeHTTP(w, r2)
	}

	return true
}

// deniedLocked tells whether verb on res is denied, by name or by wildcard. The
// caller holds c.mx.
func (c *Cluster) deniedLocked(verb, res string) bool {
	for _, k := range []string{verb + "/" + res, "*/" + res, verb + "/*", "*/*"} {
		if _, ok := c.denied[k]; ok {
			return true
		}
	}

	return false
}
