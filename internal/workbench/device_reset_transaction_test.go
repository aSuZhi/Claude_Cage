package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/containerenv"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"github.com/lima-vm/lima/v2/pkg/guestidentity"
)

type memoryArchiveRuntime struct {
	active   string
	names    map[string]string
	mode     string
	restores []string
}

func (r *memoryArchiveRuntime) State(context.Context) (containerenv.State, error) {
	if r.mode == "offline" {
		return containerenv.State{}, errors.New("engine unavailable")
	}
	return containerenv.State{Exists: r.active != "", ContainerID: r.active}, nil
}
func (r *memoryArchiveRuntime) CurrentIdentity(context.Context) (*guestidentity.Identity, error) {
	return nil, nil
}
func (r *memoryArchiveRuntime) ArchiveContainerID(_ context.Context, id string) (string, error) {
	return r.names[id], nil
}
func (r *memoryArchiveRuntime) ArchiveCurrentIf(_ context.Context, id, expected string) (string, error) {
	if r.active != expected || r.names[id] != "" || r.mode == "cannot-return" && expected == "B" {
		return "", errors.New("container rename refused")
	}
	r.names[id], r.active = r.active, ""
	return id, nil
}
func (r *memoryArchiveRuntime) RestoreIntoVacantName(_ context.Context, id, expected string) error {
	r.restores = append(r.restores, expected)
	if r.active != "" || r.names[id] != expected {
		return errors.New("unsafe restore")
	}
	r.active = expected
	delete(r.names, id)
	if (r.mode == "storage" || r.mode == "cannot-return") && expected == "B" {
		return errors.New("storage.json write and first compensating rename failed")
	}
	return nil
}

func TestDeviceResetContainerSwapPreservesBothIdentities(t *testing.T) {
	const target = "12345678"
	const swap = "87654321"
	for _, mode := range []string{"offline", "storage", "profile-move", "cannot-return"} {
		t.Run(mode, func(t *testing.T) {
			s := testServer(t)
			r := &memoryArchiveRuntime{active: "A", names: map[string]string{target: "B"}, mode: mode}
			src := filepath.Join(s.deviceResetArchivesRoot(), target)
			if err := os.MkdirAll(src, 0700); err != nil {
				t.Fatal(err)
			}
			m := deviceResetArchive{ID: target, RuntimeKind: "container", ContainerArchiveID: target, State: "ready", HasGuestProfile: true}
			if err := saveArchiveManifest(src, m); err != nil {
				t.Fatal(err)
			}
			old := filepath.Join(src, "guest-profile.json")
			if err := os.WriteFile(old, []byte("B profile"), 0600); err != nil {
				t.Fatal(err)
			}
			active := filepath.Join(s.profile, guestprofile.Filename)
			if err := os.WriteFile(active, []byte("A profile"), 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "profile-move" {
				previous := renameForDeviceReset
				renameForDeviceReset = func(a, b string) error {
					if a == old {
						return errors.New("failed returning profile")
					}
					return previous(a, b)
				}
				t.Cleanup(func() { renameForDeviceReset = previous })
			}
			err := s.withArchiveHistory(func() error { return s.swapContainerArchive(t.Context(), r, m, deviceResetArchive{}, swap) })
			if err == nil {
				t.Fatal("expected injected failure")
			}
			entries, readErr := os.ReadDir(s.deviceResetArchivesRoot())
			if readErr != nil {
				t.Fatal(readErr)
			}
			if mode == "cannot-return" {
				if r.active != "B" || r.names[swap] != "A" || len(entries) != 2 || slices.Contains(r.restores, "A") {
					t.Fatalf("rollback tried to displace B: %+v, %v", r, entries)
				}
				return
			}
			a, e1 := os.ReadFile(active)
			b, e2 := os.ReadFile(old)
			if e1 != nil || e2 != nil || string(a) != "A profile" || string(b) != "B profile" || r.active != "A" || r.names[target] != "B" || len(entries) != 1 || entries[0].Name() != target {
				t.Fatalf("lost active or archived environment: %+v, %v %v %v", r, entries, e1, e2)
			}
		})
	}
}

func TestArchiveInitializationCleanupPreservesUnverifiedPayload(t *testing.T) {
	s := testServer(t)
	root := s.deviceResetArchivesRoot()
	const empty = "0000dead"
	const initID = "1111dead"
	const corrupt = "2222dead"
	const unfinished = "3333dead"
	const unknown = "4444dead"
	const lostEngine = "5555dead"
	for _, name := range []string{empty, ".stage-" + initID, corrupt, unfinished, ".stage-" + unknown, ".stage-" + lostEngine} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveArchiveManifest(filepath.Join(root, ".stage-"+lostEngine), deviceResetArchive{ID: lostEngine, State: "staging", RuntimeKind: "container", ContainerArchiveID: lostEngine}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct{ name, id string }{{".stage-" + initID, initID}, {unfinished, unfinished}, {".stage-" + unknown, unknown}} {
		if err := saveArchiveManifest(filepath.Join(root, v.name), deviceResetArchive{ID: v.id, State: "staging", RuntimeKind: "qemu"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{corrupt, unfinished, ".stage-" + unknown} {
		if err := os.WriteFile(filepath.Join(root, name, "unverified"), []byte("preserve"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.listDeviceResetArchives(); len(got) != 6 {
		t.Fatal(got)
	} else {
		for _, m := range got {
			if m.State != "incomplete" || m.DiagnosticError == "" {
				t.Fatal(m)
			}
		}
	}
	if err := s.deleteDeviceArchive(t.Context(), empty); err != nil {
		t.Fatal(err)
	}
	if err := s.withArchiveHistory(func() error { return s.cleanArchiveInitializations(t.Context(), "") }); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{empty, ".stage-" + initID} {
		if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
	for _, id := range []string{corrupt, unfinished, unknown, lostEngine} {
		if err := s.deleteDeviceArchive(t.Context(), id); err == nil {
			t.Fatal("accepted incomplete archive", id)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".stage-"+lostEngine, "manifest.json")); err != nil {
		t.Fatal("unavailable engine was mistaken for an absent container", err)
	}
	for _, name := range []string{corrupt, unfinished, ".stage-" + unknown} {
		if raw, err := os.ReadFile(filepath.Join(root, name, "unverified")); err != nil || string(raw) != "preserve" {
			t.Fatal(name, err)
		}
	}
}

func TestLimaRebuildPreflightKeepsInvalidSource(t *testing.T) {
	s := testServer(t)
	_, _, baseDir := seedFakeLimaEnvironment(t, s.profile, "KEEP-OLD1")
	if err := os.Rename(baseDir, baseDir+"-saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(baseDir, []byte("unexpected entry"), 0600); err != nil {
		t.Fatal(err)
	}
	s.deviceReset.stopEnv = func() error { return nil }
	if err := s.executeRebuildDeviceReset(guestprofile.Options{}, false); err == nil {
		t.Fatal("invalid source passed preflight")
	}
	if entries, err := os.ReadDir(s.deviceResetArchivesRoot()); !os.IsNotExist(err) && (err != nil || len(entries) != 0) {
		t.Fatal("preflight published a directory", entries, err)
	}
	if data, err := os.ReadFile(baseDir); err != nil || string(data) != "unexpected entry" {
		t.Fatal("preflight modified the original", string(data), err)
	}
}
