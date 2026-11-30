package exitpolicy

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

type locationTransport func(*http.Request) (*http.Response, error)

func (f locationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const validLocationJSON = `{"ip":"8.8.8.8","country":"US","country_name":"United States","country_code":"US","timezone":"America/Los_Angeles"}`

func TestSingleApprovedLocationTransport(t *testing.T) {
	for _, tc := range []struct {
		name, ip      string
		approved      bool
		status, calls int
		body          string
		ok            bool
	}{
		{"default", "8.8.8.8", false, 200, 0, validLocationJSON, false},
		{"local mainland match", "114.114.114.114", true, 200, 0, validLocationJSON, false},
		{"private", "127.0.0.1", true, 200, 0, validLocationJSON, false},
		{"country evidence", "8.8.8.8", true, 200, 1, validLocationJSON, true},
		{"wrong IP", "9.9.9.9", true, 200, 1, validLocationJSON, false},
		{"failure", "8.8.8.8", true, 503, 1, "", false},
		{"redirect", "8.8.8.8", true, 302, 1, "", false},
		{"bogon", "8.8.8.8", true, 200, 1, `{"bogon":true}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: locationTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.String() != "https://ipinfo.io/"+tc.ip+"/json" || len(r.Header) != 0 {
					t.Fatal(r.URL, r.Header)
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://elsewhere.invalid/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			loc, err := LookupWithOptions(t.Context(), client, net.ParseIP(tc.ip), LookupOptions{IPInfoFallback: tc.approved})
			if calls != tc.calls || (err == nil) != tc.ok {
				t.Fatal(calls, loc, err)
			}
			if tc.ok && (loc.IP != tc.ip || loc.CountryCode != "US" || loc.Region != "" || loc.City != "") {
				t.Fatal(loc)
			}
		})
	}
}
func TestLocationIPInfoFallbackCannotBindOrFailRegion(t *testing.T) {
	loc := Location{IP: "8.8.8.8", CountryCode: "US"}
	for _, scope := range []string{"region", "city"} {
		unbound := Policy{Mode: "dynamic", Scope: scope}
		bound := unbound.BindMissing(loc)
		if bound.Region != "" || bound.City != "" {
			t.Fatalf("%s: country-only location bound finer fields: %+v", scope, bound)
		}
		configured := Policy{Mode: "dynamic", Scope: scope, CountryCode: "US", Region: "California", City: "Mountain View"}
		if state, _ := configured.Evaluate(loc.IP, &loc); state == Failed {
			t.Fatalf("%s: country-only location must not be judged a violation", scope)
		}
	}
	if state, _ := (Policy{Mode: "dynamic", Scope: "country", CountryCode: "US"}).Evaluate(loc.IP, &loc); state != Passed {
		t.Fatal("country-level rule must pass with the fallback result")
	}
}

func TestLocationDistinguishesTLSHandshakeEOF(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				// Read the client's ClientHello before closing so the peer
				// observes a clean FIN (io.EOF) instead of a TCP RST race.
				buf := make([]byte, 4096)
				_, _ = conn.Read(buf)
			}(c)
		}
	}()
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, ln.Addr().String())
		},
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	_, err = LookupWithOptions(context.Background(), &http.Client{Transport: transport, Timeout: 2 * time.Second}, net.ParseIP("8.8.8.8"), LookupOptions{IPInfoFallback: true})
	if err == nil || !strings.Contains(err.Error(), "TLS 握手失败（EOF）") {
		t.Fatalf("expected TLS handshake EOF classification, got %v", err)
	}
}
