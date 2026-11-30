package workbench

import (
	"context"
	"encoding/json"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/loopback"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPrivateControllerNativeAndExternalSessions(t *testing.T) {
	var otherHits, dns, publicDials atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits.Add(1)
		t.Error("cross-port destination contacted")
	}))
	defer other.Close()
	s := &Server{profile: t.TempDir(), desktopEntry: true, token: randomToken(), session: randomToken(), identity: ControllerIdentity{Protocol: controlProtocol, PID: os.Getpid()}}
	srv := httptest.NewUnstartedServer(nil)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	s.origin = "http://localhost:" + strconv.Itoa(port)
	s.configPath = filepath.Join(s.profile, "config.json")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/launch", s.launchTicket)
	mux.HandleFunc("POST /api/session", s.exchangeSession)
	mux.HandleFunc("GET /private", func(w http.ResponseWriter, r *http.Request) {
		c, e := r.Cookie(s.cookieName())
		if e != nil || c.Value != s.session {
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(200)
	})
	mux.HandleFunc("GET /redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, 302) })
	srv.Config.Handler = mux
	srv.Start()
	defer srv.Close()
	lock, err := openControllerLock(s.profile, os.O_CREATE|os.O_RDWR)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := lockControllerForStart(lock); err != nil {
		t.Fatal(err)
	}
	defer unlockController(lock)
	raw, _ := json.Marshal(controlFile{Port: port, Token: s.token, PID: os.Getpid(), Controller: s.identity})
	if err := host.ReplacePrivate(filepath.Join(s.profile, "control.json"), raw, nil); err != nil {
		t.Fatal(err)
	}
	controller, err := connectController(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	defer controller.close()
	ordinary, e := loopback.Client(s.origin, time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer ordinary.CloseIdleConnections()
	u, _ := url.Parse(controller.launch.URL)
	refuse := func(ticket, audience, proof string) {
		req, _ := http.NewRequest("POST", s.origin+"/api/session", strings.NewReader(`{"token":"`+ticket+`"}`))
		req.Header.Set("Origin", s.origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(loopback.AudienceHeader, audience)
		req.Header.Set(loopback.ProofHeader, proof)
		res, e := ordinary.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		res.Body.Close()
		if res.StatusCode != 401 || len(res.Header.Values("Set-Cookie")) != 0 {
			t.Fatal("unsigned browser exchange granted access")
		}
	}
	refuse(u.Fragment, "", "")
	refuse(u.Fragment, loopback.Native, loopback.Proof(s.token, loopback.Native, u.Fragment))
	if code, e := controller.exchange(t.Context(), u.Fragment, loopback.Controller); e != nil || code != 200 {
		t.Fatal("private controller exchange", code, e)
	}
	refuse(u.Fragment, loopback.Controller, loopback.Proof(s.token, loopback.Controller, u.Fragment))
	if code, e := controller.call("GET", "/private", nil, nil); e != nil || code != 200 {
		t.Fatal("private followup", code, e)
	}
	result, e := controller.nativeSession(DesktopResult{Status: "ready", Controller: s.identity})
	if e != nil || result.URL != s.origin+"/" || result.Session != s.session || result.DesktopProof != nativeSettingsProof(s.token, s.origin, "desktop") {
		t.Fatal("native launch", e)
	}
	remote := s.tickets.issueFor(ticketRemoteDesktop, loopback.Remote)
	refuse(remote, loopback.Controller, loopback.Proof(s.token, loopback.Controller, remote))
	if code, e := controller.exchange(t.Context(), remote, loopback.Remote); e != nil || code != 200 {
		t.Fatal("private remote exchange", code, e)
	}
	checkScope := func(scope ticketScope, audience, suffix string, count int) {
		ticket := s.tickets.issueFor(scope, audience)
		req, _ := http.NewRequest("POST", s.origin+"/api/session", strings.NewReader(`{"token":"`+ticket+`"}`))
		req.Header.Set("Origin", s.origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(loopback.AudienceHeader, audience)
		req.Header.Set(loopback.ProofHeader, loopback.Proof(s.token, audience, ticket))
		response, e := srv.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		response.Body.Close()
		cookies := response.Cookies()
		if len(cookies) != count {
			t.Fatal("wrong session scope", audience)
		}
		required := s.cookieName() + suffix
		found := false
		for _, c := range cookies {
			if !c.HttpOnly || c.Domain != "" || c.SameSite != http.SameSiteStrictMode || c.MaxAge != 0 {
				t.Fatal("cookie lifetime or attributes")
			}
			if c.Name == required {
				found = true
			}
		}
		if !found {
			t.Fatal("missing audience proof", audience)
		}
	}
	checkScope(ticketPlain, loopback.Controller, "", 1)
	checkScope(ticketTrustedView, loopback.Native, "-desktop", 2)
	checkScope(ticketRemoteDesktop, loopback.Remote, "-remote-desktop", 2)
	if len(ordinary.Jar.Cookies(u)) != 0 {
		t.Fatal("browser acquired cookie")
	}
	wrong, _ := url.Parse(strings.Replace(other.URL, "127.0.0.1", "localhost", 1))
	if len(controller.client.Jar.Cookies(wrong)) != 0 {
		t.Fatal("jar ignored origin port")
	}
	for _, dest := range []string{s.origin + "/redirect", wrong.String(), "http://external.invalid:40001/"} {
		ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{DNSStart: func(httptrace.DNSStartInfo) { dns.Add(1) }, ConnectStart: func(_, address string) {
			host, _, _ := net.SplitHostPort(address)
			if !net.ParseIP(host).IsLoopback() {
				publicDials.Add(1)
			}
		}})
		req, _ := http.NewRequestWithContext(ctx, "GET", dest, nil)
		if res, e := controller.client.Do(req); e == nil {
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			t.Fatal("unexpected request completion")
		}
	}
	if dns.Load() != 0 || otherHits.Load() != 0 || publicDials.Load() != 0 {
		t.Fatal("unexpected DNS or cross-origin connection")
	}
}

func TestNativeCSPRestrictsSubresourcesToSelectedPort(t *testing.T) {
	origin := "http://localhost:45001"
	policy := workbenchCSP(origin, "localhost:45001")
	for _, directive := range []string{"default-src 'none'", "connect-src 'self' ws://localhost:45001", "img-src 'self' data: blob:", "media-src 'self' blob:", "frame-src " + origin + hostViewPrefix, "form-action 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains("; "+policy+";", "; "+directive+";") {
			t.Fatal("unexpected content policy", directive)
		}
	}
	if strings.Contains(policy, "*") {
		t.Fatal("wildcard in native resource policy")
	}
}

func TestNativeOwnerRejectsUnrelatedParent(t *testing.T) {
	t.Setenv("CAGE_DESKTOP_OWNER_PID", strconv.Itoa(os.Getppid()))
	if _, err := nativeOwner(); err == nil {
		t.Fatal("non-desktop parent allowed to export session material")
	}
}

func TestPreviousProfileMigrationPreservesOtherFields(t *testing.T) {
	dir := t.TempDir()
	p, _ := managedproxy.Load(dir)
	p.Revision = "tls1-fixture"
	if err := p.Save(dir); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "previous-profile.json")
	raw, _ := json.Marshal(map[string]any{"config": map[string]any{"proxy_url": p.Endpoint(), "proxy_revision": p.Revision}, "preferences": map[string]any{"clock_12_hour": true}, "future": "retained"})
	if err := host.ReplacePrivate(file, raw, nil); err != nil {
		t.Fatal(err)
	}
	if err := migratePreviousProxy(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(b), p.Auth) || !strings.Contains(string(b), "retained") || !strings.Contains(string(b), "cage-managed://") {
		t.Fatal("invalid rollback migration", err)
	}
}
