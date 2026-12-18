// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build linux

package server

import (
	"fmt"
	"net"
	"os"
	"syscall"
)

func verifyPeerUID(conn net.Conn) error {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return nil
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return fmt.Errorf("syscall conn: %w", err)
	}

	var (
		ucred   *syscall.Ucred
		sockErr error
	)
	if ctrlErr := raw.Control(func(fd uintptr) {
		ucred, sockErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); ctrlErr != nil {
		return fmt.Errorf("control peercred: %w", ctrlErr)
	}
	if sockErr != nil {
		return fmt.Errorf("getsockopt SO_PEERCRED: %w", sockErr)
	}

	if int(ucred.Uid) != os.Geteuid() {
		return fmt.Errorf("peer uid %d does not match server euid %d", ucred.Uid, os.Geteuid())
	}

	return nil
}
