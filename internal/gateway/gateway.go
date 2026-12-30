// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// Package gateway serves the part of a scry daemon a phone needs, as JSON over
// HTTP: fleet health, agent sessions, and the answers to their approvals.
//
// It is a client of the daemon's gRPC services, so the daemon's own gates apply
// to a phone as they do to a terminal. It exposes less than those services do:
// no exec, no port-forward, no direct mutation, no change of fleet or mode.
package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/slogs"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	maxBody           = 64 << 10
	unaryTimeout      = 30 * time.Second
	readHeaderTimeout = 10 * time.Second
	bearerPrefix      = "Bearer "

	sessionIDParam = "id"
)

// Gateway answers phones on behalf of a daemon.
type Gateway struct {
	fleet     scryv1.FleetServiceClient
	agent     scryv1.AgentServiceClient
	devices   *DeviceStore
	pingEvery time.Duration
	coalesce  time.Duration
}

// New returns a gateway to the daemon behind the two clients.
func New(fleet scryv1.FleetServiceClient, agent scryv1.AgentServiceClient, devices *DeviceStore) *Gateway {
	return &Gateway{
		fleet:     fleet,
		agent:     agent,
		devices:   devices,
		pingEvery: 10 * time.Second,
		coalesce:  500 * time.Millisecond,
	}
}

// CheckAddr refuses to send tokens in the clear to other machines. Without
// TLS, only a loopback IP address will do. A name is refused, "localhost"
// included, as what it resolves to is not known here.
func CheckAddr(addr string, tls bool) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid address %q: %w", addr, err)
	}
	if tls {
		return nil
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("%q can be reached by other machines, so it needs TLS: give a certificate and key, "+
			"or listen on 127.0.0.1 behind a proxy that has them", addr)
	}

	return nil
}

// HTTPServer returns a server for the gateway. Its requests, streams included,
// end with ctx.
func (g *Gateway) HTTPServer(ctx context.Context) *http.Server {
	return &http.Server{
		Handler: g.Handler(),
		// No ReadTimeout: it would also end the streams. readBody has its own.
		ReadHeaderTimeout: readHeaderTimeout,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
}

// Handler routes the v1 API.
func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/pair", g.pair)
	mux.HandleFunc("GET /v1/device", g.reads(g.device))
	mux.HandleFunc("DELETE /v1/device", g.reads(g.unpair))
	mux.HandleFunc("GET /v1/events", g.reads(g.events))
	mux.HandleFunc("GET /v1/sessions/{id}/transcript", g.reads(g.transcript))
	mux.HandleFunc("POST /v1/sessions", g.acts(g.createSession))
	mux.HandleFunc("POST /v1/sessions/{id}/prompt", g.acts(g.prompt))
	mux.HandleFunc("POST /v1/sessions/{id}/stop", g.acts(g.stop))
	mux.HandleFunc("POST /v1/sessions/{id}/approval", g.acts(g.approval))
	mux.HandleFunc("POST /v1/sessions/{id}/read", g.acts(g.markRead))
	mux.HandleFunc("POST /v1/clusters/redial", g.acts(g.redial))

	return mux
}

type deviceHandler func(w http.ResponseWriter, r *http.Request, dev *Device) error

// reads lets any paired device through.
func (g *Gateway) reads(h deviceHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dev, err := g.devices.Authenticate(bearer(r))
		if err == nil {
			err = h(w, r, &dev)
		}
		if err != nil {
			writeError(w, err)
		}
	}
}

// acts lets operators through, and logs what they did.
func (g *Gateway) acts(h deviceHandler) http.HandlerFunc {
	return g.reads(func(w http.ResponseWriter, r *http.Request, dev *Device) error {
		if dev.Access != AccessOperator {
			return status.Error(codes.PermissionDenied, "this phone was paired read-only")
		}
		ctx, cancel := context.WithTimeout(r.Context(), unaryTimeout)
		defer cancel()
		err := h(w, r.WithContext(ctx), dev)
		slog.Info("Phone request",
			slogs.ID, dev.ID,
			slogs.Name, dev.Name,
			slogs.Command, r.Pattern,
			slogs.Path, r.URL.Path,
			slogs.Error, err,
		)

		return err
	})
}

func (g *Gateway) pair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := readBody(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	dev, token, err := g.devices.Pair(req.Code, req.Name)
	if err != nil {
		slog.Warn("Phone pairing refused", slogs.Address, r.RemoteAddr, slogs.Error, err)
		writeError(w, err)
		return
	}
	slog.Info("Phone paired", slogs.ID, dev.ID, slogs.Name, dev.Name, slogs.Type, dev.Access)
	writeJSON(w, http.StatusOK, struct {
		Token  string `json:"token"`
		Device Device `json:"device"`
	}{token, dev})
}

func (*Gateway) device(w http.ResponseWriter, _ *http.Request, dev *Device) error {
	writeJSON(w, http.StatusOK, dev)
	return nil
}

func (g *Gateway) unpair(w http.ResponseWriter, _ *http.Request, dev *Device) error {
	if err := g.devices.Revoke(dev.ID); err != nil {
		return err
	}
	slog.Info("Phone unpaired itself", slogs.ID, dev.ID, slogs.Name, dev.Name)
	w.WriteHeader(http.StatusNoContent)

	return nil
}

func (g *Gateway) createSession(w http.ResponseWriter, r *http.Request, _ *Device) error {
	var req struct {
		Title string `json:"title"`
	}
	if err := readBody(w, r, &req); err != nil {
		return err
	}
	resp, err := g.agent.CreateSession(r.Context(), &scryv1.CreateSessionRequest{
		Title: req.Title,
		Mode:  scryv1.AgentMode_AGENT_MODE_SAFETY,
	})
	if err != nil {
		return err
	}

	return writeProto(w, http.StatusCreated, resp.GetSession())
}

// prompt starts a turn only where every change will be asked about, so that
// nothing a phone asks for is applied without a tap. It also leaves a running
// turn alone: the daemon would cancel it, and it may be someone else's.
func (g *Gateway) prompt(w http.ResponseWriter, r *http.Request, _ *Device) error {
	var req struct {
		Text string `json:"text"`
	}
	if err := readBody(w, r, &req); err != nil {
		return err
	}
	snap, err := g.session(r.Context(), r.PathValue(sessionIDParam))
	if err != nil {
		return err
	}
	if reason := promptRefusal(snap); reason != "" {
		return status.Error(codes.FailedPrecondition, reason)
	}
	resp, err := g.agent.SendPrompt(r.Context(), &scryv1.SendPromptRequest{
		SessionId: snap.GetSessionId(),
		Text:      req.Text,
	})
	if err != nil {
		return err
	}

	return writeProto(w, http.StatusOK, resp)
}

func promptRefusal(snap *scryv1.SessionSnapshot) string {
	switch snap.GetStatus() {
	case scryv1.SessionStatus_SESSION_STATUS_RUNNING, scryv1.SessionStatus_SESSION_STATUS_WAITING_APPROVAL:
		return "the agent is busy: stop it or wait for it first"
	default:
	}
	if snap.GetMode() != scryv1.AgentMode_AGENT_MODE_SAFETY {
		return "this session can change clusters without asking, so it takes no prompts from a phone: " +
			"set it to safety in the terminal, or start a new one"
	}
	if trusted := snap.GetAutoApproved(); len(trusted) > 0 {
		return "this session changes " + strings.Join(trusted, ", ") + " without asking, " +
			"so it takes no prompts from a phone: start a new one"
	}

	return ""
}

func (g *Gateway) stop(w http.ResponseWriter, r *http.Request, _ *Device) error {
	resp, err := g.agent.StopTurn(r.Context(), &scryv1.StopTurnRequest{SessionId: r.PathValue(sessionIDParam)})
	if err != nil {
		return err
	}

	return writeProto(w, http.StatusOK, resp)
}

func (g *Gateway) approval(w http.ResponseWriter, r *http.Request, dev *Device) error {
	var req struct {
		ApprovalID string `json:"approvalId"`
		Decision   string `json:"decision"`
	}
	if err := readBody(w, r, &req); err != nil {
		return err
	}
	// The daemon takes an empty id as "whatever is pending". Over a network that
	// may no longer be what the person read.
	if req.ApprovalID == "" {
		return status.Error(codes.InvalidArgument, "approvalId is required")
	}
	// Trusting a whole cluster is not on offer.
	decisions := map[string]scryv1.ApprovalDecision{
		"approve": scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE,
		"deny":    scryv1.ApprovalDecision_APPROVAL_DECISION_DENY,
	}
	decision, ok := decisions[req.Decision]
	if !ok {
		return status.Error(codes.InvalidArgument, `decision must be "approve" or "deny"`)
	}
	resp, err := g.agent.ResolveApproval(r.Context(), &scryv1.ResolveApprovalRequest{
		SessionId:  r.PathValue(sessionIDParam),
		ApprovalId: req.ApprovalID,
		Decision:   decision,
	})
	if err != nil {
		return err
	}
	slog.Info("Phone answered an approval", slogs.ID, dev.ID, slogs.Key, req.ApprovalID, slogs.Verb, req.Decision)

	return writeProto(w, http.StatusOK, resp)
}

func (g *Gateway) markRead(w http.ResponseWriter, r *http.Request, _ *Device) error {
	resp, err := g.agent.MarkRead(r.Context(), &scryv1.MarkReadRequest{SessionId: r.PathValue(sessionIDParam)})
	if err != nil {
		return err
	}

	return writeProto(w, http.StatusOK, resp.GetSession())
}

func (g *Gateway) redial(w http.ResponseWriter, r *http.Request, _ *Device) error {
	var req struct {
		Context string `json:"context"`
	}
	if err := readBody(w, r, &req); err != nil {
		return err
	}
	resp, err := g.fleet.RedialCluster(r.Context(), &scryv1.RedialClusterRequest{Context: req.Context})
	if err != nil {
		return err
	}

	return writeProto(w, http.StatusOK, resp.GetStatus())
}

// session returns the current state of one session. The first message of the
// watch is the whole list.
func (g *Gateway) session(ctx context.Context, id string) (*scryv1.SessionSnapshot, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := g.agent.WatchSessions(ctx, &scryv1.WatchSessionsRequest{IncludeClosed: true})
	if err != nil {
		return nil, err
	}
	ev, err := stream.Recv()
	if err != nil {
		return nil, err
	}
	for _, s := range ev.GetSessions() {
		if s.GetSessionId() == id {
			return s, nil
		}
	}

	return nil, status.Errorf(codes.NotFound, "session %q not found", id)
}

func bearer(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), bearerPrefix)
	if !ok {
		return ""
	}

	return token
}

func readBody(w http.ResponseWriter, r *http.Request, dst any) error {
	rc := http.NewResponseController(w)
	if err := rc.SetReadDeadline(time.Now().Add(unaryTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	defer func() { _ = rc.SetReadDeadline(time.Time{}) }()
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	if err := dec.Decode(dst); err != nil && !errors.Is(err, io.EOF) {
		return status.Errorf(codes.InvalidArgument, "bad request body: %v", err)
	}

	return nil
}

var marshaler = protojson.MarshalOptions{EmitUnpopulated: true}

func writeProto(w http.ResponseWriter, code int, msg proto.Message) error {
	data, err := marshaler.Marshal(msg)
	if err != nil {
		return fmt.Errorf("encode response: %w", err)
	}
	writeRaw(w, code, data)

	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	writeRaw(w, code, data)
}

func writeRaw(w http.ResponseWriter, code int, data []byte) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, err error) {
	httpCode, name, msg := describeError(err)
	writeJSON(w, httpCode, struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}{msg, name})
}

func describeError(err error) (httpCode int, name, msg string) {
	if errors.Is(err, ErrUnknownDevice) || errors.Is(err, ErrBadCode) {
		return http.StatusUnauthorized, "unauthorized", err.Error()
	}
	st, ok := status.FromError(err)
	if !ok {
		// Anything else is the gateway's own, and may name paths on this machine.
		slog.Error("Phone gateway failed", slogs.Error, err)
		return http.StatusInternalServerError, "internal", "internal error, see the scry log"
	}
	switch st.Code() {
	case codes.InvalidArgument:
		return http.StatusBadRequest, "invalid", st.Message()
	case codes.PermissionDenied:
		return http.StatusForbidden, "forbidden", st.Message()
	case codes.NotFound:
		return http.StatusNotFound, "not_found", st.Message()
	case codes.FailedPrecondition:
		return http.StatusConflict, "conflict", st.Message()
	case codes.Unavailable, codes.Canceled, codes.DeadlineExceeded:
		return http.StatusServiceUnavailable, "unavailable", st.Message()
	default:
		return http.StatusInternalServerError, "internal", st.Message()
	}
}
