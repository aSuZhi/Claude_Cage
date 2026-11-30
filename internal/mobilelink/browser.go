package mobilelink

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type Browser struct {
	origin *url.URL
	cookie string
	root   *os.Root
	api    http.Handler
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

type OperationClient interface {
	Do(context.Context, string, string, []byte) (*Reply, error)
}

// NewBrowser serves the private native WebView. The entry URL contains no credentials.
func NewBrowser(origin, directory string, client OperationClient) (browser *Browser, launchURL string, err error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || !isLoopbackHost(u.Hostname()) || !explicitPort(u) || u.User != nil ||
		u.Path != "" || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || client == nil {
		return nil, "", errors.New("local UI requires a loopback origin and a connected peer")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, "", errors.New("cannot open local mobile build directory")
	}
	if info, err := root.Stat("mobile.html"); err != nil || !info.Mode().IsRegular() {
		root.Close()
		return nil, "", errors.New("build directory must contain mobile.html")
	}
	b := &Browser{origin: u, root: root, api: operations(client.Do), cookie: randomToken()}
	return b, origin + "/", nil
}

func (b *Browser) NativeSession() string { return b.cookie }

func (b *Browser) Close() error { return b.root.Close() }

func (b *Browser) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'")
	if r.Host != b.origin.Host || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != b.origin.String()) ||
		(r.Method != http.MethodGet && r.Header.Get("Origin") != b.origin.String()) || r.URL.RawPath != "" {
		http.Error(w, "origin refused", http.StatusForbidden)
		return
	}
	// Only the in-process mobile shell receives this credential, never HTTP.
	if r.URL.Path == "/link-session" || strings.HasPrefix(r.URL.Path, "/link-bootstrap") {
		http.Error(w, "请通过 Cage 原生应用打开", http.StatusForbidden)
		return
	}
	name := "cage_mobile_link_" + b.origin.Port()
	cookie, err := r.Cookie(name)
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(b.cookie)) != 1 {
		http.Error(w, "open the private local launch file", http.StatusUnauthorized)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		b.api.ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	file := strings.TrimPrefix(r.URL.Path, "/")
	if file == "" {
		file = "mobile.html"
	}
	if (file != "mobile.html" && !strings.HasPrefix(file, "assets/")) || !fs.ValidPath(file) || strings.Contains(file, "\\") {
		http.NotFound(w, r)
		return
	}
	f, err := b.root.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}
