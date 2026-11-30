package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/remotelink"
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
	file := savedHostFile(dir)
	if err := host.ReplacePrivate(file.Path, raw, nil); err != nil {
		t.Fatal(err)
	}
	b, err := file.Read()
	if err != nil || !bytes.Equal(b, raw) {
		t.Fatal(err)
	}
	wire, _ := os.ReadFile(file.Path)
	if runtime.GOOS == "windows" && (bytes.Contains(wire, seed) || strings.Contains(string(wire), h.Connection.LookupToken)) {
		t.Fatal("CLI state exposed stored secret")
	}
	if _, err := host.Open("workbench.mobile_pair.v1", wire); err == nil {
		t.Fatal("cross-purpose CLI state")
	}
}

func TestTruncatedSealedSeedCannotBeClaimedAsLegacy(t *testing.T) {
	dir := t.TempDir()
	seed := bytes.Repeat([]byte{123}, ed25519.SeedSize)
	if err := identityFile(dir).Create(seed); err != nil {
		t.Fatal(err)
	}
	id, err := loadIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.ReplacePrivate(identityFile(dir).Path, seed, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := loadIdentity(dir); err == nil {
		t.Fatal("damaged envelope migrated")
	}
	if err := recoverIdentity(dir, id.Pin); err == nil {
		t.Fatal("already-sealed record reclassified as legacy")
	}
	b, err := os.ReadFile(identityFile(dir).Path)
	if err != nil || !bytes.Equal(b, seed) {
		t.Fatal("original not preserved")
	}
}

func TestLegacySeedNeedsIndependentlyVerifiedPin(t *testing.T) {
	dir := t.TempDir()
	seed := bytes.Repeat([]byte{78}, ed25519.SeedSize)
	file := identityFile(dir)
	if err := host.ReplacePrivate(file.Path, seed, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := loadIdentity(dir); err == nil {
		t.Fatal("automatic ambiguous migration")
	}
	wrong := "sha256:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{63}, 32))
	if err := recoverIdentity(dir, wrong); err == nil {
		t.Fatal("unrelated identity accepted")
	}
	original, err := os.ReadFile(file.Path)
	if err != nil || !bytes.Equal(original, seed) {
		t.Fatal("ambiguous original changed")
	}
	id, err := remotelink.IdentityFromKey(ed25519.NewKeyFromSeed(seed))
	if err != nil {
		t.Fatal(err)
	}
	if err := recoverIdentity(dir, id.Pin); err != nil {
		t.Fatal(err)
	}
	reopened, err := loadIdentity(dir)
	if err != nil || reopened.Pin != id.Pin {
		t.Fatal("recovered different identity", err)
	}
	wire, err := os.ReadFile(file.Path)
	if err != nil || bytes.Equal(wire, seed) {
		t.Fatal("verified seed not sealed")
	}
}
