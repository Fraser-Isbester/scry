// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build !js

package dao

import (
	"io"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/cli-runtime/pkg/printers"
)

func printYAML(o runtime.Object, showManaged bool, w io.Writer) error {
	var p printers.ResourcePrinter = &printers.YAMLPrinter{}
	if !showManaged {
		o = o.DeepCopyObject()
		p = &printers.OmitManagedFieldsPrinter{Delegate: p}
	}
	return p.PrintObj(o, w)
}
