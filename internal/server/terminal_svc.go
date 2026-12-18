// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server

import (
	"errors"
	"io"

	"github.com/fraser-isbester/bosun/internal/api/bosunv1"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type terminalService struct {
	bosunv1.UnimplementedTerminalServiceServer
	srv *Server
}

func (t *terminalService) Exec(stream bosunv1.TerminalService_ExecServer) error {
	if t.srv.terminalProv == nil {
		return status.Error(codes.Unimplemented, "no terminal provider configured")
	}

	first, err := stream.Recv()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return status.Error(codes.InvalidArgument, "missing initial exec start message")
		}
		return err
	}
	start := first.GetStart()
	if start == nil || start.GetRef() == nil || start.GetRef().GetName() == "" {
		return status.Error(codes.InvalidArgument, "initial exec message must contain start with resource ref")
	}
	if err := t.checkTargetGate(start.GetRef(), true); err != nil {
		return err
	}

	ctx := stream.Context()
	in := make(chan *bosunv1.ExecRequest, 32)
	go func() {
		defer close(in)
		for {
			msg, recvErr := stream.Recv()
			if recvErr != nil {
				return
			}
			select {
			case in <- msg:
			case <-ctx.Done():
				return
			}
		}
	}()

	return t.srv.terminalProv.Exec(ctx, start, in, stream.Send)
}

func (t *terminalService) PortForward(stream bosunv1.TerminalService_PortForwardServer) error {
	if t.srv.terminalProv == nil {
		return status.Error(codes.Unimplemented, "no terminal provider configured")
	}

	first, err := stream.Recv()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return status.Error(codes.InvalidArgument, "missing initial port-forward start message")
		}
		return err
	}
	start := first.GetStart()
	if start == nil || start.GetRef() == nil || start.GetRef().GetName() == "" {
		return status.Error(codes.InvalidArgument, "initial port-forward message must contain start with resource ref")
	}
	if start.GetRemotePort() == 0 {
		return status.Error(codes.InvalidArgument, "remote_port must be positive")
	}
	if err := t.checkTargetGate(start.GetRef(), false); err != nil {
		return err
	}

	ctx := stream.Context()
	in := make(chan *bosunv1.PortForwardRequest, 32)
	go func() {
		defer close(in)
		for {
			msg, recvErr := stream.Recv()
			if recvErr != nil {
				return
			}
			select {
			case in <- msg:
			case <-ctx.Done():
				return
			}
		}
	}()

	return t.srv.terminalProv.PortForward(ctx, start, in, stream.Send)
}

func (t *terminalService) checkTargetGate(ref *bosunv1.ResourceRef, requireWrite bool) error {
	if ref.GetGroup() {
		return status.Error(codes.FailedPrecondition, "operation is not supported on multi-cluster group rows")
	}
	cluster := ref.GetCluster()
	if cluster == "" {
		t.srv.fleetMu.RLock()
		cluster = t.srv.fleetSelection.Primary
		t.srv.fleetMu.RUnlock()
	}
	if cluster == "" {
		return status.Error(codes.InvalidArgument, "target cluster is required")
	}

	env := t.srv.currentEnv()
	if requireWrite && env.IsReadOnly(cluster) {
		return status.Errorf(codes.PermissionDenied, "cluster %q is read-only", cluster)
	}

	if t.srv.fleet != nil {
		purpose := fleet.PurposeRead
		if requireWrite {
			purpose = fleet.PurposeWrite
		}
		_, res := t.srv.fleet.Resolve(fleet.ClusterName(cluster), purpose)
		if res.Refused() {
			return status.Error(codes.FailedPrecondition, res.Reason)
		}
	} else if !env.IsReachable(cluster) {
		return status.Errorf(codes.FailedPrecondition, "cluster %q is unreachable", cluster)
	}

	return nil
}
