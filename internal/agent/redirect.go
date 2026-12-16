// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package agent

import (
	"errors"
	"net/http"
)

// maxRedirects is what net/http allows by default.
const maxRedirects = 10

// SameOrigin is a redirect policy for requests that carry a credential: they
// stay with the scheme and host they were meant for. net/http drops
// Authorization on the way to another host, but not x-api-key or a header the
// user named. A refused redirect is returned as the answer.
func SameOrigin(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	if first := via[0].URL; req.URL.Scheme != first.Scheme || req.URL.Host != first.Host {
		return http.ErrUseLastResponse
	}

	return nil
}
