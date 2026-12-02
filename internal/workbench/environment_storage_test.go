package workbench

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
)

// Windows storage destinations must be outside AppData and system Temp. Keep
// these real migration fixtures in the ignored build output without weakening
// the production location checks or changing the profile directory fixtures.
func storageTempDir(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		return t.TempDir()
	}
	base, err := filepath.Abs(filepath.Join("..", "..", "_output", "workbench-storage-tests"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(base, "fixture-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("remove storage fixture %s: %v", dir, err)
		}
	})
	return dir
}

func TestStorageFirstSelectionAndMigrationThroughWorkbench(t *testing.T) {
	s := testServer(t)
	const endpoint = "/api/environment/storage"
	query := func() cage.StorageLocation {
		t.Helper()
		r := request(s, "GET", endpoint, s.origin, "", true)
		var loc cage.StorageLocation
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &loc) != nil {
			t.Fatalf("%d %s", r.Code, r.Body.String())
		}
		return loc
	}
	previous := query()
	if previous.HasEnvironment {
		t.Fatal("fresh profile reported an environment")
	}
	target := filepath.Join(storageTempDir(t), "Cage 空间")
	write := func(target string, prior cage.StorageLocation) Job {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"directory": target, "previous": prior.Directory, "migrate": prior.HasEnvironment})
		r := request(s, "POST", endpoint, s.origin, string(body), true)
		if r.Code != http.StatusOK {
			t.Fatal(r.Code, r.Body.String())
		}
		return awaitJobIdle(t, &s.jobs)
	}
	if job := write(target, previous); job.Error != "" {
		t.Fatal(job)
	}
	location := query()
	real, err := filepath.EvalSymlinks(target)
	if err != nil || location.Directory != real || !location.Custom {
		t.Fatal(location, real, err)
	}
	for _, path := range []string{target, filepath.Dir(target), filepath.Join(target, "state")} {
		if _, err := validateWorkspace(path, s.profile); err == nil {
			t.Fatal("environment storage exposed as project", path)
		}
	}
	project := storageTempDir(t)
	if err := s.rememberSharedProject(project); err != nil {
		t.Fatal(err)
	}
	if job := write(filepath.Join(project, "private-disks"), location); job.Error == "" {
		t.Fatal("saved project accepted as environment storage")
	}
	staleTarget := filepath.Join(storageTempDir(t), "old-window")
	if job := write(staleTarget, previous); job.Error == "" {
		t.Fatal("stale window redirected the active environment", job)
	}
	if _, err := os.Stat(staleTarget); !os.IsNotExist(err) {
		t.Fatal("stale request created a destination", err)
	}
	// A disk added between showing the form and submitting it must now require
	// the migration confirmation. Exercise the subsequent cold move through
	// the same authenticated HTTP operation used by the settings page.
	relativeDisk := filepath.Join("state", "lima", "fixture", "diffdisk")
	if err := os.MkdirAll(filepath.Dir(filepath.Join(target, relativeDisk)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, relativeDisk), []byte("isolated VM disk"), 0600); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(storageTempDir(t), "Cage 环境")
	if job := write(second, location); job.Error == "" {
		t.Fatal("unconfirmed migration was accepted")
	}
	from := query()
	if !from.HasEnvironment {
		t.Fatal("disk was not discovered")
	}
	if job := write(second, from); job.Error != "" {
		t.Fatal(job)
	}
	moved := query()
	if !moved.HasEnvironment || moved.Backup != from.Directory {
		t.Fatal(moved)
	}
	if err := cage.WithStorageHistory(s.profile, func(copies []cage.StorageBackup) error {
		for _, backup := range copies {
			if backup.Directory == from.Directory && backup.CleanGeneration == s.account.batchGenerationLocked() {
				return nil
			}
		}
		t.Fatal("workbench migration did not persist the source generation")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{moved.Backup, moved.Directory} {
		data, err := os.ReadFile(filepath.Join(root, relativeDisk))
		if err != nil || string(data) != "isolated VM disk" {
			t.Fatal(root, err)
		}
	}
}

func TestStorageChangeIsLocalAndRequiresUnlockedSession(t *testing.T) {
	s := testServer(t)
	const endpoint = "/api/environment/storage"
	s.remote = newRemoteGateway(s.profile)
	defer s.remote.manager.Close()
	s.remote.setRemote(true)
	if r := request(s, "POST", endpoint, s.origin, "{}", true); r.Code != http.StatusForbidden {
		t.Fatal("remote connection routed a storage request", r.Code)
	}
	s.remote.setRemote(false)
	s.account.lock()
	if r := request(s, "POST", endpoint, s.origin, "{}", true); r.Code != http.StatusLocked {
		t.Fatal("locked user could change storage", r.Code)
	}
}

// A storage directory deleted by hand must not leave settings unable to pick
// a new one. An unplugged disk (parent gone too) keeps the reconnect error.
func TestDeletedStorageDirectoryCanBeReplaced(t *testing.T) {
	s := testServer(t)
	const endpoint = "/api/environment/storage"
	type view struct {
		cage.StorageLocation
		Error string `json:"error"`
	}
	query := func() (int, view, string) {
		t.Helper()
		r := request(s, "GET", endpoint, s.origin, "", true)
		var v view
		_ = json.Unmarshal(r.Body.Bytes(), &v)
		return r.Code, v, r.Body.String()
	}
	write := func(body map[string]any) Job {
		t.Helper()
		data, _ := json.Marshal(body)
		if r := request(s, "POST", endpoint, s.origin, string(data), true); r.Code != http.StatusOK {
			t.Fatal(r.Code, r.Body.String())
		}
		return awaitJobIdle(t, &s.jobs)
	}
	_, initial, _ := query()
	target := filepath.Join(storageTempDir(t), "CageData")
	if job := write(map[string]any{"directory": target, "previous": initial.Directory, "migrate": false}); job.Error != "" {
		t.Fatal(job)
	}
	_, moved, _ := query()
	renamed := target + "-aside"
	if err := os.Rename(target, renamed); err != nil {
		t.Fatal(err)
	}
	code, gone, raw := query()
	if code != http.StatusOK || !gone.Missing || gone.Directory != moved.Directory || gone.HasEnvironment || !strings.Contains(gone.Error, "已不存在") {
		t.Fatal("deleted storage hid the location from settings", code, raw)
	}
	next := filepath.Join(storageTempDir(t), "New CageData")
	if job := write(map[string]any{"directory": next, "previous": gone.Directory, "migrate": false}); job.Error == "" {
		t.Fatal("a request unaware of the deleted directory was accepted")
	}
	if job := write(map[string]any{"directory": next, "previous": gone.Directory, "migrate": false, "missing": true}); job.Error != "" {
		t.Fatal(job)
	}
	code, replaced, raw := query()
	real, err := filepath.EvalSymlinks(next)
	if code != http.StatusOK || err != nil || replaced.Directory != real || replaced.Missing || replaced.Backup != moved.Directory || replaced.BackupUnregister {
		t.Fatal("replacement location", code, raw, err)
	}
	if len(replaced.BackupCopies) != 1 || !strings.Contains(replaced.BackupCopies[0].Diagnostic, filepath.Base(renamed)) {
		t.Fatal("missing rename diagnostic", raw)
	}
	if err := cage.UnregisterMissingStorageBackup(s.profile, moved.Directory); err == nil {
		t.Fatal("changing storage forgot a renamed copy of the old active environment")
	}
	if err := s.prepareEnvironment(); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(s.profile); err != nil {
		t.Fatal(err)
	} else {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "state-backup-") || strings.HasPrefix(entry.Name(), ".storage-link-") || entry.Name() == "environment-storage-pending.json" {
				t.Fatal("replacement left", entry.Name())
			}
		}
	}

	if err := os.RemoveAll(next); err != nil {
		t.Fatal(err)
	}
	if code, missing, raw := query(); code != http.StatusOK || !missing.Missing || missing.Backup != moved.Directory {
		t.Fatal("missing active location hid a registered backup", code, raw)
	}
	if err := os.RemoveAll(renamed); err != nil {
		t.Fatal(err)
	}
	if err := cage.UnregisterMissingStorageBackup(s.profile, moved.Directory); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(next)); err != nil {
		t.Fatal(err)
	}
	if code, unplugged, raw := query(); code == http.StatusOK || unplugged.Missing || !strings.Contains(raw, "重新连接原磁盘") {
		t.Fatal("a missing parent was treated as deleted storage", code, raw)
	}
}
