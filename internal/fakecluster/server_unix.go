// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build !js

package fakecluster

import (
	"net/http"
	"net/http/httptest"
)

func (c *Cluster) startServer() {
	c.srv = httptest.NewServer(http.HandlerFunc(c.serve))
}

func (c *Cluster) serverURL() string {
	return c.srv.URL
}

func (c *Cluster) stopServer() {
	if c.srv != nil {
		c.srv.CloseClientConnections()
		c.srv.Close()
	}
}
