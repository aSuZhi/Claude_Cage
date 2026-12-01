package containerenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/lima-vm/lima/v2/pkg/guestidentity"
)

var archiveIDPattern = regexp.MustCompile(`^[0-9a-f]{8,32}$`)

func (r *Runtime) archiveContainerName(archiveID string) (string, error) {
	if !archiveIDPattern.MatchString(archiveID) {
		return "", errors.New("归档标识无效")
	}
	return r.Name() + "-archive-" + archiveID, nil
}

// CurrentIdentity returns the persisted guest identity of the current container.
func (r *Runtime) CurrentIdentity(ctx context.Context) (*guestidentity.Identity, error) {
	container, err := r.inspectContainer(ctx)
	if err != nil {
		return nil, err
	}
	if container == nil {
		return nil, nil
	}
	return containerIdentity(container)
}

// ArchiveCurrent stops nothing itself: the caller must stop the container first.
// It renames the stopped container to an isolated archive name so a fresh
// container can be created without losing rollback ability.
func (r *Runtime) ArchiveCurrent(ctx context.Context, archiveID string) (string, error) {
	return r.ArchiveCurrentIf(ctx, archiveID, "")
}

// ArchiveCurrentIf pins the active container ID while holding the lifecycle lock.
func (r *Runtime) ArchiveCurrentIf(ctx context.Context, archiveID, expectedID string) (string, error) {
	target, err := r.archiveContainerName(archiveID)
	if err != nil {
		return "", err
	}
	unlock, err := lockRuntime(ctx, filepath.Join(r.InstanceDir(), "lifecycle.lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	container, err := r.inspectContainer(ctx)
	if err != nil {
		return "", err
	}
	if container == nil {
		return "", errors.New("当前没有可归档的容器环境")
	}
	if container.State.Running {
		return "", errors.New("请先停止当前容器环境后再执行换机")
	}
	if strings.TrimPrefix(container.Name, "/") != r.Name() || container.ID == "" || expectedID != "" && container.ID != expectedID {
		return "", errors.New("当前容器身份已变化")
	}
	if _, err := r.output(ctx, "rename", container.ID, target); err != nil {
		return "", fmt.Errorf("归档旧容器失败：%w", err)
	}
	_ = os.Remove(filepath.Join(r.InstanceDir(), "known_hosts"))
	return target, nil
}

// ArchiveContainerID returns the immutable engine ID of a stopped archive, or
// an empty string if the archive does not exist.
func (r *Runtime) ArchiveContainerID(ctx context.Context, archiveID string) (string, error) {
	name, err := r.archiveContainerName(archiveID)
	if err != nil {
		return "", err
	}
	c, err := r.inspectNamed(ctx, name)
	if err != nil || c == nil {
		return "", err
	}
	if c.State.Running {
		return "", errors.New("旧容器归档仍在运行")
	}
	return c.ID, nil
}

// RestoreIntoVacantName is used for a swap. It cannot displace any container.
func (r *Runtime) RestoreIntoVacantName(ctx context.Context, archiveID, targetID string) error {
	return r.RestoreArchiveReplacing(ctx, archiveID, targetID, "")
}

// RestoreArchiveReplacing may replace only the stopped container whose ID
// the caller obtained from its own successful engine create.
func (r *Runtime) RestoreArchiveReplacing(ctx context.Context, archiveID, targetID, createdID string) error {
	if targetID == "" {
		return errors.New("缺少归档容器身份")
	}
	source, err := r.archiveContainerName(archiveID)
	if err != nil {
		return err
	}
	unlock, err := lockRuntime(ctx, filepath.Join(r.InstanceDir(), "lifecycle.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	if err = restoreStoppedArchive(ctx, r, source, r.Name(), targetID, createdID); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(r.InstanceDir(), "known_hosts"))
	return nil
}

type restoreEngine interface {
	inspectNamed(context.Context, string) (*engineContainer, error)
	inspectContainer(context.Context) (*engineContainer, error)
	output(context.Context, ...string) ([]byte, error)
	recordStorage(context.Context, string) error
}

// Called under lifecycle.lock. Both names are verified before the first rename.
func restoreStoppedArchive(ctx context.Context, engine restoreEngine, source, active, expectedID, createdID string) error {
	archived, err := engine.inspectNamed(ctx, source)
	if err != nil {
		return err
	}
	if archived == nil || expectedID == "" || archived.ID != expectedID {
		return errors.New("未找到对应身份的旧容器归档")
	}
	if archived.State.Running {
		return errors.New("旧容器归档仍在运行，无法直接回滚")
	}
	current, err := engine.inspectContainer(ctx)
	if err != nil {
		return err
	}
	// The reserved name belongs to the archive namespace, so the temporarily
	// displaced container is never selected as an active instance.
	displaced := source + "-displaced"
	if current != nil {
		if createdID == "" || current.ID != createdID || current.ID == archived.ID || strings.TrimPrefix(current.Name, "/") != active {
			return errors.New("活动容器身份与预检不一致，已保留归档")
		}
		if current.State.Running {
			return errors.New("请先停止当前容器后再回滚旧环境")
		}
	}
	rollback := func(cause error) error {
		back, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		holder, err := engine.inspectNamed(back, active)
		if err == nil && holder != nil {
			if holder.ID != archived.ID || holder.State.Running {
				err = errors.New("活动名已被其他容器占用")
			} else {
				_, err = engine.output(back, "rename", archived.ID, source)
			}
		}
		if err == nil && current != nil {
			prior, e := engine.inspectNamed(back, displaced)
			if e != nil || prior == nil || prior.ID != current.ID || prior.State.Running {
				err = errors.Join(errors.New("暂存容器身份未确认"), e)
			} else if _, err = engine.output(back, "rename", current.ID, active); err == nil {
				err = engine.recordStorage(back, current.ID)
			}
		}
		if err != nil {
			return errors.Join(cause, fmt.Errorf("容器回滚尚未确认，已保留文件系统：%w", err))
		}
		return cause
	}
	if current != nil {
		if _, err := engine.output(ctx, "rename", current.ID, displaced); err != nil {
			// The engine may have renamed the container before its client lost
			// the reply. Compensate only when its exact ID is at the saved name.
			back, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			prior, e := engine.inspectNamed(back, displaced)
			if e == nil && prior != nil && prior.ID == current.ID {
				return rollback(err)
			}
			return errors.Join(fmt.Errorf("保留当前容器失败：%w", err), e)
		}
	}
	if _, err := engine.output(ctx, "rename", archived.ID, active); err != nil {
		return rollback(err)
	}
	holder, err := engine.inspectContainer(ctx)
	if err != nil || holder == nil || holder.ID != archived.ID || strings.TrimPrefix(holder.Name, "/") != active || holder.State.Running {
		return rollback(errors.Join(errors.New("恢复后的活动容器身份未确认"), err))
	}
	if err = engine.recordStorage(ctx, archived.ID); err != nil {
		return rollback(err)
	}
	if current != nil {
		prior, err := engine.inspectNamed(ctx, displaced)
		if err != nil || prior == nil || prior.ID != current.ID || prior.State.Running {
			return errors.Join(errors.New("已恢复归档；待清理容器身份未确认"), err)
		}
		_, err = engine.output(ctx, "rm", "--", createdID)
		return err
	}
	return nil
}

// WithRebuildPair verifies both names under lifecycle.lock. A reversible
// rebuild publishes its ready manifest before releasing the same lock.
func (r *Runtime) WithRebuildPair(ctx context.Context, archiveID, oldID, newID string, publish func() error) error {
	if newID == "" {
		return errors.New("缺少本次新建容器身份")
	}
	return r.withCheckedArchive(ctx, archiveID, oldID, newID, func(string) error {
		if publish != nil {
			return publish()
		}
		return nil
	})
}

// DeleteArchiveIf accepts an absent archive only for an explicit deletion.
// A rebuild must prove both immutable IDs before removing the original.
func (r *Runtime) DeleteArchiveIf(ctx context.Context, archiveID, oldID, newID string) error {
	return r.withCheckedArchive(ctx, archiveID, oldID, newID, func(id string) error {
		_, err := r.output(ctx, "rm", "--", id)
		return err
	})
}

func (r *Runtime) withCheckedArchive(ctx context.Context, archiveID, oldID, newID string, commit func(string) error) error {
	target, err := r.archiveContainerName(archiveID)
	if err != nil {
		return err
	}
	unlock, err := lockRuntime(ctx, filepath.Join(r.InstanceDir(), "lifecycle.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	return r.commitCheckedArchive(ctx, target, oldID, newID, commit)
}

// Called with the lifecycle lock held.
func (r *Runtime) commitCheckedArchive(ctx context.Context, target, oldID, newID string, commit func(string) error) error {
	if newID != "" {
		if oldID == "" || oldID == newID {
			return errors.New("新旧容器身份未确认")
		}
		active, err := r.inspectNamed(ctx, r.Name())
		if err != nil {
			return err
		}
		if active == nil || active.ID != newID {
			return errors.New("活动容器与本次新建容器身份不符，已保留归档")
		}
	}
	archived, err := r.inspectNamed(ctx, target)
	if err != nil {
		return err
	}
	if archived == nil {
		if newID != "" {
			return errors.New("本次归档容器缺失，已保留归档记录")
		}
		return nil
	}
	if oldID != "" && archived.ID != oldID {
		return errors.New("归档容器身份已变化，已保留归档")
	}
	if archived.State.Running {
		return errors.New("归档容器仍在运行，已保留归档")
	}
	return commit(archived.ID)
}

// PrepareFresh creates a brand-new stopped container using the supplied
// validated profile and guest identity. Used by L3 clean rebuild after the
// previous container has been archived.
func (r *Runtime) PrepareFresh(ctx context.Context, profile *guestprofile.Profile, identity *guestidentity.Identity, log io.Writer) (string, error) {
	if err := profile.Validate(); err != nil {
		return "", err
	}
	if err := identity.Validate(); err != nil {
		return "", err
	}
	if err := host.EnsurePrivateDir(r.InstanceDir()); err != nil {
		return "", err
	}
	unlock, err := lockRuntime(ctx, filepath.Join(r.InstanceDir(), "lifecycle.lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	rootless, err := r.rootlessEngine(ctx)
	if err != nil {
		return "", err
	}
	if !rootless {
		return "", errors.New("Cage 只允许使用独立 rootless 容器引擎")
	}
	if err := r.ensureResourceSlice(ctx); err != nil {
		return "", err
	}
	if existing, err := r.inspectContainer(ctx); err != nil {
		return "", err
	} else if existing != nil {
		return "", errors.New("当前容器仍存在，请先归档后再重建")
	}
	for _, device := range []string{"/dev/fuse", "/dev/net/tun"} {
		info, err := os.Stat(device)
		if err != nil || info.Mode()&os.ModeDevice == 0 {
			return "", fmt.Errorf("服务器缺少容器所需设备 %s", device)
		}
	}
	image, err := r.output(ctx, "image", "inspect", "--format", "{{.Id}}", r.config.Image)
	if err != nil {
		return "", errors.New("指定的固定容器基础镜像尚未安装，请先完成服务器部署")
	}
	if !imageIDPattern.MatchString(strings.TrimSpace(string(image))) {
		return "", errors.New("容器基础镜像没有有效 SHA-256 标识")
	}
	if err := guestprofile.Replace(r.profile, profile); err != nil {
		return "", err
	}
	copyID := *identity
	copyID.Hostname = profile.Hostname
	if err := copyID.Validate(); err != nil {
		return "", err
	}
	id, err := r.createStopped(ctx, &copyID)
	if err == nil && log != nil {
		fmt.Fprintln(log, "Fresh Cage container prepared with a new identity.")
	}
	return id, err
}

func (r *Runtime) inspectNamed(ctx context.Context, name string) (*engineContainer, error) {
	output, err := r.output(ctx, "container", "inspect", name)
	if err != nil {
		text := strings.ToLower(err.Error())
		var exit *exec.ExitError
		if errors.As(err, &exit) && (strings.Contains(text, "no such container") || strings.Contains(text, "no such object") ||
			strings.Contains(text, "no container with name or id") && strings.Contains(text, " found")) {
			return nil, nil
		}
		return nil, err
	}
	var found []engineContainer
	if json.Unmarshal(output, &found) != nil || len(found) != 1 || found[0].ID == "" || strings.TrimPrefix(found[0].Name, "/") != name || found[0].Config.Labels[profileLabel] != r.identity {
		return nil, errors.New("容器归档与当前 Cage 配置不匹配")
	}
	return &found[0], nil
}
