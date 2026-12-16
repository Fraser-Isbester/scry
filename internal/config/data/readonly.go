// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package data

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

const readOnlyKey = "readOnly"

// CheckReadOnly returns an error if a configuration file, the main one or that
// of a context, speaks of readOnly in a way that decodes to nothing: without a
// value, or under another case. Taken for unset, it would leave writes enabled
// that the file may well mean to forbid.
func CheckReadOnly(bb []byte) error {
	var doc struct {
		Bosun map[string]any `yaml:"bosun"`
	}
	if err := yaml.Unmarshal(bb, &doc); err != nil {
		return err
	}
	for k, v := range doc.Bosun {
		if !strings.EqualFold(k, readOnlyKey) {
			continue
		}
		if k != readOnlyKey {
			return fmt.Errorf("unknown key %q, did you mean %q?", k, readOnlyKey)
		}
		if _, ok := v.(bool); !ok {
			return errors.New(readOnlyKey + " must be true or false")
		}
	}

	return nil
}
