// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server

import (
	"context"
	"errors"
	"slices"

	"github.com/fraser-isbester/bosun/internal/api/bosunv1"
	"github.com/fraser-isbester/bosun/internal/workspace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type workspaceService struct {
	bosunv1.UnimplementedWorkspaceServiceServer
	srv *Server
}

func (w *workspaceService) Dispatch(ctx context.Context, req *bosunv1.DispatchRequest) (*bosunv1.DispatchResponse, error) {
	cmd, err := WorkspaceCommandFromProto(req.GetCommand())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%v", err)
	}

	wsID := req.GetWorkspaceId()
	if wsID == "" {
		wsID = DefaultWorkspaceID
	}
	entry := w.srv.getOrCreateWorkspace(wsID)

	if sf, ok := cmd.(workspace.SetFleet); ok {
		if _, err := w.srv.reconcileFleet(ctx, sf.Fleet, wsID); err != nil {
			return nil, err
		}
	}

	next, _, err := entry.store.Dispatch(cmd)
	if err != nil {
		return nil, mapWorkspaceErr(err)
	}

	caps := entry.store.Capabilities()

	return &bosunv1.DispatchResponse{
		State: WorkspaceStateToProto(&next, caps),
	}, nil
}

func (w *workspaceService) SetViewport(_ context.Context, req *bosunv1.SetViewportRequest) (*bosunv1.SetViewportResponse, error) {
	entry := w.srv.getOrCreateWorkspace(req.GetWorkspaceId())
	rev := entry.setViewport(req.GetOffset(), req.GetLimit(), req.GetWidth(), req.GetHeight())

	return &bosunv1.SetViewportResponse{Revision: rev}, nil
}

func (w *workspaceService) WatchWorkspace(req *bosunv1.WatchWorkspaceRequest, stream bosunv1.WorkspaceService_WatchWorkspaceServer) error {
	entry := w.srv.getOrCreateWorkspace(req.GetWorkspaceId())
	ch, err := entry.store.Subscribe(stream.Context(), req.GetSinceRevision())
	if err != nil {
		return status.Errorf(codes.Internal, "subscribe workspace: %v", err)
	}

	for ev := range ch {
		if err := stream.Send(&bosunv1.WorkspaceEvent{
			State: WorkspaceStateToProto(&ev.State, ev.Capabilities),
		}); err != nil {
			return err
		}
	}

	return nil
}

type tableSubKey struct {
	gvr        string
	namespace  string
	filter     string
	faultsOnly bool
	sortCol    string
	sortAsc    bool
	wide       bool
	grouped    bool
	primary    string
	contexts   string
}

func makeTableSubKey(sel workspace.FleetSelection, tv *workspace.TableView) tableSubKey {
	ctxs := ""
	for i, c := range sel.Contexts {
		if i > 0 {
			ctxs += ","
		}
		ctxs += c
	}

	return tableSubKey{
		gvr:        tv.GVR.String(),
		namespace:  tv.Namespace,
		filter:     tv.Filter,
		faultsOnly: tv.FaultsOnly,
		sortCol:    tv.SortCol,
		sortAsc:    tv.SortAsc,
		wide:       tv.Wide,
		grouped:    tv.Grouped,
		primary:    sel.Primary,
		contexts:   ctxs,
	}
}

func (w *workspaceService) WatchTableWindow(req *bosunv1.WatchTableWindowRequest, stream bosunv1.WorkspaceService_WatchTableWindowServer) error {
	if w.srv.tableProv == nil {
		return status.Error(codes.Unimplemented, "no table provider configured")
	}

	ctx := stream.Context()
	entry := w.srv.getOrCreateWorkspace(req.GetWorkspaceId())

	wsCh, err := entry.store.Subscribe(ctx, 0)
	if err != nil {
		return status.Errorf(codes.Internal, "subscribe workspace: %v", err)
	}
	vpCh := entry.subscribeViewport(ctx)

	vp := entry.currentViewport()
	if req.GetOffset() > 0 || req.GetLimit() > 0 {
		vp.offset = req.GetOffset()
		vp.limit = req.GetLimit()
	}

	var (
		tableCh      <-chan TableSnapshot
		cancelTable  context.CancelFunc
		hasKey       bool
		curKey       tableSubKey
		hasSnap      bool
		lastSnap     TableSnapshot
		frameVersion uint64
	)
	stopTable := func() {
		if cancelTable != nil {
			cancelTable()
			cancelTable = nil
		}
		tableCh = nil
	}
	defer stopTable()

	sendWindow := func() error {
		if !hasSnap {
			return nil
		}
		frameVersion++
		frame := sliceTableWindow(&lastSnap, vp, frameVersion)
		return stream.Send(frame)
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-wsCh:
			if !ok {
				return nil
			}
			tv, isTable := ev.State.Top().(workspace.TableView)
			if !isTable {
				stopTable()
				hasKey = false
				hasSnap = false
				continue
			}
			key := makeTableSubKey(ev.State.Fleet, &tv)
			if !hasKey || key != curKey {
				stopTable()
				tctx, cancel := context.WithCancel(ctx)
				ch, watchErr := w.srv.tableProv.WatchTable(tctx, ev.State.Fleet.Clone(), tv)
				if watchErr != nil {
					cancel()
					return status.Errorf(codes.Internal, "watch table: %v", watchErr)
				}
				cancelTable = cancel
				tableCh = ch
				curKey = key
				hasKey = true
			}
		case nextVP, ok := <-vpCh:
			if !ok {
				return nil
			}
			vp = nextVP
			if err := sendWindow(); err != nil {
				return err
			}
		case snap, ok := <-tableCh:
			if !ok {
				tableCh = nil
				continue
			}
			lastSnap = snap
			hasSnap = true
			if err := sendWindow(); err != nil {
				return err
			}
		}
	}
}

func sliceTableWindow(snap *TableSnapshot, vp viewportState, fallbackRev uint64) *bosunv1.TableWindowFrame {
	total := uint32(len(snap.Rows))
	offset := min(vp.offset, total)

	windowLen := vp.limit
	if windowLen == 0 {
		windowLen = vp.height
	}
	end := total
	if windowLen > 0 {
		end = min(offset+windowLen, total)
	}

	rev := snap.Revision
	if rev == 0 {
		rev = fallbackRev
	}

	rows := make([]*bosunv1.TableRow, end-offset)
	copy(rows, snap.Rows[offset:end])

	return &bosunv1.TableWindowFrame{
		Revision:        rev,
		Gvr:             snap.GVR,
		Namespace:       snap.Namespace,
		Headers:         slices.Clone(snap.Headers),
		Offset:          offset,
		TotalCount:      total,
		Rows:            rows,
		StaleClusters:   slices.Clone(snap.StaleClusters),
		SyncingClusters: slices.Clone(snap.SyncingClusters),
		OfflineClusters: slices.Clone(snap.OfflineClusters),
	}
}

func (w *workspaceService) StreamDetail(req *bosunv1.StreamDetailRequest, stream bosunv1.WorkspaceService_StreamDetailServer) error {
	if w.srv.detailProv == nil {
		return status.Error(codes.Unimplemented, "no detail provider configured")
	}
	if req.GetRef() == nil || req.GetRef().GetName() == "" {
		return status.Error(codes.InvalidArgument, "resource ref with name is required")
	}
	if req.GetRef().GetGroup() {
		return status.Error(codes.FailedPrecondition, "detail view is not supported on multi-cluster group rows")
	}
	if _, err := DetailKindFromProto(req.GetKind()); err != nil {
		return status.Errorf(codes.InvalidArgument, "%v", err)
	}

	return w.srv.detailProv.StreamDetail(stream.Context(), req, stream.Send)
}

func (w *workspaceService) StreamLogs(req *bosunv1.StreamLogsRequest, stream bosunv1.WorkspaceService_StreamLogsServer) error {
	if w.srv.logProv == nil {
		return status.Error(codes.Unimplemented, "no log provider configured")
	}
	if req.GetRef() == nil || req.GetRef().GetName() == "" {
		return status.Error(codes.InvalidArgument, "resource ref with name is required")
	}
	if req.GetRef().GetGroup() {
		return status.Error(codes.FailedPrecondition, "logs are not supported on multi-cluster group rows")
	}

	return w.srv.logProv.StreamLogs(stream.Context(), req, stream.Send)
}

func mapWorkspaceErr(err error) error {
	switch {
	case errors.Is(err, workspace.ErrInvalidCommand),
		errors.Is(err, workspace.ErrInvalidView),
		errors.Is(err, workspace.ErrInvalidFleet),
		errors.Is(err, workspace.ErrInvalidTarget):
		return status.Errorf(codes.InvalidArgument, "%v", err)
	case errors.Is(err, workspace.ErrIllegalTransition),
		errors.Is(err, workspace.ErrGroupRow),
		errors.Is(err, workspace.ErrUnreachableCluster):
		return status.Errorf(codes.FailedPrecondition, "%v", err)
	default:
		return status.Errorf(codes.Internal, "%v", err)
	}
}
