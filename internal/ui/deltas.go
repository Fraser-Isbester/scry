// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fraser-isbester/bosun/internal/render"
	"k8s.io/apimachinery/pkg/api/resource"
)

const (
	// DeltaSign signals a diff.
	DeltaSign = "Δ"
	// PlusSign signals inc.
	PlusSign = "[red::b]↑"
	// MinusSign signal dec.
	MinusSign = "[green::b]↓"
)

var percent = regexp.MustCompile(`\A(\d+)%\z`)

// direction tells how n moved from o.
func direction[T cmp.Ordered](o, n T) string {
	switch cmp.Compare(o, n) {
	case -1:
		return PlusSign
	case 1:
		return MinusSign
	default:
		return ""
	}
}

func deltaNumb(o, n string) (string, bool) {
	i, ok := numerical(o)
	if !ok {
		return "", false
	}

	j, _ := numerical(n)

	return direction(i, j), true
}

func deltaPerc(o, n string) (string, bool) {
	i, ok := percentage(o)
	if !ok {
		return "", false
	}

	j, _ := percentage(n)

	return direction(i, j), true
}

func deltaQty(o, n string) (string, bool) {
	q1, err := resource.ParseQuantity(o)
	if err != nil {
		return "", false
	}

	q2, _ := resource.ParseQuantity(n)

	// Cmp is already an ordering of q1 against q2, so compare it with zero.
	return direction(q1.Cmp(q2), 0), true
}

func deltaDur(o, n string) (string, bool) {
	d1, err := time.ParseDuration(o)
	if err != nil {
		return "", false
	}

	d2, _ := time.ParseDuration(n)

	return direction(d1, d2), true
}

// Deltas signals diffs between 2 strings.
func Deltas(o, n string) string {
	o, n = strings.TrimSpace(o), strings.TrimSpace(n)
	if o == "" || o == render.NAValue {
		return ""
	}

	if d, ok := deltaNumb(o, n); ok {
		return d
	}

	if d, ok := deltaPerc(o, n); ok {
		return d
	}

	if d, ok := deltaQty(o, n); ok {
		return d
	}

	if d, ok := deltaDur(o, n); ok {
		return d
	}

	switch strings.Compare(o, n) {
	case 1, -1:
		return DeltaSign
	default:
		return ""
	}
}

func percentage(s string) (int, bool) {
	if res := percent.FindStringSubmatch(s); len(res) == 2 {
		n, _ := strconv.Atoi(res[1])
		return n, true
	}

	return 0, false
}

func numerical(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}

	return n, true
}
