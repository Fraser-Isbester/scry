// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package agent

import "strings"

// Mode says who approves the changes the model wants to make. In no mode does
// it open what is closed: read-only contexts, disabled writes or exec,
// unhealthy clusters and the budget of changes block all the same.
type Mode int

// Modes.
const (
	// ModeSafety asks the user about every change.
	ModeSafety Mode = iota
	// ModeAuto lets a gatekeeper model approve what the user asked for. It
	// asks the user about the rest.
	ModeAuto
	// ModeDanger approves everything but what is published outside, such as a
	// bug report: that is always the user's to approve. It was called skip.
	ModeDanger

	numModes
)

var modeNames = [numModes]string{"safety", "auto", "danger"}

// modeAliases are the names a mode was known by before.
var modeAliases = map[string]Mode{"skip": ModeDanger}

// String is the name of the mode, as ParseMode takes it.
func (m Mode) String() string {
	if m < 0 || m >= numModes {
		return "unknown"
	}

	return modeNames[m]
}

// Next is the mode after m, around again after the last.
func (m Mode) Next() Mode { return (m + 1) % numModes }

// ParseMode returns the mode of a name. It returns safety and false for a name
// that is none.
func ParseMode(s string) (Mode, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	for i, n := range modeNames {
		if n == s {
			return Mode(i), true
		}
	}
	if m, ok := modeAliases[s]; ok {
		return m, true
	}

	return ModeSafety, false
}
