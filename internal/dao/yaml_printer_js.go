// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js

package dao

import (
	"io"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"
)

func printYAML(o runtime.Object, _ bool, w io.Writer) error {
	b, err := yaml.Marshal(o)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}
