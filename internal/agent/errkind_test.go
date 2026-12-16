// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package agent_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/stretchr/testify/assert"
)

func TestErrorKindHoldsNoneOfTheWords(t *testing.T) {
	for want, err := range map[string]error{
		"":                                  nil,
		"provider error 401 bad_key":        fmt.Errorf("x: %w", &agent.ProviderError{Status: 401, Type: "bad_key", Message: "sk-1"}),
		"provider error 400":                &agent.ProviderError{Status: 400, Type: "key sk-1 is bad"},
		"timeout":                           fmt.Errorf("sk-1: %w", context.DeadlineExceeded),
		"canceled":                          context.Canceled,
		"other error (*errors.errorString)": errors.New("sk-1"),
	} {
		assert.Equal(t, want, agent.ErrorKind(err))
	}
}
