// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package scryv1_test

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestProtoRoundTrip(t *testing.T) {
	now := timestamppb.New(time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC))
	podRef := &scryv1.ResourceRef{
		Cluster:   "prod-us-east",
		Namespace: "payments",
		Name:      "checkout-7f9b",
		Group:     false,
		Gvr:       "v1/pods",
	}

	cases := map[string]proto.Message{
		"common_capability_set": &scryv1.CapabilitySet{
			Allowed: []scryv1.Capability{
				scryv1.Capability_CAPABILITY_FILTER,
				scryv1.Capability_CAPABILITY_CLEAR_FILTER,
				scryv1.Capability_CAPABILITY_FAULTS_ONLY,
				scryv1.Capability_CAPABILITY_CLEAR_MARKS,
				scryv1.Capability_CAPABILITY_OPEN_LOGS,
				scryv1.Capability_CAPABILITY_SET_DRAWER,
				scryv1.Capability_CAPABILITY_SELECT_AGENT,
			},
			Denied: []*scryv1.DeniedCapability{
				{
					Capability: scryv1.Capability_CAPABILITY_MUTATE,
					Reason:     "context prod-us-east is read-only",
				},
			},
		},
		"fleet_status_event": &scryv1.FleetStatusEvent{
			Revision: 7,
			Selection: &scryv1.FleetSelection{
				Contexts: []string{"prod-us-east", "prod-eu-west"},
				Primary:  "prod-us-east",
			},
			Clusters: []*scryv1.ClusterStatus{
				{
					Context:       "prod-us-east",
					ClusterName:   "prod-us-east",
					Health:        scryv1.ClusterHealth_CLUSTER_HEALTH_LIVE,
					ReadOnly:      true,
					LastSync:      now,
					ServerVersion: "v1.31.2",
				},
				{
					Context:   "prod-eu-west",
					Health:    scryv1.ClusterHealth_CLUSTER_HEALTH_SYNCING,
					LastError: "",
				},
			},
		},
		"workspace_state_all_views": &scryv1.WorkspaceState{
			Revision:    42,
			WorkspaceId: "ws-default",
			Fleet: &scryv1.FleetSelection{
				Contexts: []string{"prod-us-east"},
				Primary:  "prod-us-east",
			},
			Stack: []*scryv1.ViewState{
				{View: &scryv1.ViewState_Table{Table: &scryv1.TableViewState{
					Gvr:         "v1/pods",
					Namespace:   "payments",
					Filter:      "checkout",
					FaultsOnly:  true,
					SortCol:     "AGE",
					SortAsc:     false,
					Wide:        true,
					Grouped:     false,
					SelectedRef: podRef,
					MarkedRefs:  []*scryv1.ResourceRef{podRef},
				}}},
				{View: &scryv1.ViewState_Detail{Detail: &scryv1.DetailViewState{
					Kind: scryv1.DetailKind_DETAIL_KIND_DESCRIBE,
					Ref:  podRef,
					Gvr:  "v1/pods",
				}}},
				{View: &scryv1.ViewState_Log{Log: &scryv1.LogViewState{
					Ref:         podRef,
					Gvr:         "v1/pods",
					Container:   "app",
					Interleaved: true,
					Follow:      true,
					Filter:      "error",
				}}},
				{View: &scryv1.ViewState_Flow{Flow: &scryv1.FlowViewState{Namespace: "payments"}}},
				{View: &scryv1.ViewState_Gpu{Gpu: &scryv1.GpuViewState{}}},
				{View: &scryv1.ViewState_Drift{Drift: &scryv1.DriftViewState{Namespace: "payments"}}},
			},
			ActiveAgentId: "sess-1",
			Drawer:        scryv1.DrawerState_DRAWER_STATE_SIDE,
		},
		"workspace_dispatch_command": &scryv1.DispatchRequest{
			WorkspaceId: "ws-default",
			Command: &scryv1.WorkspaceCommand{
				Command: &scryv1.WorkspaceCommand_SetFaultsOnly{
					SetFaultsOnly: &scryv1.SetFaultsOnlyCommand{Enabled: true},
				},
			},
		},
		"workspace_table_window_frame": &scryv1.TableWindowFrame{
			Revision:  12,
			Gvr:       "v1/pods",
			Namespace: "payments",
			Headers: []*scryv1.TableHeader{
				{Name: "CLUSTER", Sortable: true},
				{Name: "NAME", Sortable: true},
				{Name: "AGE", Align: "right", Sortable: true, TimeCol: true},
			},
			Offset:     0,
			TotalCount: 1,
			Rows: []*scryv1.TableRow{
				{
					Ref:       podRef,
					Cells:     []string{"prod-us-east", "checkout-7f9b", "4m"},
					Faulty:    true,
					Marked:    false,
					StyleHint: "error",
				},
			},
			StaleClusters:   []string{"staging"},
			SyncingClusters: []string{"prod-eu-west"},
			OfflineClusters: []string{"dr-west"},
		},
		"workspace_detail_and_log": &scryv1.LogLine{
			Ref:       podRef,
			Container: "app",
			Timestamp: now,
			Text:      "connection refused",
			IsStderr:  true,
		},
		"terminal_exec_start": &scryv1.ExecRequest{
			Payload: &scryv1.ExecRequest_Start{
				Start: &scryv1.ExecStart{
					Ref:       podRef,
					Container: "app",
					Command:   []string{"/bin/sh"},
					Tty:       true,
					Stdin:     true,
					Size:      &scryv1.TerminalSize{Cols: 120, Rows: 40},
				},
			},
		},
		"terminal_port_forward": &scryv1.PortForwardRequest{
			Payload: &scryv1.PortForwardRequest_Start{
				Start: &scryv1.PortForwardStart{
					Ref:        podRef,
					RemotePort: 8080,
					LocalPort:  18080,
					Address:    "127.0.0.1",
				},
			},
		},
		"agent_session_snapshot": &scryv1.SessionSnapshot{
			SessionId:     "sess-1",
			Title:         "Investigate checkout 500s",
			Summary:       "Checking pod restarts in payments",
			Status:        scryv1.SessionStatus_SESSION_STATUS_WAITING_APPROVAL,
			Unread:        true,
			Mode:          scryv1.AgentMode_AGENT_MODE_SAFETY,
			Model:         "claude-sonnet-4-6",
			PromptCount:   2,
			WritesEnabled: true,
			Provider:      "anthropic",
			AutoApproved:  []string{"prod-us-east"},
			PendingApproval: &scryv1.PendingApproval{
				ApprovalId: "appr-9",
				Tool:       "scale",
				Summary:    "replicas 2 -> 3",
				Diff:       "- replicas: 2\n+ replicas: 3",
				Clusters:   []string{"prod-us-east"},
				CanTrust:   true,
				Reason:     "traffic spike",
				Verb:       "scale",
				Object:     "prod-us-east/payments/checkout",
			},
			LastSeq:   14,
			CreatedAt: now,
			UpdatedAt: now,
		},
		"agent_transcript_event": &scryv1.TranscriptEvent{
			Seq:       14,
			SessionId: "sess-1",
			Timestamp: now,
			Event: &scryv1.TranscriptEvent_ToolCall{
				ToolCall: &scryv1.ToolCallEvent{
					CallId:        "call-1",
					Name:          "scale",
					ArgumentsJson: `{"replicas":3}`,
				},
			},
		},
		"agent_notice_event": &scryv1.TranscriptEvent{
			Seq:       15,
			SessionId: "sess-1",
			Timestamp: now,
			Event: &scryv1.TranscriptEvent_Notice{
				Notice: &scryv1.NoticeEvent{
					Level: "info",
					Text:  "auto-approve enabled for prod-us-east",
				},
			},
		},
		"agent_watch_info": &scryv1.ListWatchesResponse{
			Watches: []*scryv1.WatchInfo{
				{
					Id:        "w-1",
					SessionId: "sess-1",
					Label:     "checkout restarts",
					Kind:      "pod_restart",
					Cluster:   "prod-us-east",
					Namespace: "payments",
					Resource:  "checkout-7f9b",
					Action:    "triage",
					CreatedAt: now,
					ExpiresAt: now,
				},
			},
		},
	}

	for name, msg := range cases {
		t.Run(name, func(t *testing.T) {
			raw, err := proto.Marshal(msg)
			require.NoError(t, err)
			require.NotEmpty(t, raw)

			got := msg.ProtoReflect().New().Interface()
			require.NoError(t, proto.Unmarshal(raw, got))
			assert.True(t, proto.Equal(msg, got), "round-trip mismatch for %s", name)
		})
	}
}

type stubFleetServer struct {
	scryv1.UnimplementedFleetServiceServer
}

func (stubFleetServer) SetFleet(_ context.Context, req *scryv1.SetFleetRequest) (*scryv1.SetFleetResponse, error) {
	return &scryv1.SetFleetResponse{
		Active: req.GetSelection(),
		Clusters: []*scryv1.ClusterStatus{
			{Context: req.GetSelection().GetPrimary(), Health: scryv1.ClusterHealth_CLUSTER_HEALTH_LIVE},
		},
	}, nil
}

type stubWorkspaceServer struct {
	scryv1.UnimplementedWorkspaceServiceServer
}

func (stubWorkspaceServer) Dispatch(_ context.Context, req *scryv1.DispatchRequest) (*scryv1.DispatchResponse, error) {
	return &scryv1.DispatchResponse{
		State: &scryv1.WorkspaceState{
			Revision:    1,
			WorkspaceId: req.GetWorkspaceId(),
		},
	}, nil
}

func (stubWorkspaceServer) WatchTableWindow(_ *scryv1.WatchTableWindowRequest, stream grpc.ServerStreamingServer[scryv1.TableWindowFrame]) error {
	return stream.Send(&scryv1.TableWindowFrame{
		Revision:   1,
		Gvr:        "v1/pods",
		Namespace:  "default",
		TotalCount: 1,
		Rows: []*scryv1.TableRow{
			{
				Ref:   &scryv1.ResourceRef{Cluster: "dev", Namespace: "default", Name: "api-0", Gvr: "v1/pods"},
				Cells: []string{"dev", "api-0", "Running"},
			},
		},
	})
}

type stubTerminalServer struct {
	scryv1.UnimplementedTerminalServiceServer
}

func (stubTerminalServer) Exec(stream grpc.BidiStreamingServer[scryv1.ExecRequest, scryv1.ExecResponse]) error {
	for {
		req, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return stream.Send(&scryv1.ExecResponse{
				Payload: &scryv1.ExecResponse_Exit{Exit: &scryv1.ExecExit{Code: 0}},
			})
		}
		if err != nil {
			return err
		}
		if data := req.GetStdinData(); len(data) > 0 {
			if err := stream.Send(&scryv1.ExecResponse{
				Payload: &scryv1.ExecResponse_StdoutData{StdoutData: data},
			}); err != nil {
				return err
			}
		}
	}
}

type stubAgentServer struct {
	scryv1.UnimplementedAgentServiceServer
}

func (stubAgentServer) CreateSession(_ context.Context, req *scryv1.CreateSessionRequest) (*scryv1.CreateSessionResponse, error) {
	return &scryv1.CreateSessionResponse{
		Session: &scryv1.SessionSnapshot{
			SessionId: "sess-smoke",
			Title:     req.GetTitle(),
			Status:    scryv1.SessionStatus_SESSION_STATUS_IDLE,
			Mode:      req.GetMode(),
			Model:     req.GetModel(),
		},
	}, nil
}

func (stubAgentServer) AttachRunner(stream grpc.BidiStreamingServer[scryv1.RunnerMessage, scryv1.DaemonMessage]) error {
	msg, err := stream.Recv()
	if err != nil {
		return err
	}
	if msg.GetHello() != nil {
		return stream.Send(&scryv1.DaemonMessage{
			Payload: &scryv1.DaemonMessage_AssignTurn{
				AssignTurn: &scryv1.RunnerAssignTurn{
					SessionId: "sess-smoke",
					Prompt:    "check pods",
				},
			},
		})
	}
	return nil
}

func TestGRPCBufconnSmoke(t *testing.T) {
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	scryv1.RegisterFleetServiceServer(srv, stubFleetServer{})
	scryv1.RegisterWorkspaceServiceServer(srv, stubWorkspaceServer{})
	scryv1.RegisterTerminalServiceServer(srv, stubTerminalServer{})
	scryv1.RegisterAgentServiceServer(srv, stubAgentServer{})

	go func() {
		_ = srv.Serve(lis)
	}()
	t.Cleanup(func() {
		srv.GracefulStop()
		_ = lis.Close()
	})

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. FleetService unary smoke test.
	fleetClient := scryv1.NewFleetServiceClient(conn)
	fleetResp, err := fleetClient.SetFleet(ctx, &scryv1.SetFleetRequest{
		Selection: &scryv1.FleetSelection{Contexts: []string{"dev"}, Primary: "dev"},
	})
	require.NoError(t, err)
	assert.Equal(t, "dev", fleetResp.GetActive().GetPrimary())
	require.Len(t, fleetResp.GetClusters(), 1)
	assert.Equal(t, scryv1.ClusterHealth_CLUSTER_HEALTH_LIVE, fleetResp.GetClusters()[0].GetHealth())

	// 2. WorkspaceService unary + server-stream smoke test.
	wsClient := scryv1.NewWorkspaceServiceClient(conn)
	dispResp, err := wsClient.Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: "ws-1",
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_ClearFilter{ClearFilter: &scryv1.ClearFilterCommand{}},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(1), dispResp.GetState().GetRevision())

	winStream, err := wsClient.WatchTableWindow(ctx, &scryv1.WatchTableWindowRequest{
		WorkspaceId: "ws-1",
		Offset:      0,
		Limit:       25,
	})
	require.NoError(t, err)
	frame, err := winStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, "v1/pods", frame.GetGvr())
	require.Len(t, frame.GetRows(), 1)
	assert.Equal(t, "api-0", frame.GetRows()[0].GetRef().GetName())

	// 3. TerminalService bidi stream smoke test.
	termClient := scryv1.NewTerminalServiceClient(conn)
	execStream, err := termClient.Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, execStream.Send(&scryv1.ExecRequest{
		Payload: &scryv1.ExecRequest_Start{Start: &scryv1.ExecStart{Container: "app", Tty: true}},
	}))
	require.NoError(t, execStream.Send(&scryv1.ExecRequest{
		Payload: &scryv1.ExecRequest_StdinData{StdinData: []byte("echo hi\n")},
	}))
	require.NoError(t, execStream.CloseSend())

	out, err := execStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, []byte("echo hi\n"), out.GetStdoutData())

	exitMsg, err := execStream.Recv()
	require.NoError(t, err)
	require.NotNil(t, exitMsg.GetExit())
	assert.Equal(t, int32(0), exitMsg.GetExit().GetCode())

	// 4. AgentService unary + AttachRunner bidi smoke test.
	agentClient := scryv1.NewAgentServiceClient(conn)
	sessResp, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{
		WorkspaceId: "ws-1",
		Title:       "triage",
		Mode:        scryv1.AgentMode_AGENT_MODE_SAFETY,
		Model:       "claude-sonnet-4-6",
	})
	require.NoError(t, err)
	assert.Equal(t, "sess-smoke", sessResp.GetSession().GetSessionId())

	runnerStream, err := agentClient.AttachRunner(ctx)
	require.NoError(t, err)
	require.NoError(t, runnerStream.Send(&scryv1.RunnerMessage{
		Payload: &scryv1.RunnerMessage_Hello{
			Hello: &scryv1.RunnerHello{RunnerId: "r-1", Name: "builtin"},
		},
	}))
	assign, err := runnerStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, "check pods", assign.GetAssignTurn().GetPrompt())
	require.NoError(t, runnerStream.CloseSend())
}
