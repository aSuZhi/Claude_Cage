package workbench

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginAndRestoreWritesRequireNativeCaller(t *testing.T) {
	s := testServer(t)
	handler := s.handler()
	var denied *AgentError
	if _, err := AgentCall(t.Context(), s.configPath, "settings.restore", nil); !errors.As(err, &denied) || denied.Code != "native_transport_required" {
		t.Fatal("named restore did not direct the caller to the native window", err)
	}
	for _, op := range AgentOperations() {
		if op.Name == "settings.restore" || op.Name == "tailscale.install" {
			t.Fatalf("Agent advertises desktop grant %s", op.Name)
		}
	}
	for _, call := range []struct{ path, body string }{
		{"/api/host-tools", `{"enabled":true}`},
		{"/api/host-tools", `{"plugin":"use-cage","on":true}`},
		{"/api/host-tools", `{"plugin":"use-cage","always":true,"project":"test"}`},
		{"/api/host-tools", `{"plugin":"sample","settings":{"token":"fixture"},"confirm_guest_secrets":true}`},
		{"/api/host-tools", `{"remove":"sample"}`},
		{"/api/host-tools", `{"restore_default":"sample"}`},
		{"/api/host-tools/drafts/install", `{"id":"sample","kind":"guest"}`},
		{"/api/host-tools/drafts/discard", `{"id":"sample"}`},
		{"/api/host-tools/sync", "{}"},
		{"/api/host-tools/approvals/channel", "{}"},
		{"/api/host-tools/client-bridge", "{}"},
		{"/api/tailscale/install", "{}"},
		{"/api/restore", "{}"},
	} {
		for _, role := range []string{"agent", "desktop", "remote-desktop"} {
			req := httptest.NewRequest("POST", s.origin+call.path, strings.NewReader(call.body))
			req.Header.Set("Origin", s.origin)
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.session})
			proof := agentViewProof(s.token)
			if role != "agent" {
				proof = nativeSettingsProof(s.token, s.origin, role)
				if role == "desktop" {
					req.Header.Set(jobInitiatorHeader, jobInitiatorAgent)
				} else {
					req.Header.Set("X-Cage-Untrusted-Settings", "1")
				}
			}
			req.AddCookie(&http.Cookie{Name: s.cookieName() + "-" + role, Value: proof})
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("%s %s %s: %d %s", call.path, call.body, role, w.Code, w.Body.String())
			}
		}
	}
	req := httptest.NewRequest("GET", s.origin+"/api/host-tools", nil)
	req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.session})
	req.AddCookie(&http.Cookie{Name: s.cookieName() + "-agent", Value: agentViewProof(s.token)})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || s.preferences.HostTools || s.jobs.snapshot().ID != "" {
		t.Fatal("invalid read access or a write was admitted", rec.Code)
	}
}

func TestRestoreInheritsCurrentGrantsWhileQueued(t *testing.T) {
	s := testServer(t)
	cfg, err := loadConfig(s.configPath)
	if err != nil {
		t.Fatal(err)
	}
	// Every grant differs from the values in force when the job can run.
	snapshot := Preferences{HostTools: true, LocationIPInfoFallback: true, MobileRelay: "https://relay.invalid", Clock12Hour: true}
	if err := writePrivate(filepath.Join(s.profile, "previous-profile.json"), savedProfile{cfg, snapshot}); err != nil {
		t.Fatal(err)
	}
	s.op.Lock()
	req := trustedPluginRequest(s, "POST", "/api/restore", "{}")
	w := httptest.NewRecorder()
	s.restore(w, req)
	current := Preferences{ClaudePermissionMode: "plan", ClaudeTerminalCommand: "ccs work", HostPluginsOff: "use-cage"}
	s.mu.Lock()
	s.preferences = current
	s.storageRecoveryError = "test stops before starting the guest"
	s.mu.Unlock()
	s.op.Unlock()
	if w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	if job := awaitJobIdle(t, &s.jobs); !strings.Contains(job.Error, "test stops before starting the guest") {
		t.Fatalf("unexpected restore result: %+v", job)
	}
	raw, err := os.ReadFile(filepath.Join(s.profile, "workbench.json"))
	var got Preferences
	if err != nil || json.Unmarshal(raw, &got) != nil || checkAgentPreferences(got, current) != nil || !got.Clock12Hour {
		t.Fatal("restore did not preserve the live grants while restoring ordinary settings", err)
	}
}
