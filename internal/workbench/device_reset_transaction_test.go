package workbench

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/containerenv"
	"github.com/Lee-xeo/Claude-Cage/internal/durable"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"github.com/lima-vm/lima/v2/pkg/guestidentity"
)

type memoryArchiveRuntime struct {
	active   string
	names    map[string]string
	mode     string
	restores []string
}

type lostRebuildReceipt struct {
	memoryArchiveRuntime
	cancel  context.CancelFunc
	lost    bool
	running bool
	removed []string
	stopped []string
}

func (r *lostRebuildReceipt) ArchiveCurrentIf(ctx context.Context, id, original string) (string, error) {
	if _, err := r.memoryArchiveRuntime.ArchiveCurrentIf(ctx, id, original); err != nil {
		return "", err
	}
	if strings.HasPrefix(r.mode, "create-") {
		return id, nil
	}
	if r.mode == "occupied" {
		r.active = "C"
	}
	r.lost = true
	r.cancel()
	return "", errors.New("rename reply lost")
}
func (r *lostRebuildReceipt) State(ctx context.Context) (containerenv.State, error) {
	if r.lost && (ctx.Err() != nil || r.mode == "state-failure") {
		return containerenv.State{}, errors.New("state unavailable")
	}
	st, err := r.memoryArchiveRuntime.State(ctx)
	st.Running = r.running
	return st, err
}
func (r *lostRebuildReceipt) ArchiveContainerID(ctx context.Context, id string) (string, error) {
	if r.lost && (ctx.Err() != nil || r.mode == "archive-failure") {
		return "", errors.New("archive unavailable")
	}
	return r.memoryArchiveRuntime.ArchiveContainerID(ctx, id)
}
func (r *lostRebuildReceipt) RestoreIntoVacantName(ctx context.Context, id, expected string) error {
	if r.mode == "false-success" {
		return nil
	}
	return r.memoryArchiveRuntime.RestoreIntoVacantName(ctx, id, expected)
}
func (r *lostRebuildReceipt) RestoreArchiveReplacing(ctx context.Context, id, expected, allowed string) error {
	if r.active != "" {
		if r.active != allowed || allowed == "" || r.running {
			return errors.New("unapproved displacement")
		}
		r.removed = append(r.removed, r.active)
		r.active = ""
	}
	return r.RestoreIntoVacantName(ctx, id, expected)
}
func (r *lostRebuildReceipt) StopIfCurrent(_ context.Context, id string) error {
	r.stopped = append(r.stopped, id)
	if r.active != id {
		return errors.New("unapproved stop")
	}
	r.running = false
	return nil
}
func (r *lostRebuildReceipt) PrepareFresh(context.Context, *guestprofile.Profile, *guestidentity.Identity, io.Writer) (string, error) {
	r.active = "N"
	switch r.mode {
	case "create-occupied":
		r.names["moved-N"], r.active = "N", "C"
	case "create-running":
		r.running = true
		return "N", nil
	case "create-commit":
		return "N", nil
	case "create-before-start":
		r.names["saved-N"], r.active = "N", "C"
		return "N", nil
	case "create-storage":
	default:
		panic("unexpected guest creation after a lost reply")
	}
	return "N", errors.New("storage.json failed after create")
}
func (r *lostRebuildReceipt) WithRebuildPair(_ context.Context, archiveID, original, created string, publish func() error) error {
	if created == "" || r.active != created || original == "" || r.names[archiveID] != original {
		return errors.New("container pair changed")
	}
	if publish != nil {
		return publish()
	}
	return nil
}
func (r *lostRebuildReceipt) DeleteArchiveIf(ctx context.Context, archiveID, original, created string) error {
	return r.WithRebuildPair(ctx, archiveID, original, created, func() error {
		r.removed = append(r.removed, r.names[archiveID])
		delete(r.names, archiveID)
		return nil
	})
}

func TestContainerRebuildCommitPinsBothIdentities(t *testing.T) {
	const archiveID = "aabbccdd"
	for _, policy := range []string{"irreversible", "reversible"} {
		for _, holder := range []string{"unchanged", "before-start", "active-replaced", "archive-replaced", "archive-missing", "active-missing"} {
			t.Run(policy+"/"+holder, func(t *testing.T) {
				s := testServer(t)
				p, err := guestprofile.Create(s.profile, guestprofile.Options{Hostname: "ORIGINAL"})
				if err != nil {
					t.Fatal(err)
				}
				r := &lostRebuildReceipt{memoryArchiveRuntime: memoryArchiveRuntime{active: "A", names: map[string]string{}, mode: "create-commit"}}
				if holder == "before-start" {
					r.mode = "create-before-start"
				}
				s.deviceReset.startEnv = func(bool) error {
					m, err := s.hostArchive(archiveID)
					if err != nil || m.State != "staging" || m.ContainerEngineID != "A" || r.active != "N" || r.names[archiveID] != "A" {
						t.Fatal("start without the original intent and created container", m, err, r)
					}
					r.running = true
					switch holder {
					case "active-replaced":
						r.names["saved-N"], r.active = "N", "C"
					case "archive-replaced":
						r.names["saved-A"], r.names[archiveID] = "A", "C"
					case "archive-missing":
						delete(r.names, archiveID)
					case "active-missing":
						r.active = ""
					}
					return nil
				}
				m := deviceResetArchive{ID: archiveID, RuntimeKind: "container", State: "staging"}
				irreversible := policy == "irreversible"
				err = s.executeContainerRebuild(t.Context(), r, p, deviceResetSummary{}, m, irreversible)
				saved, readErr := s.hostArchive(archiveID)
				if holder == "unchanged" {
					if err != nil || r.active != "N" || !r.running || len(r.stopped) != 0 {
						t.Fatal(err, r)
					}
					if irreversible {
						if !slices.Equal(r.removed, []string{"A"}) || r.names[archiveID] != "" || !errors.Is(readErr, errHostArchiveAbsent) {
							t.Fatal("wrong irreversible commit", saved, readErr, r)
						}
					} else if len(r.removed) != 0 || r.names[archiveID] != "A" || readErr != nil || saved.State != "ready" || saved.ContainerEngineID != "A" {
						t.Fatal("wrong reversible commit", saved, readErr, r)
					}
					return
				}
				if err == nil || readErr != nil || saved.State != "staging" || saved.ContainerEngineID != "A" ||
					len(r.stopped) != 0 || len(r.removed) != 0 || len(r.restores) != 0 {
					t.Fatal("identity conflict committed or displaced a container", saved, err, readErr, r)
				}
				if (holder == "active-replaced" || holder == "before-start") && (r.active != "C" || r.names["saved-N"] != "N" || r.names[archiveID] != "A") ||
					holder == "archive-replaced" && (r.active != "N" || r.names["saved-A"] != "A" || r.names[archiveID] != "C") {
					t.Fatal("competing container modified", r)
				}
			})
		}
	}
}

func TestArchiveManifestEngineID(t *testing.T) {
	const id = "aabbccdd"
	for _, tc := range []struct {
		kind, archive, engine string
		valid                 bool
	}{
		{"container", id, "old-container", true},
		{"container", id, "", true}, // Older manifests had no engine ID.
		{"container", id, "  ", false},
		{"container", id, "old\ncontainer", false},
		{"container", id, "old/container", false},
		{"container", id, `old\container`, false},
		{"container", "", "old-container", false},
		{"qemu", id, "old-container", false},
	} {
		m := deviceResetArchive{ID: id, State: "staging", RuntimeKind: tc.kind, ContainerArchiveID: tc.archive, ContainerEngineID: tc.engine}
		if err := validateArchiveManifest(m, id); (err == nil) != tc.valid {
			t.Fatal(m, err)
		}
	}
}

type lostDeletionReply struct {
	*lostRebuildReceipt
	t       *testing.T
	s       *Server
	offline bool
}

func (r *lostDeletionReply) DeleteArchiveIf(ctx context.Context, archive, original, replacement string) error {
	r.t.Helper()
	journal, err := r.s.hostArchive(archive)
	if err != nil || journal.State != "deleting" || journal.ContainerEngineID != original || journal.DeleteReplacementID != replacement {
		r.t.Fatalf("missing durable removal intent: %+v, %v", journal, err)
	}
	if original != "A" || replacement != "N" || r.active != replacement {
		return errors.New("unexpected identity")
	}
	if r.names[archive] == original {
		delete(r.names, archive)
		r.removed = append(r.removed, original)
	}
	if r.offline {
		return errors.New("removal committed, cannot reach engine to confirm")
	}
	return nil
}

func TestIrreversibleContainerRemovalResumesAfterLostReply(t *testing.T) {
	s := testServer(t)
	p, err := guestprofile.Create(s.profile, guestprofile.Options{Hostname: "ORIGINAL"})
	if err != nil {
		t.Fatal(err)
	}
	id := "aabbccdd"
	env := &lostDeletionReply{lostRebuildReceipt: &lostRebuildReceipt{memoryArchiveRuntime: memoryArchiveRuntime{
		active: "A", names: map[string]string{}, mode: "create-commit",
	}}, t: t, s: s, offline: true}
	s.deviceReset.startEnv = func(bool) error { return nil }
	m := deviceResetArchive{ID: id, State: "staging", RuntimeKind: "container"}
	err = s.executeContainerRebuild(t.Context(), env, p, deviceResetSummary{}, m, true)
	if err == nil || env.active != "N" || !slices.Equal(env.removed, []string{"A"}) {
		t.Fatal("unexpected unconfirmed removal", err, env.active, env.removed)
	}
	reopened := &Server{profile: s.profile}
	rows := reopened.listDeviceResetArchives()
	if len(rows) != 1 || rows[0].State != "deleting" || rows[0].DiagnosticError == "" {
		t.Fatal("interrupted removal is invisible or not resumable", rows)
	}
	m, err = reopened.hostArchive(id)
	if err != nil || m.cleanFor("generation") {
		t.Fatal("unconfirmed archive treated as clean", m, err)
	}
	env.offline = false
	dir := filepath.Join(reopened.deviceResetArchivesRoot(), id)
	profilePath := filepath.Join(dir, guestprofile.Filename)
	original, err := os.ReadFile(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(profilePath, []byte("new profile data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = completeContainerArchiveDeletion(t.Context(), env, dir, m); err == nil {
		t.Fatal("a deletion retry accepted replacement payload")
	}
	if got, err := os.ReadFile(profilePath); err != nil || string(got) != "new profile data" {
		t.Fatal("replacement payload was not preserved", err)
	}
	if err = os.WriteFile(profilePath, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err = completeContainerArchiveDeletion(t.Context(), env, dir, m); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(env.removed, []string{"A"}) || env.active != "N" || len(reopened.listDeviceResetArchives()) != 0 {
		t.Fatal("recovery repeated the removal or stranded its intent")
	}
}

func TestContainerRebuildVerifiesLostRenameReceipt(t *testing.T) {
	const id = "ab123456"
	for _, mode := range []string{"compensate", "state-failure", "archive-failure", "false-success", "profile-sync", "occupied", "create-storage", "create-occupied", "create-running"} {
		t.Run(mode, func(t *testing.T) {
			s := testServer(t)
			s.deviceReset.stopEnv = func() error { t.Fatal("rollback stopped the active name without an ID"); return nil }
			s.deviceReset.startEnv = func(bool) error { return errors.New("start failed") }
			p, err := guestprofile.Create(s.profile, guestprofile.Options{Hostname: "ORIGINAL"})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			engine := &lostRebuildReceipt{memoryArchiveRuntime: memoryArchiveRuntime{active: "A", names: map[string]string{}, mode: mode}, cancel: cancel}
			if mode == "profile-sync" {
				syncDir := durable.SyncDir
				durable.SyncDir = func(path string) error {
					if path == s.profile && engine.lost {
						return errors.New("profile directory flush failed")
					}
					return syncDir(path)
				}
				t.Cleanup(func() { durable.SyncDir = syncDir })
			}
			manifest := deviceResetArchive{ID: id, State: "staging", RuntimeKind: "container"}
			if err = s.executeContainerRebuild(ctx, engine, p, deviceResetSummary{}, manifest, false); err == nil {
				t.Fatal("lost reply was reported as success")
			}
			if !strings.HasPrefix(mode, "create-") && !engine.lost {
				t.Fatal("did not reach the engine rename")
			}
			if mode == "occupied" || mode == "create-occupied" {
				if engine.active != "C" || engine.names[id] != "A" || len(engine.removed) != 0 || len(engine.stopped) != 0 {
					t.Fatalf("unrelated container affected: %+v", engine)
				}
			}
			if mode == "create-running" && !slices.Equal(engine.stopped, []string{"N"}) {
				t.Fatal("incorrect stop", engine.stopped)
			}
			dir := filepath.Join(s.deviceResetArchivesRoot(), id)
			if mode == "compensate" || mode == "create-storage" || mode == "create-running" {
				if mode != "compensate" && !slices.Equal(engine.removed, []string{"N"}) {
					t.Fatal("incorrect displacement", engine.removed)
				}
				if engine.active != "A" || len(engine.names) != 0 || !slices.Equal(engine.restores, []string{"A"}) {
					t.Fatalf("wrong final engine state: %+v", engine)
				}
				q, err := guestprofile.Load(s.profile)
				if err != nil || q == nil || q.Hostname != "ORIGINAL" {
					t.Fatalf("old profile not restored: %v %v", q, err)
				}
				if _, err := os.Lstat(dir); !os.IsNotExist(err) {
					t.Fatal("intent not cleared after verification", err)
				}
			} else if mode == "profile-sync" {
				intent, err := s.hostArchive(id)
				if err != nil || intent.State != "staging" || engine.active != "A" {
					t.Fatal("unsynced profile acknowledged", intent, err, engine)
				}
			} else {
				intent, err := s.hostArchive(id)
				if err != nil || intent.State != "staging" || intent.ContainerArchiveID != id || !intent.HasGuestProfile || engine.names[id] != "A" {
					t.Fatalf("lost archive intent: %+v %v", intent, err)
				}
				q, err := guestprofile.Load(dir)
				if err != nil || q == nil || q.Hostname != "ORIGINAL" {
					t.Fatalf("lost saved profile: %v %v", q, err)
				}
			}
		})
	}
}

func TestContainerArchiveProfileOnlyRoundTrip(t *testing.T) {
	const src, first, second = "12345678", "87654321", "beef1234"
	gen := strings.Repeat("d", 64)
	for _, action := range []string{"restore", "delete", "profile-sync"} {
		t.Run(action, func(t *testing.T) {
			s := testServer(t)
			s.deviceReset.startEnv = func(bool) error { return nil }
			e := &memoryArchiveRuntime{names: map[string]string{src: "B"}}
			root := s.deviceResetArchivesRoot()
			archivedDir := filepath.Join(root, src)
			if err := os.MkdirAll(archivedDir, 0700); err != nil {
				t.Fatal(err)
			}
			for dir, name := range map[string]string{s.profile: "PROFILE-A", archivedDir: "PROFILE-B"} {
				if _, err := guestprofile.Create(dir, guestprofile.Options{Hostname: name}); err != nil {
					t.Fatal(err)
				}
			}
			m := deviceResetArchive{ID: src, State: "ready", RuntimeKind: "container", ContainerArchiveID: src, ContainerEngineID: "B", HasGuestProfile: true}
			if err := saveArchiveManifest(archivedDir, m); err != nil {
				t.Fatal(err)
			}
			stamp := deviceResetArchive{KeyGeneration: gen, LegacyScopes: []string{"default"}}
			swap := func(m deviceResetArchive, id string) error {
				return s.withArchiveHistory(func() error { return s.swapContainerArchive(t.Context(), e, m, stamp, id, e.active) })
			}
			if action == "profile-sync" {
				syncDir := durable.SyncDir
				durable.SyncDir = func(path string) error {
					if path == s.profile && e.active == "B" {
						return errors.New("profile directory flush failed")
					}
					return syncDir(path)
				}
				t.Cleanup(func() { durable.SyncDir = syncDir })
				if err := swap(m, first); err == nil {
					t.Fatal("unsynced profile published")
				}
				a, errA := guestprofile.Load(s.profile)
				b, errB := guestprofile.Load(archivedDir)
				if errA != nil || errB != nil || a == nil || b == nil || a.Hostname != "PROFILE-A" || b.Hostname != "PROFILE-B" || e.active != "" || e.names[src] != "B" {
					t.Fatal("failed rollback", a, b, errA, errB, e)
				}
				return
			}
			if err := swap(m, first); err != nil {
				t.Fatal(err)
			}
			m, err := s.hostArchive(first)
			if err != nil || !m.HasGuestProfile || m.ContainerArchiveID != "" || !m.cleanFor(gen) || m.Bytes == 0 || len(m.LegacyScopes) != 0 {
				t.Fatalf("unusable profile-only backup: %+v %v", m, err)
			}
			if e.active != "B" || len(e.names) != 0 {
				t.Fatalf("unexpected engine state: %+v", e)
			}
			if clean, err := hostArchivesClean(s.profile, gen); !clean || err != nil {
				t.Fatal(clean, err)
			}
			if action == "delete" {
				if err := s.deleteDeviceArchive(t.Context(), first); err != nil {
					t.Fatal(err)
				}
				if dirs, err := os.ReadDir(root); err != nil || len(dirs) != 0 || e.active != "B" {
					t.Fatal(dirs, err, e)
				}
				return
			}
			if err = swap(m, second); err != nil {
				t.Fatal(err)
			}
			p, err := guestprofile.Load(s.profile)
			if err != nil || p == nil || p.Hostname != "PROFILE-A" || e.active != "" || e.names[second] != "B" {
				t.Fatal(p, err, e)
			}
			b, err := s.hostArchive(second)
			if err != nil || b.State != "ready" || b.ContainerArchiveID != second || b.ContainerEngineID != "B" || !b.HasGuestProfile {
				t.Fatal(b, err)
			}
		})
	}
}

func (r *memoryArchiveRuntime) StopIfCurrent(_ context.Context, expected string) error {
	if r.active != expected || expected == "" {
		return errors.New("unexpected stop target")
	}
	return nil
}

func (r *memoryArchiveRuntime) WithArchiveSwap(_ context.Context, source, swap, targetID, outgoingID string, commit func(recheck func() error) error) error {
	recheck := func() error {
		if r.active != targetID || r.names[source] != "" || r.names[swap] != outgoingID {
			return errors.New("archive or active identity changed")
		}
		return nil
	}
	if err := recheck(); err != nil || commit == nil {
		return err
	}
	return commit(recheck)
}

func TestContainerRestoreRechecksIdentitiesAtStartupAndCommit(t *testing.T) {
	const src, swap = "12345678", "87654321"
	for _, step := range []string{"legacy", "before-start", "after-start", "changed-outgoing", "reused-source", "during-publication", "during-compensation", "start-failed", "matched"} {
		t.Run(step, func(t *testing.T) {
			s := testServer(t)
			engine := &memoryArchiveRuntime{active: "A", names: map[string]string{src: "B"}}
			root := s.deviceResetArchivesRoot()
			dir := filepath.Join(root, src)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			m := deviceResetArchive{ID: src, RuntimeKind: "container", ContainerArchiveID: src, ContainerEngineID: "B", HasGuestProfile: true, State: "ready"}
			if step == "legacy" {
				m.ContainerEngineID = ""
			}
			if err := saveArchiveManifest(dir, m); err != nil {
				t.Fatal(err)
			}
			oldProfile := filepath.Join(dir, guestprofile.Filename)
			if err := os.WriteFile(oldProfile, []byte("profile B"), 0600); err != nil {
				t.Fatal(err)
			}
			activeProfile := filepath.Join(s.profile, guestprofile.Filename)
			if err := os.WriteFile(activeProfile, []byte("profile A"), 0600); err != nil {
				t.Fatal(err)
			}
			if step == "before-start" {
				rename := renameForDeviceReset
				renameForDeviceReset = func(from, to string) error {
					err := rename(from, to)
					if err == nil && from == oldProfile {
						engine.active = "C"
						engine.names["retained-B"] = "B"
					}
					return err
				}
				t.Cleanup(func() { renameForDeviceReset = rename })
			}
			starts := 0
			if step == "during-publication" || step == "during-compensation" {
				syncDir := durable.SyncDir
				durable.SyncDir = func(path string) error {
					if step == "during-compensation" && starts != 0 && path == s.profile && engine.active == "A" {
						engine.active = "C"
						engine.names["retained-A"] = "A"
					}
					if step == "during-publication" && path == filepath.Join(root, swap) && engine.active == "B" {
						engine.active = "C"
						engine.names["retained-B"] = "B"
					}
					return syncDir(path)
				}
				t.Cleanup(func() { durable.SyncDir = syncDir })
			}
			s.deviceReset.startEnv = func(bool) error {
				starts++
				switch step {
				case "start-failed", "during-compensation":
					return errors.New("start failed")
				case "after-start":
					engine.active = "C"
					engine.names["retained-B"] = "B"
				case "changed-outgoing":
					engine.names[swap] = "C"
					engine.names["retained-A"] = "A"
				case "reused-source":
					engine.names[src] = "C"
				}
				return nil
			}
			err := s.withArchiveHistory(func() error { return s.swapContainerArchive(t.Context(), engine, m, deviceResetArchive{}, swap, "A") })
			if (err == nil) != (step == "matched") {
				t.Fatal(step, err)
			}
			wantStarts := 1
			if step == "before-start" || step == "legacy" {
				wantStarts = 0
			}
			if starts != wantStarts {
				t.Fatal("wrong start count", starts)
			}
			if step == "matched" {
				if _, e := os.Stat(dir); !os.IsNotExist(e) {
					t.Fatal("source survived successful commit", e)
				}
				ready, e := s.hostArchive(swap)
				if e != nil || ready.State != "ready" || ready.ContainerEngineID != "A" {
					t.Fatal(ready, e)
				}
				return
			}
			if _, e := os.Stat(filepath.Join(dir, "manifest.json")); e != nil {
				t.Fatal("source evidence lost", e)
			}
			if step == "legacy" || step == "start-failed" {
				if engine.active != "A" || engine.names[src] != "B" {
					t.Fatal("legacy names changed", engine)
				}
				return
			}
			if staged, e := s.hostArchive(swap); e != nil || staged.State != "staging" {
				t.Fatal("missing held intent", staged, e)
			}
		})
	}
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
	for _, mode := range []string{"offline", "storage", "profile-move", "cannot-return", "changed-engine-id"} {
		t.Run(mode, func(t *testing.T) {
			s := testServer(t)
			r := &memoryArchiveRuntime{active: "A", names: map[string]string{target: "B"}, mode: mode}
			src := filepath.Join(s.deviceResetArchivesRoot(), target)
			if err := os.MkdirAll(src, 0700); err != nil {
				t.Fatal(err)
			}
			m := deviceResetArchive{ID: target, RuntimeKind: "container", ContainerArchiveID: target, ContainerEngineID: "B", State: "ready", HasGuestProfile: true}
			if mode == "changed-engine-id" {
				m.ContainerEngineID = "original-B"
			}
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
			err := s.withArchiveHistory(func() error { return s.swapContainerArchive(t.Context(), r, m, deviceResetArchive{}, swap, r.active) })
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
