// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package bosunv1_test

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/fraser-isbester/bosun/internal/api/bosunv1"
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
	podRef := &bosunv1.ResourceRef{
		Cluster:   "prod-us-east",
		Namespace: "payments",
		Name:      "checkout-7f9b",
		Group:     false,
		Gvr:       "v1/pods",
	}

	cases := map[string]proto.Message{
		"common_capability_set": &bosunv1.CapabilitySet{
			Allowed: []bosunv1.Capability{
				bosunv1.Capability_CAPABILITY_FILTER,
				bosunv1.Capability_CAPABILITY_CLEAR_FILTER,
				bosunv1.Capability_CAPABILITY_FAULTS_ONLY,
				bosunv1.Capability_CAPABILITY_CLEAR_MARKS,
				bosunv1.Capability_CAPABILITY_OPEN_LOGS,
				bosunv1.Capability_CAPABILITY_SET_DRAWER,
				bosunv1.Capability_CAPABILITY_SELECT_AGENT,
			},
			Denied: []*bosunv1.DeniedCapability{
				{
					Capability: bosunv1.Capability_CAPABILITY_MUTATE,
					Reason:     "context prod-us-east is read-only",
				},
			},
		},
		"fleet_status_event": &bosunv1.FleetStatusEvent{
			Revision: 7,
			Selection: &bosunv1.FleetSelection{
				Contexts: []string{"prod-us-east", "prod-eu-west"},
				Primary:  "prod-us-east",
			},
			Clusters: []*bosunv1.ClusterStatus{
				{
					Context:       "prod-us-east",
					ClusterName:   "prod-us-east",
					Health:        bosunv1.ClusterHealth_CLUSTER_HEALTH_LIVE,
					ReadOnly:      true,
					LastSync:      now,
					ServerVersion: "v1.31.2",
				},
				{
					Context:   "prod-eu-west",
					Health:    bosunv1.ClusterHealth_CLUSTER_HEALTH_SYNCING,
					LastError: "",
				},
			},
		},
		"workspace_state_all_views": &bosunv1.WorkspaceState{
			Revision:    42,
			WorkspaceId: "ws-default",
			Fleet: &bosunv1.FleetSelection{
				Contexts: []string{"prod-us-east"},
				Primary:  "prod-us-east",
			},
			Stack: []*bosunv1.ViewState{
				{View: &bosunv1.ViewState_Table{Table: &bosunv1.TableViewState{
					Gvr:         "v1/pods",
					Namespace:   "payments",
					Filter:      "checkout",
					FaultsOnly:  true,
					SortCol:     "AGE",
					SortAsc:     false,
					Wide:        true,
					Grouped:     false,
					SelectedRef: podRef,
					MarkedRefs:  []*bosunv1.ResourceRef{podRef},
				}}},
				{View: &bosunv1.ViewState_Detail{Detail: &bosunv1.DetailViewState{
					Kind: bosunv1.DetailKind_DETAIL_KIND_DESCRIBE,
					Ref:  podRef,
					Gvr:  "v1/pods",
				}}},
				{View: &bosunv1.ViewState_Log{Log: &bosunv1.LogViewState{
					Ref:         podRef,
					Gvr:         "v1/pods",
					Container:   "app",
					Interleaved: true,
					Follow:      true,
					Filter:      "error",
				}}},
				{View: &bosunv1.ViewState_Flow{Flow: &bosunv1.FlowViewState{Namespace: "payments"}}},
				{View: &bosunv1.ViewState_Gpu{Gpu: &bosunv1.GpuViewState{}}},
				{View: &bosunv1.ViewState_Drift{Drift: &bosunv1.DriftViewState{Namespace: "payments"}}},
			},
			ActiveAgentId: "sess-1",
			Drawer:        bosunv1.DrawerState_DRAWER_STATE_SIDE,
		},
		"workspace_dispatch_command": &bosunv1.DispatchRequest{
			WorkspaceId: "ws-default",
			Command: &bosunv1.WorkspaceCommand{
				Command: &bosunv1.WorkspaceCommand_SetFaultsOnly{
					SetFaultsOnly: &bosunv1.SetFaultsOnlyCommand{Enabled: true},
				},
			},
		},
		"workspace_table_window_frame": &bosunv1.TableWindowFrame{
			Revision:  12,
			Gvr:       "v1/pods",
			Namespace: "payments",
			Headers: []*bosunv1.TableHeader{
				{Name: "CLUSTER", Sortable: true},
				{Name: "NAME", Sortable: true},
				{Name: "AGE", Align: "right", Sortable: true, TimeCol: true},
			},
			Offset:     0,
			TotalCount: 1,
			Rows: []*bosunv1.TableRow{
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
		"workspace_detail_and_log": &bosunv1.LogLine{
			Ref:       podRef,
			Container: "app",
			Timestamp: now,
			Text:      "connection refused",
			IsStderr:  true,
		},
		"terminal_exec_start": &bosunv1.ExecRequest{
			Payload: &bosunv1.ExecRequest_Start{
				Start: &bosunv1.ExecStart{
					Ref:       podRef,
					Container: "app",
					Command:   []string{"/bin/sh"},
					Tty:       true,
					Stdin:     true,
					Size:      &bosunv1.TerminalSize{Cols: 120, Rows: 40},
				},
			},
		},
		"terminal_port_forward": &bosunv1.PortForwardRequest{
			Payload: &bosunv1.PortForwardRequest_Start{
				Start: &bosunv1.PortForwardStart{
					Ref:        podRef,
					RemotePort: 8080,
					LocalPort:  18080,
					Address:    "127.0.0.1",
				},
			},
		},
		"agent_session_snapshot": &bosunv1.SessionSnapshot{
			SessionId:     "sess-1",
			Title:         "Investigate checkout 500s",
			Summary:       "Checking pod restarts in payments",
			Status:        bosunv1.SessionStatus_SESSION_STATUS_WAITING_APPROVAL,
			Unread:        true,
			Mode:          bosunv1.AgentMode_AGENT_MODE_SAFETY,
			Model:         "claude-sonnet-4-6",
			PromptCount:   2,
			WritesEnabled: true,
			Provider:      "anthropic",
			AutoApproved:  []string{"prod-us-east"},
			PendingApproval: &bosunv1.PendingApproval{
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
		"agent_transcript_event": &bosunv1.TranscriptEvent{
			Seq:       14,
			SessionId: "sess-1",
			Timestamp: now,
			Event: &bosunv1.TranscriptEvent_ToolCall{
				ToolCall: &bosunv1.ToolCallEvent{
					CallId:        "call-1",
					Name:          "scale",
					ArgumentsJson: `{"replicas":3}`,
				},
			},
		},
		"agent_notice_event": &bosunv1.TranscriptEvent{
			Seq:       15,
			SessionId: "sess-1",
			Timestamp: now,
			Event: &bosunv1.TranscriptEvent_Notice{
				Notice: &bosunv1.NoticeEvent{
					Level: "info",
					Text:  "auto-approve enabled for prod-us-east",
				},
			},
		},
		"agent_watch_info": &bosunv1.ListWatchesResponse{
			Watches: []*bosunv1.WatchInfo{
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
	bosunv1.UnimplementedFleetServiceServer
}

func (stubFleetServer) SetFleet(_ context.Context, req *bosunv1.SetFleetRequest) (*bosunv1.SetFleetResponse, error) {
	return &bosunv1.SetFleetResponse{
		Active: req.GetSelection(),
		Clusters: []*bosunv1.ClusterStatus{
			{Context: req.GetSelection().GetPrimary(), Health: bosunv1.ClusterHealth_CLUSTER_HEALTH_LIVE},
		},
	}, nil
}

type stubWorkspaceServer struct {
	bosunv1.UnimplementedWorkspaceServiceServer
}

func (stubWorkspaceServer) Dispatch(_ context.Context, req *bosunv1.DispatchRequest) (*bosunv1.DispatchResponse, error) {
	return &bosunv1.DispatchResponse{
		State: &bosunv1.WorkspaceState{
			Revision:    1,
			WorkspaceId: req.GetWorkspaceId(),
		},
	}, nil
}

func (stubWorkspaceServer) WatchTableWindow(_ *bosunv1.WatchTableWindowRequest, stream grpc.ServerStreamingServer[bosunv1.TableWindowFrame]) error {
	return stream.Send(&bosunv1.TableWindowFrame{
		Revision:   1,
		Gvr:        "v1/pods",
		Namespace:  "default",
		TotalCount: 1,
		Rows: []*bosunv1.TableRow{
			{
				Ref:   &bosunv1.ResourceRef{Cluster: "dev", Namespace: "default", Name: "api-0", Gvr: "v1/pods"},
				Cells: []string{"dev", "api-0", "Running"},
			},
		},
	})
}

type stubTerminalServer struct {
	bosunv1.UnimplementedTerminalServiceServer
}

func (stubTerminalServer) Exec(stream grpc.BidiStreamingServer[bosunv1.ExecRequest, bosunv1.ExecResponse]) error {
	for {
		req, err := stream.Recv()
		if err == io.EOF {
			return stream.Send(&bosunv1.ExecResponse{
				Payload: &bosunv1.ExecResponse_Exit{Exit: &bosunv1.ExecExit{Code: 0}},
			})
		}
		if err != nil {
			return err
		}
		if data := req.GetStdinData(); len(data) > 0 {
			if err := stream.Send(&bosunv1.ExecResponse{
				Payload: &bosunv1.ExecResponse_StdoutData{StdoutData: data},
			}); err != nil {
				return err
			}
		}
	}
}

type stubAgentServer struct {
	bosunv1.UnimplementedAgentServiceServer
}

func (stubAgentServer) CreateSession(_ context.Context, req *bosunv1.CreateSessionRequest) (*bosunv1.CreateSessionResponse, error) {
	return &bosunv1.CreateSessionResponse{
		Session: &bosunv1.SessionSnapshot{
			SessionId: "sess-smoke",
			Title:     req.GetTitle(),
			Status:    bosunv1.SessionStatus_SESSION_STATUS_IDLE,
			Mode:      req.GetMode(),
			Model:     req.GetModel(),
		},
	}, nil
}

func (stubAgentServer) AttachRunner(stream grpc.BidiStreamingServer[bosunv1.RunnerMessage, bosunv1.DaemonMessage]) error {
	msg, err := stream.Recv()
	if err != nil {
		return err
	}
	if msg.GetHello() != nil {
		return stream.Send(&bosunv1.DaemonMessage{
			Payload: &bosunv1.DaemonMessage_AssignTurn{
				AssignTurn: &bosunv1.RunnerAssignTurn{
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
	bosunv1.RegisterFleetServiceServer(srv, stubFleetServer{})
	bosunv1.RegisterWorkspaceServiceServer(srv, stubWorkspaceServer{})
	bosunv1.RegisterTerminalServiceServer(srv, stubTerminalServer{})
	bosunv1.RegisterAgentServiceServer(srv, stubAgentServer{})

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
	fleetClient := bosunv1.NewFleetServiceClient(conn)
	fleetResp, err := fleetClient.SetFleet(ctx, &bosunv1.SetFleetRequest{
		Selection: &bosunv1.FleetSelection{Contexts: []string{"dev"}, Primary: "dev"},
	})
	require.NoError(t, err)
	assert.Equal(t, "dev", fleetResp.GetActive().GetPrimary())
	require.Len(t, fleetResp.GetClusters(), 1)
	assert.Equal(t, bosunv1.ClusterHealth_CLUSTER_HEALTH_LIVE, fleetResp.GetClusters()[0].GetHealth())

	// 2. WorkspaceService unary + server-stream smoke test.
	wsClient := bosunv1.NewWorkspaceServiceClient(conn)
	dispResp, err := wsClient.Dispatch(ctx, &bosunv1.DispatchRequest{
		WorkspaceId: "ws-1",
		Command: &bosunv1.WorkspaceCommand{
			Command: &bosunv1.WorkspaceCommand_ClearFilter{ClearFilter: &bosunv1.ClearFilterCommand{}},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(1), dispResp.GetState().GetRevision())

	winStream, err := wsClient.WatchTableWindow(ctx, &bosunv1.WatchTableWindowRequest{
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
	termClient := bosunv1.NewTerminalServiceClient(conn)
	execStream, err := termClient.Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, execStream.Send(&bosunv1.ExecRequest{
		Payload: &bosunv1.ExecRequest_Start{Start: &bosunv1.ExecStart{Container: "app", Tty: true}},
	}))
	require.NoError(t, execStream.Send(&bosunv1.ExecRequest{
		Payload: &bosunv1.ExecRequest_StdinData{StdinData: []byte("echo hi\n")},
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
	agentClient := bosunv1.NewAgentServiceClient(conn)
	sessResp, err := agentClient.CreateSession(ctx, &bosunv1.CreateSessionRequest{
		WorkspaceId: "ws-1",
		Title:       "triage",
		Mode:        bosunv1.AgentMode_AGENT_MODE_SAFETY,
		Model:       "claude-sonnet-4-6",
	})
	require.NoError(t, err)
	assert.Equal(t, "sess-smoke", sessResp.GetSession().GetSessionId())

	runnerStream, err := agentClient.AttachRunner(ctx)
	require.NoError(t, err)
	require.NoError(t, runnerStream.Send(&bosunv1.RunnerMessage{
		Payload: &bosunv1.RunnerMessage_Hello{
			Hello: &bosunv1.RunnerHello{RunnerId: "r-1", Name: "builtin"},
		},
	}))
	assign, err := runnerStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, "check pods", assign.GetAssignTurn().GetPrompt())
	require.NoError(t, runnerStream.CloseSend())
}
