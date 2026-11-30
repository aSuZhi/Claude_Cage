package workbench

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type settingsBodyReader struct {
	*io.PipeReader
	reading chan struct{}
}

func TestSettingsBodyDeadlineOnHTTPConnection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readSettingsRequest(w, r, 100*time.Millisecond)
	}))
	defer server.Close()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, err = io.WriteString(conn, "POST /api/settings HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: 128\r\nConnection: close\r\n\r\n{")
	if err != nil {
		t.Fatal(err)
	}
	response, err := io.ReadAll(conn)
	if err != nil || !strings.HasPrefix(string(response), "HTTP/1.1 408 ") {
		t.Fatalf("stalled HTTP request did not receive a timeout: %q %v", response, err)
	}
}

func (r *settingsBodyReader) Read(p []byte) (int, error) {
	select {
	case <-r.reading:
	default:
		close(r.reading)
	}
	return r.PipeReader.Read(p)
}

func TestSlowSettingsBodyLeavesOperationLockFree(t *testing.T) {
	s := testServer(t)
	input, sender := io.Pipe()
	defer sender.Close()
	body := &settingsBodyReader{input, make(chan struct{})}
	req := httptest.NewRequest(http.MethodPost, s.origin+"/api/settings", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); s.saveSettings(w, req) }()
	select {
	case <-body.reading:
	case <-time.After(time.Second):
		t.Fatal("settings handler never started reading")
	}
	if !s.op.TryLock() {
		t.Fatal("stalled HTTP body holds the operation lock")
	}
	s.mu.Lock()
	s.preferences.HostTools = true
	s.preferences.LocationIPInfoFallback = true
	s.mu.Unlock()
	s.op.Unlock()
	_, err := io.WriteString(sender, `{"clock_12_hour":true}`)
	sender.Close()
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	if job := awaitJobIdle(t, &s.jobs); job.Error != "" {
		t.Fatal(job.Error)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.preferences.HostTools || !s.preferences.LocationIPInfoFallback || !s.preferences.Clock12Hour {
		t.Fatal("save lost a newer omitted setting or the submitted value")
	}
}

func TestSettingsReadTimeoutAndSizeLimit(t *testing.T) {
	input, sender := io.Pipe()
	defer sender.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/settings", input)
	req.Header.Set("Content-Type", "application/json")
	started := time.Now()
	if _, ok := readSettingsRequest(httptest.NewRecorder(), req, 25*time.Millisecond); ok || time.Since(started) > time.Second {
		t.Fatal("stalled body did not expire")
	}
	for _, body := range []string{strings.Repeat(" ", settingsBodyLimit) + "{}", `{"clock_12_hour":"wrong"}`, "{}{}", "null"} {
		req := httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if _, ok := readSettingsRequest(httptest.NewRecorder(), req, time.Second); ok {
			t.Fatal("invalid or oversized body accepted")
		}
	}
}
