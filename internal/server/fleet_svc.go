// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server

import (
	"context"
	"slices"

	"github.com/fraser-isbester/bosun/internal/api/bosunv1"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/workspace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type fleetService struct {
	bosunv1.UnimplementedFleetServiceServer
	srv *Server
}

func (f *fleetService) SetFleet(ctx context.Context, req *bosunv1.SetFleetRequest) (*bosunv1.SetFleetResponse, error) {
	sel := FleetSelectionFromProto(req.GetSelection())
	ev, err := f.srv.reconcileFleet(ctx, sel, "")
	if err != nil {
		return nil, err
	}

	return &bosunv1.SetFleetResponse{
		Active:   ev.GetSelection(),
		Clusters: ev.GetClusters(),
	}, nil
}

func (f *fleetService) RedialCluster(ctx context.Context, req *bosunv1.RedialClusterRequest) (*bosunv1.RedialClusterResponse, error) {
	ctxName := req.GetContext()
	if ctxName == "" {
		return nil, status.Error(codes.InvalidArgument, "context is required")
	}
	if f.srv.fleet == nil {
		return nil, status.Error(codes.FailedPrecondition, "no fleet configured")
	}

	if err := f.srv.fleet.Redial(ctx, fleet.ClusterName(ctxName)); err != nil {
		return nil, status.Errorf(codes.Unavailable, "redial cluster %q: %v", ctxName, err)
	}

	ev := f.srv.broadcastFleetStatus()
	var st *bosunv1.ClusterStatus
	for _, cl := range ev.GetClusters() {
		if cl.GetContext() == ctxName {
			st = cl
			break
		}
	}

	return &bosunv1.RedialClusterResponse{Status: st}, nil
}

func (f *fleetService) MutateResource(ctx context.Context, req *bosunv1.MutateResourceRequest) (*bosunv1.MutateResourceResponse, error) {
	ref := req.GetRef()
	if ref == nil || ref.GetName() == "" {
		return nil, status.Error(codes.InvalidArgument, "resource ref with name is required")
	}
	if req.GetAction() == bosunv1.MutationAction_MUTATION_ACTION_UNSPECIFIED {
		return nil, status.Error(codes.InvalidArgument, "mutation action is required")
	}
	if ref.GetGroup() {
		return nil, status.Error(codes.FailedPrecondition, "multi-cluster group rows cannot be mutated")
	}

	cluster := ref.GetCluster()
	if cluster == "" {
		f.srv.fleetMu.RLock()
		cluster = f.srv.fleetSelection.Primary
		f.srv.fleetMu.RUnlock()
	}
	if cluster == "" {
		return nil, status.Error(codes.InvalidArgument, "target cluster is required")
	}

	env := f.srv.currentEnv()
	if env.IsReadOnly(cluster) {
		return nil, status.Errorf(codes.PermissionDenied, "cluster %q is read-only", cluster)
	}

	if f.srv.fleet != nil {
		_, res := f.srv.fleet.Resolve(fleet.ClusterName(cluster), fleet.PurposeWrite)
		if res.Refused() {
			return nil, status.Error(codes.FailedPrecondition, res.Reason)
		}
		if res.Warn() && !req.GetForce() {
			return nil, status.Errorf(codes.FailedPrecondition, "%s; pass force=true to proceed", res.Reason)
		}
	} else if !env.IsReachable(cluster) {
		return nil, status.Errorf(codes.FailedPrecondition, "cluster %q is unreachable", cluster)
	}

	if f.srv.mutator == nil {
		return nil, status.Error(codes.Unimplemented, "no mutator configured")
	}

	resolved := proto.Clone(req).(*bosunv1.MutateResourceRequest)
	resolved.Ref.Cluster = cluster

	return f.srv.mutator.Mutate(ctx, resolved)
}

func (f *fleetService) WatchFleetStatus(req *bosunv1.WatchFleetStatusRequest, stream bosunv1.FleetService_WatchFleetStatusServer) error {
	ctx := stream.Context()
	ch := f.srv.subscribeFleetStatus(ctx)

	if req.GetIncludeInitial() {
		if err := stream.Send(f.srv.snapshotFleetStatus()); err != nil {
			return err
		}
	}

	for ev := range ch {
		if err := stream.Send(ev); err != nil {
			return err
		}
	}

	return nil
}

func (s *Server) subscribeFleetStatus(ctx context.Context) <-chan *bosunv1.FleetStatusEvent {
	ch := make(chan *bosunv1.FleetStatusEvent, 16)
	s.fleetMu.Lock()
	s.nextFleetSub++
	id := s.nextFleetSub
	s.fleetWatchers[id] = ch
	s.fleetMu.Unlock()

	go func() {
		<-ctx.Done()
		s.fleetMu.Lock()
		if existing, ok := s.fleetWatchers[id]; ok {
			delete(s.fleetWatchers, id)
			close(existing)
		}
		s.fleetMu.Unlock()
	}()

	return ch
}

func (s *Server) snapshotFleetStatus() *bosunv1.FleetStatusEvent {
	s.fleetMu.RLock()
	rev := s.fleetRev
	sel := s.fleetSelection.Clone()
	s.fleetMu.RUnlock()

	return s.buildFleetStatusEvent(rev, sel)
}

// FleetSelection returns a copy of the server's current active fleet selection.
func (s *Server) FleetSelection() workspace.FleetSelection {
	s.fleetMu.RLock()
	defer s.fleetMu.RUnlock()

	return s.fleetSelection.Clone()
}

func (s *Server) reconcileFleet(ctx context.Context, sel workspace.FleetSelection, excludeWorkspaceID string) (*bosunv1.FleetStatusEvent, error) {
	if len(sel.Contexts) == 0 {
		return nil, status.Error(codes.InvalidArgument, "fleet selection must include at least one context")
	}
	if sel.Primary == "" {
		sel.Primary = sel.Contexts[0]
	} else if !slices.Contains(sel.Contexts, sel.Primary) {
		return nil, status.Errorf(codes.InvalidArgument, "primary context %q is not in fleet selection", sel.Primary)
	}

	if s.fleet != nil {
		if err := s.fleet.Reconcile(ctx, sel.Contexts); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "reconcile fleet: %v", err)
		}
	}

	s.fleetMu.Lock()
	s.fleetSelection = sel.Clone()
	s.fleetMu.Unlock()

	s.syncWorkspaceFleets(sel, excludeWorkspaceID)

	return s.broadcastFleetStatus(), nil
}

func (s *Server) syncWorkspaceFleets(sel workspace.FleetSelection, excludeWorkspaceID string) {
	s.wsMu.RLock()
	entries := make([]*workspaceEntry, 0, len(s.workspaces))
	for id, entry := range s.workspaces {
		if id == excludeWorkspaceID {
			continue
		}
		entries = append(entries, entry)
	}
	s.wsMu.RUnlock()

	for _, entry := range entries {
		cur := entry.store.Snapshot().Fleet
		if cur.Primary == sel.Primary && slices.Equal(cur.Contexts, sel.Contexts) {
			continue
		}
		_, _, _ = entry.store.Dispatch(workspace.SetFleet{Fleet: sel.Clone()})
	}
}

func (s *Server) broadcastFleetStatus() *bosunv1.FleetStatusEvent {
	s.fleetMu.Lock()
	s.fleetRev++
	rev := s.fleetRev
	sel := s.fleetSelection.Clone()
	s.fleetMu.Unlock()

	ev := s.buildFleetStatusEvent(rev, sel)

	s.fleetMu.Lock()
	for _, ch := range s.fleetWatchers {
		cloned := proto.Clone(ev).(*bosunv1.FleetStatusEvent)
		select {
		case ch <- cloned:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- cloned:
			default:
			}
		}
	}
	s.fleetMu.Unlock()

	return ev
}

func (s *Server) buildFleetStatusEvent(rev uint64, sel workspace.FleetSelection) *bosunv1.FleetStatusEvent {
	env := s.currentEnv()
	var clusters []*bosunv1.ClusterStatus

	if s.fleet != nil {
		for _, sess := range s.fleet.Sessions() {
			ctxName := sess.Context()
			var lastErr string
			if err := sess.Err(); err != nil {
				lastErr = err.Error()
			}
			clusters = append(clusters, &bosunv1.ClusterStatus{
				Context:     ctxName,
				ClusterName: string(sess.Name()),
				Health:      ClusterHealthToProto(sess.Health()),
				ReadOnly:    env.IsReadOnly(ctxName),
				LastError:   lastErr,
			})
		}
	} else {
		for _, ctxName := range sel.Contexts {
			health := bosunv1.ClusterHealth_CLUSTER_HEALTH_LIVE
			if !env.IsReachable(ctxName) {
				health = bosunv1.ClusterHealth_CLUSTER_HEALTH_OFFLINE
			}
			clusters = append(clusters, &bosunv1.ClusterStatus{
				Context:     ctxName,
				ClusterName: ctxName,
				Health:      health,
				ReadOnly:    env.IsReadOnly(ctxName),
			})
		}
	}

	return &bosunv1.FleetStatusEvent{
		Revision:  rev,
		Selection: FleetSelectionToProto(sel),
		Clusters:  clusters,
	}
}
