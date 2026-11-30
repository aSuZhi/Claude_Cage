package host

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/durable"
)

func TestSystemProtectorPurposeAndIntegrity(t *testing.T) {
	plain := []byte("unique-stage-three-offline-secret")
	sealed, err := Seal("managedproxy.sources.v1", plain)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && (bytes.Contains(sealed, plain) || !bytes.Contains(sealed, []byte("dpapi-user"))) {
		t.Fatal("expected Windows ciphertext")
	}
	actual, err := Open("managedproxy.sources.v1", sealed)
	if err != nil || !bytes.Equal(actual, plain) {
		t.Fatal("roundtrip", err)
	}
	clear(actual)
	if _, err = Open("workbench.mobile_pair.v1", sealed); err == nil {
		t.Fatal("wrong purpose accepted")
	}
	// Rewrite the visible purpose too: the backend must authenticate it.
	forged := bytes.Replace(sealed, []byte("managedproxy.sources.v1"), []byte("workbench.mobile_pair.v1"), 1)
	if _, err = Open("workbench.mobile_pair.v1", forged); err == nil {
		t.Fatal("unbound purpose")
	}
	for _, malformed := range [][]byte{append(append([]byte(nil), sealed...), 0), sealed[:len(sealed)-1], append(append(append([]byte(nil), sealed[:len(sealed)-32]...), 0), sealed[len(sealed)-32:]...)} {
		if _, err := Open("managedproxy.sources.v1", malformed); err == nil {
			t.Fatal("noncanonical ciphertext length accepted")
		}
	}
	sealed[len(sealed)-1] ^= 1
	if _, err = Open("managedproxy.sources.v1", sealed); err == nil {
		t.Fatal("tampered ciphertext")
	}
}

type fixtureProtector struct {
	cipher.AEAD
	failOpen bool
}

func (f fixtureProtector) Backend() string { return "test-aead" }
func (f fixtureProtector) Seal(p string, b []byte) ([]byte, error) {
	iv := make([]byte, f.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	return f.AEAD.Seal(iv, iv, b, []byte(p)), nil
}
func (f fixtureProtector) Open(p string, b []byte) ([]byte, error) {
	if f.failOpen || len(b) < f.NonceSize() {
		return nil, ErrSealedRecord
	}
	return f.AEAD.Open(nil, b[:f.NonceSize()], b[f.NonceSize():], []byte(p))
}
func TestSecretFileMigrationPreservesOriginalOnFailure(t *testing.T) {
	block, _ := aes.NewCipher(make([]byte, 32))
	aead, _ := cipher.NewGCM(block)
	path := filepath.Join(t.TempDir(), "record.json")
	plain := []byte(`{"secret":"migration fixture"}`)
	file := SecretFile{Path: path, Purpose: "fixture.v1", Limit: 512, Protector: fixtureProtector{aead, true}, Validate: func(b []byte) error {
		if !bytes.Equal(b, plain) {
			return errors.New("invalid fixture")
		}
		return nil
	}}
	if err := ReplacePrivate(path, plain, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Read(); err == nil {
		t.Fatal("failed readback published")
	}
	check, _ := os.ReadFile(path)
	if !bytes.Equal(check, plain) {
		t.Fatal("legacy bytes changed")
	}
	file.Protector = fixtureProtector{aead, false}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, err := file.Read()
			if err != nil || !bytes.Equal(b, plain) {
				t.Errorf("concurrent migration: %v", err)
			}
		}()
	}
	wg.Wait()
	wire, _ := os.ReadFile(path)
	if !isEnvelope(wire) || bytes.Contains(wire, plain) {
		t.Fatal("migration not sealed")
	}
	wire[len(wire)-1] ^= 1
	if err := os.WriteFile(path, wire, 0600); err != nil {
		t.Fatal(err)
	}
	for _, val := range [][]byte{plain, nil} {
		if err := file.Save(val); err == nil {
			t.Fatal("corruption overwritten")
		}
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(after, wire) {
		t.Fatal("original lost")
	}
}

func TestMigrationUsesCrossProcessLock(t *testing.T) {
	const purpose = "fixture.crossprocess"
	const legacy = `{"private":"synthetic legacy marker"}`
	file := func(path string) SecretFile {
		return SecretFile{Path: path, Purpose: purpose, Limit: 1024, Validate: func(b []byte) error {
			if string(b) != legacy {
				return ErrSealedRecord
			}
			return nil
		}}
	}
	if path := os.Getenv("CAGE_STAGE3_FIXTURE_PATH"); path != "" {
		b, err := file(path).Read()
		if err != nil || string(b) != legacy {
			t.Fatal("child migration", err)
		}
		clear(b)
		return
	}
	path := filepath.Join(t.TempDir(), "fixture.json")
	if err := ReplacePrivate(path, []byte(legacy), nil); err != nil {
		t.Fatal(err)
	}
	var children []*exec.Cmd
	var outputs []*bytes.Buffer
	for range 4 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMigrationUsesCrossProcessLock$")
		cmd.Env = append(os.Environ(), "CAGE_STAGE3_FIXTURE_PATH="+path)
		output := new(bytes.Buffer)
		cmd.Stdout = output
		cmd.Stderr = output
		outputs = append(outputs, output)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		children = append(children, cmd)
	}
	for i, cmd := range children {
		if err := cmd.Wait(); err != nil {
			t.Errorf("child failed: %v %s", err, outputs[i].String())
		}
	}
	wire, err := os.ReadFile(path)
	if err != nil || !isEnvelope(wire) {
		t.Fatal("missing envelope", err)
	}
	b, err := Open(purpose, wire)
	if err != nil || string(b) != legacy {
		t.Fatal("inconsistent published record", err)
	}
}

// Every process edits the same captured wire version. Exactly one can publish.
func TestSecretFileConcurrentCAS(t *testing.T) {
	file := func(path string) SecretFile {
		return SecretFile{Path: path, Purpose: "test.cas", Limit: 128, Validate: func([]byte) error { return nil }}
	}
	if path := os.Getenv("CAGE_CAS_TEST_RECORD"); path != "" {
		raw, err := hex.DecodeString(os.Getenv("CAGE_CAS_TEST_DIGEST"))
		if err != nil || len(raw) != 32 {
			t.Fatal("invalid fixture digest")
		}
		_, err = file(path).SaveIfCurrent([]byte(fmt.Sprintf("writer-%d", os.Getpid())), [32]byte(raw))
		if errors.Is(err, ErrStoreChanged) {
			fmt.Print("CAS_CONFLICT")
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		fmt.Print("CAS_PUBLISHED")
		return
	}
	f := file(filepath.Join(t.TempDir(), "state"))
	first, err := f.SaveIfCurrent([]byte("initial"), [32]byte{})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := f.ReadEnvelope()
	if err != nil || first != sha256.Sum256(wire) {
		t.Fatal("wrong initial envelope digest", err)
	}
	type writer struct {
		cmd    *exec.Cmd
		output *bytes.Buffer
	}
	var writers []writer
	for range 4 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSecretFileConcurrentCAS$")
		cmd.Env = append(os.Environ(), "CAGE_CAS_TEST_RECORD="+f.Path, "CAGE_CAS_TEST_DIGEST="+hex.EncodeToString(first[:]))
		output := new(bytes.Buffer)
		cmd.Stdout, cmd.Stderr = output, output
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		writers = append(writers, writer{cmd, output})
	}
	var won, lost int
	for _, w := range writers {
		if err := w.cmd.Wait(); err != nil {
			t.Fatal(err, w.output.String())
		}
		won += bytes.Count(w.output.Bytes(), []byte("CAS_PUBLISHED"))
		lost += bytes.Count(w.output.Bytes(), []byte("CAS_CONFLICT"))
	}
	if won != 1 || lost != 3 {
		t.Fatalf("published %d, conflicted %d", won, lost)
	}
	if _, err := f.SaveIfCurrent(nil, first); !errors.Is(err, ErrStoreChanged) {
		t.Fatal("stale delete", err)
	}
	b, err := f.Read()
	if err != nil || !bytes.HasPrefix(b, []byte("writer-")) {
		t.Fatal("winner lost", err)
	}
}

func TestEnvelopeUpdateReportsOnlyActualPublication(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.json")
	rejected := errors.New("fixture rejected")
	file := SecretFile{Path: path, Purpose: "test.publication", Limit: 1024, Validate: func(b []byte) error {
		if !bytes.Equal(b, []byte("approved")) {
			return rejected
		}
		return nil
	}}
	if update, err := file.SaveEnvelopeIfCurrent([]byte("invalid"), [32]byte{}); !errors.Is(err, rejected) || update.Replaced || update.Wire != nil {
		t.Fatal("pre-publication failure returned a receipt", err)
	}
	sync := durable.SyncDir
	t.Cleanup(func() { durable.SyncDir = sync })
	fault := errors.New("fixture directory flush")
	durable.SyncDir = func(string) error { return fault }
	update, err := file.SaveEnvelopeIfCurrent([]byte("approved"), [32]byte{})
	if !errors.Is(err, fault) || !update.Replaced || len(update.Wire) == 0 {
		t.Fatal("lost post-rename receipt", err)
	}
	published, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(update.Wire, published) {
		t.Fatal("wrong receipt", err)
	}
	opened, err := file.Open(update.Wire)
	if err != nil || string(opened) != "approved" {
		t.Fatal("invalid published envelope", err)
	}
	if stale, err := file.SaveEnvelopeIfCurrent([]byte("approved"), [32]byte{}); !errors.Is(err, ErrStoreChanged) || stale.Replaced || stale.Wire != nil {
		t.Fatal("stale writer returned a receipt", err)
	}
}
