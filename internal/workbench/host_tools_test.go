package workbench

import (
	"bufio"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/hostbridge"
	"github.com/Lee-xeo/Claude-Cage/internal/testutil"
)

func TestHostToolDirsListsTheCurrentProjectFirst(t *testing.T) {
	s := &Server{projectShares: map[string]*projectShare{"/p/b": {}, "/p/a": {}, "/p/c": {}}}
	s.preferences.Workspace = "/p/b"
	if got, want := s.hostToolDirs(), []string{"/p/b", "/p/a", "/p/c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	s.preferences.Workspace = "/p/unshared"
	if got, want := s.hostToolDirs(), []string{"/p/a", "/p/b", "/p/c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestHostToolsTokenIsKeptAcrossStarts(t *testing.T) {
	s := &Server{profile: t.TempDir()}
	first, err := s.hostToolsToken()
	if err != nil || len(first) < 32 {
		t.Fatalf("token %q: %v", first, err)
	}
	second, err := s.hostToolsToken()
	if err != nil || second != first {
		t.Fatalf("second token %q, first %q: %v", second, first, err)
	}
	if info, err := os.Stat(filepath.Join(s.profile, "host-tools.token")); err != nil || info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("token file: %v %v", info, err)
	}
}

// The script receives the entry on stdin and writes it into the profile of
// whichever home it runs in.
func TestHostToolsConfigInputWritesTheEntry(t *testing.T) {
	python := testutil.Python3(t)
	home := t.TempDir()
	cmd := exec.Command(python, "-", "computer", "add")
	// Python finds the home folder through USERPROFILE on Windows.
	cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home)
	cmd.Stdin = strings.NewReader(hostToolsConfigInput([]byte(`{"type":"http","url":"http://127.0.0.1:18962/","headers":{"Authorization":"Bearer \"q\\"}}`)))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	written, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"computer"`, `"http://127.0.0.1:18962/"`, `Bearer \"q\\`} {
		if !strings.Contains(string(written), want) {
			t.Fatalf("%s is missing from %s", want, written)
		}
	}
}

// The relay is what the desktop app starts: messages written to its stdin
// must reach the tools and the answers must come back on its stdout.
func TestHostToolsRelayCarriesAToolCall(t *testing.T) {
	python := testutil.Python3(t)
	dir := t.TempDir()
	token, err := hostbridge.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := hostbridge.Start(token, hostbridge.Command{Dirs: func() []string { return []string{dir} }})
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	relay := filepath.Join(dir, "relay.py")
	endpoint := filepath.Join(dir, "endpoint.json")
	settings, _ := json.Marshal(map[string]any{"url": "http://" + bridge.Addr() + "/", "headers": map[string]string{"Authorization": "Bearer " + token}})
	if err = os.WriteFile(relay, []byte(hostToolsRelayScript), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(endpoint, settings, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(python, relay, endpoint)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close(); _ = cmd.Wait() }()
	timer := time.AfterFunc(30*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	replies := bufio.NewReader(stdout)
	exchange := func(message string, id float64) map[string]any {
		t.Helper()
		if _, err := stdin.Write([]byte(message + "\n")); err != nil {
			t.Fatal(err)
		}
		for {
			line, err := replies.ReadBytes('\n')
			if err != nil {
				t.Fatalf("no reply to %s: %v", message, err)
			}
			var reply map[string]any
			if json.Unmarshal(line, &reply) == nil && reply["id"] == id {
				return reply
			}
		}
	}
	initialized := exchange(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`, 1)
	if initialized["result"] == nil {
		t.Fatalf("initialize: %v", initialized)
	}
	if _, err = stdin.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")); err != nil {
		t.Fatal(err)
	}
	listed, _ := json.Marshal(exchange(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, 2))
	if !strings.Contains(string(listed), `"run_command"`) {
		t.Fatalf("tools: %s", listed)
	}
	called, _ := json.Marshal(exchange(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"run_command","arguments":{"command":"echo relayed"}}}`, 3))
	if !strings.Contains(string(called), "relayed") {
		t.Fatalf("call: %s", called)
	}
	promptsListed, _ := json.Marshal(exchange(`{"jsonrpc":"2.0","id":4,"method":"prompts/list"}`, 4))
	if !strings.Contains(string(promptsListed), `"commands"`) {
		t.Fatalf("prompts: %s", promptsListed)
	}
	promptGot, _ := json.Marshal(exchange(`{"jsonrpc":"2.0","id":5,"method":"prompts/get","params":{"name":"commands","arguments":{"request":"check pwd"}}}`, 5))
	if !strings.Contains(string(promptGot), "run_command") || !strings.Contains(string(promptGot), "check pwd") {
		t.Fatalf("prompt get: %s", promptGot)
	}
}

// With the server gone the client gets an error for its request rather
// than silence.
func TestHostToolsRelayAnswersWhenTheServerIsGone(t *testing.T) {
	python := testutil.Python3(t)
	dir := t.TempDir()
	relay := filepath.Join(dir, "relay.py")
	endpoint := filepath.Join(dir, "endpoint.json")
	_ = os.WriteFile(relay, []byte(hostToolsRelayScript), 0o600)
	_ = os.WriteFile(endpoint, []byte(`{"url":"http://127.0.0.1:1/"}`), 0o600)
	cmd := exec.Command(python, relay, endpoint)
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/list"}` + "\n")
	output, err := cmd.Output()
	if err != nil || !strings.Contains(string(output), `"id":7`) || !strings.Contains(string(output), `"error"`) {
		t.Fatalf("output %q: %v", output, err)
	}
}

func TestHostToolsViewListsPluginFolders(t *testing.T) {
	s := &Server{profile: t.TempDir()}
	write := func(name, manifest string) {
		dir := filepath.Join(s.hostPluginDir(), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if manifest != "" {
			if err := os.WriteFile(filepath.Join(dir, hostbridge.ManifestFile), []byte(manifest), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write("clock", `{"name":"clock","version":"1.0.0","description":"Tells the time","permissions":[],"command":["python3","server.py"]}`)
	write("guest-clock", `{"name":"guest-clock","version":"1.0.0","description":"Tells the time","permissions":[],"kind":"guest","engines":{"cage":">=0.1.0"},"contributes":{"mcpServers":[{"id":"main","command":["python3","server.py"]}]}}`)
	write("broken", `{"name":"broken"}`)
	write("renamed", `{"name":"other","version":"1","description":"A plugin.","permissions":["files"],"command":["x"]}`)
	write("notes", "")
	view := s.hostToolsView()
	if view.Enabled || view.Running || !view.Available || view.Folders == nil {
		t.Fatalf("view %+v", view)
	}
	var names []string
	byName := map[string]hostPluginView{}
	for _, plugin := range view.Plugins {
		names = append(names, plugin.Name)
		byName[plugin.Name] = plugin
	}
	if want := []string{"commands", "guest-clock"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("visible plugins %v, want %v", names, want)
	}
	if _, err := hostbridge.LoadInstalledManifest(filepath.Join(s.hostPluginDir(), "clock")); !errors.Is(err, hostbridge.ErrHostPluginDisabled) {
		t.Fatal(err)
	}
	if clock := byName["guest-clock"]; clock.Kind != hostbridge.KindGuest || !clock.Supported || !clock.Enabled || clock.Loaded || clock.Version != "1.0.0" || clock.Permissions == nil {
		t.Fatal(clock)
	}
	if !byName["commands"].BuiltIn || !byName["commands"].Enabled {
		t.Fatal(byName["commands"])
	}
	if err := s.setHostPluginOn("clock", false); err != nil {
		t.Fatal(err)
	}
	if err := s.setHostPluginOn("commands", false); err != nil {
		t.Fatal(err)
	}
	if s.setHostPluginOn("missing", false) == nil || s.setHostPluginOn("../clock", false) == nil {
		t.Fatal("turned off a plugin that is not there")
	}
	saved, _ := os.ReadFile(filepath.Join(s.profile, "workbench.json"))
	if !strings.Contains(string(saved), `"host_plugins_off"`) || s.preferences.HostPluginsOff != "clock,commands" {
		t.Fatalf("saved %s, off %v", saved, s.preferences.HostPluginsOff)
	}
	for _, plugin := range s.hostToolsView().Plugins {
		if (plugin.Name == "clock" || plugin.Name == "commands") && plugin.Enabled {
			t.Fatalf("%s still shown as on", plugin.Name)
		}
	}
	if err := s.setHostPluginOn("clock", true); !errors.Is(err, hostbridge.ErrHostPluginDisabled) || s.preferences.HostPluginsOff != "clock,commands" {
		t.Fatalf("off %v: %v", s.preferences.HostPluginsOff, err)
	}
	if view.Catalog == nil || len(view.Catalog) != 0 {
		t.Fatalf("catalog %+v", view.Catalog)
	}
	if err := s.removeHostPlugin("clock"); err != nil {
		t.Fatal(err)
	}
	if aside, _ := filepath.Glob(filepath.Join(s.profile, "plugins-removed", "clock-*", hostbridge.ManifestFile)); len(aside) != 1 {
		t.Fatalf("removed plugin was not kept: %v", aside)
	}
	if s.removeHostPlugin("../x") == nil || s.removeHostPlugin("clock") == nil {
		t.Fatal("removed something that is not an installed plugin")
	}
	if len(byName["commands"].Prompts) != 1 || byName["commands"].Prompts[0].Name != "commands" {
		t.Fatalf("commands prompts %+v", byName["commands"].Prompts)
	}
}

func TestOfflineMarketListsNothingAndRefusesRemoteIcons(t *testing.T) {
	s := &Server{profile: t.TempDir()}
	for _, path := range []string{"/api/host-tools/market", "/api/host-tools/market?refresh=1"} {
		rec := httptest.NewRecorder()
		s.getHostMarket(rec, httptest.NewRequest("GET", path, nil))
		var result struct {
			Disabled bool
			Entries  []json.RawMessage
		}
		if json.Unmarshal(rec.Body.Bytes(), &result) != nil || !result.Disabled || len(result.Entries) != 0 {
			t.Fatal(rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	s.hostPluginIcon(rec, httptest.NewRequest("GET", "/api/host-tools/icon?market=1&name=use-cage", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatal(rec.Code)
	}
}

func TestMissingProgramMessageAndProjectPlaceholderHelpers(t *testing.T) {
	for program, want := range map[string]string{
		"uv":      "https://docs.astral.sh/uv/",
		"uvx":     "https://docs.astral.sh/uv/",
		"npx":     "https://nodejs.org/",
		"node":    "https://nodejs.org/",
		"python3": "https://www.python.org/",
		"custom":  "custom",
	} {
		msg := missingProgramMessage(program)
		if !strings.Contains(msg, want) {
			t.Errorf("missingProgramMessage(%q) = %q, want %q", program, msg, want)
		}
	}

	s := &Server{
		profile:       t.TempDir(),
		preferences:   Preferences{HostTools: true, Workspace: "/p/main"},
		projectShares: map[string]*projectShare{"/p/main": {}, "/p/other": {}},
		hostTools: &hostTools{
			serving:         true,
			pluginProblems:  map[string]string{"blender": missingProgramMessage("uv")},
			missingPrograms: map[string]string{"blender": "uv"},
		},
	}
	if got := s.hostActiveProjectDir(); got != "/p/main" {
		t.Fatalf("hostActiveProjectDir = %q, want /p/main", got)
	}
	if got := s.guestActiveProjectDir(); got == "" {
		t.Fatal("guestActiveProjectDir returned empty")
	}
	// The current workspace is not shared: no other shared folder stands in.
	s.preferences.Workspace = "/env/default"
	if got := s.hostActiveProjectDir(); got != "" {
		t.Fatalf("hostActiveProjectDir for an unshared workspace = %q, want empty", got)
	}
	if got := s.guestActiveProjectDir(); got != "" {
		t.Fatalf("guestActiveProjectDir for an unshared workspace = %q, want empty", got)
	}
	s.preferences.Workspace = "/p/main"
	s.clientWorkspace = "/mnt/client/demo"
	if host, guest := s.hostActiveProjectDir(), s.guestActiveProjectDir(); host != "" || guest != "/mnt/client/demo" {
		t.Fatalf("client workspace: host %q guest %q", host, guest)
	}
	s.clientWorkspace = ""
	blenderDir := filepath.Join(s.hostPluginDir(), "blender")
	if err := os.MkdirAll(blenderDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blenderDir, hostbridge.ManifestFile), []byte(
		`{"name":"blender","version":"0.1.0","description":"Blender","permissions":["files"],"kind":"guest","engines":{"cage":">=0.1.0"},"contributes":{"mcpServers":[{"id":"main","command":["uv","run","--with","blender-mcp==1.3.1","python","server.py","--root","${PROJECT_DIR}"]}]}}`,
	), 0o644); err != nil {
		t.Fatal(err)
	}
	view := s.hostToolsView()
	found := false
	for _, p := range view.Plugins {
		if p.Name == "blender" {
			found = true
			if p.MissingProgram != "uv" || !strings.Contains(p.Problem, "https://docs.astral.sh/uv/") {
				t.Fatalf("blender plugin view: %+v", p)
			}
		}
	}
	if !found {
		t.Fatal("blender not found in hostToolsView")
	}
}
