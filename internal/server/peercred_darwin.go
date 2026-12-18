// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build darwin

package server

import (
	"fmt"
	"net"
	"os"

	"golang.org/x/sys/unix"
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
		xucred  *unix.Xucred
		sockErr error
	)
	if ctrlErr := raw.Control(func(fd uintptr) {
		xucred, sockErr = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	}); ctrlErr != nil {
		return fmt.Errorf("control peercred: %w", ctrlErr)
	}
	if sockErr != nil {
		return fmt.Errorf("getsockopt LOCAL_PEERCRED: %w", sockErr)
	}

	if int(xucred.Uid) != os.Geteuid() {
		return fmt.Errorf("peer uid %d does not match server euid %d", xucred.Uid, os.Geteuid())
	}

	return nil
}
