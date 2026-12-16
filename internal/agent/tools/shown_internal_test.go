// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// While a question is open, a plan keeps no object: it may be a Secret.
func TestAPlanKeepsNoObject(t *testing.T) {
	typ := reflect.TypeOf(applyItem{})
	for i := range typ.NumField() {
		assert.NotEqual(t, reflect.TypeOf(&unstructured.Unstructured{}), typ.Field(i).Type, typ.Field(i).Name)
	}
}
