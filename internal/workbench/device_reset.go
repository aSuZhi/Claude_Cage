package workbench

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"al.essio.dev/pkg/shellescape"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/containerenv"
	"github.com/Lee-xeo/Claude-Cage/internal/diagnostics"
	"github.com/Lee-xeo/Claude-Cage/internal/durable"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/hostbridge"
	"github.com/Lee-xeo/Claude-Cage/internal/vm"
	"github.com/Lee-xeo/Claude-Cage/internal/vmname"
	"github.com/lima-vm/lima/v2/pkg/guestidentity"
)

//go:embed device_reset.py
var deviceResetSource string

//go:embed device_reset_files.py
var deviceResetFiles string

// The controller supplies these helpers as immutable code through cage-control.
var deviceResetScript = deviceResetFiles + "\nWRITER_CHECK = " + strconv.Quote(desktopKeyringUsers) + "\n" + deviceResetSource

var deviceResetIDPattern = regexp.MustCompile(`^[0-9a-f]{8,32}$`)

type deviceResetSummary struct {
	Hostname              string `json:"hostname,omitempty"`
	MACSuffix             string `json:"mac_suffix,omitempty"`
	UUIDPrefix            string `json:"uuid_prefix,omitempty"`
	MachineIDPrefix       string `json:"machine_id_prefix,omitempty"`
	SystemSerialSuffix    string `json:"system_serial_suffix,omitempty"`
	Username              string `json:"username,omitempty"`
	BrowserUsername       string `json:"browser_username,omitempty"`
	AudioDescription      string `json:"audio_description,omitempty"`
	DisplaySize           string `json:"display_size,omitempty"`
	BrowserSize           string `json:"browser_size,omitempty"`
	RuntimeKind           string `json:"runtime_kind,omitempty"`
	SMBIOSSupported       bool   `json:"smbios_supported"`
	VZIdentifierSupported bool   `json:"vz_identifier_supported"`
}

type deviceResetTarget struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	AffectsIdentity bool   `json:"affects_identity"`
	DefaultSelected bool   `json:"default_selected"`
	Present         bool   `json:"present"`
	Bytes           int64  `json:"bytes"`
	Files           int    `json:"files"`
}

type deviceResetBatch struct {
	ID               string   `json:"id"`
	CreatedAt        int64    `json:"created_at"`
	Count            int      `json:"count"`
	ItemIDs          []string `json:"item_ids,omitempty"`
	Bytes            int64    `json:"bytes"`
	PreviousHostname string   `json:"previous_hostname,omitempty"`
}

type deviceResetArchive struct {
	DiagnosticError     string                `json:"diagnostic_error,omitempty"`
	InventoryVersion    int                   `json:"inventory_version,omitempty"`
	KeyGeneration       string                `json:"key_generation,omitempty"`
	CleanKeyrings       bool                  `json:"clean_keyrings,omitempty"`
	LegacyScopes        []string              `json:"legacy_scopes,omitempty"`
	ID                  string                `json:"id"`
	State               string                `json:"state"`
	CreatedAt           int64                 `json:"created_at"`
	RuntimeKind         string                `json:"runtime_kind"`
	PreviousHostname    string                `json:"previous_hostname,omitempty"`
	PreviousUsername    string                `json:"previous_username,omitempty"`
	Bytes               int64                 `json:"bytes"`
	InstanceName        string                `json:"instance_name,omitempty"`
	HasInstance         bool                  `json:"has_instance,omitempty"`
	HasBaseTemplate     bool                  `json:"has_base_template,omitempty"`
	HasBaseVersion      bool                  `json:"has_base_version,omitempty"`
	HasBaseBuiltBy      bool                  `json:"has_base_built_by,omitempty"`
	HasGuestProfile     bool                  `json:"has_guest_profile,omitempty"`
	ContainerArchiveID  string                `json:"container_archive_id,omitempty"`
	ContainerEngineID   string                `json:"container_engine_id,omitempty"`
	DeleteReplacementID string                `json:"delete_replacement_id,omitempty"`
	DeleteProfileHash   string                `json:"delete_profile_hash,omitempty"`
	PreviousProfile     *guestprofile.Profile `json:"previous_profile,omitempty"`
}

type deviceResetResult struct {
	Mode              string             `json:"mode"`
	CompletedAt       int64              `json:"completed_at"`
	Irreversible      bool               `json:"irreversible"`
	ArchiveID         string             `json:"archive_id,omitempty"`
	BatchID           string             `json:"batch_id,omitempty"`
	Before            deviceResetSummary `json:"before"`
	After             deviceResetSummary `json:"after"`
	CleanedItems      []string           `json:"cleaned_items"`
	SkippedItems      []string           `json:"skipped_items,omitempty"`
	VZIdentifierReset bool               `json:"vz_identifier_reset,omitempty"`
	SMBIOSRotated     bool               `json:"smbios_rotated,omitempty"`
	OSRotated         bool               `json:"os_rotated,omitempty"`
}

type deviceResetStatus struct {
	Supported         bool                      `json:"supported"`
	UnsupportedReason string                    `json:"unsupported_reason,omitempty"`
	RuntimeKind       string                    `json:"runtime_kind"`
	HostOS            string                    `json:"host_os"`
	Container         bool                      `json:"container"`
	VMRunning         bool                      `json:"vm_running"`
	Ready             bool                      `json:"ready"`
	LegacyProfile     bool                      `json:"legacy_profile"`
	Current           deviceResetSummary        `json:"current"`
	Targets           []deviceResetTarget       `json:"targets"`
	Protected         []string                  `json:"protected"`
	Archives          []deviceResetArchive      `json:"archives"`
	RecoveryBatches   []deviceResetBatch        `json:"recovery_batches"`
	LastResult        *deviceResetResult        `json:"last_result,omitempty"`
	AudioModels       []guestprofile.AudioModel `json:"audio_models"`
}

type guestResetInspectResponse struct {
	Version         int                 `json:"version"`
	Hostname        string              `json:"hostname"`
	MachineIDPrefix string              `json:"machine_id_prefix"`
	Items           []deviceResetTarget `json:"items"`
	Batches         []deviceResetBatch  `json:"batches"`
}

type guestResetActionResponse struct {
	Status          string `json:"status"`
	BatchID         string `json:"batch_id"`
	Irreversible    bool   `json:"irreversible"`
	OSRotated       bool   `json:"os_rotated"`
	Hostname        string `json:"hostname"`
	MachineIDPrefix string `json:"machine_id_prefix"`
	Outcomes        []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"outcomes"`
}

type deviceResetHooks struct {
	runGuestReset  func(context.Context, map[string]any) ([]byte, error)
	stopEnv        func() error
	startEnv       func(bool) error
	currentLima    func(context.Context, string) (vm.IdentityInfo, error)
	rotateLima     func(context.Context, string, *guestidentity.Identity) (*guestidentity.Identity, bool, error)
	archiveDirSize func(string) int64
}

func defaultDeviceResetTargets() []deviceResetTarget {
	return []deviceResetTarget{
		{
			ID:              "browser_profile",
			Title:           "浏览器完整资料与登录态",
			Description:     "Cookie、LocalStorage、IndexedDB、浏览器设备 ID（Local State）、历史与登录配置",
			AffectsIdentity: true,
			DefaultSelected: true,
		},
		{
			ID:              "claude_code",
			Title:           "Claude Code 登录与设备状态",
			Description:     "CLI 认证凭据、用户/设备标识与本地缓存",
			AffectsIdentity: true,
			DefaultSelected: true,
		},
		{
			ID:              "claude_desktop",
			Title:           "Claude Desktop 登录与应用数据",
			Description:     "桌面端 Cookie、存储、GPU 缓存与本地设备状态",
			AffectsIdentity: true,
			DefaultSelected: true,
		},
		{
			ID:              "editor_state",
			Title:           "内置编辑器状态与缓存",
			Description:     "工作区界面布局、最近打开记录与编辑器缓存（不影响项目文件）",
			AffectsIdentity: false,
			DefaultSelected: true,
		},
		{
			ID:              "system_traces",
			Title:           "终端历史与系统临时痕迹",
			Description:     "Shell 命令历史、临时状态与旧控制扩展目录",
			AffectsIdentity: false,
			DefaultSelected: true,
		},
	}
}

func validDeviceResetTarget(id string) bool {
	for _, t := range defaultDeviceResetTargets() {
		if t.ID == id {
			return true
		}
	}
	return false
}

func protectedDeviceResetItems() []string {
	return []string{
		"宿主机上所有项目文件夹（双向共享，绝不删除或修改）",
		"代理订阅、节点配置与出口规则",
		"密码库、收藏与 Cage 应用通用设置",
	}
}

func (s *Server) registerDeviceReset(mux *discoverableMux) {
	mux.HandleFunc("GET /api/environment/device-reset", s.deviceResetStatusHandler)
	mux.HandleFunc("POST /api/environment/device-reset/preview", s.deviceResetPreviewHandler)
	mux.HandleFunc("POST /api/environment/device-reset/execute", s.deviceResetExecuteHandler)
	mux.HandleFunc("POST /api/environment/device-reset/restore", s.deviceResetRestoreHandler)
	mux.HandleFunc("POST /api/environment/device-reset/delete-archive", s.deviceResetDeleteArchiveHandler)
	mux.HandleFunc("POST /api/environment/device-reset/bind-archive", s.bindLegacyArchive)
}

func (s *Server) deviceResetArchivesRoot() string {
	return filepath.Join(s.profile, "state", "device-reset-archives")
}

func (s *Server) deviceResetLastResultPath() string {
	return filepath.Join(s.profile, "state", "device-reset-last.json")
}

func (s *Server) deviceResetLimaHome() string {
	return filepath.Join(s.profile, "state", "lima")
}

func (s *Server) limaBackend() (*vm.Lima, error) {
	return vm.NewLima(s.deviceResetLimaHome(), filepath.Join(s.profile, "state"))
}

func (s *Server) hookCurrentLima(ctx context.Context, name string) (vm.IdentityInfo, error) {
	if s.deviceReset.currentLima != nil {
		return s.deviceReset.currentLima(ctx, name)
	}
	b, err := s.limaBackend()
	if err != nil {
		return vm.IdentityInfo{}, err
	}
	return b.CurrentIdentity(ctx, name)
}

func (s *Server) hookRotateLima(ctx context.Context, name string, next *guestidentity.Identity) (*guestidentity.Identity, bool, error) {
	if s.deviceReset.rotateLima != nil {
		return s.deviceReset.rotateLima(ctx, name, next)
	}
	b, err := s.limaBackend()
	if err != nil {
		return nil, false, err
	}
	return b.RotateIdentity(ctx, name, next)
}

func (s *Server) hookStopEnv() error {
	if s.deviceReset.stopEnv != nil {
		return s.deviceReset.stopEnv()
	}
	return s.stopEnvironment()
}

func (s *Server) hookStartEnv(syncTimezone bool) error {
	if s.deviceReset.startEnv != nil {
		return s.deviceReset.startEnv(syncTimezone)
	}
	return s.startEnvironment(syncTimezone)
}

func (s *Server) guestResetRPC(ctx context.Context, request map[string]any) ([]byte, error) {
	if s.deviceReset.runGuestReset != nil {
		return s.deviceReset.runGuestReset(ctx, request)
	}
	p, err := guestprofile.Load(s.profile)
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	// Stream the fixed helper separately from the JSON request. Windows SSH
	// cannot pass a program this size in a CreateProcess command line.
	const loader = "import sys; size=int(sys.argv.pop()); src=sys.stdin.buffer.read(size); exec(compile(src, '<cage-device-reset>', 'exec'))"
	python := []string{"sudo", "-n", "/usr/bin/env", "-C", "/", "/usr/bin/python3", "-I", "-c", loader, p.WorkHomePath(), p.BrowserHomePath(), strconv.Itoa(len(deviceResetScript))}
	out, _, err := s.link().QuickInput(ctx, "cd / && exec "+shellescape.QuoteCommand(python), append([]byte(deviceResetScript), input...), accountRecordLimit)
	return out, err
}

func macSuffix(mac string) string {
	parts := strings.Split(mac, ":")
	if len(parts) == 6 {
		return "..:" + parts[4] + ":" + parts[5]
	}
	return ""
}

func prefixOf(text string, n int) string {
	if len(text) < n {
		return text
	}
	return text[:n]
}

func suffixOf(text string, n int) string {
	if len(text) <= n {
		return text
	}
	return ".." + text[len(text)-n:]
}

func buildDeviceSummary(profile *guestprofile.Profile, id *guestidentity.Identity, runtimeKind, guestHostname, guestMachineIDPrefix string) deviceResetSummary {
	summary := deviceResetSummary{
		RuntimeKind:           runtimeKind,
		SMBIOSSupported:       runtimeKind == "qemu",
		VZIdentifierSupported: runtimeKind == "vz",
		MachineIDPrefix:       guestMachineIDPrefix,
	}
	if profile != nil {
		summary.Hostname = profile.Hostname
		summary.Username = profile.Username
		summary.BrowserUsername = profile.BrowserUsername
		summary.AudioDescription = profile.AudioDescription
		if profile.DisplayWidth > 0 && profile.DisplayHeight > 0 {
			summary.DisplaySize = fmt.Sprintf("%dx%d", profile.DisplayWidth, profile.DisplayHeight)
		}
		if profile.BrowserWidth > 0 && profile.BrowserHeight > 0 {
			summary.BrowserSize = fmt.Sprintf("%dx%d", profile.BrowserWidth, profile.BrowserHeight)
		}
	} else {
		summary.Username = "cage"
		summary.BrowserUsername = "cage-browser"
	}
	if id != nil {
		if id.Hostname != "" {
			summary.Hostname = id.Hostname
		}
		summary.MACSuffix = macSuffix(id.MACAddress)
		summary.UUIDPrefix = prefixOf(id.UUID, 8)
		if id.SystemSerial != "" {
			summary.SystemSerialSuffix = suffixOf(id.SystemSerial, 4)
		}
		if summary.MachineIDPrefix == "" && len(id.MachineID()) >= 8 {
			summary.MachineIDPrefix = id.MachineID()[:8]
		}
	}
	if guestHostname != "" {
		summary.Hostname = guestHostname
	}
	return summary
}

func (s *Server) detectRuntimeAndIdentity(ctx context.Context) (runtimeKind string, id *guestidentity.Identity, err error) {
	if containerenv.Configured(s.profile) {
		env, loadErr := containerenv.Load(s.profile)
		if loadErr != nil {
			return "container", nil, loadErr
		}
		cid, idErr := env.CurrentIdentity(ctx)
		return "container", cid, idErr
	}
	instName := cage.InstanceName(s.profile, s.environmentDir())
	info, infoErr := s.hookCurrentLima(ctx, instName)
	if infoErr != nil {
		if runtime.GOOS == "darwin" {
			return "vz", nil, nil
		}
		return "qemu", nil, nil
	}
	kind := info.VMType
	if kind == "" {
		if runtime.GOOS == "darwin" {
			kind = "vz"
		} else {
			kind = "qemu"
		}
	}
	return kind, info.Identity, nil
}

func (s *Server) loadLastDeviceResetResult() *deviceResetResult {
	data, err := os.ReadFile(s.deviceResetLastResultPath())
	if err != nil {
		return nil
	}
	var result deviceResetResult
	if json.Unmarshal(data, &result) != nil || result.Mode == "" {
		return nil
	}
	return &result
}

func (s *Server) saveLastDeviceResetResult(result *deviceResetResult) {
	if result == nil {
		return
	}
	_ = host.EnsurePrivateDir(filepath.Dir(s.deviceResetLastResultPath()))
	_ = writePrivate(s.deviceResetLastResultPath(), result)
}

func (s *Server) listDeviceResetArchives() []deviceResetArchive {
	archives := []deviceResetArchive{}
	err := withHostArchiveRoot(s.profile, func(root *os.Root) error {
		if root == nil {
			return nil
		}
		entries, err := fs.ReadDir(root.FS(), ".")
		if err != nil {
			return err
		}
		for _, entry := range entries {
			m, err := readHostArchive(root, entry.Name())
			if err == nil && m.State == "deleting" {
				m.DiagnosticError = "删除意图已保存。请重试删除以核验引擎状态并完成清理"
			} else if err != nil || m.State != "ready" {
				m = deviceResetArchive{ID: entry.Name(), State: "incomplete", DiagnosticError: "环境归档未完成，已保留目录，请手动核查"}
				if err != nil {
					m.DiagnosticError += "：" + err.Error()
				}
			} else if err = requireBoundContainerArchive(m); err != nil {
				m.State, m.DiagnosticError = "incomplete", err.Error()
			}
			archives = append(archives, m)
		}
		return nil
	})
	if err != nil {
		return []deviceResetArchive{{State: "incomplete", DiagnosticError: "无法核验归档目录，请手动核查：" + err.Error()}}
	}
	sort.Slice(archives, func(i, j int) bool {
		return archives[i].CreatedAt > archives[j].CreatedAt
	})
	return archives
}

func (s *Server) measureDirBytes(dir string) int64 {
	if s.deviceReset.archiveDirSize != nil {
		return s.deviceReset.archiveDirSize(dir)
	}
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if info, e := d.Info(); e == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func (s *Server) deviceResetStatusHandler(w http.ResponseWriter, r *http.Request) {
	if !s.hasTrustedView(r) {
		http.Error(w, "请在已信任的 Cage 窗口管理环境换机", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	status := deviceResetStatus{
		Supported:       !s.clientOnly,
		HostOS:          runtime.GOOS,
		Container:       containerenv.Configured(s.profile),
		Targets:         defaultDeviceResetTargets(),
		Protected:       protectedDeviceResetItems(),
		Archives:        s.listDeviceResetArchives(),
		RecoveryBatches: []deviceResetBatch{},
		LastResult:      s.loadLastDeviceResetResult(),
		AudioModels:     guestprofile.AudioModels(),
	}
	if s.clientOnly {
		status.UnsupportedReason = "远程客户端暂不支持直接重置宿主虚拟机，请在虚拟机所在电脑上操作。"
		jsonReply(w, status)
		return
	}

	s.mu.Lock()
	ready := s.ready && !s.closing
	s.mu.Unlock()
	status.Ready = ready
	status.VMRunning = ready || s.vmRunning()

	profile, err := guestprofile.Load(s.profile)
	if err != nil {
		requestError(w, err)
		return
	}
	status.LegacyProfile = profile == nil

	runtimeKind, id, _ := s.detectRuntimeAndIdentity(ctx)
	status.RuntimeKind = runtimeKind

	var guestHostname, guestMidPrefix string
	if ready {
		if data, inspectErr := s.runGuestDeviceReset(ctx, map[string]any{"action": "inspect"}); inspectErr == nil {
			var inspected guestResetInspectResponse
			if json.Unmarshal(data, &inspected) == nil && inspected.Version == 1 {
				guestHostname = inspected.Hostname
				guestMidPrefix = inspected.MachineIDPrefix
				if len(inspected.Items) > 0 {
					status.Targets = inspected.Items
				}
				if inspected.Batches != nil {
					status.RecoveryBatches = inspected.Batches
				}
			}
		}
	}
	status.Current = buildDeviceSummary(profile, id, runtimeKind, guestHostname, guestMidPrefix)
	jsonReply(w, status)
}

func (s *Server) deviceResetPreviewHandler(w http.ResponseWriter, r *http.Request) {
	if !s.hasTrustedView(r) {
		http.Error(w, "请在已信任的 Cage 窗口预览新机配置", http.StatusForbidden)
		return
	}
	var options guestprofile.Options
	if !readJSON(w, r, &options) {
		return
	}
	if err := options.ValidatePlatform("linux"); err != nil {
		requestError(w, err)
		return
	}
	if options.GPUBackend == "virgl" && (runtime.GOOS != "linux" || containerenv.Configured(s.profile)) {
		requestError(w, errors.New("VirGL 目前仅支持 Linux 主机上的 QEMU 客机"))
		return
	}
	p, err := guestprofile.New(options)
	if err != nil {
		requestError(w, err)
		return
	}
	jsonReply(w, p.Options)
}

func (s *Server) deviceResetExecuteHandler(w http.ResponseWriter, r *http.Request) {
	if !s.hasTrustedView(r) {
		http.Error(w, "请在已信任的 Cage 窗口执行环境换机", http.StatusForbidden)
		return
	}
	if s.clientOnly {
		http.Error(w, "请在虚拟机所在电脑上执行换机操作", http.StatusConflict)
		return
	}
	var input struct {
		Mode                string                `json:"mode"`
		Items               []string              `json:"items"`
		Irreversible        bool                  `json:"irreversible"`
		ConfirmIrreversible bool                  `json:"confirm_irreversible"`
		CustomProfile       *guestprofile.Options `json:"custom_profile,omitempty"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		http.Error(w, "换机请求参数无效", http.StatusBadRequest)
		return
	}
	if input.Mode != "quick" && input.Mode != "rebuild" {
		http.Error(w, "换机模式无效，请选择快速换机或彻底换新机", http.StatusBadRequest)
		return
	}
	if s.storageRecoveryStatus().Required {
		if !s.localVMStorage() {
			http.Error(w, "请在虚拟机所在电脑上恢复或重建环境", http.StatusConflict)
			return
		}
		if input.Mode != "rebuild" {
			http.Error(w, "环境存储待恢复，原地快速换机不可用；请先恢复原存储，或改用「彻底换新机」", http.StatusConflict)
			return
		}
	}
	if input.Irreversible && !input.ConfirmIrreversible {
		http.Error(w, "勾选彻底清理（不可恢复）后必须明确二次确认", http.StatusBadRequest)
		return
	}
	seen := make(map[string]bool)
	cleanedItems := make([]string, 0, len(input.Items))
	for _, id := range input.Items {
		if !validDeviceResetTarget(id) || seen[id] {
			http.Error(w, "清理目标选择无效", http.StatusBadRequest)
			return
		}
		seen[id] = true
		cleanedItems = append(cleanedItems, id)
	}
	var customOpts guestprofile.Options
	if input.Mode == "rebuild" && input.CustomProfile != nil {
		customOpts = *input.CustomProfile
		if err := customOpts.Validate(); err != nil {
			requestError(w, err)
			return
		}
		if err := customOpts.ValidatePlatform("linux"); err != nil {
			requestError(w, err)
			return
		}
		if customOpts.GPUBackend == "virgl" && (runtime.GOOS != "linux" || containerenv.Configured(s.profile)) {
			requestError(w, errors.New("VirGL 目前仅支持 Linux 主机上的 QEMU 客机"))
			return
		}
	}
	if input.Mode == "quick" {
		s.mu.Lock()
		ready := s.ready && !s.closing
		s.mu.Unlock()
		if !ready {
			http.Error(w, "原地快速换机需要当前环境处于运行就绪状态；请先启动环境，或改用「彻底换新机」", http.StatusConflict)
			return
		}
	}

	s.launch(w, "device-reset", func() error {
		if input.Mode == "quick" {
			return s.executeQuickDeviceReset(cleanedItems, input.Irreversible)
		}
		return s.executeRebuildDeviceReset(customOpts, input.Irreversible)
	})
}

func (s *Server) executeQuickDeviceReset(items []string, irreversible bool) error {
	ctx := s.operationContext()
	s.setMessage("正在读取当前环境身份并生成新硬件与系统指纹…")

	oldProfile, err := guestprofile.Load(s.profile)
	if err != nil {
		return err
	}
	runtimeKind, oldIdentity, _ := s.detectRuntimeAndIdentity(ctx)

	var beforeHostname, beforeMidPrefix string
	if data, inspectErr := s.runGuestDeviceReset(ctx, map[string]any{"action": "inspect"}); inspectErr == nil {
		var inspected guestResetInspectResponse
		if json.Unmarshal(data, &inspected) == nil && inspected.Version == 1 {
			beforeHostname = inspected.Hostname
			beforeMidPrefix = inspected.MachineIDPrefix
		}
	}
	beforeSummary := buildDeviceSummary(oldProfile, oldIdentity, runtimeKind, beforeHostname, beforeMidPrefix)

	nextIdentity, err := guestidentity.New()
	if err != nil {
		return fmt.Errorf("生成新机器身份失败：%w", err)
	}
	nextProfile, err := guestprofile.RotateInPlace(oldProfile, guestprofile.Options{})
	if err != nil {
		return fmt.Errorf("生成新设备配置失败：%w", err)
	}
	if nextProfile != nil {
		nextIdentity.Hostname = nextProfile.Hostname
	}

	s.setMessage("正在客机内停止客户端、轮换系统标识并清理所选数据…")
	guestReq := map[string]any{
		"action":       "reset",
		"items":        items,
		"irreversible": irreversible,
		"rotate_os":    true,
		"hostname":     nextIdentity.Hostname,
		"machine_id":   nextIdentity.MachineID(),
	}
	if oldIdentity != nil && oldIdentity.MACAddress != "" && runtimeKind != "container" {
		guestReq["old_mac"] = oldIdentity.MACAddress
		guestReq["new_mac"] = nextIdentity.MACAddress
	}
	if oldProfile != nil && oldProfile.ExtensionSuffix != "" {
		guestReq["old_extension_suffix"] = oldProfile.ExtensionSuffix
	}
	rawOutcome, err := s.runGuestDeviceReset(ctx, guestReq)
	if err != nil {
		return fmt.Errorf("客机内重置失败，请重试：%w", err)
	}
	var outcome guestResetActionResponse
	if json.Unmarshal(rawOutcome, &outcome) != nil || outcome.Status == "" {
		return errors.New("客机内重置返回了无效结果")
	}

	s.setMessage("正在停止环境以应用新硬件身份…")
	if err := s.hookStopEnv(); err != nil {
		return fmt.Errorf("停止环境失败：%w", err)
	}

	vzReset := false
	smbiosRotated := false
	if runtimeKind != "container" {
		instName := cage.InstanceName(s.profile, s.environmentDir())
		var rotErr error
		_, vzReset, rotErr = s.hookRotateLima(ctx, instName, nextIdentity)
		if rotErr != nil {
			return fmt.Errorf("写入新虚拟机硬件身份失败：%w", rotErr)
		}
		smbiosRotated = runtimeKind == "qemu" && nextIdentity.SystemSerial != ""
	}
	if nextProfile != nil {
		if err := guestprofile.Replace(s.profile, nextProfile); err != nil {
			if runtimeKind != "container" && oldIdentity != nil {
				_, _, _ = s.hookRotateLima(ctx, cage.InstanceName(s.profile, s.environmentDir()), oldIdentity)
			}
			return fmt.Errorf("保存新设备配置失败：%w", err)
		}
	}

	s.setMessage("正在以全新身份重新启动环境…")
	startErr := s.hookStartEnv(false)
	var netErr networkCheckError
	if startErr != nil && !errors.As(startErr, &netErr) {
		return fmt.Errorf("新身份已写入，但重启环境未就绪：%w", startErr)
	}

	cleaned := make([]string, 0, len(items))
	skipped := []string{}
	for _, o := range outcome.Outcomes {
		if o.Status == "cleaned" {
			cleaned = append(cleaned, o.ID)
		} else if o.Status == "error" {
			skipped = append(skipped, o.ID)
		}
	}
	afterSummary := buildDeviceSummary(nextProfile, nextIdentity, runtimeKind, nextIdentity.Hostname, prefixOf(nextIdentity.MachineID(), 8))
	s.saveLastDeviceResetResult(&deviceResetResult{
		Mode:              "quick",
		CompletedAt:       time.Now().Unix(),
		Irreversible:      irreversible,
		BatchID:           outcome.BatchID,
		Before:            beforeSummary,
		After:             afterSummary,
		CleanedItems:      cleaned,
		SkippedItems:      skipped,
		VZIdentifierReset: vzReset,
		SMBIOSRotated:     smbiosRotated,
		OSRotated:         outcome.OSRotated,
	})
	diagnostics.Log("info", "device-reset", fmt.Sprintf("quick reset completed mode=quick runtime=%s irreversible=%v", runtimeKind, irreversible))
	if startErr != nil {
		return fmt.Errorf("换机已完成，环境已启动但外网保持关闭（建议切换代理节点后重新检测）：%w", startErr)
	}
	return nil
}

func saveArchiveManifest(dir string, manifest deviceResetArchive) error {
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if len(raw) > accountRecordLimit {
		return errors.New("整机归档清单过大")
	}
	return host.ReplacePrivate(filepath.Join(dir, "manifest.json"), raw, nil)
}

func randomArchiveID() (string, error) {
	var b [8]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// renameForDeviceReset is replaced in tests to simulate moves across volumes.
var renameForDeviceReset = os.Rename

// errNotSameDevice is Windows ERROR_NOT_SAME_DEVICE, returned by MoveFileEx
// when the target is on another volume.
const errNotSameDevice = syscall.Errno(17)

func isCrossDeviceError(err error) bool {
	if errors.Is(err, syscall.EXDEV) {
		return true
	}
	return runtime.GOOS == "windows" && errors.Is(err, errNotSameDevice)
}

// movePath renames src to dst. guest-profile.json lives in the config
// directory while archives live under state, which storage migration may turn
// into a symlink or junction to another volume. A regular file that cannot be
// renamed across volumes is copied, synced and then removed from its source.
// The copy is restricted to the current user because a new file on Windows
// inherits its owner and access from the target directory, not from src.
func movePath(src, dst string) error {
	err := renameForDeviceReset(src, dst)
	if err == nil || !isCrossDeviceError(err) {
		return err
	}
	info, statErr := os.Lstat(src)
	if statErr != nil || !info.Mode().IsRegular() {
		return err
	}
	if err := copyPrivateFileSynced(src, dst); err != nil {
		_ = os.Remove(dst)
		return err
	}
	if err := durable.SyncDir(filepath.Dir(dst)); err != nil {
		_ = os.Remove(dst)
		return err
	}
	if err := os.Remove(src); err != nil {
		// Keep exactly one copy so callers can treat the move as not done.
		_ = os.Remove(dst)
		return err
	}
	return nil
}

func copyPrivateFileSynced(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if err := host.ProtectFile(dst); err != nil {
		_ = out.Close()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func moveIfExists(src, dst string) (bool, error) {
	if _, err := os.Lstat(src); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if err := movePath(src, dst); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Server) executeRebuildDeviceReset(customOpts guestprofile.Options, irreversible bool) error {
	return s.withArchiveHistory(func() error {
		err := s.rebuildWithHistory(customOpts, irreversible)
		if err == nil && irreversible {
			return s.settleArchiveRemoval(s.operationContext())
		}
		return err
	})
}

func (s *Server) rebuildWithHistory(customOpts guestprofile.Options, irreversible bool) error {
	ctx := s.operationContext()
	if _, err := s.archiveKeyringState(ctx, true); err != nil {
		return err
	}
	s.setMessage("正在准备新机配置与安全归档…")

	oldProfile, err := guestprofile.Load(s.profile)
	if err != nil {
		return err
	}
	runtimeKind, oldIdentity, err := s.detectRuntimeAndIdentity(ctx)
	if err != nil {
		return err
	}
	beforeSummary := buildDeviceSummary(oldProfile, oldIdentity, runtimeKind, "", "")

	nextProfile, err := guestprofile.New(customOpts)
	if err != nil {
		return fmt.Errorf("生成新机配置失败：%w", err)
	}
	archiveID, err := randomArchiveID()
	if err != nil {
		return err
	}

	inRecovery := s.storageRecoveryStatus().Required
	if !inRecovery || s.vmRunning() {
		s.setMessage("正在停止当前环境…")
		if err := s.hookStopEnv(); err != nil {
			return fmt.Errorf("停止当前环境失败，原环境未改动：%w", err)
		}
	}
	stamp, err := s.archiveKeyringState(ctx, false)
	if err != nil {
		return err
	}
	if inRecovery {
		s.setMessage("正在脱离失效的环境存储并准备重建…")
		if err := cage.ResetBrokenStorageForRebuild(s.profile); err != nil {
			return fmt.Errorf("重置失效存储配置失败：%w", err)
		}
		if err := s.prepareEnvironment(); err != nil {
			return fmt.Errorf("准备新环境存储失败：%w", err)
		}
		s.mu.Lock()
		s.storageRecoveryError = ""
		s.mu.Unlock()
		diagnostics.Log("info", "storage", "detached broken storage configuration for explicit rebuild")
	}

	if err := s.cleanArchiveInitializations(ctx, ""); err != nil {
		return err
	}
	manifest := deviceResetArchive{
		InventoryVersion: stamp.InventoryVersion, KeyGeneration: stamp.KeyGeneration, CleanKeyrings: stamp.CleanKeyrings, LegacyScopes: stamp.LegacyScopes,
		ID:               archiveID,
		State:            "staging",
		CreatedAt:        time.Now().Unix(),
		RuntimeKind:      runtimeKind,
		PreviousHostname: beforeSummary.Hostname,
		PreviousUsername: beforeSummary.Username,
		PreviousProfile:  oldProfile,
	}

	if runtimeKind == "container" {
		env, err := containerenv.Load(s.profile)
		if err != nil {
			return err
		}
		return s.executeContainerRebuild(ctx, env, nextProfile, beforeSummary, manifest, irreversible)
	}
	return s.executeLimaRebuild(ctx, nextProfile, beforeSummary, manifest, irreversible)
}

func (s *Server) executeLimaRebuild(ctx context.Context, nextProfile *guestprofile.Profile, beforeSummary deviceResetSummary, manifest deviceResetArchive, irreversible bool) error {
	limaHome := s.deviceResetLimaHome()
	instName := cage.InstanceName(s.profile, s.environmentDir())
	manifest.InstanceName = instName
	stateDir := filepath.Join(s.profile, "state")

	instSrc := filepath.Join(limaHome, instName)
	baseSrc := filepath.Join(limaHome, vmname.Template)
	baseVerSrc := filepath.Join(stateDir, ".agent-vm-base-version")
	baseBuiltSrc := filepath.Join(stateDir, ".agent-vm-base-built-by")
	profileSrc := filepath.Join(s.profile, guestprofile.Filename)

	// Record presence only after every source has been successfully checked.
	// A failed stat must never make rollback treat an original as disposable.
	present, err := checkArchiveSources([]string{instSrc, baseSrc}, []string{baseVerSrc, baseBuiltSrc, profileSrc})
	if err != nil {
		return err
	}
	archiveDir, err := s.publishArchiveIntent(manifest)
	if err != nil {
		return err
	}
	instDst := filepath.Join(archiveDir, "lima-instance")
	baseDst := filepath.Join(archiveDir, "lima-base")
	baseVerDst := filepath.Join(archiveDir, "base-version")
	baseBuiltDst := filepath.Join(archiveDir, "base-built-by")
	profileDst := filepath.Join(archiveDir, "guest-profile.json")

	// existed records what was really present before any change. Rollback only
	// deletes a source path it replaced or that did not exist before; a path
	// whose archive move failed is still the user's original and must stay.
	restoreOne := func(moved bool, dst, src string) bool {
		if !moved {
			return true
		}
		return movePath(dst, src) == nil
	}
	rollback := func() {
		s.setMessage("新机构建未完成，正在自动回滚原环境…")
		_ = s.hookStopEnv()
		removeNew := func(had, moved bool, path string, remove func(string) error) {
			if !had || moved {
				_ = remove(path)
			}
		}
		removeNew(present[instSrc], manifest.HasInstance, instSrc, host.RemoveAllWritable)
		removeNew(present[baseSrc], manifest.HasBaseTemplate, baseSrc, host.RemoveAllWritable)
		_ = host.RemoveAllWritable(filepath.Join(limaHome, "base-building"))
		removeNew(present[baseVerSrc], manifest.HasBaseVersion, baseVerSrc, os.Remove)
		removeNew(present[baseBuiltSrc], manifest.HasBaseBuiltBy, baseBuiltSrc, os.Remove)
		removeNew(present[profileSrc], manifest.HasGuestProfile, profileSrc, os.Remove)
		ok := restoreOne(manifest.HasInstance, instDst, instSrc)
		ok = restoreOne(manifest.HasBaseTemplate, baseDst, baseSrc) && ok
		ok = restoreOne(manifest.HasBaseVersion, baseVerDst, baseVerSrc) && ok
		ok = restoreOne(manifest.HasBaseBuiltBy, baseBuiltDst, baseBuiltSrc) && ok
		ok = restoreOne(manifest.HasGuestProfile, profileDst, profileSrc) && ok
		if ok {
			_ = host.RemoveAllWritable(archiveDir)
		} else {
			// Never delete the archive when any piece could not be put back.
			diagnostics.Log("error", "device-reset", "rollback incomplete; archive kept for manual recovery")
		}
	}

	if manifest.HasInstance, err = moveIfExists(instSrc, instDst); err != nil {
		rollback()
		return fmt.Errorf("归档旧工作实例失败：%w", err)
	}
	if manifest.HasBaseTemplate, err = moveIfExists(baseSrc, baseDst); err != nil {
		rollback()
		return fmt.Errorf("归档旧基础模板失败：%w", err)
	}
	if manifest.HasBaseVersion, err = moveIfExists(baseVerSrc, baseVerDst); err != nil {
		rollback()
		return fmt.Errorf("归档模板版本标记失败：%w", err)
	}
	if manifest.HasBaseBuiltBy, err = moveIfExists(baseBuiltSrc, baseBuiltDst); err != nil {
		rollback()
		return fmt.Errorf("归档模板构建标记失败：%w", err)
	}
	if manifest.HasGuestProfile, err = moveIfExists(profileSrc, profileDst); err != nil {
		rollback()
		return fmt.Errorf("归档旧客机配置失败：%w", err)
	}
	if err := saveArchiveManifest(archiveDir, manifest); err != nil {
		rollback()
		return err
	}

	if err := guestprofile.Replace(s.profile, nextProfile); err != nil {
		rollback()
		return fmt.Errorf("写入新机配置失败：%w", err)
	}

	s.setMessage("正在从本地缓存镜像重建全新客机，可能需要数分钟…")
	startErr := s.hookStartEnv(false)
	var netErr networkCheckError
	if startErr != nil && !errors.As(startErr, &netErr) {
		rollback()
		return fmt.Errorf("重建新机失败，已自动回滚到原有环境：%w", startErr)
	}

	newRuntime, newIdentity, _ := s.detectRuntimeAndIdentity(ctx)
	finalArchiveID := manifest.ID
	if irreversible {
		s.setMessage("新机已验证就绪，正在彻底清理旧环境归档…")
		if rmErr := host.RemoveAllWritable(archiveDir); rmErr != nil {
			return fmt.Errorf("清理旧环境归档失败：%w", rmErr)
		}
		if err := durable.SyncDir(s.deviceResetArchivesRoot()); err != nil {
			return err
		}
		finalArchiveID = ""
	} else {
		manifest.State = "ready"
		manifest.Bytes = s.measureDirBytes(archiveDir)
		if err := saveArchiveManifest(archiveDir, manifest); err != nil {
			return err
		}
	}

	afterSummary := buildDeviceSummary(nextProfile, newIdentity, newRuntime, nextProfile.Hostname, "")
	allIDs := make([]string, 0, len(defaultDeviceResetTargets()))
	for _, t := range defaultDeviceResetTargets() {
		allIDs = append(allIDs, t.ID)
	}
	s.saveLastDeviceResetResult(&deviceResetResult{
		Mode:              "rebuild",
		CompletedAt:       time.Now().Unix(),
		Irreversible:      irreversible,
		ArchiveID:         finalArchiveID,
		Before:            beforeSummary,
		After:             afterSummary,
		CleanedItems:      allIDs,
		VZIdentifierReset: newRuntime == "vz",
		SMBIOSRotated:     newRuntime == "qemu",
		OSRotated:         true,
	})
	diagnostics.Log("info", "device-reset", fmt.Sprintf("rebuild completed runtime=%s irreversible=%v archive=%s", newRuntime, irreversible, finalArchiveID))
	if startErr != nil {
		return fmt.Errorf("新机已重建完成，外网保持关闭（建议切换代理节点后重新检测）：%w", startErr)
	}
	return nil
}

type rebuildContainerRuntime interface {
	archiveContainerRuntime
	RestoreArchiveReplacing(context.Context, string, string, string) error
	PrepareFresh(context.Context, *guestprofile.Profile, *guestidentity.Identity, io.Writer) (string, error)
	WithRebuildPair(context.Context, string, string, string, func() error) error
	DeleteArchiveIf(context.Context, string, string, string) error
}

func (s *Server) executeContainerRebuild(ctx context.Context, env rebuildContainerRuntime, nextProfile *guestprofile.Profile, beforeSummary deviceResetSummary, manifest deviceResetArchive, irreversible bool) error {
	current, err := env.State(ctx)
	if err != nil {
		return err
	}
	if !current.Exists || current.Running || current.ContainerID == "" {
		return errors.New("没有可归档的已停止容器")
	}
	if err = checkVacantArchive(ctx, env, manifest.ID); err != nil {
		return err
	}
	nextIdentity, err := guestidentity.New()
	if err != nil {
		return err
	}
	nextIdentity.Hostname = nextProfile.Hostname
	profileSrc := filepath.Join(s.profile, guestprofile.Filename)
	present, err := checkArchiveSources(nil, []string{profileSrc})
	if err != nil {
		return err
	}
	manifest.ContainerArchiveID = manifest.ID // Reserve the name even if the engine loses its rename reply.
	manifest.ContainerEngineID = current.ContainerID
	archiveDir, err := s.publishArchiveIntent(manifest)
	if err != nil {
		return err
	}
	profileDst := filepath.Join(archiveDir, "guest-profile.json")

	var createdID string
	startAttempted := false
	rollback := func(cause error) error {
		s.setMessage("新容器重建未完成，正在自动回滚原容器…")
		back, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		active, activeErr := env.State(back)
		archived, archiveErr := env.ArchiveContainerID(back, manifest.ID)
		if startAttempted && (!active.Exists || active.ContainerID != createdID || archived != current.ContainerID) {
			return errors.Join(cause, errors.New("重建中的容器身份已变化，已保留两侧现场与归档意图"), activeErr, archiveErr)
		}
		var restoreErr error
		if activeErr == nil && archiveErr == nil && archived == current.ContainerID {
			if createdID == "" {
				restoreErr = env.RestoreIntoVacantName(back, manifest.ID, current.ContainerID)
			} else {
				if active.Running && active.ContainerID == createdID {
					restoreErr = env.StopIfCurrent(back, createdID)
				}
				if restoreErr == nil {
					restoreErr = env.RestoreArchiveReplacing(back, manifest.ID, current.ContainerID, createdID)
				}
			}
			active, activeErr = env.State(back)
			archived, archiveErr = env.ArchiveContainerID(back, manifest.ID)
		}
		if restoreErr != nil || activeErr != nil || archiveErr != nil || !active.Exists || active.Running || active.ContainerID != current.ContainerID || archived != "" {
			return errors.Join(cause, errors.New("原容器复位未确认，已保留归档"), activeErr, archiveErr, restoreErr)
		}
		if startAttempted {
			s.disconnectEnvironmentClients()
		}
		if manifest.HasGuestProfile {
			err = movePath(profileDst, profileSrc)
		} else if !present[profileSrc] {
			err = os.Remove(profileSrc)
			if os.IsNotExist(err) {
				err = nil
			}
		} else {
			_, err = os.Lstat(profileSrc)
		}
		if err == nil {
			err = durable.SyncDir(s.profile)
		}
		if err != nil {
			return errors.Join(cause, fmt.Errorf("容器配置回滚未确认，已保留归档：%w", err))
		}
		return errors.Join(cause, removeArchiveIntent(archiveDir))
	}

	if manifest.HasGuestProfile, err = moveIfExists(profileSrc, profileDst); err != nil {
		return rollback(err)
	}
	if err := saveArchiveManifest(archiveDir, manifest); err != nil {
		return rollback(err)
	}
	if _, err := env.ArchiveCurrentIf(ctx, manifest.ID, current.ContainerID); err != nil {
		return rollback(err)
	}

	s.setMessage("正在基于固定基础镜像创建全新容器环境…")
	createdID, err = env.PrepareFresh(ctx, nextProfile, nextIdentity, nil)
	if err != nil {
		return rollback(fmt.Errorf("创建新容器失败：%w", err))
	}
	startAttempted = true
	if err := env.WithRebuildPair(ctx, manifest.ID, current.ContainerID, createdID, nil); err != nil {
		return rollback(err)
	}
	var startErr error
	if s.deviceReset.startEnv != nil {
		startErr = s.deviceReset.startEnv(false)
	} else {
		startErr = s.startEnvironmentForContainer(false, false, &containerenv.RebuildTarget{ActiveID: createdID, ArchiveID: manifest.ID, OldID: current.ContainerID})
	}
	var netErr networkCheckError
	if startErr != nil && !errors.As(startErr, &netErr) {
		return rollback(fmt.Errorf("启动新容器失败：%w", startErr))
	}

	finalArchiveID := manifest.ID
	if irreversible {
		// Once this decision is durable, recovery rolls forward. Rolling back
		// after an uncertain rm could attempt to restore an already-deleted A.
		publishing := false
		if err := env.WithRebuildPair(ctx, manifest.ID, current.ContainerID, createdID, func() error {
			publishing = true
			return journalContainerArchiveDeletion(archiveDir, &manifest, createdID)
		}); err != nil {
			if publishing {
				// A replace can succeed before its directory flush reports an
				// error. Roll back only when the old staging journal still exists.
				observed, e := s.hostArchive(manifest.ID)
				if e != nil || observed.State != "staging" {
					return errors.Join(err, e)
				}
			}
			return rollback(err)
		}
		if err := completeContainerArchiveDeletion(ctx, env, archiveDir, manifest); err != nil {
			return err
		}
		finalArchiveID = ""
	} else {
		if err := env.WithRebuildPair(ctx, manifest.ID, current.ContainerID, createdID, func() error {
			manifest.State = "ready"
			return saveArchiveManifest(archiveDir, manifest)
		}); err != nil {
			return rollback(err)
		}
	}

	afterSummary := buildDeviceSummary(nextProfile, nextIdentity, "container", nextProfile.Hostname, prefixOf(nextIdentity.MachineID(), 8))
	allIDs := make([]string, 0, len(defaultDeviceResetTargets()))
	for _, t := range defaultDeviceResetTargets() {
		allIDs = append(allIDs, t.ID)
	}
	s.saveLastDeviceResetResult(&deviceResetResult{
		Mode:         "rebuild",
		CompletedAt:  time.Now().Unix(),
		Irreversible: irreversible,
		ArchiveID:    finalArchiveID,
		Before:       beforeSummary,
		After:        afterSummary,
		CleanedItems: allIDs,
		OSRotated:    true,
	})
	if startErr != nil {
		return fmt.Errorf("新容器已重建完成，外网保持关闭（建议切换代理节点后重新检测）：%w", startErr)
	}
	return nil
}

func (s *Server) deviceResetRestoreHandler(w http.ResponseWriter, r *http.Request) {
	if !s.hasTrustedView(r) {
		http.Error(w, "请在已信任的 Cage 窗口恢复旧环境", http.StatusForbidden)
		return
	}
	if s.clientOnly {
		http.Error(w, "请在虚拟机所在电脑上恢复旧环境", http.StatusConflict)
		return
	}
	var input struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		http.Error(w, "恢复请求无效", http.StatusBadRequest)
		return
	}
	if (input.Kind != "archive" && input.Kind != "batch") || !deviceResetIDPattern.MatchString(input.ID) {
		http.Error(w, "恢复目标标识无效", http.StatusBadRequest)
		return
	}
	if input.Kind == "batch" {
		if !s.op.TryLock() {
			http.Error(w, "环境正在执行其他操作，请稍后重试", http.StatusConflict)
			return
		}
		defer s.op.Unlock()
		s.mu.Lock()
		ready := s.ready && !s.closing
		s.mu.Unlock()
		if !ready {
			http.Error(w, "请先启动当前环境后再恢复数据批次", http.StatusConflict)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		data, err := s.runGuestDeviceReset(ctx, map[string]any{"action": "restore", "batch": input.ID})
		if err != nil {
			requestError(w, errors.New("恢复批次失败，已有数据与恢复副本均保留"))
			return
		}
		jsonReply(w, json.RawMessage(data))
		return
	}

	s.launch(w, "device-reset-restore", func() error {
		return s.restoreDeviceArchive(input.ID)
	})
}

func (s *Server) restoreDeviceArchive(archiveID string) error {
	ctx := s.operationContext()
	return s.withArchiveHistory(func() error {
		if err := s.cleanArchiveInitializations(ctx, ""); err != nil {
			return err
		}
		if _, err := s.archiveKeyringState(ctx, true); err != nil {
			return err
		}

		manifest, err := s.hostArchive(archiveID)
		if err != nil {
			return err
		}
		if manifest.State != "ready" {
			return errors.New("旧环境归档尚未就绪")
		}
		s.setMessage("正在停止当前环境以回滚旧环境归档…")
		expectedActive, err := s.stopForArchiveRestore(ctx, manifest)
		if err != nil {
			return fmt.Errorf("停止当前环境失败：%w", err)
		}
		stamp, err := s.archiveKeyringState(ctx, false)
		if err != nil {
			return err
		}
		checked := manifest
		manifest, err = s.hostArchive(archiveID)
		if err != nil {
			return err
		}
		if manifest.State != "ready" || manifest.RuntimeKind != checked.RuntimeKind || manifest.ContainerEngineID != checked.ContainerEngineID || manifest.ContainerArchiveID != checked.ContainerArchiveID {
			return errors.New("归档状态已变化")
		}
		if err := s.swapDeviceArchive(ctx, manifest, stamp, expectedActive); err != nil {
			return err
		}
		if manifest.RuntimeKind == "container" {
			return nil
		}
		s.setMessage("正在启动恢复后的环境…")
		return s.hookStartEnv(false)
	})
}

func (s *Server) swapDeviceArchive(ctx context.Context, manifest, stamp deviceResetArchive, expectedActive string) error {
	archiveDir := filepath.Join(s.deviceResetArchivesRoot(), manifest.ID)

	// The environment being replaced is never discarded: it is kept as a new
	// ready archive so the rollback itself can be undone.
	swapID, err := randomArchiveID()
	if err != nil {
		return err
	}
	swapDir := filepath.Join(s.deviceResetArchivesRoot(), swapID)

	if manifest.RuntimeKind == "container" {
		env, err := containerenv.Load(s.profile)
		if err != nil {
			return err
		}
		return s.swapContainerArchive(ctx, env, manifest, stamp, swapID, expectedActive)
	}

	limaHome := s.deviceResetLimaHome()
	currentName := cage.InstanceName(s.profile, s.environmentDir())
	instName := manifest.InstanceName
	if instName == "" {
		instName = currentName
	}
	stateDir := filepath.Join(s.profile, "state")

	if currentName != instName {
		if _, e := os.Lstat(filepath.Join(limaHome, instName)); !os.IsNotExist(e) {
			return errors.New("待恢复实例名已被占用，已保留两个环境")
		}
	}
	instSrc := filepath.Join(limaHome, currentName)
	baseSrc := filepath.Join(limaHome, vmname.Template)
	baseVerSrc := filepath.Join(stateDir, ".agent-vm-base-version")
	baseBuiltSrc := filepath.Join(stateDir, ".agent-vm-base-built-by")
	profileSrc := filepath.Join(s.profile, guestprofile.Filename)

	if _, err := checkArchiveSources([]string{instSrc, baseSrc}, []string{baseVerSrc, baseBuiltSrc, profileSrc}); err != nil {
		return err
	}
	swap := deviceResetArchive{InventoryVersion: stamp.InventoryVersion, KeyGeneration: stamp.KeyGeneration, CleanKeyrings: stamp.CleanKeyrings, LegacyScopes: stamp.LegacyScopes, ID: swapID, State: "staging", CreatedAt: time.Now().Unix(), RuntimeKind: manifest.RuntimeKind, InstanceName: currentName}
	if cur, err := guestprofile.Load(s.profile); err != nil {
		return err
	} else if cur != nil {
		swap.PreviousProfile = cur
		swap.PreviousHostname = cur.Hostname
		swap.PreviousUsername = cur.Username
	}
	type pair struct {
		src, dst string
		moved    *bool
	}
	curPairs := []pair{
		{instSrc, filepath.Join(swapDir, "lima-instance"), &swap.HasInstance},
		{baseSrc, filepath.Join(swapDir, "lima-base"), &swap.HasBaseTemplate},
		{baseVerSrc, filepath.Join(swapDir, "base-version"), &swap.HasBaseVersion},
		{baseBuiltSrc, filepath.Join(swapDir, "base-built-by"), &swap.HasBaseBuiltBy},
		{profileSrc, filepath.Join(swapDir, "guest-profile.json"), &swap.HasGuestProfile},
	}
	archPairs := []pair{
		{filepath.Join(archiveDir, "lima-instance"), filepath.Join(limaHome, instName), &manifest.HasInstance},
		{filepath.Join(archiveDir, "lima-base"), baseSrc, &manifest.HasBaseTemplate},
		{filepath.Join(archiveDir, "base-version"), baseVerSrc, &manifest.HasBaseVersion},
		{filepath.Join(archiveDir, "base-built-by"), baseBuiltSrc, &manifest.HasBaseBuiltBy},
		{filepath.Join(archiveDir, "guest-profile.json"), profileSrc, &manifest.HasGuestProfile},
	}
	// Persist the intent first so an interrupted swap leaves a self-describing
	// staging directory instead of unexplained files.
	if err := s.armArchiveKeyrings(manifest); err != nil {
		return err
	}
	if _, err := s.publishArchiveIntent(swap); err != nil {
		return err
	}

	// undo puts every moved piece back. Nothing is deleted: the only removals
	// are of the (empty) swap directory after all pieces returned.
	var restoredFromArchive []pair
	undo := func() {
		for i := len(restoredFromArchive) - 1; i >= 0; i-- {
			p := restoredFromArchive[i]
			_ = movePath(p.dst, p.src)
		}
		ok := true
		for _, p := range curPairs {
			if *p.moved && movePath(p.dst, p.src) != nil {
				ok = false
			}
		}
		if ok {
			_ = os.Remove(filepath.Join(swapDir, "manifest.json"))
			_ = os.Remove(swapDir)
		}
	}

	for _, p := range curPairs {
		moved, err := moveIfExists(p.src, p.dst)
		if err != nil {
			undo()
			return fmt.Errorf("暂存当前环境失败，未做任何改动：%w", err)
		}
		*p.moved = moved
	}
	for _, p := range archPairs {
		if !*p.moved {
			continue
		}
		if err := movePath(p.src, p.dst); err != nil {
			undo()
			return fmt.Errorf("恢复旧环境失败，已还原当前环境：%w", err)
		}
		restoredFromArchive = append(restoredFromArchive, p)
	}

	// Keep the replaced environment as a normal rollback target.
	if swap.HasInstance || swap.HasBaseTemplate || swap.HasGuestProfile {
		swap.State = "ready"
		swap.Bytes = s.measureDirBytes(swapDir)
		if err := saveArchiveManifest(swapDir, swap); err != nil {
			return err
		}
		if err := durable.SyncDir(s.deviceResetArchivesRoot()); err != nil {
			return err
		}
	} else {
		_ = os.Remove(filepath.Join(swapDir, "manifest.json"))
		_ = os.Remove(swapDir)
	}
	if err := host.RemoveAllWritable(archiveDir); err != nil {
		return err
	}
	return durable.SyncDir(s.deviceResetArchivesRoot())
}

func (s *Server) deviceResetDeleteArchiveHandler(w http.ResponseWriter, r *http.Request) {
	if !s.hasTrustedView(r) {
		http.Error(w, "请在已信任的 Cage 窗口管理旧环境归档", http.StatusForbidden)
		return
	}
	if s.clientOnly {
		http.Error(w, "请在虚拟机所在电脑上管理旧环境归档", http.StatusConflict)
		return
	}
	var input struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		http.Error(w, "删除归档请求无效", http.StatusBadRequest)
		return
	}
	if (input.Kind != "archive" && input.Kind != "batch") || !deviceResetIDPattern.MatchString(input.ID) {
		http.Error(w, "归档标识无效", http.StatusBadRequest)
		return
	}
	if !s.op.TryLock() {
		http.Error(w, "环境正在执行其他操作，请稍后重试", http.StatusConflict)
		return
	}
	defer s.op.Unlock()

	if input.Kind == "batch" {
		s.mu.Lock()
		ready := s.ready && !s.closing
		s.mu.Unlock()
		if !ready {
			http.Error(w, "请先启动当前环境后再删除恢复批次", http.StatusConflict)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		data, err := s.runGuestDeviceReset(ctx, map[string]any{"action": "delete_batch", "batch": input.ID})
		if err != nil {
			requestError(w, errors.New("删除恢复批次失败"))
			return
		}
		jsonReply(w, json.RawMessage(data))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.deleteDeviceArchive(ctx, input.ID); err != nil {
		if errors.Is(err, errHostArchiveAbsent) {
			http.Error(w, "未找到指定的旧环境归档", http.StatusNotFound)
		} else {
			requestError(w, err)
		}
		return
	}
	jsonReply(w, map[string]any{"status": "ok", "id": input.ID})
}

func (s *Server) bindLegacyArchive(w http.ResponseWriter, r *http.Request) {
	if s.clientOnly || !s.hasNativeControlView(r) {
		http.Error(w, "请在受信任的 Cage 窗口核验旧归档", http.StatusForbidden)
		return
	}
	var input struct {
		ID       string `json:"id"`
		EngineID string `json:"engine_id"`
	}
	if !readJSON(w, r, &input, 4096) {
		return
	}
	if !deviceResetIDPattern.MatchString(input.ID) || !validClaudeSubject(input.EngineID) {
		http.Error(w, "请输入原始记录中的完整容器 ID", http.StatusBadRequest)
		return
	}
	if !s.op.TryLock() {
		http.Error(w, "环境正在执行其他操作，请稍后重试", http.StatusConflict)
		return
	}
	defer s.op.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	err := s.withArchiveHistory(func() error {
		if _, _, _, err := s.archiveAccountState(); err != nil {
			return err
		}
		m, err := s.hostArchive(input.ID)
		if err != nil {
			return err
		}
		if m.State != "ready" || m.RuntimeKind != "container" || m.ContainerArchiveID != input.ID ||
			(m.ContainerEngineID != "" && m.ContainerEngineID != input.EngineID) {
			return errors.New("归档状态或身份已变化，请刷新")
		}
		engine, err := containerenv.Load(s.profile)
		if err != nil {
			return err
		}
		return engine.WithVerifiedArchive(ctx, input.ID, input.EngineID, func() error {
			if m.ContainerEngineID == input.EngineID {
				return nil
			}
			// Authenticating an old engine ID does not certify the keyring inventory.
			m.InventoryVersion, m.CleanKeyrings, m.KeyGeneration = 0, false, ""
			m.ContainerEngineID = input.EngineID
			return saveArchiveManifest(filepath.Join(s.deviceResetArchivesRoot(), input.ID), m)
		})
	})
	if err != nil {
		requestError(w, err)
		return
	}
	jsonReply(w, map[string]string{"status": "ok"})
}

func (s *Server) deleteDeviceArchive(ctx context.Context, id string) error {
	return s.withArchiveHistory(func() error {
		_, _, _, err := s.archiveAccountState()
		if err != nil {
			return err
		}
		if !deviceResetIDPattern.MatchString(id) {
			return errors.New("归档标识无效")
		}
		if err := s.cleanArchiveInitializations(ctx, id); err != nil {
			return err
		}
		manifest, err := s.hostArchive(id)
		if err != nil && !errors.Is(err, errHostArchiveAbsent) {
			return err
		}
		if err == nil {
			if manifest.State != "ready" && manifest.State != "deleting" {
				return errors.New("归档未完成，请手动核查保留目录")
			}
			if manifest.RuntimeKind == "container" && manifest.ContainerArchiveID != "" {
				if err := requireBoundContainerArchive(manifest); err != nil {
					return err
				}
				env, err := containerenv.Load(s.profile)
				if err != nil {
					return err
				}
				dir := filepath.Join(s.deviceResetArchivesRoot(), id)
				if manifest.State == "ready" {
					if err := journalContainerArchiveDeletion(dir, &manifest, ""); err != nil {
						return err
					}
				}
				if err := completeContainerArchiveDeletion(ctx, env, dir, manifest); err != nil {
					return err
				}
			} else if err = host.RemoveAllWritable(filepath.Join(s.deviceResetArchivesRoot(), id)); err != nil {
				return err
			}
			if err = durable.SyncDir(s.deviceResetArchivesRoot()); err != nil {
				return err
			}
		}
		// Also finish a deletion whose reply or final directory flush was lost.
		return s.settleArchiveRemoval(ctx)
	})
}

type containerArchiveDeleter interface {
	DeleteArchiveIf(context.Context, string, string, string) error
}

func containerArchiveProfileHash(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	b, _, err := hostbridge.ReadPluginFile(root, guestprofile.Filename, 8192)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(b)), nil
}

func journalContainerArchiveDeletion(dir string, m *deviceResetArchive, replacement string) error {
	if m.HasGuestProfile {
		sum, err := containerArchiveProfileHash(dir)
		if err != nil {
			return err
		}
		m.DeleteProfileHash = sum
	}
	m.State, m.DeleteReplacementID = "deleting", replacement
	return saveArchiveManifest(dir, *m)
}

func completeContainerArchiveDeletion(ctx context.Context, env containerArchiveDeleter, dir string, m deviceResetArchive) error {
	if err := env.DeleteArchiveIf(ctx, m.ID, m.ContainerEngineID, m.DeleteReplacementID); err != nil {
		return err
	}
	// Keep the journal until the host payload has been removed and the
	// directory synced, so the original key grant survives an interrupted cleanup.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	profilePresent := false
	for _, entry := range entries {
		if entry.Name() == "manifest.json" {
			continue
		}
		if entry.Name() != guestprofile.Filename || !m.HasGuestProfile || !entry.Type().IsRegular() {
			return errors.New("待清理归档包含未确认的载荷，已保留目录")
		}
		sum, err := containerArchiveProfileHash(dir)
		if err != nil || sum != m.DeleteProfileHash {
			return errors.Join(errors.New("归档配置在删除期间已更改，已保留现场"), err)
		}
		profilePresent = true
	}
	if profilePresent {
		if err := os.Remove(filepath.Join(dir, guestprofile.Filename)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := durable.SyncDir(dir); err != nil {
		return err
	}
	return removeArchiveIntent(dir)
}

// Called under the history lock after a permanent whole-environment removal.
func (s *Server) settleArchiveRemoval(ctx context.Context) error {
	generation, m, epoch, err := s.archiveAccountState()
	if err != nil {
		return err
	}
	if m == nil || len(m.Pending) != 0 {
		return nil
	}
	if m.ActiveCleanGeneration == generation {
		return s.account.settleDesktopScope(ctx, epoch, "", nil)
	}
	if s.archiveGuestReady() {
		return s.account.settleDesktopScope(ctx, epoch, "", s.keyringHistory)
	}
	return nil
}
