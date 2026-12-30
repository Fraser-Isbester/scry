// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/remote"
	"github.com/fraser-isbester/scry/internal/server"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// askingRunner asks for one approval and reports the answer.
type askingRunner struct {
	got  chan scryv1.ApprovalDecision
	next string // The id of the approval to ask for. appr-1 if blank.
}

func (*askingRunner) ID() string { return "asking" }

//nolint:gocritic // The signature is that of server.Runner.
func (r *askingRunner) RunTurn(ctx context.Context, _ server.TurnRequest, sink server.TurnSink) error {
	if _, err := sink.Append(sessionlog.EventToolResult, sessionlog.ToolResultPayload{
		CallID: "c1", Name: "logs", Output: strings.Repeat("é", maxToolOutput),
	}); err != nil {
		return err
	}
	id := r.next
	if id == "" {
		id = "appr-1"
	}
	dec, err := sink.RequestApproval(ctx, sessionlog.ApprovalRequestedPayload{
		ApprovalID: id, Verb: "scale", Object: "deploy/api", Clusters: []string{"east"}, CanTrust: true,
	})
	if err != nil {
		return err
	}
	r.got <- dec

	return nil
}

type rig struct {
	t      *testing.T
	url    string
	store  *DeviceStore
	agent  scryv1.AgentServiceClient
	runner *askingRunner
}

func newRig(t *testing.T) *rig {
	t.Helper()

	return newRigWith(t, unaryTimeout)
}

func newRigWith(t *testing.T, readTimeout time.Duration) *rig {
	t.Helper()
	runner := &askingRunner{got: make(chan scryv1.ApprovalDecision, 1)}
	srv, err := server.New(server.Options{SessionDir: t.TempDir(), BuiltinRunner: runner})
	require.NoError(t, err)
	lis, dialer := server.ListenBufconn(0)
	var wg sync.WaitGroup
	wg.Go(func() { _ = srv.Serve(lis) })
	client, err := remote.DialBufconn(dialer)
	require.NoError(t, err)

	store := NewDeviceStore(t.TempDir())
	g := New(client.Fleet(), client.Agent(), store)
	g.pingEvery, g.coalesce = 20*time.Millisecond, 10*time.Millisecond
	g.readTimeout = readTimeout
	hs := httptest.NewUnstartedServer(nil)
	hs.Config = g.HTTPServer(context.Background())
	hs.Start()
	t.Cleanup(func() {
		hs.CloseClientConnections()
		hs.Close()
		_ = client.Close()
		srv.Stop()
		wg.Wait()
	})

	return &rig{t: t, url: hs.URL, store: store, agent: client.Agent(), runner: runner}
}

func (r *rig) token(access Access) string {
	r.t.Helper()
	code, err := r.store.NewPairing(access)
	require.NoError(r.t, err)
	_, token, err := r.store.Pair(code, "test")
	require.NoError(r.t, err)

	return token
}

func (r *rig) do(method, path, token, body string) (code int, reply map[string]any) {
	r.t.Helper()
	req, err := http.NewRequestWithContext(r.t.Context(), method, r.url+path, strings.NewReader(body))
	require.NoError(r.t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(r.t, err)
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	require.NoError(r.t, err)
	if len(data) > 0 {
		require.NoError(r.t, json.Unmarshal(data, &reply), string(data))
	}

	return resp.StatusCode, reply
}

// stream returns the data of the events of one kind. It closes with the stream.
func (r *rig) stream(path, token, kind string) <-chan string {
	r.t.Helper()
	req, err := http.NewRequestWithContext(r.t.Context(), http.MethodGet, r.url+path, http.NoBody)
	require.NoError(r.t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req) //nolint:bodyclose // The reader below closes it.
	require.NoError(r.t, err)
	require.Equal(r.t, http.StatusOK, resp.StatusCode)
	out := make(chan string, 256)
	go func() {
		defer close(out)
		defer func() { _ = resp.Body.Close() }()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(nil, 1<<20)
		var event string
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
				event = v
			}
			if v, ok := strings.CutPrefix(sc.Text(), "data: "); ok && event == kind {
				out <- v
			}
		}
	}()

	return out
}

func await(t *testing.T, ch <-chan string, want string) string {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case v, ok := <-ch:
			require.True(t, ok, "stream ended before %s", want)
			if strings.Contains(v, want) {
				return v
			}
		case <-deadline:
			t.Fatalf("no event with %s", want)
		}
	}
}

func (r *rig) newSession(token string) string {
	r.t.Helper()
	code, body := r.do(http.MethodPost, "/v1/sessions", token, `{"title":"from phone"}`)
	require.Equal(r.t, http.StatusCreated, code)
	require.Equal(r.t, "AGENT_MODE_SAFETY", body["mode"])

	return body["sessionId"].(string)
}

func TestPairing(t *testing.T) {
	r := newRig(t)
	code, err := r.store.NewPairing(AccessOperator)
	require.NoError(t, err)

	status, _ := r.do(http.MethodPost, "/v1/pair", "", `{"code":"AAAAA-AAAAA"}`)
	assert.Equal(t, http.StatusUnauthorized, status)

	// Typed on a phone: lower case, no dash.
	typed := strings.ToLower(strings.ReplaceAll(code, "-", ""))
	status, body := r.do(http.MethodPost, "/v1/pair", "", `{"code":"`+typed+`","name":"Pixel\u001b[2J"}`)
	require.Equal(t, http.StatusOK, status)
	token := body["token"].(string)
	assert.Equal(t, "Pixel[2J", body["device"].(map[string]any)["name"], "control characters must not reach a terminal")

	status, _ = r.do(http.MethodPost, "/v1/pair", "", `{"code":"`+typed+`"}`)
	assert.Equal(t, http.StatusUnauthorized, status, "a code works once")

	status, body = r.do(http.MethodGet, "/v1/device", token, "")
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "operator", body["access"])

	status, _ = r.do(http.MethodDelete, "/v1/device", token, "")
	assert.Equal(t, http.StatusNoContent, status)
	status, _ = r.do(http.MethodGet, "/v1/device", token, "")
	assert.Equal(t, http.StatusUnauthorized, status)
}

func TestPairingCodeExpiresAndIsWonOnce(t *testing.T) {
	store := NewDeviceStore(t.TempDir())
	now := time.Now()
	store.now = func() time.Time { return now }
	code, err := store.NewPairing(AccessViewer)
	require.NoError(t, err)
	now = now.Add(PairingTTL + time.Second)
	_, _, err = store.Pair(code, "late")
	require.ErrorIs(t, err, ErrBadCode)

	code, err = store.NewPairing(AccessViewer)
	require.NoError(t, err)
	var wg sync.WaitGroup
	won := make(chan struct{}, 16)
	for range 16 {
		wg.Go(func() {
			if _, _, err := store.Pair(code, "racer"); err == nil {
				won <- struct{}{}
			}
		})
	}
	wg.Wait()
	assert.Len(t, won, 1)
}

func TestStoreKeepsNoSecrets(t *testing.T) {
	dir := t.TempDir()
	store := NewDeviceStore(dir)
	pending, err := store.NewPairing(AccessViewer)
	require.NoError(t, err)
	code, err := store.NewPairing(AccessOperator)
	require.NoError(t, err)
	_, token, err := store.Pair(code, "phone")
	require.NoError(t, err)
	_, secret, _ := strings.Cut(token, ".")

	files := os.DirFS(dir)
	require.NoError(t, fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, path)
		assert.NotContains(t, string(data), secret)
		assert.NotContains(t, string(data)+path, normalizeCode(pending))
		info, statErr := d.Info()
		require.NoError(t, statErr)
		assert.Zero(t, info.Mode().Perm()&0o077)

		return err
	}))
}

func TestAuthRefusals(t *testing.T) {
	r := newRig(t)
	valid := r.token(AccessOperator)
	id, _, _ := strings.Cut(valid, ".")
	for _, token := range []string{"", "x", ".", "../devices/" + id + ".x", id + ".", id + ".wrong"} {
		status, _ := r.do(http.MethodGet, "/v1/device", token, "")
		assert.Equal(t, http.StatusUnauthorized, status, token)
	}
}

func TestViewerCannotAct(t *testing.T) {
	r := newRig(t)
	id := r.newSession(r.token(AccessOperator))
	viewer := r.token(AccessViewer)
	for _, path := range []string{
		"/v1/sessions", "/v1/clusters/redial",
		"/v1/sessions/" + id + "/prompt", "/v1/sessions/" + id + "/stop",
		"/v1/sessions/" + id + "/approval", "/v1/sessions/" + id + "/read",
	} {
		status, _ := r.do(http.MethodPost, path, viewer, `{}`)
		assert.Equal(t, http.StatusForbidden, status, path)
	}
	await(t, r.stream("/v1/events", viewer, eventSessions), id)
}

func TestApprovalFromPhone(t *testing.T) {
	r := newRig(t)
	token := r.token(AccessOperator)
	id := r.newSession(token)
	sessions := r.stream("/v1/events", token, eventSessions)
	base := "/v1/sessions/" + id
	transcript := r.stream(base+"/transcript?since=0", token, eventTranscript)

	status, _ := r.do(http.MethodPost, base+"/prompt", token, `{"text":"scale it"}`)
	require.Equal(t, http.StatusOK, status)
	await(t, sessions, "appr-1")

	var tool struct {
		ToolResult struct{ Output string } `json:"toolResult"`
	}
	require.NoError(t, json.Unmarshal([]byte(await(t, transcript, "toolResult")), &tool))
	assert.True(t, strings.HasSuffix(tool.ToolResult.Output, truncatedMark))
	assert.LessOrEqual(t, len(tool.ToolResult.Output), maxToolOutput+len(truncatedMark))
	assert.NotContains(t, tool.ToolResult.Output, "\uFFFD")

	for body, want := range map[string]int{
		`{"decision":"approve"}`:                                  http.StatusBadRequest, // Which one?
		`{"approvalId":"appr-0","decision":"approve"}`:            http.StatusConflict,
		`{"approvalId":"appr-1","decision":"approve_context"}`:    http.StatusBadRequest,
		`{"approvalId":"appr-1","decision":"APPROVAL_DECISION_"}`: http.StatusBadRequest,
	} {
		status, _ = r.do(http.MethodPost, base+"/approval", token, body)
		assert.Equal(t, want, status, body)
	}
	status, _ = r.do(http.MethodPost, base+"/prompt", token, `{"text":"again"}`)
	assert.Equal(t, http.StatusConflict, status, "a prompt must not cancel a running turn")

	status, _ = r.do(http.MethodPost, base+"/approval", token, `{"approvalId":"appr-1","decision":"approve"}`)
	require.Equal(t, http.StatusOK, status)
	select {
	case dec := <-r.runner.got:
		assert.Equal(t, scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE, dec)
	case <-time.After(5 * time.Second):
		t.Fatal("the agent did not get the answer")
	}
	await(t, transcript, "approvalResolved")
}

func TestPromptRefusedWhereChangesAreNotAskedAbout(t *testing.T) {
	r := newRig(t)
	token := r.token(AccessOperator)

	danger := r.newSession(token)
	_, err := r.agent.SetMode(t.Context(), &scryv1.SetModeRequest{SessionId: danger, Mode: scryv1.AgentMode_AGENT_MODE_DANGER})
	require.NoError(t, err)
	trusted := r.newSession(token)
	_, err = r.agent.SetAutoApprove(t.Context(), &scryv1.SetAutoApproveRequest{SessionId: trusted, Cluster: "east", Approved: true})
	require.NoError(t, err)

	// Trust given in the terminal's dialog, not with SetAutoApprove.
	dialog := r.newSession(token)
	_, err = r.agent.SendPrompt(t.Context(), &scryv1.SendPromptRequest{SessionId: dialog, Text: "scale"})
	require.NoError(t, err)
	await(t, r.stream("/v1/events", token, eventSessions), "appr-1")
	_, err = r.agent.ResolveApproval(t.Context(), &scryv1.ResolveApprovalRequest{
		SessionId: dialog, ApprovalId: "appr-1", Decision: scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_CONTEXT,
	})
	require.NoError(t, err)
	<-r.runner.got
	require.Eventually(t, func() bool {
		_, body := r.do(http.MethodPost, "/v1/sessions/"+dialog+"/prompt", token, `{"text":"go"}`)
		msg, _ := body["error"].(string)
		return strings.Contains(msg, "without asking")
	}, 5*time.Second, 10*time.Millisecond)

	for _, id := range []string{danger, trusted} {
		status, body := r.do(http.MethodPost, "/v1/sessions/"+id+"/prompt", token, `{"text":"go"}`)
		assert.Equal(t, http.StatusConflict, status)
		assert.Contains(t, body["error"], "without asking")
	}
	status, _ := r.do(http.MethodPost, "/v1/sessions/nope/prompt", token, `{"text":"go"}`)
	assert.Equal(t, http.StatusNotFound, status)
	status, _ = r.do(http.MethodGet, "/v1/sessions/nope/transcript", token, "")
	assert.Equal(t, http.StatusNotFound, status)
}

func TestRevokingEndsStreams(t *testing.T) {
	r := newRig(t)
	token := r.token(AccessOperator)
	events := r.stream("/v1/events", token, eventFleet)
	transcript := r.stream("/v1/sessions/"+r.newSession(token)+"/transcript", token, eventTranscript)
	await(t, events, "clusters")

	id, _, _ := strings.Cut(token, ".")
	require.NoError(t, r.store.Revoke(id))
	for _, ch := range []<-chan string{events, transcript} {
		require.Eventually(t, func() bool {
			select {
			case _, ok := <-ch:
				return !ok
			default:
				return false
			}
		}, 5*time.Second, time.Millisecond)
	}
}

func TestCheckAddr(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:7433": true, "[::1]:7433": true,
		"0.0.0.0:7433": false, ":7433": false, "192.168.1.4:7433": false, "localhost:7433": false, "7433": false,
	} {
		assert.Equal(t, ok, CheckAddr(addr, false) == nil, addr)
	}
	require.NoError(t, CheckAddr("0.0.0.0:7433", true))
	require.Error(t, CheckAddr("7433", true))
}

// Two turns started at once would leave one that nothing can stop, and that
// holds up the shutdown.
func TestSimultaneousPromptsStartOneTurn(t *testing.T) {
	r := newRig(t)
	token := r.token(AccessOperator)
	for range 10 {
		path := "/v1/sessions/" + r.newSession(token) + "/prompt"
		codes := make(chan int, 4)
		for range cap(codes) {
			go func() {
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, r.url+path, strings.NewReader(`{"text":"go"}`))
				if err != nil {
					codes <- 0
					return
				}
				req.Header.Set("Authorization", "Bearer "+token)
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					codes <- 0
					return
				}
				_ = resp.Body.Close()
				codes <- resp.StatusCode
			}()
		}
		var got []int
		for range cap(codes) {
			got = append(got, <-codes)
		}
		assert.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict, http.StatusConflict, http.StatusConflict}, got)
	}
}

func TestApprovalOfReplacedTurnIsRefused(t *testing.T) {
	r := newRig(t)
	token := r.token(AccessOperator)
	id := r.newSession(token)
	events := r.stream("/v1/events", token, eventSessions)
	status, _ := r.do(http.MethodPost, "/v1/sessions/"+id+"/prompt", token, `{"text":"one"}`)
	require.Equal(t, http.StatusOK, status)
	await(t, events, "appr-1")

	r.runner.next = "appr-2"
	_, err := r.agent.SendPrompt(t.Context(), &scryv1.SendPromptRequest{SessionId: id, Text: "two"}) // From the terminal.
	require.NoError(t, err)
	status, _ = r.do(http.MethodPost, "/v1/sessions/"+id+"/approval", token, `{"approvalId":"appr-1","decision":"approve"}`)
	assert.Equal(t, http.StatusConflict, status)
	assert.Empty(t, r.runner.got)
}

func TestTitlesFromPhonesAreCut(t *testing.T) {
	r := newRig(t)
	_, body := r.do(http.MethodPost, "/v1/sessions", r.token(AccessOperator), `{"title":"\u001b[2J`+strings.Repeat("é", 1000)+`"}`)
	title := body["title"].(string)
	assert.Len(t, []rune(title), maxTitle)
	assert.NotContains(t, title, "\x1b")
}

func TestStalledBodyIsCutOffAndStreamsAreNot(t *testing.T) {
	const limit = 150 * time.Millisecond
	r := newRigWith(t, limit)
	token := r.token(AccessOperator)
	sid := r.newSession(token)
	events := r.stream("/v1/events", token, eventSessions)

	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "tcp", strings.TrimPrefix(r.url, "http://"))
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	_, err = io.WriteString(conn, "POST /v1/sessions HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\n{")
	require.NoError(t, err)
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, err = io.ReadAll(conn)
	require.NoError(t, err, "the server hangs up")

	time.Sleep(2 * limit)
	_, err = r.agent.CloseSession(t.Context(), &scryv1.CloseSessionRequest{SessionId: sid})
	require.NoError(t, err)
	var last string
	require.Eventually(t, func() bool {
		select {
		case ev, ok := <-events:
			require.True(t, ok, "the stream ended")
			last = ev
		default:
		}
		return last != "" && !strings.Contains(last, sid)
	}, 3*time.Second, 5*time.Millisecond)
}
