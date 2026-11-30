package mobilelink

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"testing"
)

func TestRelayRequiresExplicitHTTPSAndProxy(t *testing.T) {
	for _, origin := range []string{"", "http://127.0.0.1:8123", "http://relay.invalid", "https://user@relay.invalid", "https://relay.invalid/", "https://relay.invalid#"} {
		if _, err := relayOrigin(origin); err == nil {
			t.Fatalf("accepted %q", origin)
		}
	}
	if _, err := relayOrigin("https://relay.invalid:443"); err != nil {
		t.Fatal(err)
	}
	requests := 0
	direct := requireRelayProxy(func(r *http.Request) (*url.URL, error) {
		requests++
		if r.URL.Scheme != "https" {
			t.Fatal(r.URL.Scheme)
		}
		return nil, nil
	})
	for _, scheme := range []string{"https", "wss"} {
		r := &http.Request{URL: &url.URL{Scheme: scheme, Host: "relay.invalid"}}
		if _, err := direct(r); !errors.Is(err, errRelayProxyRequired) {
			t.Fatal("DIRECT accepted", scheme)
		}
		r.URL.Host = "127.0.0.1"
		if p, err := direct(r); err != nil || p != nil {
			t.Fatal(p, err)
		}
	}
	if requests != 2 {
		t.Fatal(requests)
	}
}

func TestRelayProxyForHTTPAndWebSocketUsesSameApprovedProxy(t *testing.T) {
	approved, _ := url.Parse("http://127.0.0.1:19000")
	for _, scheme := range []string{"https", "wss"} {
		req := &http.Request{URL: &url.URL{Scheme: scheme, Host: "selfhosted.invalid", Path: "/test"}}
		selected, err := requireRelayProxy(func(r *http.Request) (*url.URL, error) {
			if r.URL.Scheme != "https" || r.URL.Host != "selfhosted.invalid" {
				t.Fatal(r.URL)
			}
			return approved, nil
		})(req)
		if err != nil || selected != approved || req.URL.Scheme != scheme {
			t.Fatal(selected, err, req.URL)
		}
	}
}

func TestDirectRelayRefusalPrecedesDial(t *testing.T) {
	dials := 0
	transport := &http.Transport{
		Proxy: requireRelayProxy(func(*http.Request) (*url.URL, error) { return nil, nil }),
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			dials++
			return nil, errors.New("unexpected dial")
		},
	}
	defer transport.CloseIdleConnections()
	req, _ := http.NewRequest(http.MethodPost, "https://selfhosted.invalid/v1/rooms", nil)
	_, err := transport.RoundTrip(req)
	if !errors.Is(err, errRelayProxyRequired) || dials != 0 {
		t.Fatalf("direct dialing was attempted: %d %v", dials, err)
	}
}
