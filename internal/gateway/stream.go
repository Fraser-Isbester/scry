// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package gateway

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const (
	eventFleet      = "fleet"
	eventSessions   = "sessions"
	eventTranscript = "transcript"

	// writeTimeout frees a stream whose phone went out of range without a word.
	writeTimeout = 20 * time.Second

	// A tool can print megabytes, and a transcript is replayed over a phone's
	// connection.
	maxToolOutput = 8 << 10
	truncatedMark = "\n… truncated"
)

// sse writes server-sent events. It is used by one goroutine.
type sse struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func newSSE(w http.ResponseWriter) *sse {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")

	return &sse{w: w, rc: http.NewResponseController(w)}
}

func (s *sse) send(event string, msg proto.Message) error {
	data, err := marshaler.Marshal(msg) // protojson has no newlines unless asked.
	if err != nil {
		return fmt.Errorf("encode %s event: %w", event, err)
	}

	return s.write("event: " + event + "\ndata: " + string(data) + "\n\n")
}

func (s *sse) ping() error { return s.write(": ping\n\n") }

func (s *sse) write(frame string) error {
	if err := s.rc.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return err
	}
	if _, err := s.w.Write([]byte(frame)); err != nil {
		return err
	}

	return s.rc.Flush()
}

// pump forwards what recv returns until it fails or ctx ends.
func pump[T any](ctx context.Context, recv func() (T, error)) (values <-chan T, failed <-chan error) {
	out := make(chan T)
	errc := make(chan error, 1)
	go func() {
		for {
			v, err := recv()
			if err != nil {
				errc <- err
				return
			}
			select {
			case out <- v:
			case <-ctx.Done():
				errc <- ctx.Err()
				return
			}
		}
	}()

	return out, errc
}

// events streams the fleet's health and the open sessions. The daemon repeats
// the session list for every token an agent writes, so it is held back to one
// every g.coalesce, the newest.
func (g *Gateway) events(w http.ResponseWriter, r *http.Request, _ *Device) error {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	fleetStream, err := g.fleet.WatchFleetStatus(ctx, &scryv1.WatchFleetStatusRequest{IncludeInitial: true})
	if err != nil {
		return err
	}
	sessStream, err := g.agent.WatchSessions(ctx, &scryv1.WatchSessionsRequest{})
	if err != nil {
		return err
	}
	fleetCh, fleetErr := pump(ctx, fleetStream.Recv)
	sessCh, sessErr := pump(ctx, sessStream.Recv)

	var (
		out      = newSSE(w)
		ping     = time.NewTicker(g.pingEvery)
		pending  *scryv1.SessionsEvent
		flush    <-chan time.Time
		lastSent time.Time
	)
	defer ping.Stop()

	// Once the stream has begun its status is sent, so an error can only end it.
	for {
		var werr error
		select {
		case <-ctx.Done():
			return nil
		case <-fleetErr:
			return nil
		case <-sessErr:
			return nil
		case ev := <-fleetCh:
			werr = out.send(eventFleet, ev)
		case ev := <-sessCh:
			pending = ev
			if flush == nil {
				flush = time.After(g.coalesce - time.Since(lastSent))
			}
		case <-flush:
			werr = out.send(eventSessions, pending)
			pending, flush, lastSent = nil, nil, time.Now()
		case <-ping.C:
			werr = g.stillPaired(r, out)
		}
		if werr != nil {
			return nil //nolint:nilerr // The phone is gone or revoked: there is no one to tell.
		}
	}
}

func (g *Gateway) transcript(w http.ResponseWriter, r *http.Request, _ *Device) error {
	var since uint64
	if q := r.URL.Query().Get("since"); q != "" {
		v, err := strconv.ParseUint(q, 10, 64)
		if err != nil {
			return status.Error(codes.InvalidArgument, "since must be a sequence number")
		}
		since = v
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// The daemon waits in silence on a session it does not know.
	snap, err := g.session(ctx, r.PathValue(sessionIDParam))
	if err != nil {
		return err
	}
	stream, err := g.agent.WatchTranscript(ctx, &scryv1.WatchTranscriptRequest{
		SessionId: snap.GetSessionId(),
		SinceSeq:  since,
	})
	if err != nil {
		return err
	}
	evCh, evErr := pump(ctx, stream.Recv)

	out := newSSE(w)
	if err := out.ping(); err != nil { // Tells the phone it is connected, however quiet the session.
		return nil //nolint:nilerr // The phone is gone.
	}
	ping := time.NewTicker(g.pingEvery)
	defer ping.Stop()
	for {
		var werr error
		select {
		case <-ctx.Done():
			return nil
		case <-evErr:
			return nil
		case ev := <-evCh:
			trimToolOutput(ev)
			werr = out.send(eventTranscript, ev)
		case <-ping.C:
			werr = g.stillPaired(r, out)
		}
		if werr != nil {
			return nil //nolint:nilerr // The phone is gone or revoked: there is no one to tell.
		}
	}
}

// stillPaired pings a phone that is, and fails for one that was revoked since
// its stream began.
func (g *Gateway) stillPaired(r *http.Request, out *sse) error {
	if _, err := g.devices.Authenticate(bearer(r)); err != nil {
		return err
	}

	return out.ping()
}

func trimToolOutput(ev *scryv1.TranscriptEvent) {
	res := ev.GetToolResult()
	if res == nil || len(res.GetOutput()) <= maxToolOutput {
		return
	}
	cut := maxToolOutput
	for cut > 0 && !utf8.RuneStart(res.Output[cut]) {
		cut--
	}
	res.Output = res.Output[:cut] + truncatedMark
}
