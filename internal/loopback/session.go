// Package loopback binds private HTTP credentials to an exact controller origin.
package loopback

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"time"
)

const ProofHeader = "X-Cage-Session-Proof"
const AudienceHeader = "X-Cage-Session-Audience"
const Controller = "controller"
const Native = "native-view"
const Remote = "private-link"

func Proof(secret, audience, ticket string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("cage/private-session/v1\x00" + audience + "\x00" + ticket))
	return hex.EncodeToString(mac.Sum(nil))
}
func ValidOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.Host == "" || raw != "http://"+u.Host {
		return false
	}
	host := u.Hostname()
	port, err := strconv.Atoi(u.Port())
	return (host == "localhost" || host == "127.0.0.1" || host == "::1") && err == nil && port > 0 && port <= 65535 && u.Host == net.JoinHostPort(host, strconv.Itoa(port))
}

type originJar struct {
	origin string
	jar    http.CookieJar
}

func (j originJar) accepts(u *url.URL) bool {
	return u != nil && u.User == nil && u.Scheme+"://"+u.Host == j.origin
}
func (j originJar) Cookies(u *url.URL) []*http.Cookie {
	if !j.accepts(u) {
		return nil
	}
	return j.jar.Cookies(u)
}
func (j originJar) SetCookies(u *url.URL, c []*http.Cookie) {
	if j.accepts(u) {
		j.jar.SetCookies(u, c)
	}
}
func NewJar(origin string) http.CookieJar {
	if !ValidOrigin(origin) {
		origin = ""
	}
	jar, _ := cookiejar.New(nil)
	return originJar{origin, jar}
}

type transport struct {
	origin string
	base   *http.Transport
}

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.User != nil || r.URL.Scheme+"://"+r.URL.Host != t.origin || (r.Host != "" && r.Host != r.URL.Host) {
		return nil, errors.New("controller origin refused")
	}
	return t.base.RoundTrip(r)
}
func (t transport) CloseIdleConnections() { t.base.CloseIdleConnections() }
func Client(origin string, timeout time.Duration) (*http.Client, error) {
	if !ValidOrigin(origin) {
		return nil, errors.New("invalid loopback origin")
	}
	base := &http.Transport{Proxy: nil, DialContext: Dial(origin)}
	return &http.Client{Jar: NewJar(origin), Transport: transport{origin, base}, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("controller redirect refused") }}, nil
}

// Dial is shared by HTTP and WebSocket controllers. localhost never needs a DNS lookup.
func Dial(origin string) func(context.Context, string, string) (net.Conn, error) {
	u, _ := url.Parse(origin)
	valid := ValidOrigin(origin)
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if !valid || network != "tcp" || address != u.Host {
			return nil, errors.New("controller dial refused")
		}
		host := u.Hostname()
		if host == "localhost" {
			host = "127.0.0.1"
		}
		d := net.Dialer{Timeout: 5 * time.Second}
		return d.DialContext(ctx, network, net.JoinHostPort(host, u.Port()))
	}
}
