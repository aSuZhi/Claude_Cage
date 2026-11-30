package workbench

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestPhoneSingleAndMultiSealedMigration(t *testing.T) {
	for _, name := range []string{"mobile-paired-device.json", "phones.json"} {
		for _, single := range []bool{false, true} {
			dir := t.TempDir()
			records := []phoneRecord{{Seed: bytes.Repeat([]byte{31}, 32), Relay: "https://fixture.invalid", Lookup: "fixture-private-lookup", Admin: "fixture-private-admin", Pin: "fixture-pin"}}
			var value any = records[0]
			if !single {
				records = append(records, phoneRecord{ID: "second", Seed: bytes.Repeat([]byte{32}, 32), Relay: records[0].Relay, Lookup: "second-private-lookup"})
				value = phoneStore{Version: 2, Devices: records}
			}
			raw, _ := json.Marshal(value)
			path := filepath.Join(dir, name)
			if err := host.ReplacePrivate(path, raw, nil); err != nil {
				t.Fatal(err)
			}
			file, err := phoneRecordFile(dir)
			if err != nil || file.Path != path {
				t.Fatal("incorrect migration path", err)
			}
			plain, err := file.Read()
			if err != nil || !bytes.Equal(raw, plain) {
				t.Fatal("migration", err)
			}
			parsed, err := parsePhoneRecords(plain)
			clear(plain)
			if err != nil || len(parsed) != len(records) || parsed[0].ID != legacyPhoneID(records[0].Seed) || parsed[0].Admin != records[0].Admin || parsed[0].Pin != records[0].Pin {
				t.Fatal("migration changed identity")
			}
			disk, _ := os.ReadFile(path)
			if runtime.GOOS == "windows" {
				for _, v := range []string{records[0].Lookup, records[0].Admin, base64.StdEncoding.EncodeToString(records[0].Seed)} {
					if bytes.Contains(disk, []byte(v)) {
						t.Fatal("phone secret in plaintext")
					}
				}
			}
			if _, err := host.Open("managedproxy.sources.v1", disk); err == nil {
				t.Fatal("cross-purpose read")
			}
			disk[len(disk)-1] ^= 1
			if err := os.WriteFile(path, disk, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := file.Read(); err == nil || file.Save(nil) == nil || file.Save(raw) == nil {
				t.Fatal("corrupt phone store allowed access")
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(disk, after) {
				t.Fatal("corrupt original lost")
			}
		}
	}
}

func TestPairSaveUnderAccountThenPhoneLock(t *testing.T) {
	s := &Server{profile: t.TempDir(), account: &localAccount{}}
	done := make(chan error, 1)
	go func() {
		s.account.mu.Lock()
		defer s.account.mu.Unlock()
		s.phones.mu.Lock()
		defer s.phones.mu.Unlock()
		done <- s.savePhones([]phoneRecord{{Seed: bytes.Repeat([]byte{1}, 32), Relay: "https://fixture.invalid", Lookup: "lock-order-fixture", Pin: "fixture-pin"}})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("phone save attempted to take an account or phone lock twice")
	}
}
