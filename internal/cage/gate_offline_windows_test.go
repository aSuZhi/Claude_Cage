package cage

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestStoppedWindowsUnixGatesAreOffline(t *testing.T) {
	for _, op := range []*net.OpError{{Op: "dial", Err: syscall.Errno(10013)}, {Op: "read", Err: syscall.Errno(10061)}} {
		if offlineGateDial(op) {
			t.Fatalf("active or unauthorized error classified offline: %v", op)
		}
	}
	dir, err := os.MkdirTemp("", "gate61-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "gate.sock")
	client := GateClient{record: gateRecord{Socket: path, Token: strings.Repeat("1", 64), RunID: "fixture"}}
	offline := func(t *testing.T) {
		t.Helper()
		if _, err := client.Status(t.Context()); !errors.Is(err, ErrGateOffline) {
			t.Fatalf("stopped gate: %v", err)
		}
	}
	t.Run("never-created", offline)
	addr := &net.UnixAddr{Name: path, Net: "unix"}
	ln, err := net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatal("fixture must leave the socket name", err)
	}
	t.Run("closed-listener", offline)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	ln, err = net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatal(err)
	}
	srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "denied", http.StatusForbidden) })}
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	defer func() { srv.Close(); <-done }()
	if _, err := client.Status(context.Background()); err == nil || errors.Is(err, ErrGateOffline) {
		t.Fatal("a responding gate's rejection must be reported", err)
	}
}
