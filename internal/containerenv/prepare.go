package containerenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/lima-vm/lima/v2/pkg/guestidentity"
)

// Docker supplies a read-only cgroup mount. In the container's private cgroup
// and user namespaces, mount cgroup2 afresh so systemd sees only its delegated
// subtree. No host filesystem is bound into the container.
const dockerInit = `set -eu
umount /sys/fs/cgroup
mount -t cgroup2 none /sys/fs/cgroup
exec /sbin/init
`

func (r *Runtime) createArguments(identity *guestidentity.Identity) []string {
	data, _ := json.Marshal(identity)
	args := []string{"create", "--name", r.Name(), "--label", profileLabel + "=" + r.identity, "--network", "none", "--cgroupns", "private", "--cgroup-parent", r.resourceSlice(), "--ipc", "private", "--label", guestIdentityLabel + "=" + string(data), "--hostname", identity.Hostname, "--add-host", identity.Hostname + ":127.0.1.1", "--env", "container_uuid=" + identity.UUID, "--cpus", strconv.Itoa(r.config.CPUs), "--memory", strconv.FormatInt(r.config.MemoryBytes, 10), "--pids-limit", strconv.Itoa(PIDLimit), "--device", "/dev/fuse", "--device", "/dev/net/tun", "--cap-add", "SYS_ADMIN", "--cap-add", "NET_ADMIN", "--tmpfs", "/run", "--tmpfs", "/tmp", "--stop-signal", "SIGRTMIN+3", "--stop-timeout", "30"}
	if r.config.Engine == "podman" {
		return append(args, "--http-proxy=false", "--systemd", "always", "--pull", "never", "--entrypoint", "/sbin/init", r.config.Image)
	}
	return append(args, "--pull", "never", "--entrypoint", "/bin/sh", r.config.Image, "-c", dockerInit)
}

// Prepare creates one stopped, persistent container from a locally available
// pinned image. It never pulls an image, removes a container, or rebuilds an
// existing writable layer. Guest tooling is installed over the guarded SSH
// maintenance path after Start establishes the network and protected share.
func (r *Runtime) Prepare(ctx context.Context, log io.Writer) error {
	if err := host.EnsurePrivateDir(r.InstanceDir()); err != nil {
		return err
	}
	unlock, err := lockRuntime(ctx, filepath.Join(r.InstanceDir(), "lifecycle.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	rootless, err := r.rootlessEngine(ctx)
	if err != nil {
		return err
	}
	if !rootless {
		return errors.New("Cage 只允许使用独立 rootless 容器引擎")
	}
	if err := r.ensureResourceSlice(ctx); err != nil {
		return err
	}
	container, err := r.inspectContainer(ctx)
	if err != nil {
		return err
	}
	if container != nil {
		if err := checkContainerConfiguration(container); err != nil {
			return err
		}
		if container.HostConfig.CgroupParent != r.resourceSlice() {
			return errors.New("已有容器缺少宿主资源边界；未重建或删除原数据")
		}
		if r.rebuild != nil {
			return r.checkRebuildStart(ctx)
		}
		return r.recordStorage(ctx, container.ID)
	}
	for _, device := range []string{"/dev/fuse", "/dev/net/tun"} {
		info, err := os.Stat(device)
		if err != nil || info.Mode()&os.ModeDevice == 0 {
			return fmt.Errorf("服务器缺少容器所需设备 %s", device)
		}
	}
	image, err := r.output(ctx, "image", "inspect", "--format", "{{.Id}}", r.config.Image)
	if err != nil {
		return errors.New("指定的固定容器基础镜像尚未安装，请先完成服务器部署")
	}
	if !imageIDPattern.MatchString(strings.TrimSpace(string(image))) {
		return errors.New("容器基础镜像没有有效 SHA-256 标识")
	}
	identity, err := guestidentity.New()
	if err != nil {
		return err
	}
	profile, err := guestprofile.Create(r.profile, guestprofile.Options{})
	if err != nil {
		return err
	}
	identity.Hostname = profile.Hostname
	if err := identity.Validate(); err != nil {
		return err
	}
	if _, err := r.createStopped(ctx, identity); err != nil {
		return err
	}
	if log != nil {
		fmt.Fprintln(log, "Cage container prepared with a persistent filesystem and no default network.")
	}
	return nil
}

// The engine's create receipt identifies the new filesystem, even if a later
// inspection or the storage.json commit fails. A name lookup cannot supply it.
func (r *Runtime) createStopped(ctx context.Context, identity *guestidentity.Identity) (string, error) {
	receipt, err := r.output(ctx, r.createArguments(identity)...)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(receipt))
	if len(id) != 64 || strings.Trim(id, "0123456789abcdef") != "" {
		return "", errors.New("容器引擎未返回完整的新建容器 ID")
	}
	container, err := r.inspectContainer(ctx)
	if err != nil {
		return id, err
	}
	if container == nil || container.ID != id || strings.TrimPrefix(container.Name, "/") != r.Name() {
		return id, errors.New("活动容器与本次新建容器的身份不一致")
	}
	if err := checkCreatedContainer(container, identity); err != nil {
		return id, err
	}
	return id, r.recordStorage(ctx, id)
}

func (r *Runtime) recordStorage(ctx context.Context, containerID string) error {
	path, err := r.StoragePath(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]string{"engine": r.config.Engine, "container_id": containerID, "storage_path": path})
	if err != nil {
		return err
	}
	return host.ReplacePrivate(filepath.Join(r.InstanceDir(), "storage.json"), raw, nil)
}

func (r *Runtime) checkRebuildStart(ctx context.Context) error {
	if source := r.rebuild.SwapSource; source != "" {
		id, err := r.ArchiveContainerID(ctx, source)
		if err != nil || id != "" {
			return errors.Join(errors.New("原归档名已变化，已停止启动"), err)
		}
	}
	archivedID, err := r.ArchiveContainerID(ctx, r.rebuild.ArchiveID)
	if err != nil || archivedID != r.rebuild.OldID {
		return errors.Join(errors.New("归档容器与本次重建身份不符"), err)
	}
	raw, err := host.ReadPrivateBytes(filepath.Join(r.InstanceDir(), "storage.json"), 64<<10)
	if err != nil {
		return err
	}
	var record struct {
		ContainerID string `json:"container_id"`
		Engine      string `json:"engine"`
	}
	if json.Unmarshal(raw, &record) != nil || record.ContainerID != r.rebuild.ActiveID || record.Engine != r.config.Engine {
		return errors.New("容器存储记录与本次新建容器身份不符")
	}
	return nil
}
