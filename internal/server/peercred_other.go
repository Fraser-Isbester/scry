// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build !linux && !darwin

package server

import "net"

func verifyPeerUID(_ net.Conn) error {
	return nil
}
