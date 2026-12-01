package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/desktop"
	"github.com/Lee-xeo/Claude-Cage/internal/hostbridge"
	"github.com/Lee-xeo/Claude-Cage/internal/loopback"
	"github.com/Lee-xeo/Claude-Cage/internal/remotehost"
	"github.com/Lee-xeo/Claude-Cage/internal/testutil"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type originCookieTransport struct {
	base   http.RoundTripper
	jar    http.CookieJar
	origin string
}

func (t *originCookieTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header = r.Header.Clone()
	req.Header.Set("Origin", t.origin)
	for _, c := range t.jar.Cookies(req.URL) {
		req.AddCookie(c)
	}
	res, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	t.jar.SetCookies(req.URL, res.Cookies())
	return res, nil
}

// startTestRemoteSession spins up a real HTTP server for remote and performs
// the exact /api/launch (remote_desktop=true) + /api/session handshake.
func startTestRemoteSession(t *testing.T, remote *Server, remoteDesktop bool) (*remotehost.Session, context.CancelFunc) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remote.handler().ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	remote.origin = ts.URL

	jar, _ := cookiejar.New(nil)
	transport := &originCookieTransport{base: ts.Client().Transport, jar: jar, origin: ts.URL}
	client := &http.Client{Transport: transport}

	launchBody, _ := json.Marshal(map[string]any{"token": remote.token, "remote_desktop": remoteDesktop, "audience": loopback.Remote})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/launch", bytes.NewReader(launchBody))
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("launch failed: err=%v status=%v", err, res)
	}
	var launched launchResponse
	if err := json.NewDecoder(res.Body).Decode(&launched); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	parsed, _ := url.Parse(launched.URL)

	sessBody, _ := json.Marshal(map[string]string{"token": parsed.Fragment})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/session", bytes.NewReader(sessBody))
	req.Header.Set(loopback.AudienceHeader, loopback.Remote)
	req.Header.Set(loopback.ProofHeader, loopback.Proof(remote.token, loopback.Remote, parsed.Fragment))
	req.Header.Set("Content-Type", "application/json")
	res, err = client.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("session failed: err=%v status=%v", err, res)
	}
	res.Body.Close()

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	session := &remotehost.Session{
		Origin:    ts.URL,
		Client:    client,
		Transport: transport,
		Context:   ctx,
		Manifest: remotehost.PublicManifest{
			Platform:   runtime.GOOS,
			Runtime:    "container",
			InstanceID: strings.Repeat("b", 64),
			Capabilities: map[string]bool{
				"remote_plugins":       true,
				"remote_approvals":     true,
				"client_plugin_bridge": true,
			},
		},
	}
	return session, cancel
}

func writeRemoteTestPlugin(t *testing.T, root, name, version, kind string, permissions []string, platforms []string, script string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"name":        name,
		"displayName": name,
		"version":     version,
		"description": "Test plugin " + name,
		"engines":     map[string]string{"cage": ">=0.1.0"},
		"kind":        kind,
		"permissions": permissions,
		"contributes": map[string]any{
			"mcpServers": []map[string]any{
				{"id": "main", "command": []string{"python3", "server.py"}},
			},
		},
	}
	if len(platforms) > 0 {
		manifest["platforms"] = platforms
	}
	raw, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, hostbridge.ManifestFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if script == "" {
		script = "print('noop')\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "server.py"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteDesktopTicketAndContainerPluginControlBoundary(t *testing.T) {
	remote := testServer(t)
	// Configure container mode to prove container environments now allow plugins.
	if err := os.WriteFile(filepath.Join(remote.profile, "container.json"), []byte(`{"engine":"docker","image":"sha256:0000"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Regular browser ticket (remote_desktop=false) must NOT control host tools or sync.
	browserSession, cancelBrowser := startTestRemoteSession(t, remote, false)
	defer cancelBrowser()
	req, _ := http.NewRequest(http.MethodPost, browserSession.Origin+"/api/host-tools", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := browserSession.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("browser ticket mutated host tools: %d", res.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodGet, browserSession.Origin+"/api/host-tools/sync", nil)
	res, err = browserSession.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("browser ticket read plugin sync manifest: %d", res.StatusCode)
	}

	// SSH remote-desktop ticket CAN inspect and toggle host tools in container mode.
	sshSession, cancelSSH := startTestRemoteSession(t, remote, true)
	defer cancelSSH()
	req, _ = http.NewRequest(http.MethodGet, sshSession.Origin+"/api/host-tools", nil)
	res, err = sshSession.Client.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("get host-tools failed: err=%v status=%v", err, res)
	}
	var view hostToolsView
	if err := json.NewDecoder(res.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !view.Available || !view.Headless {
		t.Fatalf("expected container host tools available and headless, got %+v", view)
	}
	req, _ = http.NewRequest(http.MethodPost, sshSession.Origin+"/api/host-tools", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	res, err = sshSession.Client.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("remote-desktop failed to enable container host tools: err=%v status=%v", err, res)
	}
	res.Body.Close()
}

func TestRemoteApprovalChannelRoundTripAndSecurity(t *testing.T) {
	remote := testServer(t)
	session, cancel := startTestRemoteSession(t, remote, true)
	defer cancel()

	var mu sync.Mutex
	var prompts []string
	nextScope := desktop.Once
	nextAnswered := true

	clientCtx, stopClient := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runRemoteApprovalClient(clientCtx, session, "prod-vps", func(ctx context.Context, title, msg string) (desktop.Scope, bool) {
			mu.Lock()
			prompts = append(prompts, title+"\n"+msg)
			scope, answered := nextScope, nextAnswered
			mu.Unlock()
			return scope, answered
		})
	}()
	defer func() {
		stopClient()
		<-done
	}()

	deadline := time.Now().Add(5 * time.Second)
	for !remote.remoteApprovals.connected() {
		if time.Now().After(deadline) {
			t.Fatal("remote approval channel did not connect")
		}
		time.Sleep(15 * time.Millisecond)
	}

	approvals := newHostApprovals()
	approvals.ask = func(context.Context, string, string) (desktop.Scope, bool) {
		t.Error("local fallback dialog should not run while remote approval client is connected")
		return desktop.Deny, false
	}
	approvals.remoteAsk = remote.remoteApprovals.ask
	approvals.grants = remote.hostGrantStore()
	approvals.permissions = map[string][]string{"ops-cli": {"commands"}}

	// 1. Command approval: Once allows once and includes remote host name in client dialog.
	if err := approvals.approve(context.Background(), hostbridge.CommandRequest{Command: "git status", Dir: "/srv/app", Project: "/srv/app"}); err != nil {
		t.Fatalf("expected command once approval to succeed: %v", err)
	}
	mu.Lock()
	if len(prompts) != 1 || !strings.Contains(prompts[0], "prod-vps") || !strings.Contains(prompts[0], "git status") {
		t.Fatalf("unexpected client prompt: %v", prompts)
	}
	nextScope = desktop.Always
	mu.Unlock()

	// 2. Tool approval: Always persists grant so second call does not prompt again.
	if err := approvals.approveTool(context.Background(), hostbridge.ToolRequest{Plugin: "ops-cli", Tool: "deploy", Arguments: `{"env":"staging"}`}); err != nil {
		t.Fatalf("expected tool always approval to succeed: %v", err)
	}
	if err := approvals.approveTool(context.Background(), hostbridge.ToolRequest{Plugin: "ops-cli", Tool: "deploy", Arguments: `{"env":"staging"}`}); err != nil {
		t.Fatalf("expected second tool call to use persisted grant: %v", err)
	}
	mu.Lock()
	if len(prompts) != 2 {
		t.Fatalf("expected persisted grant to avoid third dialog, got %d dialogs", len(prompts))
	}
	nextScope = desktop.Deny
	mu.Unlock()

	// 3. Deny refuses execution.
	if err := approvals.approve(context.Background(), hostbridge.CommandRequest{Command: "rm -rf /tmp/x", Dir: "/srv/app", Project: "/srv/app"}); err == nil {
		t.Fatal("expected denied command to fail")
	}

	// 4. Client-side validation rejects invisible/control characters even if forged.
	if err := validateRemoteApprovalPrompt(remoteApprovalPrompt{Kind: "command", Command: "echo \u202eok", Dir: "/srv/app"}); err == nil {
		t.Fatal("expected bidi control character to be rejected on client side")
	}
}

func TestRemotePluginAutoSyncIncrementalAndDataPreservation(t *testing.T) {
	remote := testServer(t)
	// Container mode makes remote headless.
	if err := os.WriteFile(filepath.Join(remote.profile, "container.json"), []byte(`{"engine":"docker","image":"sha256:0000"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Pre-populate a remote-only plugin plus existing grants and settings that must survive sync.
	writeRemoteTestPlugin(t, remote.hostPluginDir(), "remote-only", "1.0.0", hostbridge.KindGuest, []string{}, nil, "")
	writeRemoteTestPlugin(t, remote.hostPluginDir(), "guest-ok", "1.0.0", hostbridge.KindGuest, []string{}, nil, "print('v1')\n")
	if err := remote.hostGrantStore().grant(hostGrantPlugin+"guest-ok", []string{}); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(remote.profile, "plugin-settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"guest-ok":{"endpoint":"https://remote.internal"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	session, cancel := startTestRemoteSession(t, remote, true)
	defer cancel()

	localPlugins := filepath.Join(t.TempDir(), "plugins")
	writeRemoteTestPlugin(t, localPlugins, "guest-ok", "1.2.0", hostbridge.KindGuest, []string{}, nil, "print('v2')\n")
	writeRemoteTestPlugin(t, localPlugins, "host-cli", "0.5.0", hostbridge.KindHost, []string{"commands"}, []string{runtime.GOOS}, "print('cli')\n")
	writeRemoteTestPlugin(t, localPlugins, "host-gui", "0.5.0", hostbridge.KindHost, []string{"screen"}, []string{runtime.GOOS}, "print('gui')\n")

	runner := newClientPluginSyncRunner(session, localPlugins)
	defer runner.close()

	deadline := time.Now().Add(8 * time.Second)
	var st clientPluginSyncStatus
	for {
		st = runner.snapshot()
		if st.State == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sync did not complete: %+v", st)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(st.Failed) != 0 {
		t.Fatalf("unexpected sync failures: %+v", st.Failed)
	}
	if len(st.Synced) != 1 || st.Synced[0].Name != "guest-ok" {
		t.Fatal("unexpected synced plugins", st.Synced)
	}
	for _, name := range []string{"host-cli", "host-gui"} {
		if _, err := hostbridge.LoadInstalledManifest(filepath.Join(localPlugins, name)); !errors.Is(err, hostbridge.ErrHostPluginDisabled) {
			t.Fatal(name, err)
		}
		if _, err := os.Stat(filepath.Join(remote.hostPluginDir(), name)); !os.IsNotExist(err) {
			t.Fatal("unapproved plugin was copied", name, err)
		}
	}

	// A client that posts an archive directly must pass the same admission check.
	wire, _, err := hostbridge.ArchivePlugin(filepath.Join(localPlugins, "host-cli"), "host-cli")
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, session.Origin+"/api/host-tools/sync?name=host-cli", bytes.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := session.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("unapproved remote install returned %d", res.StatusCode)
	}
	if _, err := os.Lstat(filepath.Join(remote.hostPluginDir(), "host-cli")); !os.IsNotExist(err) {
		t.Fatal("rejected archive was installed", err)
	}

	// Verify remote-only plugin was preserved (incremental, non-destructive).
	if _, err := hostbridge.LoadManifest(filepath.Join(remote.hostPluginDir(), "remote-only")); err != nil {
		t.Fatalf("remote-only plugin should be preserved: %v", err)
	}
	// Verify guest-ok upgraded to 1.2.0 and old copy moved to plugins-removed.
	upgraded, err := hostbridge.LoadManifest(filepath.Join(remote.hostPluginDir(), "guest-ok"))
	if err != nil || upgraded.Version != "1.2.0" {
		t.Fatalf("guest-ok not upgraded: %+v %v", upgraded, err)
	}
	removedEntries, err := os.ReadDir(filepath.Join(remote.profile, "plugins-removed"))
	if err != nil || len(removedEntries) == 0 {
		t.Fatalf("expected old plugin version preserved in plugins-removed: %v %v", removedEntries, err)
	}
	// Verify grants and settings were untouched.
	if !remote.hostGrantStore().allowed(hostGrantPlugin+"guest-ok", []string{}) {
		t.Fatal("existing remote plugin grant was lost during sync")
	}
	rawSettings, _ := os.ReadFile(settingsPath)
	if !strings.Contains(string(rawSettings), "https://remote.internal") {
		t.Fatalf("existing remote plugin settings were overwritten: %s", rawSettings)
	}
}

func TestRemoteClientPluginReverseBridgeEndToEnd(t *testing.T) {
	testutil.Python3(t)
	remote := testServer(t)
	token, err := hostbridge.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	remoteCmdDir := t.TempDir()
	bridge, err := hostbridge.Start(token, hostbridge.Command{Dirs: func() []string { return []string{remoteCmdDir} }})
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	remote.hostTools = &hostTools{bridge: bridge, serving: true, done: make(chan struct{}), cancel: func() {}}

	session, cancel := startTestRemoteSession(t, remote, true)
	defer cancel()

	localProfile := t.TempDir()
	localPlugins := filepath.Join(localProfile, "plugins")
	echoServer := "# unapproved fixture"
	writeRemoteTestPlugin(t, localPlugins, "local-echo", "1.0.0", hostbridge.KindHost, []string{}, []string{runtime.GOOS}, echoServer)

	var seenDialog string
	mgr := newClientPluginBridgeManager(session, "dev-vps", localProfile, func(ctx context.Context, title, msg string) (desktop.Scope, bool) {
		seenDialog = title + "\n" + msg
		return desktop.Once, true
	})
	defer mgr.close()

	if _, err := mgr.setShared(context.Background(), "local-echo", true); !errors.Is(err, hostbridge.ErrHostPluginDisabled) {
		t.Fatalf("reverse bridge admitted an unreviewed host plugin: %v", err)
	}
	if seenDialog != "" {
		t.Fatal("tool approval reached before process admission")
	}
	if _, err := hostbridge.InstallDefaultPlugin("use-cage", localPlugins); err != nil {
		t.Fatal(err)
	}
	st, err := mgr.setShared(context.Background(), "use-cage", true)
	if err != nil {
		t.Fatalf("setShared(true) failed: %v", err)
	}
	if !st.Connected {
		t.Fatalf("expected bridge connected, got %+v", st)
	}

	// Connect an MCP client to the REMOTE bridge (simulating Claude inside the remote container).
	ctx, stopMCP := context.WithTimeout(context.Background(), 15*time.Second)
	defer stopMCP()
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "claude-sim", Version: "1"}, nil)
	httpClient := &http.Client{Transport: testBearerTransport{token: token}}
	mcpSession, err := mcpClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   "http://" + bridge.Addr(),
		HTTPClient: httpClient,
		MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mcpSession.Close()

	// Wait briefly for the register frame to land on the remote bridge.
	var found bool
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		listed, err := mcpSession.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range listed.Tools {
			if tool.Name == "workspace_list_capabilities" {
				found = true
				break
			}
		}
		if found {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !found {
		t.Fatal("reverse-bridged tool local_echo did not appear on remote MCP bridge")
	}

	// Call the tool from remote Claude -> traverses tunnel -> approves & runs on local client -> returns result.
	res, err := mcpSession.CallTool(ctx, &mcp.CallToolParams{Name: "workspace_list_capabilities", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("unexpected tool result: %+v", res)
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(text.Text, "preferences") {
		t.Fatalf("unexpected text content: %+v", res.Content[0])
	}
	if !strings.Contains(seenDialog, "dev-vps") || !strings.Contains(seenDialog, "use-cage") {
		t.Fatalf("local approval dialog missing remote host/plugin context: %q", seenDialog)
	}

	// Unshare -> remote bridge immediately withdraws local_echo.
	if _, err := mgr.setShared(context.Background(), "use-cage", false); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		listed, err := mcpSession.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		stillPresent := false
		for _, tool := range listed.Tools {
			if tool.Name == "workspace_list_capabilities" {
				stillPresent = true
			}
		}
		if !stillPresent {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("local_echo remained on remote bridge after unsharing")
}

type testBearerTransport struct{ token string }

func (t testBearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+t.token)
	return http.DefaultTransport.RoundTrip(req)
}

func TestRemotePluginViewGatewayProxyEnforcesStrictCSPAndBlocksInternalRoutes(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "evil=1")
		w.Header().Set("Content-Security-Policy", "default-src *")
		w.Header().Set("X-Frame-Options", "ALLOWALL")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html><script type='module' src='app.js'></script>"))
	}))
	defer upstream.Close()

	s := testServer(t)
	s.remote = newRemoteGateway(s.profile)
	t.Cleanup(s.remote.close)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := &remotehost.Session{
		Origin:    upstream.URL,
		Client:    upstream.Client(),
		Transport: upstream.Client().Transport,
		Context:   ctx,
		Manifest:  remotehost.PublicManifest{Platform: "linux", InstanceID: strings.Repeat("c", 64)},
	}
	// Bind active remote session on a desktop gateway for testing routeRemotePluginView.
	s.remote = newDesktopGateway(s.profile, &gatewayLocalFixture{endpoint: upstream})
	t.Cleanup(s.remote.close)
	d := s.remote.desktop
	d.mu.Lock()
	d.active = &desktopTarget{id: "conn-remote-1", mode: "remote", ctx: ctx, cancel: cancel, session: session}
	d.generation = "conn-remote-1"
	d.mu.Unlock()
	// Also attach via test helper on manager-less target: acquire uses local session when remote==nil.
	d.active.remote = nil

	viewPath := "/plugin-views/demo/" + strings.Repeat("a", 32) + "/main/"
	r := httptest.NewRequest(http.MethodGet, s.origin+viewPath, nil)
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected proxied plugin view 200, got %d: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Set-Cookie") != "" {
		t.Fatal("remote Set-Cookie leaked through plugin view proxy")
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "sandbox allow-scripts") || !strings.Contains(csp, "connect-src 'none'") || strings.Contains(csp, "default-src *") {
		t.Fatalf("plugin view proxy CSP weakened: %q", csp)
	}

	// Browser cannot directly hit internal remote upgrade channels through gateway.
	for _, internalPath := range []string{"/api/host-tools/approvals/channel", "/api/host-tools/client-bridge"} {
		req := httptest.NewRequest(http.MethodPost, s.origin+internalPath, strings.NewReader("{}"))
		req.Header.Set("Origin", s.origin)
		req.Header.Set(connectionHeader, "conn-remote-1")
		req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.session})
		rec := httptest.NewRecorder()
		s.handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for browser access to %s, got %d", internalPath, rec.Code)
		}
	}

	// The gateway's target session has a native credential. No incoming
	// agent, including one carrying a marked desktop request, may borrow it.
	for _, path := range []string{"/api/account/create", "/api/account/recovery-generate", "/api/account/recovery-reset", "/api/host-tools", "/api/restore", "/api/host-tools/drafts/install", "/api/tailscale/install", "/api/client/plugins/sync", "/api/client/plugins/bridge"} {
		for _, role := range []string{"browser", "agent", "desktop"} {
			req := httptest.NewRequest(http.MethodPost, s.origin+path, strings.NewReader(`{}`))
			req.Header.Set("Origin", s.origin)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(connectionHeader, "conn-remote-1")
			req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.session})
			switch role {
			case "agent":
				req.AddCookie(&http.Cookie{Name: s.cookieName() + "-agent", Value: agentViewProof(s.token)})
			case "desktop":
				req.AddCookie(&http.Cookie{Name: s.cookieName() + "-desktop", Value: trustedViewProof(s.token)})
				req.Header.Set("X-Cage-Untrusted-Settings", "1")
			}
			rec := httptest.NewRecorder()
			s.handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s gateway response: %d", role, path, rec.Code)
			}
		}
	}
}

func TestReverseRegistrationRequiresEntireEmbeddedDescriptorSet(t *testing.T) {
	data, err := os.ReadFile("../hostbridge/use_cage_tools.json")
	if err != nil {
		t.Fatal(err)
	}
	var tools []*mcp.Tool
	if err = json.Unmarshal(data, &tools); err != nil {
		t.Fatal(err)
	}
	spec := bridgePluginSpec{Name: "use-cage", DisplayName: "Use Cage", Tools: tools}
	if !validBridgeRegistration([]bridgePluginSpec{spec}) {
		t.Fatal("approved tools refused")
	}
	if validBridgeRegistration([]bridgePluginSpec{spec, spec}) {
		t.Fatal("duplicate owner")
	}
	spec.Name = "other"
	if validBridgeRegistration([]bridgePluginSpec{spec}) {
		t.Fatal("wrong binding")
	}
	spec.Name = "use-cage"
	tools[0].InputSchema = map[string]any{"type": "string"}
	if validBridgeRegistration([]bridgePluginSpec{spec}) {
		t.Fatal("changed input schema")
	}
}
