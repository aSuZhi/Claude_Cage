# Claude Cage 第三阶段加固与三阶段收官报告

2026-11-30，分支 `security-hardening`。第三阶段从 `fb7a2f75` 开始，实施提交 `9ecb321a03a80bfbedd991d2437694595b238c3e`，涉及 104 个源码、测试和配套文件。[设计评估](HARDENING-EVALUATION.md) · [第一阶段报告](HARDENING-APPLIED.md) · [第二阶段报告](HARDENING-STAGE2-APPLIED.md)

**10-B 与 12-A 已完成约定的离线验收。** 真实 Windows 用户级 DPAPI、旧数据迁移、解密失败保留原件、运行文件所有权、私有控制器、原生窗口会话以及跨端口拒绝均有自动化测试。Windows 壳全部 16 个 C# 源文件编译通过，0 警告、0 错误。按本次确认的范围，未执行完整打包和 `Assert-WindowsWorkbench`，也未安装或启动发行版客户端。

## 三阶段交付状态

| 阶段与实施提交 | 已实施的评估项 | 已建立的边界 |
| --- | --- | --- |
| 第一阶段 · `c48ca918` | 01-A、03-A、02 定制版、04-A、13-A、14-A 核心阻断、07-B 核心锁钥 | 宿主文件动作只定位，宿主插件限内置核准摘要和最小环境。交互式 Claude 默认审批，用户可手动选择五个档位，模型不能提权。宿主更新关闭，剪贴板默认手动，手机中继须显式批准，Claude Desktop APT 钥匙串只允许核准主钥。 |
| 第二阶段 · `03ce5a62` | 11-A、08-A、05-A、06、15-B、16-A，以及 Windows Python 排序 | 代理节点强制证书校验，移动提供商凭据限经过检查的 HTTPS。预装及 APT 信任范围收紧，Claude 版本与三个包摘要作为构建输入。出口测点收敛，官网关闭 GA4，答疑默认只发送本轮文字。 |
| 第三阶段 · `9ecb321a` | 10-B、12-A | Windows 上代理与配对秘密由登录用户的 DPAPI 保护。工作台敏感会话由原生壳或持有私有控制凭据的客户端建立。普通浏览器中的旧 fragment 无法换取 Cookie。 |

“收官”覆盖三次任务约定的实施项。评估第 09 节中的完整干净构建、独立签名与发布流水线验收，以及评估中的其他可选方案，不计为已通过。本次离线环境没有为 Claude Code 生成发行锁值。

## 10-B · 凭据如何保存和迁移

| 位置 | 保护及兼容行为 |
| --- | --- |
| `proxy/sources.json` | 用途 `managedproxy.sources.v1` 密封整个来源库，包括订阅 URL、查询串、代理口令、节点 UUID 和内联私钥。普通加载与缓存加载均支持原地迁移。缓存按文件路径和实际封套字节的 SHA-256 命中；同大小、同时间戳的篡改也会重新验证。[来源库](../../internal/managedproxy/store.go) · [缓存与关闸检查](../../internal/managedproxy/applied.go) |
| `config.json`、`previous-profile.json` | 主配置只持久化无认证信息的 `cage-managed://127.0.0.1:<port>` 和 revision。运行时从已验证来源库重建 SOCKS URL，端口或 revision 不匹配就拒绝使用。迁移先发布来源库，后发布主引用；两文件间中断后可重试。修复入口可重新应用有效来源，损坏密文仍然返回错误。历史设置快照只替换代理引用，保留其他字段。[主配置](../../internal/cage/config.go) · [历史快照处理](../../internal/workbench/settings.go) |
| 桌面手机配对库 | 原有默认文件为 `mobile-paired-device.json`，也支持已有的 `phones.json` 原地迁移，用途为 `workbench.mobile_pair.v1`。保留旧单设备派生 ID、多设备身份、去重及八设备上限。两个文件同时存在时报告冲突、保留两份原件。保存回调继续遵循 account → phones 的持锁顺序，密封过程不再获取账号锁。落盘成功后才替换活动记录。[配对存储](../../internal/workbench/mobile_pair_store.go) · [恢复与保存](../../internal/workbench/mobile_pair.go) |
| 独立移动助手 | 私有 `device.seed` 和 `saved-host.json` 分别使用 `mobilelink.cli.seed.v1` 和 `mobilelink.cli.host.v1`。用户主动导出的邀请或跨设备连接文件保留可传输的协议格式，用户指定的中继管理员令牌文件仍由其提供方管理。[身份](../../cmd/cage-mobile-link/state.go) · [已保存主机](../../cmd/cage-mobile-link/saved.go) |

封套带有 `CAGE-SEAL` 标记、版本、后端标识和用途。Windows 直接调用 crypt32 的 `CryptProtectData` 与 `CryptUnprotectData`，使用当前登录用户、`CRYPTPROTECT_UI_FORBIDDEN` 和绑定头部及业务用途的 Optional Entropy。临时明文缓冲区会清零，系统分配的结果缓冲区清零后调用 `LocalFree`。实测发现 DPAPI 对部分追加的尾字节仍可成功解密，因此每条记录还在 DPAPI 保护载荷内保存随机认证密钥，以 HMAC-SHA-256 覆盖精确密文字节。追加、截断、修改可见用途或篡改内容都会被拒绝。[封套接口](../../internal/host/seal.go) · [Windows 实现](../../internal/host/seal_windows.go)

迁移使用稳定的同目录锁文件协调不同进程。锁内重读、校验旧格式、写入私有临时封套、Sync，然后重新打开临时文件、解密并逐字节比对，校验业务结构后原子替换。Windows 读取句柄允许发布替换；遇到短暂共享冲突，仅限时重试同一份已核验的临时文件。保存或删除也必须先验证已有记录。错误用途、损坏封套、不可解密记录都不会被当作空库。无法验证时，代理授权失败，工作台拒绝恢复或续期相应联网状态。[原子发布与锁](../../internal/host/secret_file.go) · [Windows 文件操作](../../internal/host/record_lock_windows.go)

**平台差异。** Windows 新发布的秘密文件和运行目录使用当前用户独占 DACL。macOS/Linux 当前使用标识为 `posix-private` 的兼容封套、内容校验、文件所有者检查和严格 `0600` 权限，目录为 `0700`；该后端不提供内容加密。换 Windows 用户或系统后无法直接复用原用户的密文，应在原用户上下文恢复，或重新导入、配对。既有外部备份与用户显式导出物不参与原地迁移。[POSIX 后端](../../internal/host/seal_unix.go)

**Mihomo 运行期。** 工作核心仍需要可读的 YAML。活动配置、验证文件和预检目录具有私有权限。验证结束删除临时 YAML，候选进程退出后清理对应目录。正式核心确认退役后删除 `config.yaml`；服务启动时按锁、进程身份和文件所有者清扫遗留的私有配置与数字后缀临时文件。仍在使用或身份不明的配置被保留。Windows 通过已打开句柄取得文件身份，使先前观测无法误停并发替换后的新一代核心。诊断导出维持固定文件范围，测试逐项解压核对了文件名和内容。删除采用文件系统 unlink，不承诺介质级擦除。[生命周期](../../internal/managedproxy/runtime_files.go) · [预检清扫](../../internal/managedproxy/preflight_sweep.go) · [诊断导出测试](../../internal/diagnostics/secrets_export_test.go)

## 12-A · 会话如何建立

1. 桌面用户通过 Cage 原生应用进入。CLI 的原生输出通道核对父 PID、父进程映像与当前安装的壳文件身份，并要求标准输出为管道。无原生 owner 的桌面入口返回打开 Cage 应用的提示。独立移动助手的普通浏览器 `client` 入口在读取身份、建房或开始监听前拒绝。[桌面入口](../../internal/workbench/desktop_entry.go) · [宿主映像检查](../../internal/workbench/native_parent.go)
2. 服务端分别记录票据受众和权限档位。一次性票据有效期一分钟；兑换需要私有通道提供绑定受众和票据的 HMAC 证明。只有原生受众获得 trusted-view，受 SSH 验证的桌面连接使用 remote-desktop，配对手机只需基础会话。错误受众、裸 fragment、重放均不能获得 Cookie。启动新服务会重新生成控制与会话秘密。[签发与兑换](../../internal/workbench/session_exchange.go) · [SSH 私有入口](../../internal/workbench/remote_entry.go)
3. 原生启动器先在受限控制连接内兑换，然后经父进程管道把 Cookie 值交给独立 WebView 的原生 Cookie 管理器。原生存储写入完成后才导航到干净 URL；刷新桥仅向页面返回 URL。Windows、macOS 和 Linux 均限制导航与子资源。主页面 CSP 限定同源连接、特定端口的 WebSocket、图片、媒体和插件 frame。Go 的 CookieJar、HTTP 传输和本地 WebSocket 拨号同时核对协议、主机与端口，localhost 直接拨数字回环，跨源重定向停止。[回环客户端](../../internal/loopback/session.go) · [Windows 壳](../../desktop/windows/MainWindow.cs) · [macOS 壳](../../desktop/Cage.swift) · [Linux 壳](../../desktop/linux/cage-desktop.c)
4. 原生手机通过进程内绑定取得自己的视图凭据。移动 HTTP 服务关闭旧 `/link-bootstrap` 和 `/link-session` 签发方式。Android 同时连接多个主机需要支持独立 WebView profile，旧引擎限一个活动连接；iOS 使用每个连接独立的非持久化 WebView 存储。[移动视图](../../internal/mobilelink/browser.go) · [移动客户端](../../internal/mobilelink/nativeclient/client.go)

升级前退出旧版客户端和控制器，升级后以原 Windows 用户从桌面应用启动。独立部署的远端控制器也需要支持新的私有兑换证明。运行中的旧二进制和其他以同一用户权限任意执行的程序不在新服务的隔离边界内。

## 这次实际执行的离线验收

| 验证 | 结果及证据 |
| --- | --- |
| 仓库直接运行的 Go 包 | **23 个顶层用例通过，1 个跳过**。覆盖 `loopback`、`exitpolicy`、`cliconversation`、`durable` 和 `www/support`，另有 26 个子用例通过。跳过的是真实 Claude CLI 联调。 |
| 可用缓存范围内的 Go 源码隔离验收 | **33 个顶层用例通过，1 个跳过**。宿主密封与 ACL 4、代理来源库和生命周期 16、主配置 1、工作台 9、移动视图 1、独立助手 1、诊断 ZIP 1。跳过的旧预检符号链接用例需要 Windows 开发者模式。生产 DPAPI、文件锁、原子替换、票据兑换、CookieJar、拨号和诊断导出均实际执行；使用临时 Profile 和回环监听器。Mihomo 启停等无需执行的外部边界使用明确的替身，未将这些结果计作真实核心或完整工作台运行。 |
| DPAPI 与迁移故障 | 真机验证正常往返、跨用途与改写用途拒绝、密文尾部追加、截断和篡改拒绝。可注入 Protector 模拟临时文件读回失败，原文件逐字节保持一致。四个独立进程同时迁移一份旧记录连续通过 **40 轮**；另在正常 Windows 登录用户上下文复核 **20 轮**真实 DPAPI、DACL 与四进程迁移。 |
| 代理、配对、隐私 | 直接加载与 StoreReader 均迁移旧库；同尺寸和时间戳的损坏不能命中旧授权。验证了主配置与受保护来源之间的中断、重新应用、历史快照字段保留、两种文件名下的单/多手机迁移、持锁配对保存、损坏时拒绝覆盖/删除。诊断 ZIP 中，代理配置或配对文件数为 **0**，植入的秘密标记出现次数为 **0**。 |
| 会话与出站计数 | 实际运行 `connectController`、私有启动/兑换处理器、真实 Windows 父进程与命名管道检查。使用测试可执行文件模拟原生父/子进程布局，不启动 GUI。普通请求即使持有有效票据也无 Set-Cookie；私有、原生和远端受众得到各自的权限。第二个本机端口收到 **0** 个请求，越界负例中的 DNS 查询和公网 TCP 拨号为 **0**。测试期间没有发起公网请求。 |
| Windows C# | 用 .NET SDK **10.0.404**、本机 Windows Desktop 引用包和真实 Microsoft WebView2 Core/WinForms 程序集编译了 `desktop/windows` 下全部 **16 个 C# 文件**。Release 编译 **0 警告、0 错误**，仓库的 Cage.Windows.Tests 项目也已离线编译，并实际运行 `--session-policy-tests`，原生入口、资源和 WebSocket 端口策略测试通过。离线使用的两个 WebView2 程序集版本均为 **1.0.2478.35**；正式项目锁定 **1.0.4314.35**，仓库依赖未改。临时验证项目未执行发布、签名或安装。 |
| 前两阶段相关回归及静态检查 | Node **4 通过**，Python **11 通过**，含权限档位、账号接续、工作台插件、提供商 TLS 和 APT 来源策略。Node 守卫记录的真实 fetch/socket 尝试为 **0**。本次改动的 Go、JS/JSX 语法与 Git 空白检查通过。Linux amd64、macOS arm64 的密封文件测试代码已交叉编译。 |

本机为全新检出。离线环境使用 Go 1.27.4，并禁用工具链自动下载、模块代理与校验网络。完整工作台 Go 包的编译准备受锁定版本模块及已生成的 `internal/workbench/web/*` 缺失所限。源码隔离使用本机已有的 x/sys v0.38.0、YAML v3.0.4 和 Go 自带 HTTP 头解析代码。没有修改 go.mod/go.sum 以绕过依赖要求。没有执行真实 macOS/Linux 桌面壳、Android/iOS 设备、Mihomo 服务、真实 Claude 账号或完整打包烟测。前两阶段未在本轮重复执行的验收结果及各自边界见各阶段报告。

### 在依赖齐备的检出中复验

```powershell
$env:GOTOOLCHAIN = 'local'
$env:GOPROXY = 'off'
$env:GOSUMDB = 'off'
$env:GOVCS = '*:off'
go test ./internal/loopback ./internal/exitpolicy ./internal/cliconversation ./internal/durable ./www/support
go test ./internal/host -run 'Test(SystemProtector|SecretFileMigration|MigrationUsesCrossProcessLock|PublishedRecord)'
go test ./internal/managedproxy -run 'Test(LegacySources|StoppedRuntime|Sweep)'
go test ./internal/cage -run TestManagedConfigReferenceMigrationAndInterruptedApply
go test ./internal/workbench -run 'Test(PhoneSingle|PairSaveUnder|PrivateController|NativeCSP|WindowsNativeOwner|NativeOwnerRejects|PreviousProfileMigration)'
go test ./internal/mobilelink ./cmd/cage-mobile-link ./internal/diagnostics -run 'Test(MobileOnlyNativeView|CLIPairingPrivateStorage|ExportExcludesAllPrivateRecords)'
dotnet run --no-restore --project desktop/windows.tests/Cage.Windows.Tests.csproj -- --session-policy-tests
```

## 构建前最后一步

在**受信且可联网的维护机**上选定准备分发的 Claude Code 精确版本。当前提交中版本和三个 SHA-512 字段有意留空。先执行锁定脚本，检查主包、Linux amd64、Linux arm64 三个 128 位十六进制摘要和版本，再将锁文件纳入最终构建提交。

```powershell
$claudeVersion = Read-Host '输入要分发的 Claude Code 精确版本 X.Y.Z'
node scripts/pin-claude-version.mjs $claudeVersion
if ($LASTEXITCODE -ne 0) { throw 'Claude Code 锁定失败' }
git diff -- internal/cage/tool-versions.env
```

锁值会嵌入新构建的 Cage。已有 Linux 客机在更新客户端后，通过维护窗口执行 `cage update-tools` 切换到已核验版本。Windows 构建和可选安装包步骤沿用第一阶段报告；本次离线验收没有调用 registry 或写入猜测的摘要。[锁定脚本](../../scripts/pin-claude-version.mjs) · [锁文件](../../internal/cage/tool-versions.env) · [Windows 构建步骤](HARDENING-APPLIED.md#本地构建-windows-x64-客户端)

## 第三阶段实施文件清单

下表对应 `git diff --name-status fb7a2f75 9ecb321a`。A 表示新增，M 表示修改。报告和第一阶段报告顶部的索引随后单独提交。

| 仓库目录 | 变更文件 |
| --- | --- |
| `cmd/cage-client` | M [main.go](../../cmd/cage-client/main.go) |
| `cmd/cage-mobile-link` | M [README.md](../../cmd/cage-mobile-link/README.md)　M [main.go](../../cmd/cage-mobile-link/main.go)　M [saved.go](../../cmd/cage-mobile-link/saved.go)　A [sealed_state_test.go](../../cmd/cage-mobile-link/sealed_state_test.go)　M [state.go](../../cmd/cage-mobile-link/state.go)　M [workbench_test.go](../../cmd/cage-mobile-link/workbench_test.go) |
| `cmd/cage` | M [main.go](../../cmd/cage/main.go)　M [proxy.go](../../cmd/cage/proxy.go) |
| `desktop` | M [AccountDevice.swift](../../desktop/AccountDevice.swift)　M [Cage.swift](../../desktop/Cage.swift) |
| `desktop/linux` | M [cage-desktop.c](../../desktop/linux/cage-desktop.c)　M [test-smoke.mjs](../../desktop/linux/test-smoke.mjs) |
| `desktop/windows.tests` | M [Program.cs](../../desktop/windows.tests/Program.cs)　A [SessionPolicyTests.cs](../../desktop/windows.tests/SessionPolicyTests.cs) |
| `desktop/windows` | M [MainWindow.cs](../../desktop/windows/MainWindow.cs)　M [UpdatePolicy.cs](../../desktop/windows/UpdatePolicy.cs) |
| `internal/cage` | M [config.go](../../internal/cage/config.go)　A [config_secret_test.go](../../internal/cage/config_secret_test.go) |
| `internal/diagnostics` | M [redact.go](../../internal/diagnostics/redact.go)　A [secrets_export_test.go](../../internal/diagnostics/secrets_export_test.go) |
| `internal/host` | M [private_unix.go](../../internal/host/private_unix.go)　M [private_windows.go](../../internal/host/private_windows.go)　A [record_lock_unix.go](../../internal/host/record_lock_unix.go)　A [record_lock_windows.go](../../internal/host/record_lock_windows.go)　A [seal.go](../../internal/host/seal.go)　A [seal_test.go](../../internal/host/seal_test.go)　A [seal_unix.go](../../internal/host/seal_unix.go)　A [seal_windows.go](../../internal/host/seal_windows.go)　A [seal_windows_test.go](../../internal/host/seal_windows_test.go)　A [secret_file.go](../../internal/host/secret_file.go) |
| `internal/loopback` | A [session.go](../../internal/loopback/session.go)　A [session_test.go](../../internal/loopback/session_test.go) |
| `internal/managedproxy` | M [applied.go](../../internal/managedproxy/applied.go)　M [config_cache.go](../../internal/managedproxy/config_cache.go)　M [config_cache_test.go](../../internal/managedproxy/config_cache_test.go)　M [core.go](../../internal/managedproxy/core.go)　M [platform_linux.go](../../internal/managedproxy/platform_linux.go)　M [platform_windows.go](../../internal/managedproxy/platform_windows.go)　M [preflight.go](../../internal/managedproxy/preflight.go)　M [preflight_sweep.go](../../internal/managedproxy/preflight_sweep.go)　M [preflight_sweep_test.go](../../internal/managedproxy/preflight_sweep_test.go)　M [preflight_test.go](../../internal/managedproxy/preflight_test.go)　A [runtime_files.go](../../internal/managedproxy/runtime_files.go)　A [runtime_files_other.go](../../internal/managedproxy/runtime_files_other.go)　A [runtime_files_windows_test.go](../../internal/managedproxy/runtime_files_windows_test.go)　A [sealed_store_test.go](../../internal/managedproxy/sealed_store_test.go)　M [store.go](../../internal/managedproxy/store.go)　M [store_test.go](../../internal/managedproxy/store_test.go) |
| `internal/mobilelink` | M [backend.go](../../internal/mobilelink/backend.go)　M [browser.go](../../internal/mobilelink/browser.go)　M [link_test.go](../../internal/mobilelink/link_test.go)　A [private_browser_test.go](../../internal/mobilelink/private_browser_test.go) |
| `internal/mobilelink/nativeclient` | M [client.go](../../internal/mobilelink/nativeclient/client.go)　M [client_test.go](../../internal/mobilelink/nativeclient/client_test.go) |
| `internal/remotehost` | M [connector.go](../../internal/remotehost/connector.go)　M [connector_test.go](../../internal/remotehost/connector_test.go)　M [types.go](../../internal/remotehost/types.go) |
| `internal/workbench` | M [agent_socket.go](../../internal/workbench/agent_socket.go)　M [cli_channel_test.go](../../internal/workbench/cli_channel_test.go)　M [control_lifecycle.go](../../internal/workbench/control_lifecycle.go)　M [desktop.go](../../internal/workbench/desktop.go)　M [desktop_entry.go](../../internal/workbench/desktop_entry.go)　M [desktop_trusted_view_test.go](../../internal/workbench/desktop_trusted_view_test.go)　M [host_cli_client.go](../../internal/workbench/host_cli_client.go)　M [mobile_cli_e2e_test.go](../../internal/workbench/mobile_cli_e2e_test.go)　M [mobile_pair.go](../../internal/workbench/mobile_pair.go)　A [mobile_pair_store.go](../../internal/workbench/mobile_pair_store.go)　M [mobile_pair_test.go](../../internal/workbench/mobile_pair_test.go)　M [mobile_transcript_browser_test.go](../../internal/workbench/mobile_transcript_browser_test.go)　A [native_owner_windows_test.go](../../internal/workbench/native_owner_windows_test.go)　A [native_parent.go](../../internal/workbench/native_parent.go)　A [native_parent_darwin.go](../../internal/workbench/native_parent_darwin.go)　A [native_parent_linux.go](../../internal/workbench/native_parent_linux.go)　A [native_parent_other.go](../../internal/workbench/native_parent_other.go)　A [native_parent_windows.go](../../internal/workbench/native_parent_windows.go)　A [phone_seal_test.go](../../internal/workbench/phone_seal_test.go)　A [private_session_test.go](../../internal/workbench/private_session_test.go)　M [proxy.go](../../internal/workbench/proxy.go)　M [remote_entry.go](../../internal/workbench/remote_entry.go)　M [remote_plugins_test.go](../../internal/workbench/remote_plugins_test.go)　M [safety.go](../../internal/workbench/safety.go)　M [server.go](../../internal/workbench/server.go)　M [server_test.go](../../internal/workbench/server_test.go)　A [session_exchange.go](../../internal/workbench/session_exchange.go)　M [session_tickets.go](../../internal/workbench/session_tickets.go)　M [settings.go](../../internal/workbench/settings.go)　M [storage_recovery_test.go](../../internal/workbench/storage_recovery_test.go) |
| `mobile/android/src/io/github/leexeo/cage/mobile` | M [MainActivity.java](../../mobile/android/src/io/github/leexeo/cage/mobile/MainActivity.java) |
| `mobile/bindings` | M [client.go](../../mobile/bindings/client.go) |
| `mobile/ios/CageMobile` | M [CageMobile.swift](../../mobile/ios/CageMobile/CageMobile.swift)　M [NativeConnection.h](../../mobile/ios/CageMobile/NativeConnection.h)　M [NativeConnection.m](../../mobile/ios/CageMobile/NativeConnection.m) |
| `scripts` | M [agent-client-smoke.mjs](../../scripts/agent-client-smoke.mjs)　A [private-workbench-fixture.mjs](../../scripts/private-workbench-fixture.mjs)　M [test-linux-install.sh](../../scripts/test-linux-install.sh)　M [test-macos-install.mjs](../../scripts/test-macos-install.mjs) |
| `ui/scripts` | M [mobile-cli-live-smoke.mjs](../../ui/scripts/mobile-cli-live-smoke.mjs)　M [mobile-transcript-smoke.mjs](../../ui/scripts/mobile-transcript-smoke.mjs)　M [shared-cli-live-smoke.mjs](../../ui/scripts/shared-cli-live-smoke.mjs) |
| `ui/src` | M [account.jsx](../../ui/src/account.jsx)　M [api.js](../../ui/src/api.js)　M [main.jsx](../../ui/src/main.jsx)　M [remote-hosts.jsx](../../ui/src/remote-hosts.jsx) |
