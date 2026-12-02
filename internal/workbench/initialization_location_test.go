package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
)

func TestInitializationLocationConsentAfterFailedStart(t *testing.T) {
	s := testServer(t)
	s.exe = filepath.Join(s.profile, "must-not-start-cage.exe")
	s.preferences = Preferences{
		Keyboard: "native", AutoTimezone: true, AutoLanguage: true,
		Clock12Hour: true, ClaudePermissionMode: "plan", HostTools: true,
		HostPluginsOff: "use-cage", DebianMirror: "nju",
	}
	if err := writePrivate(filepath.Join(s.profile, "initialization.json"), initializationRecord{Version: 1, Started: true}); err != nil {
		t.Fatal(err)
	}
	s.setJobForTest(Job{ID: "failed-install", Kind: "start", Initiator: jobInitiatorSetup,
		Error: "缺少获准的出口定位服务，无法确认出口国家或地区，外网保持关闭"})
	originalConfig, err := loadConfig(s.configPath)
	if err != nil {
		t.Fatal(err)
	}

	// Saving the permission must not itself probe an exit, start a temporary
	// proxy, or boot a guest. Installation retries perform those operations.
	var probeCalls, preflightCalls atomic.Int32
	savedProbe, savedPreflight := probeEnvironmentLocation, startPreflightProxy
	probeEnvironmentLocation = func(context.Context, cage.Config, Preferences) (Location, error) {
		probeCalls.Add(1)
		return Location{}, errors.New("consent save unexpectedly queried the exit")
	}
	startPreflightProxy = func(context.Context, string, managedproxy.Store) (*managedproxy.PreflightProxy, error) {
		preflightCalls.Add(1)
		return nil, errors.New("consent save unexpectedly started a proxy")
	}
	t.Cleanup(func() { probeEnvironmentLocation, startPreflightProxy = savedProbe, savedPreflight })
	t.Cleanup(s.jobs.close)

	server := httptest.NewServer(s.handler())
	t.Cleanup(server.Close)
	s.origin = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	client := server.Client()
	requestJSON := func(t *testing.T, method, path, body, initiator string, native bool) (int, []byte) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, s.origin+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", s.origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(jobInitiatorHeader, initiator)
		r.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.session})
		if native {
			r.AddCookie(&http.Cookie{Name: s.cookieName() + "-desktop", Value: nativeSettingsProof(s.token, s.origin, "desktop")})
		}
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, raw
	}
	readSettings := func(t *testing.T) Settings {
		t.Helper()
		code, raw := requestJSON(t, http.MethodGet, "/api/settings", "", jobInitiatorSetup, true)
		var settings Settings
		if code != http.StatusOK || json.Unmarshal(raw, &settings) != nil {
			t.Fatalf("read settings: %d %s", code, raw)
		}
		return settings
	}
	assertUninitialized := func(t *testing.T) {
		t.Helper()
		code, raw := requestJSON(t, http.MethodGet, "/api/environment/initialization", "", jobInitiatorSetup, true)
		var state initializationView
		if code != http.StatusOK || json.Unmarshal(raw, &state) != nil || !state.Required || !state.Started || state.Prepared {
			t.Fatalf("consent save bypassed or changed initialization: %d %s", code, raw)
		}
	}
	assertUninitialized(t)
	baseline := readSettings(t)
	if baseline.LocationIPInfoFallback {
		t.Fatal("initialization implicitly granted country lookup")
	}

	for _, caller := range []struct {
		name, initiator string
		native          bool
	}{
		{"setup without native grant", jobInitiatorSetup, false},
		{"agent with native cookie", jobInitiatorAgent, true},
	} {
		t.Run(caller.name, func(t *testing.T) {
			code, raw := requestJSON(t, http.MethodPost, "/api/settings", `{"location_ipinfo_fallback":true}`, caller.initiator, caller.native)
			if code != http.StatusForbidden || readSettings(t).LocationIPInfoFallback || s.jobs.snapshot().ID != "failed-install" {
				t.Fatalf("untrusted country lookup consent was admitted: %d %s", code, raw)
			}
		})
	}

	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprintf("save_%t", enabled), func(t *testing.T) {
			if !enabled {
				// Revocation also discards a previously obtained country result.
				s.mu.Lock()
				s.location = &Location{IP: "8.8.8.8", CountryCode: "US"}
				s.locations = map[string]Location{"8.8.8.8": *s.location}
				s.mu.Unlock()
			}
			code, raw := requestJSON(t, http.MethodPost, "/api/settings", fmt.Sprintf(`{"location_ipinfo_fallback":%t}`, enabled), jobInitiatorSetup, true)
			var accepted Job
			if code != http.StatusOK || json.Unmarshal(raw, &accepted) != nil || accepted.ID == "" || accepted.Kind != "settings" || accepted.Initiator != jobInitiatorSetup {
				t.Fatalf("setup consent was not accepted as a settings job: %d %s", code, raw)
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				code, raw = requestJSON(t, http.MethodGet, "/api/status", "", jobInitiatorSetup, true)
				var state struct {
					Job         Job  `json:"job"`
					VMRunning   bool `json:"vm_running"`
					NetworkOpen bool `json:"network_open"`
				}
				if code != http.StatusOK || json.Unmarshal(raw, &state) != nil || state.Job.ID != accepted.ID || state.Job.Kind != "settings" || state.Job.Error != "" || state.Job.Canceled || state.VMRunning || state.NetworkOpen {
					t.Fatalf("setup settings job failed or started the guest/network: %d %s", code, raw)
				}
				if !state.Job.Running {
					if !state.Job.SettingsSaved {
						t.Fatal("settings job completed without confirming persistence")
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("setup consent settings job did not complete")
				}
				time.Sleep(10 * time.Millisecond)
			}
			want := baseline
			want.LocationIPInfoFallback = enabled
			if got := readSettings(t); !reflect.DeepEqual(got, want) {
				t.Fatalf("single-field consent save lost other settings: got %+v; want %+v", got, want)
			}
			persisted, err := os.ReadFile(filepath.Join(s.profile, "workbench.json"))
			var prefs Preferences
			if err != nil || json.Unmarshal(persisted, &prefs) != nil || prefs != want.Preferences {
				t.Fatal("saved consent or preserved preferences were not written to disk", err)
			}
			cfg, err := loadConfig(s.configPath)
			if err != nil || !reflect.DeepEqual(cfg, originalConfig) {
				t.Fatal("consent save changed the network configuration", err)
			}
			if !enabled && (s.location != nil || len(s.locations) != 0) {
				t.Fatal("withdrawn consent retained country lookup evidence")
			}
			assertUninitialized(t)
		})
	}
	if probeCalls.Load() != 0 || preflightCalls.Load() != 0 {
		t.Fatalf("consent save performed network probes: location=%d preflight=%d", probeCalls.Load(), preflightCalls.Load())
	}
	if _, err := os.Stat(s.instanceDir()); !os.IsNotExist(err) {
		t.Fatal("consent save created a VM instance directory", err)
	}
}
