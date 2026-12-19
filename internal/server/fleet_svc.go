// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server

import (
	"context"
	"slices"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/fleet"
	"github.com/fraser-isbester/scry/internal/workspace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type fleetService struct {
	scryv1.UnimplementedFleetServiceServer
	srv *Server
}

func (f *fleetService) SetFleet(ctx context.Context, req *scryv1.SetFleetRequest) (*scryv1.SetFleetResponse, error) {
	sel := FleetSelectionFromProto(req.GetSelection())
	ev, err := f.srv.reconcileFleet(ctx, sel, "")
	if err != nil {
		return nil, err
	}

	return &scryv1.SetFleetResponse{
		Active:   ev.GetSelection(),
		Clusters: ev.GetClusters(),
	}, nil
}

func (f *fleetService) RedialCluster(ctx context.Context, req *scryv1.RedialClusterRequest) (*scryv1.RedialClusterResponse, error) {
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
	var st *scryv1.ClusterStatus
	for _, cl := range ev.GetClusters() {
		if cl.GetContext() == ctxName {
			st = cl
			break
		}
	}

	return &scryv1.RedialClusterResponse{Status: st}, nil
}

func (f *fleetService) MutateResource(ctx context.Context, req *scryv1.MutateResourceRequest) (*scryv1.MutateResourceResponse, error) {
	ref := req.GetRef()
	if ref == nil || ref.GetName() == "" {
		return nil, status.Error(codes.InvalidArgument, "resource ref with name is required")
	}
	if req.GetAction() == scryv1.MutationAction_MUTATION_ACTION_UNSPECIFIED {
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

	resolved := proto.Clone(req).(*scryv1.MutateResourceRequest)
	resolved.Ref.Cluster = cluster

	return f.srv.mutator.Mutate(ctx, resolved)
}

func (f *fleetService) WatchFleetStatus(req *scryv1.WatchFleetStatusRequest, stream scryv1.FleetService_WatchFleetStatusServer) error {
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

func (s *Server) subscribeFleetStatus(ctx context.Context) <-chan *scryv1.FleetStatusEvent {
	ch := make(chan *scryv1.FleetStatusEvent, 16)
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

func (s *Server) snapshotFleetStatus() *scryv1.FleetStatusEvent {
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

func (s *Server) reconcileFleet(ctx context.Context, sel workspace.FleetSelection, excludeWorkspaceID string) (*scryv1.FleetStatusEvent, error) {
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

func (s *Server) broadcastFleetStatus() *scryv1.FleetStatusEvent {
	s.fleetMu.Lock()
	s.fleetRev++
	rev := s.fleetRev
	sel := s.fleetSelection.Clone()
	s.fleetMu.Unlock()

	ev := s.buildFleetStatusEvent(rev, sel)

	s.fleetMu.Lock()
	for _, ch := range s.fleetWatchers {
		cloned := proto.Clone(ev).(*scryv1.FleetStatusEvent)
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

func (s *Server) buildFleetStatusEvent(rev uint64, sel workspace.FleetSelection) *scryv1.FleetStatusEvent {
	env := s.currentEnv()
	var clusters []*scryv1.ClusterStatus

	if s.fleet != nil {
		for _, sess := range s.fleet.Sessions() {
			ctxName := sess.Context()
			var lastErr string
			if err := sess.Err(); err != nil {
				lastErr = err.Error()
			}
			clusters = append(clusters, &scryv1.ClusterStatus{
				Context:     ctxName,
				ClusterName: string(sess.Name()),
				Health:      ClusterHealthToProto(sess.Health()),
				ReadOnly:    env.IsReadOnly(ctxName),
				LastError:   lastErr,
			})
		}
	} else {
		for _, ctxName := range sel.Contexts {
			health := scryv1.ClusterHealth_CLUSTER_HEALTH_LIVE
			if !env.IsReachable(ctxName) {
				health = scryv1.ClusterHealth_CLUSTER_HEALTH_OFFLINE
			}
			clusters = append(clusters, &scryv1.ClusterStatus{
				Context:     ctxName,
				ClusterName: ctxName,
				Health:      health,
				ReadOnly:    env.IsReadOnly(ctxName),
			})
		}
	}

	return &scryv1.FleetStatusEvent{
		Revision:  rev,
		Selection: FleetSelectionToProto(sel),
		Clusters:  clusters,
	}
}
