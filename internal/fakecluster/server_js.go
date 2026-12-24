// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js

package fakecluster

import (
	"fmt"
	"io"
	"net/http"
	"sync"
)

var (
	inMemMu       sync.RWMutex
	inMemHandlers = map[string]http.HandlerFunc{}
	inMemOnce     sync.Once
)

func installInMemTransport() {
	inMemOnce.Do(func() {
		orig := http.DefaultTransport
		http.DefaultTransport = &inMemTransport{fallback: orig}
	})
}

type inMemTransport struct {
	fallback http.RoundTripper
}

func (t *inMemTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	inMemMu.RLock()
	h, ok := inMemHandlers[req.URL.Host]
	inMemMu.RUnlock()
	if !ok {
		if t.fallback != nil {
			return t.fallback.RoundTrip(req)
		}
		return nil, fmt.Errorf("unknown fakecluster host %q", req.URL.Host)
	}

	pr, pw := io.Pipe()
	rw := &pipeResponseWriter{
		header: make(http.Header),
		pw:     pw,
		ready:  make(chan struct{}),
	}
	go func() {
		defer func() {
			rw.markReady()
			_ = pw.Close()
		}()
		h(rw, req)
	}()

	select {
	case <-rw.ready:
	case <-req.Context().Done():
		_ = pr.Close()
		return nil, req.Context().Err()
	}

	code := rw.code
	if code == 0 {
		code = http.StatusOK
	}
	return &http.Response{
		StatusCode: code,
		Status:     fmt.Sprintf("%d %s", code, http.StatusText(code)),
		Header:     rw.header.Clone(),
		Body:       pr,
		Request:    req,
	}, nil
}

type pipeResponseWriter struct {
	mu     sync.Mutex
	header http.Header
	code   int
	pw     *io.PipeWriter
	ready  chan struct{}
	once   sync.Once
}

func (w *pipeResponseWriter) Header() http.Header { return w.header }

func (w *pipeResponseWriter) markReady() {
	w.once.Do(func() { close(w.ready) })
}

func (w *pipeResponseWriter) WriteHeader(statusCode int) {
	w.mu.Lock()
	if w.code == 0 {
		w.code = statusCode
	}
	w.mu.Unlock()
	w.markReady()
}

func (w *pipeResponseWriter) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.pw.Write(p)
}

func (w *pipeResponseWriter) Flush() {
	w.markReady()
}

func (c *Cluster) startServer() {
	installInMemTransport()
	host := c.name + ".fakecluster.local"
	inMemMu.Lock()
	inMemHandlers[host] = c.serve
	inMemMu.Unlock()
}

func (c *Cluster) serverURL() string {
	return "http://" + c.name + ".fakecluster.local"
}

func (c *Cluster) stopServer() {
	host := c.name + ".fakecluster.local"
	inMemMu.Lock()
	delete(inMemHandlers, host)
	inMemMu.Unlock()
}
