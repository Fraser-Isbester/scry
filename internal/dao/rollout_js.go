// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js

package dao

import (
	"errors"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
)

func restartObject(runtime.Object) ([]byte, error) {
	return nil, errors.New("restart is not supported in browser builds")
}

func rollbackObject(schema.GroupKind, kubernetes.Interface, runtime.Object, int64) error {
	return errors.New("rollback is not supported in browser builds")
}
