// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"context"
	"errors"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/util/csaupgrade"
)

// maxOwnTries bounds how often the ownership of a new object is written while
// controllers write the object too.
const maxOwnTries = 5

// createShown makes an object that was shown as new. An apply would merge into
// whatever somebody else made under that name in the meantime; a create fails.
// It returns a note for the user if there is something left to say.
func createShown(ctx context.Context, ri dynamic.ResourceInterface, it *applyItem) (note string, err error) {
	obj := &unstructured.Unstructured{}
	if err = obj.UnmarshalJSON(it.body); err != nil {
		return "", errors.New("the object cannot be read again")
	}
	made, err := ri.Create(ctx, obj, metav1.CreateOptions{FieldManager: fieldManager})
	if apierrors.IsAlreadyExists(err) {
		return "", errChanged(it.name)
	}
	if err != nil {
		return "", err
	}
	if err := ownAsApplied(ctx, ri, made); err != nil {
		return fmt.Sprintf("; its field ownership could not be recorded (%v), so a later apply may need forceConflicts", err), nil
	}

	return "", nil
}

// ownAsApplied records the fields of a new object as applied. The server takes
// what is created and what is applied for two owners, even of one name: without
// this, the next apply of the manifest would be in conflict with the create. It
// writes nothing but that record, so it may be tried again.
func ownAsApplied(ctx context.Context, ri dynamic.ResourceInterface, made *unstructured.Unstructured) error {
	now := made
	for try := 1; ; try++ {
		patch, err := csaupgrade.UpgradeManagedFieldsPatch(now, sets.New(fieldManager), fieldManager)
		if err != nil || patch == nil {
			return err
		}
		_, err = ri.Patch(ctx, made.GetName(), types.JSONPatchType, patch, metav1.PatchOptions{FieldManager: fieldManager})
		if !apierrors.IsConflict(err) || try == maxOwnTries {
			return err
		}
		if now, err = ri.Get(ctx, made.GetName(), metav1.GetOptions{}); err != nil {
			return err
		}
		if now.GetUID() != made.GetUID() {
			return errChanged(made.GetName())
		}
	}
}
