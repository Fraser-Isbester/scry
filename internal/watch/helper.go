// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package watch

import (
	"path"
	"strings"

	"github.com/fraser-isbester/bosun/internal/client"
)

func namespaced(n string) (ns, res string) {
	ns, res = path.Split(client.PlainPath(n))

	return strings.Trim(ns, "/"), res
}
