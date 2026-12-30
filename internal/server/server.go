// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// Package server implements the scry core gRPC daemon: named workspace stores,
// durable agent session management, pluggable runner hub, fleet gating,
// terminal proxying, UDS/bufconn transports, and idle-timeout lifecycle.
package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"sync"
	"time"

	"github.com/fraser-isbester/scry/internal/agent/watch"
	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/fleet"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/fraser-isbester/scry/internal/workspace"
	"google.golang.org/grpc"
)

// DefaultWorkspaceID is the workspace automatically created on server startup
// and used when a client omits workspace_id.
const DefaultWorkspaceID = "default"

// TableSnapshot is the full, unwindowed table data produced by a TableProvider.
// WatchTableWindow slices [offset, offset+limit] into a TableWindowFrame.
type TableSnapshot struct {
	Revision        uint64
	GVR             string
	Namespace       string
	Headers         []*scryv1.TableHeader
	Rows            []*scryv1.TableRow
	StaleClusters   []string
	SyncingClusters []string
	OfflineClusters []string
}

// TableProvider supplies live table snapshots for a workspace's active TableView.
type TableProvider interface {
	WatchTable(ctx context.Context, sel workspace.FleetSelection, view workspace.TableView) (<-chan TableSnapshot, error)
}

// DetailProvider streams resource detail content (YAML, describe, events).
type DetailProvider interface {
	StreamDetail(ctx context.Context, req *scryv1.StreamDetailRequest, send func(*scryv1.DetailChunk) error) error
}

// LogProvider streams container or workload log lines.
type LogProvider interface {
	StreamLogs(ctx context.Context, req *scryv1.StreamLogsRequest, send func(*scryv1.LogLine) error) error
}

// Mutator executes a resource mutation after the server verifies per-context
// read-only, group-row, and cluster health gates.
type Mutator interface {
	Mutate(ctx context.Context, req *scryv1.MutateResourceRequest) (*scryv1.MutateResourceResponse, error)
}

// TerminalProvider handles interactive container exec and port-forward streams.
type TerminalProvider interface {
	Exec(ctx context.Context, start *scryv1.ExecStart, in <-chan *scryv1.ExecRequest, send func(*scryv1.ExecResponse) error) error
	PortForward(ctx context.Context, start *scryv1.PortForwardStart, in <-chan *scryv1.PortForwardRequest, send func(*scryv1.PortForwardResponse) error) error
}

// Options configures a scry core Server.
type Options struct {
	// Sessions is an existing durable sessionlog.Store. If nil, SessionDir is
	// opened; if both are empty, an ephemeral temp directory is created and
	// removed on Close.
	Sessions   *sessionlog.Store
	SessionDir string

	// Fleet is an optional multi-cluster fleet manager.
	Fleet *fleet.Fleet

	// InitialWorkspace overrides the initial state of the "default" workspace
	// (and template for newly created workspaces).
	InitialWorkspace *workspace.State

	// EnvProvider supplies workspace.Env for capability evaluation and write
	// gating. If nil, the server synthesizes Env from Fleet and ReadOnlyContexts.
	EnvProvider func() workspace.Env

	// ReadOnlyContexts marks cluster contexts as read-only when EnvProvider is nil.
	ReadOnlyContexts map[string]bool

	// Injectable resource providers.
	TableProvider    TableProvider
	DetailProvider   DetailProvider
	LogProvider      LogProvider
	TerminalProvider TerminalProvider
	Mutator          Mutator

	// BuiltinRunner is an optional in-process agent Runner.
	BuiltinRunner Runner

	// RequireRunnerToken enforces scoped token authentication on AttachRunner.
	RequireRunnerToken bool

	// IdleTimeout closes IdleNotify() after the server has had zero active
	// streams, RPCs, and agent turns for this duration. Zero disables it.
	IdleTimeout time.Duration

	// GRPCServerOptions are appended when constructing the underlying grpc.Server.
	GRPCServerOptions []grpc.ServerOption
}

type viewportState struct {
	offset   uint32
	limit    uint32
	width    uint32
	height   uint32
	revision uint64
}

type workspaceEntry struct {
	store      *workspace.Store
	vpMu       sync.RWMutex
	viewport   viewportState
	vpWatchers map[uint64]chan viewportState
	nextVPSub  uint64
}

func newWorkspaceEntry(store *workspace.Store) *workspaceEntry {
	return &workspaceEntry{
		store:      store,
		vpWatchers: make(map[uint64]chan viewportState),
	}
}

func (e *workspaceEntry) setViewport(offset, limit, width, height uint32) uint64 {
	e.vpMu.Lock()
	e.viewport.offset = offset
	e.viewport.limit = limit
	e.viewport.width = width
	e.viewport.height = height
	e.viewport.revision++
	vp := e.viewport
	for _, ch := range e.vpWatchers {
		select {
		case ch <- vp:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- vp:
			default:
			}
		}
	}
	e.vpMu.Unlock()

	return vp.revision
}

func (e *workspaceEntry) currentViewport() viewportState {
	e.vpMu.RLock()
	defer e.vpMu.RUnlock()

	return e.viewport
}

func (e *workspaceEntry) subscribeViewport(ctx context.Context) <-chan viewportState {
	ch := make(chan viewportState, 4)
	e.vpMu.Lock()
	e.nextVPSub++
	id := e.nextVPSub
	e.vpWatchers[id] = ch
	e.vpMu.Unlock()

	go func() {
		<-ctx.Done()
		e.vpMu.Lock()
		if existing, ok := e.vpWatchers[id]; ok {
			delete(e.vpWatchers, id)
			close(existing)
		}
		e.vpMu.Unlock()
	}()

	return ch
}

// Server is the core scry daemon hosting gRPC services, workspace stores,
// durable agent sessions, and pluggable runners.
type Server struct {
	opts Options

	grpcSrv *grpc.Server

	sessions      *sessionlog.Store
	ownsSessions  bool
	ephemeralDir  string
	fleet         *fleet.Fleet
	unsubFleet    func()
	tableProv     TableProvider
	detailProv    DetailProvider
	logProv       LogProvider
	terminalProv  TerminalProvider
	mutator       Mutator
	builtinRunner Runner

	wsMu       sync.RWMutex
	workspaces map[string]*workspaceEntry

	fleetMu        sync.RWMutex
	fleetRev       uint64
	fleetSelection workspace.FleetSelection
	fleetWatchers  map[uint64]chan *scryv1.FleetStatusEvent
	nextFleetSub   uint64

	// approvalMu makes checking and answering an approval one step, so that two
	// clients cannot both answer it.
	approvalMu sync.Mutex

	agentMu       sync.Mutex
	sessionMeta   map[string]*agentSessionMeta
	activeTurns   map[string]*activeTurn
	pendingTriage map[string][]queuedTurn
	extRunners    map[string]*attachedRunner
	runnerTokens  map[string]string // token -> scoped runnerID ("" means any)
	turnWG        sync.WaitGroup

	idleMu        sync.Mutex
	idleTimeout   time.Duration
	activeRPCs    int
	activeStreams int
	activeTurnCnt int
	idleTimer     *time.Timer
	idleNotify    chan struct{}
	idleFired     bool
	closed        bool
}

// New constructs a Server with all scry v1 gRPC services registered.
//
//nolint:gocritic // Options is a configuration value passed once at startup.
func New(opts Options) (*Server, error) {
	sessions := opts.Sessions
	ownsSessions := false
	ephemeralDir := ""
	if sessions == nil {
		dir := opts.SessionDir
		if dir == "" {
			tmp, err := os.MkdirTemp("", "scry-sessions-*")
			if err != nil {
				return nil, fmt.Errorf("create ephemeral session dir: %w", err)
			}
			dir = tmp
			ephemeralDir = tmp
		}
		st, err := sessionlog.NewStore(dir)
		if err != nil {
			if ephemeralDir != "" {
				_ = os.RemoveAll(ephemeralDir)
			}
			return nil, fmt.Errorf("open session store: %w", err)
		}
		sessions = st
		ownsSessions = true
	}

	s := &Server{
		opts:          opts,
		sessions:      sessions,
		ownsSessions:  ownsSessions,
		ephemeralDir:  ephemeralDir,
		fleet:         opts.Fleet,
		tableProv:     opts.TableProvider,
		detailProv:    opts.DetailProvider,
		logProv:       opts.LogProvider,
		terminalProv:  opts.TerminalProvider,
		mutator:       opts.Mutator,
		builtinRunner: opts.BuiltinRunner,
		workspaces:    make(map[string]*workspaceEntry),
		fleetWatchers: make(map[uint64]chan *scryv1.FleetStatusEvent),
		sessionMeta:   make(map[string]*agentSessionMeta),
		activeTurns:   make(map[string]*activeTurn),
		pendingTriage: make(map[string][]queuedTurn),
		extRunners:    make(map[string]*attachedRunner),
		runnerTokens:  make(map[string]string),
		idleTimeout:   opts.IdleTimeout,
		idleNotify:    make(chan struct{}),
	}

	if opts.InitialWorkspace != nil {
		s.fleetSelection = opts.InitialWorkspace.Fleet.Clone()
	}

	// Auto-create the "default" workspace.
	s.getOrCreateWorkspace(DefaultWorkspaceID)

	if s.fleet != nil {
		s.unsubFleet = s.fleet.Subscribe(func(_ fleet.Event) {
			s.broadcastFleetStatus()
		})
	}
	if wb, ok := s.builtinRunner.(watchFireBinder); ok {
		wb.SetWatchFireHandler(s.handleWatchFire)
	}

	grpcOpts := make([]grpc.ServerOption, 0, len(opts.GRPCServerOptions)+2)
	grpcOpts = append(grpcOpts,
		grpc.ChainUnaryInterceptor(s.unaryActivityInterceptor),
		grpc.ChainStreamInterceptor(s.streamActivityInterceptor),
	)
	grpcOpts = append(grpcOpts, opts.GRPCServerOptions...)
	s.grpcSrv = grpc.NewServer(grpcOpts...)

	scryv1.RegisterWorkspaceServiceServer(s.grpcSrv, &workspaceService{srv: s})
	scryv1.RegisterFleetServiceServer(s.grpcSrv, &fleetService{srv: s})
	scryv1.RegisterAgentServiceServer(s.grpcSrv, &agentService{srv: s})
	scryv1.RegisterTerminalServiceServer(s.grpcSrv, &terminalService{srv: s})

	// Start idle timer if IdleTimeout is enabled and server starts idle.
	s.idleMu.Lock()
	s.rearmIdleTimerLocked()
	s.idleMu.Unlock()

	return s, nil
}

// GRPCServer returns the underlying *grpc.Server.
func (s *Server) GRPCServer() *grpc.Server {
	return s.grpcSrv
}

// Serve accepts incoming connections on lis until GracefulStop or Stop is called.
func (s *Server) Serve(lis net.Listener) error {
	return s.grpcSrv.Serve(lis)
}

// IdleNotify returns a channel that is closed when the server has been
// continuously idle (zero active RPCs, streams, and agent turns) for IdleTimeout.
func (s *Server) IdleNotify() <-chan struct{} {
	return s.idleNotify
}

// GracefulStop gracefully stops the gRPC server and releases owned resources.
func (s *Server) GracefulStop() {
	s.grpcSrv.GracefulStop()
	_ = s.Close()
}

// Stop immediately stops the gRPC server and releases owned resources.
func (s *Server) Stop() {
	s.grpcSrv.Stop()
	_ = s.Close()
}

// Close stops timers, cancels active turns, and closes owned stores.
func (s *Server) Close() error {
	s.idleMu.Lock()
	if s.closed {
		s.idleMu.Unlock()
		return nil
	}
	s.closed = true
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
	s.idleMu.Unlock()

	if s.unsubFleet != nil {
		s.unsubFleet()
	}

	s.cancelAllTurns()
	s.turnWG.Wait()
	if closer, ok := s.builtinRunner.(io.Closer); ok {
		_ = closer.Close()
	}

	var err error
	if s.ownsSessions && s.sessions != nil {
		err = s.sessions.Close()
	}
	if s.ephemeralDir != "" {
		_ = os.RemoveAll(s.ephemeralDir)
	}

	return err
}

// Sessions returns the durable sessionlog.Store owned by the server.
func (s *Server) Sessions() *sessionlog.Store {
	return s.sessions
}

// Workspace returns the named workspace store, auto-creating it if needed.
// An empty id resolves to DefaultWorkspaceID ("default").
func (s *Server) Workspace(id string) *workspace.Store {
	return s.getOrCreateWorkspace(id).store
}

// IssueRunnerToken generates a random scoped token for AttachRunner.
// If runnerID is non-empty, the token may only be used by that runnerID.
func (s *Server) IssueRunnerToken(runnerID string) string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	tok := hex.EncodeToString(b[:])

	s.agentMu.Lock()
	s.runnerTokens[tok] = runnerID
	s.agentMu.Unlock()

	return tok
}

// RevokeRunnerToken invalidates a previously issued runner token.
func (s *Server) RevokeRunnerToken(token string) {
	s.agentMu.Lock()
	delete(s.runnerTokens, token)
	s.agentMu.Unlock()
}

func (s *Server) getOrCreateWorkspace(id string) *workspaceEntry {
	if id == "" {
		id = DefaultWorkspaceID
	}

	s.wsMu.RLock()
	if entry, ok := s.workspaces[id]; ok {
		s.wsMu.RUnlock()
		return entry
	}
	s.wsMu.RUnlock()

	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	if entry, ok := s.workspaces[id]; ok {
		return entry
	}

	var initState workspace.State
	if s.opts.InitialWorkspace != nil {
		initState = s.opts.InitialWorkspace.Clone()
	} else {
		initState = workspace.State{
			Stack: []workspace.ViewState{
				workspace.TableView{
					GVR:       *client.NewGVR("v1/pods"),
					Namespace: client.NamespaceAll,
				},
			},
			Drawer: workspace.DrawerClosed,
		}
	}
	if sel := s.FleetSelection(); len(sel.Contexts) > 0 {
		initState.Fleet = sel
	}
	initState.WorkspaceID = id

	store := workspace.NewStore(initState, s.currentEnv)
	entry := newWorkspaceEntry(store)
	s.workspaces[id] = entry

	return entry
}

func (s *Server) currentEnv() workspace.Env {
	if s.opts.EnvProvider != nil {
		return s.opts.EnvProvider()
	}
	env := workspace.Env{
		ReadOnlyContexts: maps.Clone(s.opts.ReadOnlyContexts),
	}
	if s.fleet != nil {
		sessions := s.fleet.Sessions()
		if len(sessions) > 0 {
			reachable := make(map[string]bool, len(sessions))
			for _, sess := range sessions {
				h := sess.Health()
				reachable[sess.Context()] = h == fleet.Live || h == fleet.Syncing || h == fleet.Stale
			}
			env.ReachableContexts = reachable
		}
	}

	return env
}

func (s *Server) unaryActivityInterceptor(
	ctx context.Context,
	req any,
	_ *grpc.UnaryServerInfo,
	handler grpc.UnaryHandler,
) (any, error) {
	s.idleMu.Lock()
	s.activeRPCs++
	s.stopIdleTimerLocked()
	s.idleMu.Unlock()

	defer func() {
		s.idleMu.Lock()
		s.activeRPCs--
		s.rearmIdleTimerLocked()
		s.idleMu.Unlock()
	}()

	return handler(ctx, req)
}

func (s *Server) streamActivityInterceptor(
	srv any,
	ss grpc.ServerStream,
	_ *grpc.StreamServerInfo,
	handler grpc.StreamHandler,
) error {
	s.idleMu.Lock()
	s.activeStreams++
	s.stopIdleTimerLocked()
	s.idleMu.Unlock()

	defer func() {
		s.idleMu.Lock()
		s.activeStreams--
		s.rearmIdleTimerLocked()
		s.idleMu.Unlock()
	}()

	return handler(srv, ss)
}

func (s *Server) beginTurnActivity() {
	s.idleMu.Lock()
	s.activeTurnCnt++
	s.stopIdleTimerLocked()
	s.idleMu.Unlock()
}

func (s *Server) endTurnActivity() {
	s.idleMu.Lock()
	if s.activeTurnCnt > 0 {
		s.activeTurnCnt--
	}
	s.rearmIdleTimerLocked()
	s.idleMu.Unlock()
}

func (s *Server) watchManager() *watch.Manager {
	if wp, ok := s.builtinRunner.(watchProvider); ok {
		return wp.Watches()
	}

	return nil
}

func (s *Server) activeWatchCount() int {
	if mgr := s.watchManager(); mgr != nil {
		return mgr.Count()
	}

	return 0
}

func (s *Server) rearmIdleTimer() {
	s.idleMu.Lock()
	s.rearmIdleTimerLocked()
	s.idleMu.Unlock()
}

func (s *Server) stopIdleTimerLocked() {
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
}

func (s *Server) rearmIdleTimerLocked() {
	if s.closed || s.idleFired || s.idleTimeout <= 0 {
		return
	}
	if s.activeRPCs > 0 || s.activeStreams > 0 || s.activeTurnCnt > 0 || s.activeWatchCount() > 0 {
		s.stopIdleTimerLocked()
		return
	}
	s.stopIdleTimerLocked()
	s.idleTimer = time.AfterFunc(s.idleTimeout, func() {
		s.idleMu.Lock()
		defer s.idleMu.Unlock()
		if s.closed || s.idleFired {
			return
		}
		if s.activeRPCs > 0 || s.activeStreams > 0 || s.activeTurnCnt > 0 || s.activeWatchCount() > 0 {
			return
		}
		s.idleFired = true
		close(s.idleNotify)
	})
}

func newRandomID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])

	return prefix + "-" + hex.EncodeToString(b[:])
}
