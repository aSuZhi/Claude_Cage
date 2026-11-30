package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Lee-xeo/Claude-Cage/internal/loopback"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgentRoutesComeFromTheActualListener(t *testing.T) {
	s := agentTestController(t)
	response, err := AgentRequest(context.Background(), s.configPath, AgentTarget{}, "GET", "/api/agent/routes", nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var routes []string
	_ = json.Unmarshal(response.Data, &routes)
	for _, pattern := range []string{"POST /api/agent/native", "POST /api/browser/extensions/upload", "POST /api/account/{action}", "GET /api/proxy"} {
		found := false
		for _, route := range routes {
			found = found || route == pattern
		}
		if !found {
			t.Fatal("missing registered UI route", pattern)
		}
	}
}

func TestAgentRawInputAndBinaryOutputUseProductionHandler(t *testing.T) {
	s := agentTestController(t)
	s.ready = true
	var received string
	s.browserControl = browserClientForTest(t, s, browserTransport(func(r *http.Request) (*http.Response, error) {
		body := make([]byte, 4)
		_, _ = r.Body.Read(body)
		received = string(body)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"upload":"accepted"}`))}, nil
	}))
	// Existing UI upload boundary validates and forwards the binary archive.
	upload, err := AgentRequest(context.Background(), s.configPath, AgentTarget{}, "POST", "/api/browser/extensions/upload", strings.NewReader("ZIP!"), "application/octet-stream", "")
	if err != nil || !strings.Contains(string(upload.Data), "accepted") {
		t.Fatal(upload, err)
	}
	if received != "ZIP!" {
		t.Fatal("raw upload never reached production receiver", err, received)
	}
	path := filepath.Join(t.TempDir(), "bundle.zip")
	result, err := AgentRequest(context.Background(), s.configPath, AgentTarget{}, "GET", "/api/diagnostics/export", nil, "", path)
	if err != nil || result.Path != path {
		t.Fatal(result, err)
	}
	before, err := os.ReadFile(path)
	if err != nil || len(before) < 2 || string(before[:2]) != "PK" {
		t.Fatal("not a real diagnostic ZIP", err)
	}
	_, err = AgentRequest(context.Background(), s.configPath, AgentTarget{}, "GET", "/api/diagnostics/export", nil, "", path)
	if err == nil {
		t.Fatal("existing output replaced")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("original output changed")
	}
}

func testWindowRegistration(t *testing.T, s *Server) string {
	t.Helper()
	in := windowRegistration{Origin: s.origin, Window: uuid.NewString(), Owner: os.Getpid()}
	in.Authorization = loopback.Proof(s.token, "register-agent-window", in.binding())
	body, _ := json.Marshal(in)
	response := request(s, "POST", "/api/agent/native/window", s.origin, string(body), true)
	var result map[string]string
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil || result["origin"] != s.origin || len(result["window_proof"]) != 64 {
		t.Fatal("native window registration failed", response.Code)
	}
	return result["window_proof"]
}

func TestAgentNativeQueueClaimsOnceAndKeepsReceipts(t *testing.T) {
	s := agentTestController(t)
	s.account.lock() // Native account unlock must be reachable from the lock screen.
	if w := request(s, "POST", "/api/agent/native", s.origin, `{"connection_id":"local","request":{"action":"accountDevice"}}`, true); w.Code != 403 {
		t.Fatal("submission lacked launcher proof", w.Code)
	}
	data, err := AgentCall(context.Background(), s.configPath, "native.submit", json.RawMessage(`{"connection_id":"local","request":{"action":"accountDevice","operation":"status"}}`))
	if err != nil {
		t.Fatal(err)
	}
	var item agentNativeItem
	_ = json.Unmarshal(data, &item)
	if item.Status != "pending" {
		t.Fatal(string(data))
	}
	if w := request(s, "GET", "/api/agent/native?consumer=window", "", "", true); w.Code != 403 {
		t.Fatal("ordinary session could claim native request", w.Code)
	}
	ticket := s.issueTicket()
	proof := testWindowRegistration(t, s)
	if replay := request(s, "POST", "/api/agent/native/window", s.origin, `{"ticket":"`+ticket+`"}`, true); replay.Code != 403 {
		t.Fatal("native ticket replay accepted")
	}
	claim := func(connection string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", s.origin+"/api/agent/native?consumer=window", nil)
		r.Header.Set(connectionHeader, connection)
		r.Header.Set("X-Cage-Agent-Window", proof)
		r.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.session})
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		return w
	}
	if w := claim("old-generation"); strings.Contains(w.Body.String(), item.ID) {
		t.Fatal("wrong window claimed action")
	}
	if w := claim("local"); !strings.Contains(w.Body.String(), item.ID) {
		t.Fatal("correct window cannot claim", w.Code, w.Body.String())
	}
	if w := claim("local"); strings.Contains(w.Body.String(), item.ID) {
		t.Fatal("native operation replayed")
	}
	complete := "/api/agent/native/" + item.ID + "/complete"
	other := httptest.NewRequest("POST", s.origin+complete, strings.NewReader("{}"))
	other.Header.Set("X-Cage-Agent-Window", testWindowRegistration(t, s))
	other.SetPathValue("id", item.ID)
	denied := httptest.NewRecorder()
	s.agentNative(denied, other)
	if denied.Code != 403 {
		t.Fatal("different window completed claim", denied.Code)
	}
	for _, body := range []string{`{"result":{"supported":false}}`, `{"result":{"supported":true}}`} {
		if denied := request(s, "POST", complete, s.origin, body, true); denied.Code != 403 {
			t.Fatal("ordinary session forged native completion")
		}
		r := httptest.NewRequest("POST", s.origin+complete, strings.NewReader(body))
		r.Header.Set("Origin", s.origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Cage-Agent-Window", proof)
		r.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.session})
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	result, err := AgentRequest(context.Background(), s.configPath, AgentTarget{}, "GET", "/api/agent/native/"+item.ID, nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(result.Data), `"supported":false`) {
		t.Fatal("repeated completion changed original result", string(result.Data))
	}
	if w := request(s, "GET", "/api/agent/native/"+item.ID, "", "", true); w.Code != 403 {
		t.Fatal("untrusted view read native secret")
	}
}

func TestAgentDesktopConfigurationUsesExplicitSelection(t *testing.T) {
	full := filepath.Join(t.TempDir(), "config.json")
	s := agentTestController(t)
	// Reuse this production listener under the actual desktop-entry location.
	s.desktopEntry = true
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { jsonReply(w, map[string]bool{"ok": true}) }))
	t.Cleanup(endpoint.Close)
	s.remote = newDesktopGateway(s.profile, &gatewayLocalFixture{endpoint: endpoint, status: DesktopLocalStatus{Known: true}})
	t.Cleanup(s.remote.close)
	path := desktopConfigPath(full)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	record, err := os.ReadFile(filepath.Join(s.profile, "control.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := writePrivate(filepath.Join(filepath.Dir(path), "control.json"), json.RawMessage(record)); err != nil {
		t.Fatal(err)
	}
	lock, err := openControllerLock(filepath.Dir(path), os.O_CREATE|os.O_RDWR)
	if err != nil {
		t.Fatal(err)
	}
	if err := lockController(lock); err != nil {
		t.Fatal(err)
	}
	defer func() { unlockController(lock); lock.Close() }()
	s.configPath = path
	target := AgentTarget{Scope: "desktop"}
	result, err := AgentRequest(context.Background(), full, target, "GET", "/api/client/context", nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var current ClientContext
	_ = json.Unmarshal(result.Data, &current)
	if !current.DesktopGateway || current.ConnectionID == "" {
		t.Fatal(string(result.Data))
	}
	body := `{"name":"test host","host":"127.0.0.1","port":22,"user":"qa","auth":{"kind":"agent"}}`
	result, err = AgentRequest(context.Background(), full, target, "POST", "/api/client/hosts", strings.NewReader(body), "application/json", "")
	if err != nil {
		t.Fatal(err)
	}
	if result.HTTPStatus != 200 || !strings.Contains(string(result.Data), "test host") {
		t.Fatal(string(result.Data))
	}
	_, err = AgentRequest(context.Background(), full, target, "POST", "/api/stop", strings.NewReader(`{}`), "application/json", "")
	var ae *AgentError
	if !errors.As(err, &ae) || ae.Code != "invalid_input" {
		t.Fatal("implicit target accepted", err)
	}
	_, err = AgentRequest(context.Background(), full, AgentTarget{Scope: "selected", Connection: "old"}, "POST", "/api/stop", strings.NewReader(`{}`), "application/json", "")
	if !errors.As(err, &ae) || ae.Code != "state_conflict" {
		t.Fatal("stale target accepted", err)
	}
	// A real candidate creation returns 202. The HTTP adapter must preserve it.
	result, err = AgentRequest(context.Background(), full, target, "POST", "/api/client/candidate", strings.NewReader(`{"mode":"local","connection_id":"`+current.ConnectionID+`"}`), "application/json", "")
	if err != nil || result.HTTPStatus != 202 {
		t.Fatalf("candidate 202 rejected: %+v %v", result, err)
	}
}

func TestAgentSocketUsesTheSameTerminalAndAccountLock(t *testing.T) {
	s := agentTestController(t)
	t.Cleanup(s.terminals.close)
	session, err := s.terminals.start(terminalChildCommand("echo"), "/project", "shell")
	if err != nil {
		t.Fatal(err)
	}
	input, writer := io.Pipe()
	output, reader := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		err := AgentSocket(ctx, s.configPath, AgentTarget{}, "/api/terminals/"+session.id+"/stream", input, reader)
		reader.Close()
		done <- err
	}()
	type frame struct {
		Status string          `json:"status"`
		Type   string          `json:"type"`
		Data   json.RawMessage `json:"data"`
	}
	decoder := json.NewDecoder(output)
	var connected frame
	if err := decoder.Decode(&connected); err != nil || connected.Status != "connected" {
		t.Fatal(connected, err)
	}
	payload, _ := json.Marshal(map[string]any{"type": "input", "data": terminalInputLine("agent-socket-parity")})
	if err := json.NewEncoder(writer).Encode(map[string]any{"type": "text", "data": string(payload)}); err != nil {
		t.Fatal(err)
	}
	var captured strings.Builder
	for !strings.Contains(captured.String(), "child:agent-socket-parity") {
		var item frame
		if err := decoder.Decode(&item); err != nil {
			t.Fatal(err, captured.String())
		}
		if item.Type == "binary" {
			var data []byte
			_ = json.Unmarshal(item.Data, &data)
			captured.Write(data)
		}
	}
	cancel()
	writer.Close()
	go func() { _, _ = io.Copy(io.Discard, output) }()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	output.Close()
	s.account.lock()
	if err := AgentSocket(context.Background(), s.configPath, AgentTarget{}, "/api/terminals/"+session.id+"/stream", io.NopCloser(strings.NewReader("")), io.Discard); err == nil {
		t.Fatal("locked account retained terminal access")
	}
}

func TestAgentDoesNotExportNativeDeviceWrappingCredentials(t *testing.T) {
	for _, path := range []string{"/api/agent/native/window", "/api/account/device-enroll", "/api/account/device-unlock", "/api/account/device-revoke", "/api/launch", "/api/session", "/api/desktop-local/trusted-login"} {
		_, err := AgentRequest(context.Background(), filepath.Join(t.TempDir(), "config.json"), AgentTarget{}, "POST", path, strings.NewReader(`{}`), "application/json", "")
		var ae *AgentError
		if !errors.As(err, &ae) || ae.Code != "native_transport_required" {
			t.Fatal(path, err)
		}
	}
}

func TestAgentSocketRejectsMalformedInputWithoutWaitingForRemote(t *testing.T) {
	s := agentTestController(t)
	t.Cleanup(s.terminals.close)
	session, err := s.terminals.start(terminalChildCommand("echo"), "/project", "shell")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := time.Now()
	err = AgentSocket(ctx, s.configPath, AgentTarget{}, "/api/terminals/"+session.id+"/stream", io.NopCloser(strings.NewReader("malformed JSON")), io.Discard)
	var ae *AgentError
	if !errors.As(err, &ae) || ae.Code != "invalid_input" || time.Since(started) > time.Second {
		t.Fatal("malformed input hung or was reported as success", err)
	}
}

func TestAgentNativeLongPollWakesOnSubmissionAndClose(t *testing.T) {
	s := agentTestController(t)
	proof := testWindowRegistration(t, s)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		r := httptest.NewRequest("GET", s.origin+"/api/agent/native?consumer=window&wait=5", nil)
		r.Header.Set(connectionHeader, "local")
		r.Header.Set("X-Cage-Agent-Window", proof)
		r.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.session})
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		done <- w
	}()
	time.Sleep(40 * time.Millisecond)
	select {
	case w := <-done:
		t.Fatalf("long poll returned early without work: %d %s", w.Code, w.Body.String())
	default:
	}
	data, err := AgentCall(context.Background(), s.configPath, "native.submit", json.RawMessage(`{"connection_id":"local","request":{"action":"notificationStatus"}}`))
	if err != nil {
		t.Fatal(err)
	}
	var item agentNativeItem
	_ = json.Unmarshal(data, &item)
	select {
	case w := <-done:
		if w.Code != 200 || !strings.Contains(w.Body.String(), item.ID) {
			t.Fatalf("long poll did not claim submitted item: %d %s", w.Code, w.Body.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("long poll did not wake up after submission")
	}
	// Closing the server unblocks waiting consumers immediately.
	closing := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		r := httptest.NewRequest("GET", s.origin+"/api/agent/native?consumer=window&wait=10", nil)
		r.Header.Set(connectionHeader, "local")
		r.Header.Set("X-Cage-Agent-Window", proof)
		r.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.session})
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		closing <- w
	}()
	time.Sleep(40 * time.Millisecond)
	s.beginClose()
	select {
	case w := <-closing:
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "{}" {
			t.Fatalf("unexpected close response: %d %s", w.Code, w.Body.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("long poll did not unblock on server close")
	}
}

func TestAgentCannotSubmitProtectedSettings(t *testing.T) {
	s := agentTestController(t)
	for field, value := range map[string]any{"claude_permission_mode": "bypassPermissions", "claude_terminal_command": "ccs other", "mobile_relay": "https://relay.invalid", "location_ipinfo_fallback": true} {
		for _, path := range []string{"/api/settings", "/api/settings/probe", "/api/agent/settings"} {
			body := map[string]any{field: value}
			if path == "/api/agent/settings" {
				body = map[string]any{"patch": body}
			}
			raw, _ := json.Marshal(body)
			res, err := AgentRequest(t.Context(), s.configPath, AgentTarget{}, "POST", path, strings.NewReader(string(raw)), "application/json", "")
			if res.HTTPStatus != 403 || err == nil {
				t.Fatalf("%s %s: %d %v", path, field, res.HTTPStatus, err)
			}
		}
	}
}

func TestNativeWindowUsesDedicatedOriginBoundAuthorization(t *testing.T) {
	s := &Server{origin: "http://localhost:17643", token: "only-fixture"}
	send := func(v windowRegistration, origin string) (int, map[string]string) {
		b, _ := json.Marshal(v)
		r := httptest.NewRequest("POST", s.origin+"/api/agent/native/window", strings.NewReader(string(b)))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.agentNativeWindow(w, r)
		var out map[string]string
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	v := windowRegistration{Origin: s.origin, Window: uuid.NewString(), Owner: os.Getpid()}
	v.Authorization = loopback.Proof(s.token, "controller", v.binding())
	if code, _ := send(v, s.origin); code != 403 {
		t.Fatal("ordinary controller proof accepted")
	}
	v.Authorization = loopback.Proof(s.token, "register-agent-window", v.binding())
	if code, _ := send(v, "http://localhost:17644"); code != 403 {
		t.Fatal("wrong origin accepted")
	}
	code, first := send(v, s.origin)
	if code != 200 || len(first["window_proof"]) != 64 {
		t.Fatal("registration failed", code)
	}
	v.Window = uuid.NewString()
	if code, _ := send(v, s.origin); code != 403 {
		t.Fatal("unbound window accepted")
	}
	v.Authorization = loopback.Proof(s.token, "register-agent-window", v.binding())
	code, second := send(v, s.origin)
	if code != 200 || first["window_proof"] == second["window_proof"] {
		t.Fatal("window identities shared")
	}
}

// The JS consumer receives its real server-issued registration over the fixture
// parent pipe. Only the OS bridge is substituted. Claim and receipt use HTTP.
func TestNoFragmentWindowConsumerContract(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node unavailable")
	}
	s := &Server{token: randomToken()}
	mux := http.NewServeMux()
	s.agentNativeRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()
	s.origin = server.URL
	v := windowRegistration{Origin: s.origin, Owner: os.Getpid(), Window: uuid.NewString()}
	v.Authorization = loopback.Proof(s.token, "register-agent-window", v.binding())
	body, _ := json.Marshal(v)
	r := httptest.NewRequest("POST", s.origin+"/api/agent/native/window", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", s.origin)
	w := httptest.NewRecorder()
	s.agentNativeWindow(w, r)
	if w.Code != 200 {
		t.Fatalf("registration: %d", w.Code)
	}
	item := &agentNativeItem{ID: "one", Connection: "local", Request: json.RawMessage(`{"action":"notificationStatus"}`), Status: "pending", created: time.Now()}
	s.agentNativeQueue.items = []*agentNativeItem{item}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--input-type=module", "-e", `
import assert from 'node:assert/strict';
import http from 'node:http';
import {createAgentNativeConsumer} from '../../ui/src/agent-native.js';
let data=''; for await (const b of process.stdin) data+=b;
const registration=JSON.parse(data);
const url=new URL(registration.origin+'/'); assert.equal(url.hash,'');
assert.equal(url.hostname,'127.0.0.1');
const actions=[];
const consumer=createAgentNativeConsumer({
  getOrigin:()=>url.origin,getContext:()=>({connection_id:'local'}),nativeAvailable:()=>true,waitSeconds:0,
  native:async (action)=>{actions.push(action);if(action==='registerAgentWindow')return registration;
    assert.equal(action,'notificationStatus');return {supported:true};},
  api:async (path,body,_,headers)=>new Promise((resolve,reject)=>{
    const req=http.request(url.origin+'/api'+path,{agent:false,method:body?'POST':'GET',headers:{...headers,
      Origin:url.origin,'Content-Type':'application/json','X-Cage-Connection':'local'}},res=>{
      let raw='';res.on('data',b=>raw+=b);res.on('end',()=>{
        if(res.statusCode!==200)return reject(Error('queue HTTP '+res.statusCode));
        if(body)consumer.stop();resolve(JSON.parse(raw));
      });
    });req.on('error',reject);req.end(body?JSON.stringify(body):undefined);
  }),onError:e=>{consumer.stop();console.error(e.message);process.exitCode=1;}
});
consumer.start();
process.on('beforeExit',()=>assert.deepEqual(actions,['registerAgentWindow','notificationStatus']));
`)
	cmd.Stdin = strings.NewReader(w.Body.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("headless JS consumer: %v %s", err, out)
	}
	s.agentNativeQueue.mu.Lock()
	defer s.agentNativeQueue.mu.Unlock()
	if item.Status != "completed" || string(item.Result) != `{"supported":true}` {
		t.Fatalf("missing real queue receipt: %s", item.Status)
	}
}
