// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js

package dao

import (
	"context"
	"errors"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

var errHelmUnsupported = errors.New("helm is not supported in browser builds")

// HelmChart is stubbed in js/wasm builds.
type HelmChart struct{ NonResource }

func (*HelmChart) List(context.Context, string) ([]runtime.Object, error) { return nil, nil }
func (*HelmChart) Get(context.Context, string) (runtime.Object, error)    { return nil, errHelmUnsupported }
func (*HelmChart) GetValues(string, bool) ([]byte, error)                 { return nil, errHelmUnsupported }
func (*HelmChart) Describe(string) (string, error)                        { return "", errHelmUnsupported }
func (*HelmChart) ToYAML(string, bool) (string, error)                    { return "", errHelmUnsupported }
func (*HelmChart) Delete(context.Context, string, *metav1.DeletionPropagation, Grace) error {
	return errHelmUnsupported
}
func (*HelmChart) Uninstall(string, bool) error { return errHelmUnsupported }

// HelmHistory is stubbed in js/wasm builds.
type HelmHistory struct{ NonResource }

func (*HelmHistory) List(context.Context, string) ([]runtime.Object, error) { return nil, nil }
func (*HelmHistory) Get(context.Context, string) (runtime.Object, error)    { return nil, errHelmUnsupported }
func (*HelmHistory) Describe(string) (string, error)                        { return "", errHelmUnsupported }
func (*HelmHistory) ToYAML(string, bool) (string, error)                    { return "", errHelmUnsupported }
func (*HelmHistory) GetValues(string, bool) ([]byte, error)                 { return nil, errHelmUnsupported }
func (*HelmHistory) Rollback(context.Context, string, string) error         { return errHelmUnsupported }
func (*HelmHistory) Delete(context.Context, string, *metav1.DeletionPropagation, Grace) error {
	return errHelmUnsupported
}
