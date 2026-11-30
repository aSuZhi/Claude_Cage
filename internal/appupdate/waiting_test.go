package appupdate

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestDisabledUpdaterMakesNoRequests(t *testing.T) {
	var requests atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer proxy.Close()
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")
	path := t.TempDir() + "/config.json"
	for _, op := range []string{"check", "download"} {
		var output bytes.Buffer
		code := Run(path, []string{op}, &output)
		var state State
		if json.Unmarshal(output.Bytes(), &state) != nil || state.Phase != "disabled" || (code == 0) != (op == "check") {
			t.Fatal(code, output.String())
		}
	}
	if state, err := Check(t.Context(), path); err != nil || state.Phase != "disabled" {
		t.Fatal(state, err)
	}
	about := CheckAbout(t.Context(), path)
	if about.Source.Status != "disabled" || about.Release.Status != "disabled" || requests.Load() != 0 {
		t.Fatal(about, requests.Load())
	}
}
