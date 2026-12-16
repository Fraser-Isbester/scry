// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fakecluster

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	utiljson "k8s.io/apimachinery/pkg/util/json"
)

const patchJSON = "application/json-patch+json"

// OnRequest calls f with every request before it is served. Tests use it to
// change an object between two requests of a client.
func (c *Cluster) OnRequest(f func(Request)) {
	c.mx.Lock()
	defer c.mx.Unlock()
	c.hook = f
}

func conflict(w http.ResponseWriter, resource, name, why string) {
	status(w, http.StatusConflict, metav1.StatusReasonConflict, fmt.Sprintf("Operation cannot be fulfilled on %s %q: %s", resource, name, why))
}

const staleVersion = "the object has been modified; please apply your changes to the latest version and try again"

// stale tells if a write that names a version is about another one than cur.
func stale(cur *unstructured.Unstructured, version string) bool {
	return version != "" && version != cur.GetResourceVersion()
}

// jsonPatch applies the operations test, add, replace and remove of RFC 6902
// to the fields of maps. It returns false if a test does not hold.
func jsonPatch(dst map[string]any, body []byte) (bool, error) {
	var ops []struct {
		Op    string          `json:"op"`
		Path  string          `json:"path"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(body, &ops); err != nil {
		return false, err
	}
	for _, op := range ops {
		segs := strings.Split(strings.TrimPrefix(op.Path, "/"), "/")
		for i, s := range segs {
			segs[i] = strings.NewReplacer("~1", "/", "~0", "~").Replace(s)
		}
		m, last := dst, segs[len(segs)-1]
		for _, s := range segs[:len(segs)-1] {
			next, ok := m[s].(map[string]any)
			if !ok {
				return false, fmt.Errorf("no such path: %s", op.Path)
			}
			m = next
		}
		var v any
		if op.Op != "remove" {
			if err := utiljson.Unmarshal(op.Value, &v); err != nil {
				return false, err
			}
		}
		switch op.Op {
		case "test":
			if !reflect.DeepEqual(m[last], v) {
				return false, nil
			}
		case "add", "replace":
			m[last] = v
		case "remove":
			delete(m, last)
		default:
			return false, fmt.Errorf("operation %q is not supported", op.Op)
		}
	}

	return true, nil
}
