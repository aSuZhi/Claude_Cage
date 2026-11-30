package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCLIPairingPrivateStorageMigration(t *testing.T) {
	dir := t.TempDir()
	seed := bytes.Repeat([]byte{78}, 32)
	pin := "sha256:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{63}, 32))
	h := savedHost{Connection: connectionFile{Version: 1, Relay: "https://fixture.invalid", LookupToken: base64.RawURLEncoding.EncodeToString(seed), HostPin: pin}, Settings: hostSettings{Relay: "https://fixture.invalid", Config: filepath.Join(dir, "config.json"), CageBinary: filepath.Join(dir, "cage")}, PeerPin: pin}
	raw, _ := json.Marshal(h)
	for _, tc := range []struct {
		file  host.SecretFile
		plain []byte
	}{{identityFile(dir), seed}, {savedHostFile(dir), raw}} {
		if err := host.ReplacePrivate(tc.file.Path, tc.plain, nil); err != nil {
			t.Fatal(err)
		}
		b, err := tc.file.Read()
		if err != nil || !bytes.Equal(b, tc.plain) {
			t.Fatal(err)
		}
		wire, _ := os.ReadFile(tc.file.Path)
		if runtime.GOOS == "windows" && (bytes.Contains(wire, seed) || strings.Contains(string(wire), h.Connection.LookupToken)) {
			t.Fatal("CLI state exposed stored secret")
		}
		if _, err := host.Open("workbench.mobile_pair.v1", wire); err == nil {
			t.Fatal("cross-purpose CLI state")
		}
	}
}
