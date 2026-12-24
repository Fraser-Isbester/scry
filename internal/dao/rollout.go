// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build !js

package dao

import (
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
	cmdutil "k8s.io/kubectl/pkg/cmd/util"
	"k8s.io/kubectl/pkg/polymorphichelpers"
)

func restartObject(r runtime.Object) ([]byte, error) {
	return polymorphichelpers.ObjectRestarterFn(r)
}

func rollbackObject(gk schema.GroupKind, dial kubernetes.Interface, obj runtime.Object, version int64) error {
	rb, err := polymorphichelpers.RollbackerFor(gk, dial)
	if err != nil {
		return err
	}
	_, err = rb.Rollback(obj, map[string]string{}, version, cmdutil.DryRunNone)
	return err
}
