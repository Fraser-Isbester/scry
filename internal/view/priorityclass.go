// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"github.com/fraser-isbester/bosun/internal/client"
)

// PriorityClass presents a priority class viewer.
type PriorityClass struct {
	ResourceViewer
}

// NewPriorityClass returns a new viewer.
func NewPriorityClass(gvr *client.GVR) ResourceViewer {
	return &PriorityClass{
		ResourceViewer: NewBrowser(gvr),
	}
}
