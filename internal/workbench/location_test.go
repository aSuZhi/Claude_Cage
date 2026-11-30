package workbench

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/exitpolicy"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
)

const approvedLocationJSON = `{"ip":"8.8.8.8","country":"US","timezone":"America/Los_Angeles"}`

func locationResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestApprovedLocationUsesOnlyMeasuredIP(t *testing.T) {
	for _, body := range []string{approvedLocationJSON, "private-secret", strings.ReplaceAll(approvedLocationJSON, "8.8.8.8", "9.9.9.9"), strings.ReplaceAll(approvedLocationJSON, "America/Los_Angeles", "Local")} {
		calls := 0
		client := &http.Client{Transport: browserTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.String() != "https://ipinfo.io/8.8.8.8/json" || r.Method != "GET" || len(r.Header) != 0 {
				t.Fatal(r.URL)
			}
			return locationResponse(200, body), nil
		})}
		loc, err := lookupLocation(t.Context(), client, net.ParseIP("8.8.8.8"), exitpolicy.LookupOptions{IPInfoFallback: true})
		if calls != 1 || (err == nil) != (body == approvedLocationJSON) {
			t.Fatal(calls, loc, err)
		}
		if err != nil && strings.Contains(err.Error(), "private-secret") {
			t.Fatal("provider data in error")
		}
		if err == nil && (loc.CountryCode != "US" || loc.SuggestedLocale != "en_US.UTF-8" || loc.Region != "" || loc.City != "") {
			t.Fatal(loc)
		}
	}
}

func TestLocationCancellationStopsFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	client := &http.Client{Transport: browserTransport(func(*http.Request) (*http.Response, error) {
		calls++
		cancel()
		return nil, context.Canceled
	})}
	_, err := lookupLocation(ctx, client, net.ParseIP("8.8.8.8"), exitpolicy.LookupOptions{IPInfoFallback: true})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal("canceled lookup continued to fallback", calls, err)
	}
}

func TestLocationProvidersLiveIntegration(t *testing.T) {
	path := os.Getenv("CAGE_TEST_CONFIG")
	if path == "" {
		t.Skip("explicit proxy profile required")
	}
	cfg, err := cage.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if core := os.Getenv("CAGE_TEST_CORE"); core != "" {
		cfg = isolatedLocationProxy(t, path, core, cfg)
	}
	egress, err := cage.NewEgress(cfg)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{Proxy: nil, DialContext: egress.DialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}
	t.Run("measured exit", func(t *testing.T) {
		loc, err := probeLocation(context.Background(), cfg, exitpolicy.LookupOptions{IPInfoFallback: true})
		if err != nil || loc.IP == "" || loc.Timezone == "" {
			t.Fatal("measured-exit location lookup failed", err)
		}
	})
	for _, policy := range []cage.ExitPolicy{
		{Mode: "static", Scope: "country"},
		{Mode: "dynamic", Scope: "any"},
	} {
		t.Run("manual settings "+policy.Mode, func(t *testing.T) {
			manual := cfg
			manual.ExitPolicy = policy
			manual.Timezone, manual.Locale, manual.BrowserLanguage = "Asia/Shanghai", "zh_CN.UTF-8", "zh-CN"
			loc, err := probeEnvironmentLocation(context.Background(), manual, Preferences{LocationIPInfoFallback: true})
			if err != nil || loc.IP == "" || loc.Timezone == "" || loc.CountryCode == "" {
				t.Fatal("manual settings skipped mandatory country evidence", err)
			}
			if manual.Timezone != "Asia/Shanghai" || manual.Locale != "zh_CN.UTF-8" || manual.BrowserLanguage != "zh-CN" {
				t.Fatal("manual settings changed during probe")
			}
		})
	}
	t.Run("manual settings retain country verification", func(t *testing.T) {
		restricted := cfg
		restricted.ExitPolicy = cage.ExitPolicy{Mode: "dynamic", Scope: "country", CountryCode: "US"}
		loc, err := probeEnvironmentLocation(context.Background(), restricted, Preferences{LocationIPInfoFallback: true})
		if err != nil || loc.CountryCode == "" || loc.Timezone == "" {
			t.Fatal("manual settings skipped required country lookup", err)
		}
	})
	t.Run("manual settings persist through validated save", func(t *testing.T) {
		s := testServer(t)
		store, err := managedproxy.Load(filepath.Dir(path))
		if err != nil {
			t.Fatal("cannot load test source")
		}
		endpoint, _ := url.Parse(cfg.ProxyURL)
		store.Port, _ = strconv.Atoi(endpoint.Port())
		store.Auth, _ = endpoint.User.Password()
		if err := store.Save(s.profile); err != nil {
			t.Fatal("cannot save isolated proxy source")
		}
		before := cfg
		before.ExitPolicy = cage.ExitPolicy{Mode: "dynamic", Scope: "any"}
		if err := writePrivate(s.configPath, before); err != nil {
			t.Fatal(err)
		}
		if err := before.RequireManagedProxy(s.profile); err != nil {
			t.Fatal("test proxy source is not applied")
		}
		after := before
		after.Timezone, after.Locale, after.BrowserLanguage = "Asia/Tokyo", "ja_JP.UTF-8", "ja-JP"
		preferences := Preferences{Keyboard: "mac", LocationIPInfoFallback: true}
		if err := s.apply(savedProfile{Config: after, Preferences: preferences}, true); err != nil {
			t.Fatal("validated manual settings save failed", err)
		}
		saved, err := cage.Load(s.configPath)
		if err != nil || saved.Timezone != after.Timezone || saved.Locale != after.Locale || saved.BrowserLanguage != after.BrowserLanguage || saved.ExitPolicy != before.ExitPolicy {
			t.Fatal("manual settings were not persisted or exit rule changed")
		}
		if s.preferences.AutoTimezone || s.preferences.AutoLanguage {
			t.Fatal("manual mode was not applied")
		}
	})
	_, err = lookupLocation(t.Context(), client, net.ParseIP("8.8.8.8"), exitpolicy.LookupOptions{IPInfoFallback: true})
	if err != nil {
		t.Fatal(err)
	}
}

// Run the generated config with a fresh port, credentials and directory. The
// daily core and its node selection are never stopped or reconfigured.
func isolatedLocationProxy(t *testing.T, configPath, core string, cfg cage.Config) cage.Config {
	t.Helper()
	store, err := managedproxy.Load(filepath.Dir(configPath))
	if err != nil {
		t.Fatal("cannot load test proxy source")
	}
	if node, ok := store.Find(store.Selected); ok {
		server, _ := node.Config["server"].(string)
		t.Logf("Selected test node requires domain bootstrap: %t", net.ParseIP(server) == nil)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	store.Port = listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	store.Auth = managedproxy.Token()
	profile := t.TempDir()
	wire, err := store.Runtime(profile)
	if err != nil {
		t.Fatal("cannot generate isolated core config", err)
	}
	name, err := managedproxy.PhysicalInterface(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	wire, err = managedproxy.BindInterface(wire, name)
	if err != nil {
		t.Fatal(err)
	}
	socketDir := filepath.Dir(managedproxy.Socket(profile))
	if err := os.MkdirAll(socketDir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(socketDir) })
	file := filepath.Join(managedproxy.Dir(profile), "config.yaml")
	if err := managedproxy.Write(file, wire); err != nil {
		t.Fatal(err)
	}
	log, err := os.OpenFile(filepath.Join(profile, "core.log"), os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	validate := exec.Command(core, "-t", "-d", managedproxy.Dir(profile), "-f", file)
	validate.Stdout, validate.Stderr = log, log
	if err := validate.Run(); err != nil {
		t.Fatal("bundled core rejected generated config")
	}
	cmd := exec.Command(core, "-d", managedproxy.Dir(profile), "-f", file)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal("cannot start isolated core")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if managedproxy.Running(ctx, profile, store) {
			cfg.ProxyURL = store.Endpoint()
			return cfg
		}
		select {
		case <-ctx.Done():
			t.Fatal("isolated proxy did not become ready")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func TestLocationIPInfoFallbackFollowsPreference(t *testing.T) {
	for _, tc := range []struct {
		name  string
		prefs Preferences
		want  []string
	}{
		{"default off", Preferences{}, nil},
		{"opted in", Preferences{LocationIPInfoFallback: true}, []string{"ipinfo.io:443"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			targets := make(chan string, 8)
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				targets <- r.Host
				w.WriteHeader(http.StatusBadGateway)
			}))
			defer proxy.Close()
			cfg := cage.DefaultConfig()
			cfg.ProxyURL = proxy.URL
			if _, err := probeLocationForIP(context.Background(), cfg, "8.8.8.8", tc.prefs.locationOptions()); err == nil {
				t.Fatal("rejected proxy requests produced a location")
			}
			close(targets)
			var got []string
			for target := range targets {
				got = append(got, target)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("location targets = %v, want %v", got, tc.want)
			}
		})
	}
}
