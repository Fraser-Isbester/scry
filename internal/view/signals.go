// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build !js

package view

import (
	"os"
	"os/signal"
	"syscall"
)

func (*App) initSignals() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGHUP)

	go func(sig chan os.Signal) {
		<-sig
		os.Exit(0)
	}(sig)
}
