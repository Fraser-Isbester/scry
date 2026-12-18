// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build unix

package cmd

import "syscall"

func detachSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
