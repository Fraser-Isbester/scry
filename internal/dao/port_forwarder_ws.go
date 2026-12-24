// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build !js

package dao

import cmdutil "k8s.io/kubectl/pkg/cmd/util"

func portForwardWebsocketsEnabled() bool {
	return !cmdutil.PortForwardWebsockets.IsDisabled()
}
