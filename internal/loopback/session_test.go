package loopback

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestExactOriginEvenOnAnotherLocalPort(t *testing.T) {
	var foreign, public, dns atomic.Int32
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { foreign.Add(1) }))
	defer second.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/move" {
			http.Redirect(w, r, second.URL, 302)
			return
		}
		if r.Header.Get("Cookie") != "fixture=owned" {
			t.Error("missing private cookie")
		}
	}))
	defer first.Close()
	client, err := Client(first.URL, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	u, _ := url.Parse(first.URL)
	v, _ := url.Parse(second.URL)
	client.Jar.SetCookies(u, []*http.Cookie{{Name: "fixture", Value: "owned", Path: "/"}})
	client.Jar.SetCookies(v, []*http.Cookie{{Name: "other", Value: "foreign", Path: "/"}})
	if len(client.Jar.Cookies(v)) != 0 || len(client.Jar.Cookies(u)) != 1 {
		t.Fatal("jar accepted foreign-port cookies")
	}
	for _, dest := range []string{first.URL, first.URL + "/move", second.URL, "http://offline-test.invalid:32109/"} {
		ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{DNSStart: func(httptrace.DNSStartInfo) { dns.Add(1) }, ConnectStart: func(_, address string) {
			host, _, _ := net.SplitHostPort(address)
			if !net.ParseIP(host).IsLoopback() {
				public.Add(1)
			}
		}})
		req, _ := http.NewRequestWithContext(ctx, "GET", dest, nil)
		resp, err := client.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		if (err == nil) != (dest == first.URL) {
			t.Fatal("incorrect routing for fixture URL")
		}
	}
	if foreign.Load() != 0 || public.Load() != 0 || dns.Load() != 0 {
		t.Fatal("unexpected network activity")
	}
	for _, bad := range []string{"https://localhost:1234", "http://localhost:1234/", "http://localhost.invalid:32109", "http://u@localhost:1234", strings.Replace(first.URL, "127.0.0.1", "127.0.0.2", 1)} {
		if ValidOrigin(bad) {
			t.Fatal("invalid controller origin accepted")
		}
	}
}
