package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
)

func TestClaudeTerminalRunsSavedCommandOnceAndReturnsToShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("guest Bash integration runs on Unix")
	}
	dir := filepath.Join(t.TempDir(), "project with ' quotes")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	command := `printf '%s\n' 'argument with spaces; $(not-executed)' >> command-result`
	cmd := exec.Command("bash", "-c", terminalScript(dir, "claude", command))
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	cmd.Stdin = strings.NewReader("printf shell-returned > shell-result\nexit\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "command-result"))
	if err != nil || string(b) != "argument with spaces; $(not-executed)\n" {
		t.Fatalf("startup command quoting/repetition: %q, %v", b, err)
	}
	b, err = os.ReadFile(filepath.Join(dir, "shell-result"))
	if err != nil || string(b) != "shell-returned" {
		t.Fatalf("terminal did not return to shell: %q, %v", b, err)
	}
}

func TestClaudeTerminalPreferenceValidationAndPersistence(t *testing.T) {
	s := testServer(t)
	cfg, _ := cage.Load(s.configPath)
	if settingsView(cfg, s.preferences).ClaudeTerminalCommand != "claude" {
		t.Fatal("missing default")
	}
	input := settingsView(cfg, s.preferences)
	input.ClaudeTerminalCommand = "claude --continue --model sonnet"
	_, p, err := proposedSettings(input, cfg, s.profile)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.apply(savedProfile{cfg, p}, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(s.profile, "workbench.json"))
	if err != nil || !strings.Contains(string(data), input.ClaudeTerminalCommand) {
		t.Fatalf("command not saved: %v", err)
	}
	after, _ := cage.Load(s.configPath)
	if after != cfg {
		t.Fatal("terminal preference modified environment configuration")
	}
	for _, bad := range []string{"claude\nexit", "claude\r", "claude\x00", strings.Repeat("x", 4097)} {
		input.ClaudeTerminalCommand = bad
		if _, _, err := proposedSettings(input, cfg, s.profile); err == nil {
			t.Fatal("invalid command accepted")
		}
	}
}

func TestClaudeLoginOutputNeverEntersReconnectHistory(t *testing.T) {
	var manager terminalManager
	t.Cleanup(manager.close)
	selection := claudeSelection{ID: "aaaaaaaaaaaaaaaaaaaaaaaa", GuestID: "aaaaaaaaaaaaaaaaaaaaaaaa"}
	session, err := manager.startSession(terminalChildCommand("echo"), "/project", "claude-login", selection, nil)
	if err != nil {
		t.Fatal(err)
	}
	view := session.subscribe()
	defer view.Close()
	if err = session.enqueueInput(context.Background(), terminalInputLine("private-login-code")); err != nil {
		t.Fatal(err)
	}
	readTerminalUntil(t, view, "child:private-login-code")
	observation := session.subscribe()
	defer observation.Close()
	if strings.Contains(string(observation.History), "private-login-code") || len(session.history) != 0 {
		t.Fatal("login output was retained for reconnect")
	}
	if session.summary()["claude_account_id"] != selection.ID || session.summary()["claude_account_source"] != "managed" {
		t.Fatal("terminal lost its original account binding")
	}
	if again, err := manager.existingClaudeLogin(session.claudeAccountID, true); err != nil || again != session {
		t.Fatal("repeated login did not reattach to the same PTY")
	}
	if _, err := manager.existingClaudeLogin(session.claudeAccountID, false); err == nil {
		t.Fatal("started a Claude terminal while its profile is changing identity")
	}
}

func TestManagedTerminalPreservesTheSelectedProfileInTheGuestShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("guest Bash integration runs on Unix")
	}
	home := t.TempDir()
	const managed = "111111111111111111111111"
	for _, tc := range []struct{ guestID, want string }{
		{"default", home + "/custom-config"},
		{managed, home + "/.local/share/cage/claude-accounts/" + managed + "/config"},
	} {
		work := t.TempDir()
		cmd := exec.Command("bash", "-c", managedClaudeTerminalScript(work, `printf '%s' "$CLAUDE_CONFIG_DIR/$CAGE_CLAUDE_ACCOUNT_ID/$CAGE_CLAUDE_SUBJECT" > observed`, tc.guestID, "expected", false))
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=" + home + "/custom-config"}
		cmd.Stdin = strings.NewReader("exit\n")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("guest launch: %v: %s", err, b)
		}
		b, err := os.ReadFile(filepath.Join(work, "observed"))
		if err != nil || string(b) != tc.want+"/"+tc.guestID+"/expected" {
			t.Fatalf("profile override or subject lost: %s, %v", b, err)
		}
	}
}

func TestClaudeTerminalSourceSurvivesAdoptingAnIndependentProfile(t *testing.T) {
	var manager terminalManager
	t.Cleanup(manager.close)
	account := claudeSelection{ID: "aaaaaaaaaaaaaaaaaaaaaaaa", GuestID: "default"}
	original, err := manager.startSession(terminalChildCommand("echo"), "/project", "claude", account, nil)
	if err != nil {
		t.Fatal(err)
	}
	account.GuestID = "bbbbbbbbbbbbbbbbbbbbbbbb"
	adopted, err := manager.startSession(terminalChildCommand("echo"), "/project", "claude", account, nil)
	if err != nil {
		t.Fatal(err)
	}
	if original.summary()["claude_account_source"] != "default" || adopted.summary()["claude_account_source"] != "managed" ||
		original.summary()["claude_account_id"] != adopted.summary()["claude_account_id"] {
		t.Fatal("adoption changed an existing terminal's account source")
	}
}

func TestDefaultClaudeProbeUsesRegularLoginEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("guest Bash integration runs on Unix")
	}
	home := t.TempDir()
	profile := "echo startup-banner\nexport CAGE_FIXTURE_AUTH=shell-route\n"
	if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte(profile), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "show-environment"), []byte("#!/bin/sh\nprintf '%s' \"$CAGE_FIXTURE_AUTH|$PWD|$1|$2\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(claudeSnapshotCommand("default"), "/usr/local/bin/cage-claude-account", `"$HOME/show-environment"`, 1)
	cmd := exec.Command("bash", "-c", script)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	b, err := cmd.Output()
	realHome, _ := filepath.EvalSymlinks(home)
	if err != nil || (string(b) != "shell-route|"+home+"|snapshot|default" && string(b) != "shell-route|"+realHome+"|snapshot|default") {
		t.Fatalf("login env or guest JSON stream changed: %q, %v", b, err)
	}
}

func TestPermissionSelectionPreservesNamedAccountAndAutomaticHandoff(t *testing.T) {
	a := claudeSelection{ID: strings.Repeat("a", 24), GuestID: strings.Repeat("b", 24), Subject: strings.Repeat("1", 64)}
	b := claudeSelection{ID: strings.Repeat("c", 24), GuestID: strings.Repeat("d", 24), Subject: strings.Repeat("2", 64)}
	handoff := true
	for _, mode := range []string{"default", "acceptEdits", "plan", "auto", "bypassPermissions"} {
		var record mobileRecord
		prefix, err := bindInteractiveAccount(&record, "claude", a, mode, true, &handoff, "wait")
		if err != nil || len(prefix) != 5 || prefix[4] != a.GuestID || record.Account != a || record.Launcher != "claude" || record.PermissionMode != mode || record.SwitchPolicy != "allow" {
			t.Fatal(mode, prefix, err)
		}
		prefix, err = bindInteractiveAccount(&record, "claude", b, "bypassPermissions", false, nil, "wait")
		if err != nil || len(prefix) != 5 || prefix[4] != b.GuestID || record.Account != b || record.PermissionMode != mode || record.SwitchPolicy != "allow" {
			t.Fatal("handoff", mode, prefix, err)
		}
	}
}

func TestExplicitClaudeArgumentsAndNoninteractiveIsolation(t *testing.T) {
	for _, tc := range []struct {
		args []string
		tty  bool
		want []string
	}{
		{[]string{"--dangerously-skip-permissions"}, true, []string{"--dangerously-skip-permissions"}},
		{[]string{"--permission-mode=plan"}, true, []string{"--allow-dangerously-skip-permissions", "--permission-mode=plan"}},
		{[]string{"-p", "read"}, true, []string{"-p", "read"}},
		{[]string{"auth", "status"}, true, []string{"auth", "status"}},
		{[]string{"read"}, false, []string{"read"}},
		{nil, true, []string{"--permission-mode", "auto", "--allow-dangerously-skip-permissions"}},
	} {
		if got := officialInteractiveArgs(tc.args, tc.tty, "auto"); !slices.Equal(got, tc.want) {
			t.Fatalf("%v => %v, want %v", tc.args, got, tc.want)
		}
	}
}

func TestGuestPermissionAndWorkspacePluginContracts(t *testing.T) {
	name := "python3"
	if runtime.GOOS == "windows" {
		name = "python"
	}
	python, err := exec.LookPath(name)
	if err != nil {
		t.Skip("Python 3 unavailable")
	}
	for _, script := range []string{"permission_hardening_test.py", "provider_transport_test.py"} {
		cmd := exec.Command(python, "-I", "-B", script)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", script, err, output)
		}
	}
}

func TestPermissionPreferenceRequiresTrustedSettingsAndPreservesOldClients(t *testing.T) {
	s := testServer(t)
	cfg, err := cage.Load(s.configPath)
	if err != nil {
		t.Fatal(err)
	}
	s.preferences.ClaudePermissionMode = "plan"
	data, err := json.Marshal(settingsView(cfg, s.preferences))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, path string
		trusted    bool
		want       int
	}{
		{"acceptEdits", "/api/settings", true, 200},
		{"bypassPermissions", "/api/settings", false, 403},
		{"bypassPermissions", "/api/settings/probe", true, 403},
		{"unknown", "/api/settings", true, 400},
		{"", "/api/settings", false, 200},
	} {
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if tc.mode == "" {
			delete(fields, "claude_permission_mode")
		} else {
			fields["claude_permission_mode"] = tc.mode
		}
		body, _ := json.Marshal(fields)
		req := httptest.NewRequest(http.MethodPost, s.origin+tc.path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if tc.trusted {
			req.AddCookie(&http.Cookie{Name: s.cookieName() + "-desktop", Value: nativeSettingsProof(s.token, s.origin, "desktop")})
		}
		res := httptest.NewRecorder()
		got, _, ok := s.proposedWithOptions(res, req)
		if res.Code != tc.want || ok != (tc.want == 200) {
			t.Fatalf("%+v: %d %s", tc, res.Code, res.Body.String())
		}
		if ok && tc.mode == "" && got.Preferences.ClaudePermissionMode != "plan" {
			t.Fatal("old client cleared existing mode")
		}
	}
}

func TestSettingsRequireNativeGrantBeforeProposal(t *testing.T) {
	s := &Server{token: "test-private-controller", origin: "http://localhost:12468", configPath: filepath.Join(t.TempDir(), "config.json")}
	for key, value := range map[string]any{"claude_permission_mode": "plan", "claude_terminal_command": "ccs private", "mobile_relay": "https://relay.invalid", "location_ipinfo_fallback": true} {
		raw, _ := json.Marshal(map[string]any{key: value})
		for _, kind := range []string{"agent-cookie", "legacy-desktop", "initiator", "forwarded", "probe"} {
			path := "/api/settings"
			if kind == "probe" {
				path += "/probe"
			}
			r := httptest.NewRequest("POST", s.origin+path, bytes.NewReader(raw))
			r.Header.Set("Content-Type", "application/json")
			cookie := http.Cookie{Name: s.cookieName() + "-desktop", Value: nativeSettingsProof(s.token, s.origin, "desktop")}
			switch kind {
			case "agent-cookie":
				cookie.Name = s.cookieName() + "-agent"
				cookie.Value = agentViewProof(s.token)
			case "legacy-desktop":
				cookie.Value = trustedViewProof(s.token)
			case "initiator":
				r.Header.Set(jobInitiatorHeader, jobInitiatorAgent)
			case "forwarded":
				r.Header.Set("X-Cage-Untrusted-Settings", "1")
			}
			r.AddCookie(&cookie)
			w := httptest.NewRecorder()
			_, _, ok := s.proposedWithOptions(w, r)
			if ok || w.Code != 403 {
				t.Fatalf("%s/%s admitted: %d", kind, key, w.Code)
			}
		}
	}
}
