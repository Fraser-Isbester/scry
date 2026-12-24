// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js

package render

import "strings"

func relaxedJSONPath(expr string) (string, error) {
	if strings.HasPrefix(expr, "{") && strings.HasSuffix(expr, "}") {
		return expr, nil
	}
	return "{" + expr + "}", nil
}
