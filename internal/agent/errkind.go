// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package agent

import (
	"context"
	"errors"
	"fmt"
	"regexp"
)

var errorType = regexp.MustCompile(`^[a-z][a-z_]{0,40}$`)

// ErrorKind describes an error for the log by its kind and status only: the
// words of a provider may repeat a part of the key it refused.
func ErrorKind(err error) string {
	var pe *ProviderError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &pe):
		if errorType.MatchString(pe.Type) {
			return fmt.Sprintf("provider error %d %s", pe.Status, pe.Type)
		}

		return fmt.Sprintf("provider error %d", pe.Status)
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}

	return fmt.Sprintf("other error (%T)", err)
}
