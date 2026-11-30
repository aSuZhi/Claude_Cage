package mobilelink

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type privateViewFixture struct{}

func (privateViewFixture) Do(context.Context, string, string, []byte) (*Reply, error) {
	panic("unexpected operation")
}
func TestMobileOnlyNativeViewGetsSession(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mobile.html"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:14321"
	view, entry, err := NewBrowser(origin, dir, privateViewFixture{})
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	u, _ := url.Parse(entry)
	if u.Fragment != "" || u.RawQuery != "" || u.Path != "/" {
		t.Fatal("launch URL is not clean")
	}
	for _, target := range []string{"/link-session", "/link-bootstrap"} {
		req := httptest.NewRequest("POST", origin+target, strings.NewReader(`{"token":"`+view.NativeSession()+`"}`))
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		view.ServeHTTP(rec, req)
		if rec.Code != 403 || len(rec.Result().Cookies()) != 0 {
			t.Fatal("HTTP bootstrap exposed credentials")
		}
	}
	req := httptest.NewRequest("GET", entry, nil)
	rec := httptest.NewRecorder()
	view.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatal("external view opened")
	}
	req.AddCookie(&http.Cookie{Name: "cage_mobile_link_" + u.Port(), Value: view.NativeSession()})
	rec = httptest.NewRecorder()
	view.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != "fixture" || len(rec.Result().Cookies()) != 0 {
		t.Fatal("native session unavailable")
	}
}
