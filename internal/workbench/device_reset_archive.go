package workbench

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/containerenv"
	"github.com/Lee-xeo/Claude-Cage/internal/durable"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/hostbridge"
	"github.com/lima-vm/lima/v2/pkg/guestidentity"
)

func checkArchiveSources(dirs, files []string) (map[string]bool, error) {
	present := make(map[string]bool)
	check := func(path string, directory bool) error {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if directory && info.Mode().Type() != os.ModeDir || !directory && !info.Mode().IsRegular() {
			return fmt.Errorf("待归档项目类型异常：%s", filepath.Base(path))
		}
		present[path] = true
		return nil
	}
	for _, path := range dirs {
		if err := check(path, true); err != nil {
			return nil, err
		}
	}
	for _, path := range files {
		if err := check(path, false); err != nil {
			return nil, err
		}
	}
	return present, nil
}

// publishArchiveIntent runs under the profile's archive history lock. Payload
// moves start only after the final name contains a durable staging manifest.
func (s *Server) publishArchiveIntent(m deviceResetArchive) (string, error) {
	root := s.deviceResetArchivesRoot()
	if err := host.EnsureSecretDir(root); err != nil {
		return "", err
	}
	if err := durable.SyncDir(filepath.Dir(root)); err != nil {
		return "", err
	}
	final := filepath.Join(root, m.ID)
	if _, err := os.Lstat(final); !os.IsNotExist(err) {
		return "", errors.Join(errors.New("归档目录标识已被占用或无法确认"), err)
	}
	stage := filepath.Join(root, ".stage-"+m.ID)
	if err := os.Mkdir(stage, 0700); err != nil {
		return "", err
	}
	dir := stage
	err := saveArchiveManifest(stage, m)
	if err == nil {
		err = os.Rename(stage, final)
		if err == nil {
			dir = final
			err = durable.SyncDir(root)
		}
	}
	if err != nil {
		// This invocation has not moved any payload. Never recursively remove
		// the directory, even if an unexpected entry appeared after creation.
		return "", errors.Join(err, removeArchiveIntent(dir))
	}
	return final, nil
}

func removeArchiveIntent(dir string) error {
	if err := os.Remove(filepath.Join(dir, "manifest.json")); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Remove(dir); err != nil {
		return err
	}
	return durable.SyncDir(filepath.Dir(dir))
}

// A root handle survives verification of the storage anchor. Cleanup mutates
// only entries of that same pinned archive root, under .desktop-history.lock.
func (s *Server) cleanArchiveInitializations(ctx context.Context, only string) error {
	var root *os.Root
	err := withHostArchiveRoot(s.profile, func(r *os.Root) (e error) {
		if r != nil {
			root, e = r.OpenRoot(".")
		}
		return e
	})
	if root != nil {
		defer root.Close()
	}
	if err != nil || root == nil {
		return err
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, item := range entries {
		name := item.Name()
		id := strings.TrimPrefix(name, ".stage-")
		if !deviceResetIDPattern.MatchString(id) || only != "" && only != id {
			continue
		}
		err := s.cleanArchiveInitialization(ctx, root, name, id)
		if err != nil && only != "" {
			return err
		}
		if err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return nil
}

func (s *Server) cleanArchiveInitialization(ctx context.Context, root *os.Root, name, id string) error {
	entry, err := root.Lstat(name)
	if err != nil || entry.Mode().Type() != os.ModeDir {
		return errors.Join(errors.New("归档目录身份未确认"), err)
	}
	child, err := root.OpenRoot(name)
	if err != nil {
		return err
	}
	defer child.Close()
	dirStat, err := child.Stat(".")
	if err != nil || !os.SameFile(entry, dirStat) {
		return errors.Join(errors.New("归档目录身份已变化"), err)
	}
	items, err := fs.ReadDir(child.FS(), ".")
	if err != nil {
		return err
	}
	if name == id && len(items) > 0 {
		return nil // Published entries with any content belong to readHostArchive.
	}
	// Validate the entire set before unlinking even a single metadata file.
	metadata := make(map[string]os.FileInfo, len(items))
	containerIntent := false
	for _, item := range items {
		n := item.Name()
		if n != "manifest.json" && n != ".tmp" && !strings.HasPrefix(n, ".cage-private-") {
			return errors.New("暂存归档含有待核查载荷")
		}
		st, err := child.Lstat(n)
		if err != nil || !st.Mode().IsRegular() {
			return errors.Join(errors.New("暂存归档元数据身份无效"), err)
		}
		raw, _, err := hostbridge.ReadPluginFile(child, n, accountRecordLimit)
		if err != nil {
			return err
		}
		if n == "manifest.json" || len(raw) != 0 {
			var m deviceResetArchive
			if !decodeArchiveReceipt(raw, &m) || validateArchiveManifest(m, id) != nil || m.State != "staging" ||
				m.HasInstance || m.HasBaseTemplate || m.HasBaseVersion || m.HasBaseBuiltBy || m.HasGuestProfile || m.Bytes != 0 {
				return errors.New("暂存归档清单无法确认零载荷")
			}
			containerIntent = containerIntent || m.RuntimeKind == "container"
		}
		metadata[n] = st
	}
	if containerIntent || containerenv.Configured(s.profile) {
		env, err := containerenv.Load(s.profile)
		if err != nil {
			return err
		}
		if err := checkVacantArchive(ctx, env, id); err != nil {
			return err
		}
	}
	for n, st := range metadata {
		now, err := child.Lstat(n)
		if err != nil || !os.SameFile(st, now) || st.Size() != now.Size() || !st.ModTime().Equal(now.ModTime()) {
			return errors.Join(errors.New("暂存归档元数据已变化"), err)
		}
		if err = child.Remove(n); err != nil {
			return err
		}
	}
	now, err := root.Lstat(name)
	if err != nil || !os.SameFile(now, entry) {
		return errors.Join(errors.New("归档目录身份已变化"), err)
	}
	child.Close()
	if err := root.Remove(name); err != nil {
		return err
	}
	return durable.SyncDir(root.Name())
}

type archiveContainerRuntime interface {
	State(context.Context) (containerenv.State, error)
	CurrentIdentity(context.Context) (*guestidentity.Identity, error)
	ArchiveContainerID(context.Context, string) (string, error)
	ArchiveCurrentIf(context.Context, string, string) (string, error)
	RestoreIntoVacantName(context.Context, string, string) error
	StopIfCurrent(context.Context, string) error
	WithArchiveSwap(context.Context, string, string, string, string, func(recheck func() error) error) error
}

func checkVacantArchive(ctx context.Context, env archiveContainerRuntime, id string) error {
	archive, err := env.ArchiveContainerID(ctx, id)
	if err != nil {
		return err
	}
	if archive != "" {
		return errors.New("同名归档容器已存在，已保留归档")
	}
	return nil
}

// Stop the exact outgoing instance. The same ID is checked again before the swap.
func (s *Server) stopForArchiveRestore(ctx context.Context, m deviceResetArchive) (string, error) {
	if m.RuntimeKind != "container" {
		return "", s.hookStopEnv()
	}
	if err := requireBoundContainerArchive(m); err != nil {
		return "", err
	}
	env, err := containerenv.Load(s.profile)
	if err != nil {
		return "", err
	}
	target, err := env.ArchiveContainerID(ctx, m.ID)
	if err != nil || target != m.ContainerEngineID {
		return "", errors.Join(errors.New("待恢复容器身份未确认，当前环境已保留"), err)
	}
	current, err := env.State(ctx)
	if err != nil {
		return "", err
	}
	if current.Exists && (current.ContainerID == "" || current.ContainerID == target) {
		return "", errors.New("活动容器身份未确认")
	}
	if s.deviceReset.stopEnv != nil {
		err = s.deviceReset.stopEnv()
	} else if current.Exists {
		err = env.StopIfCurrent(ctx, current.ContainerID)
	}
	if err != nil {
		return "", err
	}
	s.disconnectEnvironmentClients()
	s.desktopStatus.invalidate()
	return current.ContainerID, nil
}

func (s *Server) swapContainerArchive(ctx context.Context, env archiveContainerRuntime, m, stamp deviceResetArchive, swapID, expectedActive string) error {
	if err := requireBoundContainerArchive(m); err != nil {
		return err
	}
	current, err := env.State(ctx)
	if err != nil {
		return err
	}
	if current.Running || current.Exists != (expectedActive != "") || current.ContainerID != expectedActive {
		return errors.New("待暂存容器身份或停机状态未确认")
	}
	identity, err := env.CurrentIdentity(ctx)
	if err != nil {
		return err
	}
	targetID, err := env.ArchiveContainerID(ctx, m.ID)
	if err != nil || (targetID == "") != (m.ContainerArchiveID == "") || targetID != "" && targetID == current.ContainerID ||
		m.ContainerEngineID != targetID {
		return errors.Join(errors.New("待恢复容器身份未确认"), err)
	}
	if err = checkVacantArchive(ctx, env, swapID); err != nil {
		return err
	}
	swap := stamp
	swap.ID, swap.State, swap.CreatedAt, swap.RuntimeKind = swapID, "staging", time.Now().Unix(), "container"
	if current.Exists {
		swap.ContainerArchiveID = swapID
		swap.ContainerEngineID = current.ContainerID
	}
	if identity != nil {
		swap.PreviousHostname = identity.Hostname
	}
	activeProfile := filepath.Join(s.profile, guestprofile.Filename)
	if _, err := checkArchiveSources(nil, []string{activeProfile}); err != nil {
		return err
	}
	if err := s.armArchiveKeyrings(m); err != nil {
		return err
	}
	swapDir, err := s.publishArchiveIntent(swap)
	if err != nil {
		return err
	}
	srcDir := filepath.Join(s.deviceResetArchivesRoot(), m.ID)
	savedProfile := filepath.Join(swapDir, "guest-profile.json")
	targetProfile := filepath.Join(srcDir, "guest-profile.json")
	swap.HasGuestProfile, err = moveIfExists(activeProfile, savedProfile)
	if err != nil {
		return errors.Join(err, removeArchiveIntent(swapDir))
	}
	movedTargetProfile := false
	undo := func(cause error) error {
		back, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		cur, err := env.State(back)
		if err != nil {
			return errors.Join(cause, err)
		}
		if targetID != "" && cur.Exists && cur.ContainerID == targetID {
			if cur.Running {
				if err := env.StopIfCurrent(back, targetID); err != nil {
					return errors.Join(cause, err)
				}
			}
			if _, err = env.ArchiveCurrentIf(back, m.ContainerArchiveID, targetID); err != nil {
				return errors.Join(cause, fmt.Errorf("待恢复容器未能安全归档，已保留两侧现场：%w", err))
			}
			cur = containerenv.State{}
		}
		if cur.Exists && (!current.Exists || cur.ContainerID != current.ContainerID) {
			return errors.Join(cause, errors.New("活动容器身份已变化，已保留两侧归档"))
		}
		restoredID, err := env.ArchiveContainerID(back, m.ID)
		if err != nil || restoredID != targetID {
			return errors.Join(cause, errors.New("待恢复容器尚未归回原名，已保留两侧现场"), err)
		}
		if !cur.Exists && current.Exists {
			if err = env.RestoreIntoVacantName(back, swapID, current.ContainerID); err != nil {
				return errors.Join(cause, err)
			}
		}
		// Compensation has the reverse name bindings. Verify them under the
		// same engine lock before publishing restored files and clearing intent.
		restoreErr := env.WithArchiveSwap(back, swapID, m.ID, current.ContainerID, targetID, func(recheck func() error) error {
			if movedTargetProfile {
				if err := movePath(activeProfile, targetProfile); err != nil {
					return err
				}
				if err := durable.SyncDir(srcDir); err != nil {
					return err
				}
			}
			if swap.HasGuestProfile {
				if err := movePath(savedProfile, activeProfile); err != nil {
					return err
				}
			}
			if err := durable.SyncDir(s.profile); err != nil {
				return err
			}
			if err := recheck(); err != nil {
				return err
			}
			return removeArchiveIntent(swapDir)
		})
		return errors.Join(cause, restoreErr)
	}
	if current.Exists {
		if _, err = env.ArchiveCurrentIf(ctx, swapID, current.ContainerID); err != nil {
			return undo(err)
		}
	}
	if targetID != "" {
		if err = env.RestoreIntoVacantName(ctx, m.ContainerArchiveID, targetID); err != nil {
			return undo(err)
		}
	} else if active, err := env.State(ctx); err != nil || active.Exists {
		return undo(errors.Join(errors.New("活动容器名尚未确认空置"), err))
	}
	if m.HasGuestProfile {
		if err = movePath(targetProfile, activeProfile); err != nil {
			return undo(err)
		}
		movedTargetProfile = true
	}
	if swap.HasGuestProfile || movedTargetProfile {
		if err = durable.SyncDir(s.profile); err != nil {
			return undo(err)
		}
	}
	if !current.Exists && swap.HasGuestProfile {
		p, err := guestprofile.Load(swapDir)
		if err != nil || p == nil {
			return undo(errors.Join(errors.New("待归档的客机配置无效"), err))
		}
		if stamp.KeyGeneration != "" {
			swap.InventoryVersion, swap.CleanKeyrings, swap.LegacyScopes = 2, true, nil
		}
		swap.Bytes = s.measureDirBytes(swapDir)
	}
	var startErr error
	if targetID != "" {
		if err := env.WithArchiveSwap(ctx, m.ID, swapID, targetID, current.ContainerID, nil); err != nil {
			return err
		}
		s.setMessage("正在启动恢复后的容器…")
		if s.deviceReset.startEnv != nil {
			startErr = s.deviceReset.startEnv(false)
		} else {
			startErr = s.startEnvironmentForContainer(false, false, &containerenv.RebuildTarget{
				ActiveID: targetID, OldID: current.ContainerID, ArchiveID: swapID, SwapSource: m.ID,
			})
		}
		var networkErr networkCheckError
		if startErr != nil && !errors.As(startErr, &networkErr) {
			s.disconnectEnvironmentClients()
			return undo(startErr)
		}
	}
	// Keep the source and its retirement veto until the final identity checks.
	commitErr := env.WithArchiveSwap(ctx, m.ID, swapID, targetID, current.ContainerID, func(recheck func() error) error {
		if current.Exists || swap.HasGuestProfile {
			swap.State = "ready"
			if err := saveArchiveManifest(swapDir, swap); err != nil {
				return err
			}
		}
		// The host manifest write may take time. An external engine client
		// does not participate in our lock, so check again before consuming
		// the source. Keep diagnostic evidence on both sides on conflict.
		if err := recheck(); err != nil {
			swap.State = "staging"
			return errors.Join(err, saveArchiveManifest(swapDir, swap))
		}
		if !current.Exists && !swap.HasGuestProfile {
			if err := removeArchiveIntent(swapDir); err != nil {
				return err
			}
		}
		return removeArchiveIntent(srcDir)
	})
	if commitErr != nil && targetID != "" {
		s.disconnectEnvironmentClients()
	}
	return errors.Join(startErr, commitErr)
}

func requireBoundContainerArchive(m deviceResetArchive) error {
	if m.RuntimeKind == "container" && m.ContainerArchiveID != "" && m.ContainerEngineID == "" {
		return errors.New("旧容器归档缺少原始引擎 ID。请从可信的宿主备份核对原始容器身份并保全文件系统。归档与迁移凭据已保留")
	}
	return nil
}
