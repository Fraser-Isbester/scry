// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fakecluster

import (
	"errors"
	"fmt"
	"net/http"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/managedfields"
	"k8s.io/apimachinery/pkg/util/managedfields/managedfieldstest"
)

const kindStatus = "Status"

// Who owns which field is told by the code of the API server itself, for the
// objects that clients create or apply under a name. Objects seeded by a test
// have no owners, and an apply to them is a plain merge.

func fieldManagerOf(o *unstructured.Unstructured) *managedfields.FieldManager {
	return managedfieldstest.NewFakeFieldManager(managedfields.NewDeducedTypeConverter(), o.GroupVersionKind())
}

func emptyLike(o *unstructured.Unstructured) *unstructured.Unstructured {
	e := &unstructured.Unstructured{Object: map[string]any{}}
	e.SetGroupVersionKind(o.GroupVersionKind())

	return e
}

// ownedByUpdate records that a manager made an object with a create.
func ownedByUpdate(o *unstructured.Unstructured, manager string) (*unstructured.Unstructured, error) {
	return asUnstructured(fieldManagerOf(o).Update(emptyLike(o), o, manager))
}

// applyOwned is a server-side apply. cur is nil if there is no object yet.
func applyOwned(cur, o *unstructured.Unstructured, r *http.Request) (*unstructured.Unstructured, error) {
	if cur == nil {
		cur = emptyLike(o)
	}
	q := r.URL.Query()

	return asUnstructured(fieldManagerOf(o).Apply(cur.DeepCopy(), o, q.Get("fieldManager"), q.Get("force") == strTrue))
}

func asUnstructured(o runtime.Object, err error) (*unstructured.Unstructured, error) {
	if err != nil {
		return nil, err
	}
	u, ok := o.(*unstructured.Unstructured)
	if !ok {
		return nil, fmt.Errorf("unexpected object %T", o)
	}

	return u, nil
}

func replyErr(w http.ResponseWriter, err error) {
	var s apierrors.APIStatus
	if errors.As(err, &s) {
		st := s.Status()
		st.TypeMeta = metav1.TypeMeta{Kind: kindStatus, APIVersion: verV1}
		reply(w, int(st.Code), st)
		return
	}
	status(w, http.StatusInternalServerError, metav1.StatusReasonInternalError, err.Error())
}
