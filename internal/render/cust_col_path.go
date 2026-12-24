// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build !js

package render

import "k8s.io/kubectl/pkg/cmd/get"

func relaxedJSONPath(expr string) (string, error) {
	return get.RelaxedJSONPathExpression(expr)
}
