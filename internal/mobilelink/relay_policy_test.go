package mobilelink

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/remotelink"
	"github.com/Lee-xeo/Claude-Cage/internal/testrelay"
)

func TestFixtureRootDoesNotAuthorizeOtherRelayCertificates(t *testing.T) {
	trusted := testrelay.New(t, http.NotFoundHandler())
	defer trusted.Close()
	id, err := remotelink.NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	untrusted := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("relay received a request before certificate verification")
	}))
	untrusted.TLS = &tls.Config{Certificates: []tls.Certificate{id.Certificate}}
	untrusted.StartTLS()
	defer untrusted.Close()
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	_, httpsErr := CreateRoom(t.Context(), untrusted.URL, token)
	ws, wssErr := join(t.Context(), untrusted.URL, token, "client", token)
	if ws != nil {
		ws.Close()
	}
	for _, err := range []error{httpsErr, wssErr} {
		if err == nil || err.Error() != "relay HTTPS certificate verification failed" || Retryable(err) {
			t.Fatalf("untrusted relay did not fail closed: %v", err)
		}
	}
}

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
