# Claude Cage 最终增量安全复审与编译放行报告

## 最新 HEAD 复检 · 56333d1c

**[BLOCK - 需修复以下阻塞项后再编译]**

本次独立核对 `a0c62ac34094dba39d4560ee4090bcbe6c24a6d1..56333d1c05cd9e803734a83425e79d8a951340b8`，分支为 `security-hardening`。期间只有一笔提交，涉及 107 个路径，其中 60 个 Go 文件分属 11 个包目录。上次报告在候选提交中的 Git blob 为 `5c94eece79c90603d0caed199bb50b4009eeaf27`。下文引用的源码行号均指 `56333d1c`。后面的历史报告保留上次行号及当时的结论。

**阻止放行的直接原因**是 Agent 设置补丁仍可把受保护的权限模式带入最终配置，Guest 归档安装、服务安装和会话接续也未统一经过修复后的检查。Windows 发布构建还有独立的 B6 阻塞。原生队列从干净 URL 注册、领取和完成的旧故障已经修通。

### 逐项对照上次报告

| 编号 | 复检判定 | 最新代码或独立验证 |
| --- | --- | --- |
| B1 权限与设置 | **未闭合** | 通用 Agent 已使用单独的 `-agent` 证明，完整设置入口要求原生授权。`settings.patch` 自己合并和解码字段时仍有差异，见下文。`internal/workbench/agent_transport.go:56`、`internal/workbench/trusted_login.go:45`、`internal/workbench/agent.go:535`。 |
| B2 原生窗口队列 | **原故障已闭合** | 三端壳改用专用注册操作，后端把证明绑定于 origin、窗口和 owner，完成回执须与领取窗口一致。用生产 JS 消费者和 Go 队列处理器的回环契约用例实际取得完成回执。真实三端壳联调仍待验。`ui/src/agent-native.js:107`、`internal/workbench/agent_native.go:158`、`internal/workbench/agent_native.go:318`、`desktop/windows/MainWindow.cs:761`、`desktop/Cage.swift:853`、`desktop/linux/cage-desktop.c:1386`。 |
| B3 特权工件交接 | **原列钥匙、deb、sudoers 已修；相邻归档路径仍阻塞** | 钥匙和 deb 在特权暂存目录校验并使用同一份文件。实际运行了本地交接回归。插件的 archive 分支仍重新按 Guest 用户路径取件。`internal/cage/repository-key.sh:31`、`internal/cage/guest-tools.sh:182`、`agent-vm.setup.sh:119`、`internal/workbench/linux-app-install.sh:206`。 |
| B4 有效 APT 源 | **原 Desktop 安装/修复入口已修；初装服务阶段未闭合** | Desktop 首次包操作前已准备快照，解析器也处理 Deb822 续行及有效源目录。独立生成的 services 阶段仍使用系统默认源。`internal/cage/claude-desktop-install.sh:21`、`internal/cage/apt_source_policy.py:31`、`internal/cage/apt_source_policy.py:207`、`internal/cage/guest.go:223`。 |
| B5 提供商 HTTPS | **新建受管终端已修；接续前置探测未闭合** | 正式启动的设置被冻结，CCS 配置作为数据传入。active/handoff 探测仍从 Guest 用户可写位置加载执行检查的程序。`internal/workbench/cli_channel.py:1126`、`internal/workbench/mobile_cli_identity.py:273`、`internal/workbench/mobile_cli_http.go:127`、`internal/workbench/cli_channel.go:198`。 |
| B6 正式构建 | **未通过** | 锁版本 `go build -mod=readonly ./...` 退出 1，缺模块和 `web/*`；正式 Windows 项目 `dotnet restore --locked-mode` 退出 1，报 NU1100。仓库只读链接检查 26/26 不合格。详细结果见下表。 |
| J1 插件边界 | **部分闭合** | 宿主枚举、图标、视图与反向注册已收敛，内嵌服务器的 5 个工具描述符与冻结清单逐项一致。Guest 打包和桌面应用 resolver 的宿主读文件路径仍不受同一目录句柄约束。`internal/hostbridge/external.go:121`、`internal/workbench/remote_plugin_bridge.go:381`、`internal/workbench/host_tools_guest.go:94`、`internal/workbench/desktop_apps.go:85`。 |
| J2 Windows 共存及 npm 安装 | **原默认路径及入口已闭合** | 固定 D 盘与 LocalAppData 均使用 CageHardened，默认 Profile、窗口和更新管道已经分开。npm 平台安装导出拒绝执行。源码及 Node 策略测试通过，新旧 NSIS 安装包并存尚未实测。`packaging/windows/Cage.nsi:278`、`internal/cage/config.go:27`、`desktop/windows/Backend.cs:15`、`desktop/windows/Program.cs:54`、`desktop/windows/CliUpdatePipe.cs:31`。 |
| J3 跨进程更新 | **磁盘旧写与回滚已闭合；运行态仍有竞态** | 精确密文摘要在记录锁内比较，条件保存和过期回滚测试通过。业务入口停核心在先，确认候选版本在后，冲突方仍能影响胜出方的运行状态。`internal/host/secret_file.go:260`、`internal/managedproxy/store.go:234`、`internal/workbench/proxy.go:679`。 |
| J4 二进制身份迁移 | **已闭合** | 普通加载拒绝歧义旧 seed，显式恢复核对独立指纹，已迁移记录受格式标记保护。Windows 上两个身份回归通过。`cmd/cage-mobile-link/state.go:57`、`cmd/cage-mobile-link/state.go:125`、`cmd/cage-mobile-link/state.go:143`。 |
| J5 剪贴板 | **原路径已闭合** | 宿主写入要求有期限、目标匹配且可一次性消费的复制请求。普通网页复制只提示用户确认；原生队列双方都限制动作。独立 Node 测试覆盖普通点击、重复回执和焦点变化。`ui/src/remote-input.js:469`、`ui/src/remote-input.js:477`、`internal/workbench/agent_native.go:100`、`ui/src/agent-native.js:89`。 |
| J6 远程凭据输出 | **误写终端与文件已闭合；对端绑定未实现** | 签发前检查实际输出句柄并用同一句柄编码。普通文件、空设备拒绝，匿名管道通过。`ModeNamedPipe` 单独不能认证读端。若验收要求仅允许指定 SSH/手机助手领取凭据，还需绑定 IPC 对端；此差异以同一 OS 用户可访问控制记录为前提。未见匿名浏览器借此获得会话。`internal/workbench/remote_entry.go:83`、`internal/workbench/remote_entry.go:129`。 |
| N1、N2 归档发布器和提示 | **原列两项已修** | Claude 发布器检查输入句柄及大小、逐级打开受信目录，再按目录句柄替换。移动指南和 npm 帮助已更正。Claude 真实三包的摘要与来源没有在本次离线复检中重新认证。`internal/cage/publish_claude.py:19`、`internal/cage/publish_claude.py:49`、`internal/cage/publish_claude.py:78`、`docs/guide/mobile.md:43`、`packaging/npm/launcher.mjs:76`。 |

**与 16 项历史风险的对应关系。** H1 的安装出口和默认 Windows 共存、H3 的 Claude Desktop 主钥交接、M4 的手动剪贴板路径，按上表的新证据更新。H2、H6、H7、M3 仍有与此次复检相关的开放项。M1 的 Windows 密封已定向验证，POSIX 保密范围沿用原结论；M2 的原生定位授权已与一般 Agent 凭据分离；M5 的普通浏览器旧入口与合法远程凭据的交付边界分别见 B2、J6。H4、H5、H9、L1 沿用上次对原触发路径的结论，H8、I1 的来源证明仍待补。下方旧表描述的是上次提交。

### 需要修复的代码

1. **BLOCKER · B1，字段授权与解码使用不同的名称匹配规则。** `protectedAgentSetting` 使用 `strings.ToLower`；`mergeAgentSettings` 允许把未经精确字段白名单校验的原键加入 map。随后 `encoding/json` 对结构体标签使用 Unicode 折叠匹配，`DisallowUnknownFields` 也会接受这种等价键。两种规则并不等价。独立运行的标准库用例只使用无敏感含义的 `status` 字段，确认存在被前一种规则区分、被后一种规则当作同一字段并覆盖已有值的键。生产补丁中的 `claude_permission_mode` 受此差异影响。该 handler 直接调用 `applyWithOptions`，未经过完整设置入口的原生授权复核。建议只接收与可写 schema **逐字节匹配**的规范键，并在操作锁内对解码后的实际敏感值再比较一次。证据见 `internal/workbench/agent.go:498`、`internal/workbench/agent.go:504`、`internal/workbench/agent.go:525`、`internal/workbench/agent.go:535`、`internal/workbench/agent.go:565`。

2. **BLOCKER · B3 同类路径，插件归档未交接同一份受验证字节。** 插件 Desktop 声明正式支持 archive 类型。下载阶段的摘要可省略；即使有摘要，校验发生在 Guest 用户目录，特权解包阶段仍重新打开该用户的归档路径。后续会把部分文件设置为特权模式。前提是实际执行该类安装且 Guest 用户暂存内容可被并发更改。影响边界是客机。应要求受信摘要，将归档复制到 root 独占暂存区，在同一快照上验证、检查归档成员、解包，然后按批准清单设置权限。证据见 `internal/hostbridge/desktop_app.go:117`、`internal/workbench/linux-app-install.sh:22`、`internal/workbench/linux-app-install.sh:79`、`internal/workbench/linux-app-install.sh:121`、`internal/workbench/linux-app-install.sh:206`、`internal/workbench/linux-app-install.sh:226`。

3. **BLOCKER · B4，容器服务安装没有自己的源/钥匙快照。** 云客机制作脚本把 tools 和 services 分为两个独立 `engine exec`。前一进程导出的 `CAGE_APT_CONFIG` 不会传递给后一进程，tools 结束时还会清理快照。services 返回 `GuestSetup`，直接拼接 APT 引导及依赖安装；缺少该变量时，依赖安装传入 `/dev/null`，APT 回到系统配置。在已有额外源或两阶段间配置发生变化时，无法保证这一阶段只消费前一步审核的源。修复应在 services 的受管入口、第一次包操作之前自行生成并使用快照，兼顾当前以 zsh 运行该段和 Bash helper 的解释器要求。证据见 `deploy/cloud/build-guest.sh:114`、`deploy/cloud/build-guest.sh:119`、`cmd/cage/main.go:768`、`internal/cage/guest.go:223`、`internal/cage/guest-setup.sh:3`。

4. **BLOCKER · B5，接续检查的执行程序仍由 Guest 工作用户控制。** 新终端使用安装在受控目录中的程序；恢复或自动接续先经 `runCLIChannel` 执行 active/handoff。此分支使用登录 shell，并从工作用户 HOME 下的缓存选择检查程序，启动时只查文件存在；Python 再从同目录载入提供商策略并调用 CLI 枚举会话。安装阶段曾校验压缩包，不能证明下次探测时的字节仍相同。若模型能写该 Guest 用户目录，凭据前置检查的完整性就不能成立。本次没有启动真实供应商 CLI 或观测到凭据发送。应让涉及身份、恢复和提供商的探测与正式启动共用受保护的 helper、策略文件和固定解释器，状态数据仍可留在用户目录。证据见 `internal/workbench/mobile_cli_http.go:115`、`internal/workbench/mobile_cli_http.go:127`、`internal/workbench/cli_channel.go:193`、`internal/workbench/cli_channel.go:199`、`internal/workbench/cli_channel.go:220`、`internal/workbench/cli_channel.py:739`、`internal/workbench/cli_channel.py:755`。

5. **MAJOR · J1，宿主向 Guest 发送插件材料时还有两处按路径重读。** Guest MCP 打包先判断目录项类型和大小，再用 `os.ReadFile(path)` 重新打开，归档随后交给 Guest。桌面应用 resolver 也从宿主插件路径直接整文件读取，读完才比较 256 KiB 上限；未命中已审核快照的安装计划仍会构造该脚本。若安装目录或其中的路径可被替换，读取结果和上限检查可能失去约束，宿主目录外的内容可能进入客机。这两处均应复用本提交新增的目录句柄约束，在同一已打开文件上核验并限长读取。证据见 `internal/workbench/host_tools_guest.go:74`、`internal/workbench/host_tools_guest.go:94`、`internal/workbench/host_tools_guest.go:295`、`internal/workbench/desktop_apps.go:85`、`internal/workbench/desktop_app_sources.go:83`。

6. **MAJOR · J3，存储冲突发生前已经停止运行核心。** `applyProxy` 在行 670 关闸，行 679 停核心，到行 700 才条件保存。另一进程已生效时，旧候选可能先中断当前服务，再收到 `ErrStoreChanged`；此时 `saved` 仍为假，回滚分支直接返回。磁盘数据得以保留，可用性仍受影响。应让改变运行状态的各进程共用一次生命周期事务，在事务内核准候选版本，再关闭对应代际的核心；保留真正撤销不安全路线的及时关闸行为。证据见 `internal/workbench/proxy.go:657`、`internal/workbench/proxy.go:670`、`internal/workbench/proxy.go:679`、`internal/workbench/proxy.go:685`、`internal/workbench/proxy.go:700`。

7. **MAJOR · 新增，全局操作锁跨越 HTTP 请求体读取。** `saveSettings` 取得 `s.op` 后才在 `proposedWithOptions` 中读 JSON。服务设置了请求头超时和空闲超时；正常已认证请求体没有对应的读取期限。15 秒超时仅用于等锁，取得锁后不再约束读取。因此一个中途停顿的合法设置请求可以长时间阻塞其他工作台操作，直至断开或上下文取消。应先在锁外限长读取、保留字段是否出现，再持锁继承当前值、鉴权及提交。这个锁等待问题没有被当作已证实的互斥死锁。证据见 `internal/workbench/server.go:337`、`internal/workbench/server.go:900`、`internal/workbench/server.go:992`、`internal/workbench/jobs_service.go:16`。

### 本次实际验证

| 范围 | 实际结果 |
| --- | --- |
| Go 正式联编 | Windows/amd64，Go 1.27.4，工具链本地、模块代理仅指向本机文件缓存、禁止 VCS 下载。`go build -mod=readonly ./...` 退出 1，缺 `golang.org/x/sys v0.49.0`、`al.essio.dev/pkg/shellescape v1.6.1` 等，`internal/workbench/server.go:40` 的 `web/*` 无匹配文件。仓库自己的检查识别出 26 个不可用 Git 链接，`core.symlinks=false`。 |
| Go 源码与隔离回归 | 对 11 个变更包目录和仓内依赖按 Windows/amd64、Linux/amd64、Darwin/arm64 选文件作语法及部分类型检查。未确认新增行产生本地符号或签名断裂；缺失的外部接口和 cgo 链接仍未验证。临时模块的 **12 个定向用例通过**，含 5 个密封/ACL/锁用例、1 个 Store 条件更新用例、2 个身份恢复用例、4 个窗口/管道用例。使用当前提交源码、本机 `x/sys v0.38.0` 和 UUID 库；窗口队列测试用管道替代原生桥、使用真实回环 HTTP，隔离环境代替了无关控制器依赖。 |
| Windows 壳 | .NET 10.0.404。测试项目编译及 `--session-policy-tests` 成功。16 个壳源文件使用本机 WebView2 1.0.2478.35 单独编译，0 警告、0 错误。**正式锁定还原失败**，报 NU1100，缺 WebView2 1.0.4314.35、ILLink 等。`Assert-WindowsWorkbench` 和 NSIS 共存安装未执行。 |
| Node、Python、Bash | Node 87 通过、1 跳过；Python 17 通过、2 跳过。Python 的沙箱临时文件替换失败后，在系统临时目录复跑得到此结果。Git Bash 的特权文件交接及双架构 Claude 归档用例通过，包源和包管理工具使用测试替身。8 个 shell 脚本、14 个 JS/MJS、11 个 Python、1 个 JSON 通过语法或解码检查。未执行真实 Debian APT、外部 CLI 认证或移动设备联调。 |
| 历史锁值与审计范围 | `internal/cage/tool-versions.env` 和上次 HEAD 的 Git blob 相同，仍为 Claude Code 2.1.332 和三份既有 SHA-512。上次 H8/I1 的独立构建来源证据没有随此次修复提交补齐。复检期间没有公网请求，业务源码和 Git HEAD 保持原状。 |

**再次放行的依据**应包括上述剩余路径的修复或适用重大项的明确处置，以及同一修复提交、真实 UI 资源和正式锁版本的一次成功联编及 Windows 自检。仅补齐依赖不能关闭 B1，也不能替代对其余调用路径的复核。

---

## 历史复审 · a0c62ac3

## 1. 最终放行裁决

**[BLOCK - 需修复以下阻塞项后再编译]**

复审的是 `security-hardening` 的 **`a0c62ac34094dba39d4560ee4090bcbe6c24a6d1`**，基线为 `d028d4b331445a88af71b356d333eb9119e728d5`。最直接的两项证据是，通用 Agent 通道仍能以桌面信任身份提交敏感设置，原生窗口任务消费者仍依赖新版壳已经删除的 URL fragment。客机 APT 还存在“验过的字节”和“特权进程最终使用的字节”不同的路径。即使补齐编译缓存，这些问题仍成立。

**本检出也不具备完整 Windows 编译条件。** 锁版本的离线 Go 构建退出 1，工作台缺少嵌入资源，发布版 NuGet 还原失败。仓库自己的只读链接检查识别出 26 个 Git 链接，26 个均是不可用的占位文件。目前没有证据把这些失败归因为新的 Go 未定义符号。本报告没有授予发版、签名或安装许可。

| 核验 | 本次独立取得的结果 |
| --- | --- |
| 差异范围 | 起始工作树干净。`git diff d028d4b..a0c62ac3` 涉及 9 个提交、327 个路径、37,963 行增加、8,827 行删除。全差异纳入文件、变更块和危险调用筛查，另追踪调用它们的未改文件。包含 191 个 Go 文件、14 个 UI 语言包和 8 个历史审计产物。`git diff --check` 无输出。行号均指被审 HEAD。 |
| Go 静态联编检查 | 通过 `go/build`、`go/parser`、`go/types` 对 23 个变更包目录及其主模块内依赖按平台选文件，并交叉检索变更符号的调用点，包含包内和外部测试。检查 Windows/amd64、Linux/amd64、Darwin/arm64、Android/arm64、iOS/arm64。逐目标建立本地包依赖和类型关系，未发现可确认的本地循环导入、缺字段、错参、重复声明或未使用导入。每目标仍有 66–68 个非主模块导入路径未由这次类型检查解析，cgo 与外部包的诊断有级联误报。此结果不能替代锁版本编译器和链接器。 |
| 真正执行的 Go 构建和测试 | Windows Go 1.27.4，`GOTOOLCHAIN=local`，禁止 VCS 下载，仅用本机文件模块代理。`go build -mod=readonly ./...` 缺少 `x/sys v0.49.0`、`shellescape v1.6.1` 等精确模块，也报 `internal/workbench/server.go:40` 的 `web/*` 无匹配文件。直接运行的 `internal/loopback`、`internal/exitpolicy`、`internal/cliconversation`、`www/support` 四个包测试通过。 |
| Windows 密封和父进程 | 在临时模块使用被审源码、真实系统 DPAPI、DACL、文件锁及临时 Profile。4 个密封/迁移/跨进程锁/ACL 用例、1 个父映像及输出管道用例通过。系统保护器用例实际调用 DPAPI；其中的迁移故障注入用例另用测试 AEAD。隔离模块采用本机已有的 `x/sys v0.38.0`；父进程用例使用仓库的两份测试程序模拟安装布局。隔离的密封包也通过 Linux/amd64、Darwin/arm64 测试二进制交叉编译。 |
| Windows 壳 | .NET SDK 10.0.404。`Cage.Windows.Tests`、`UpdateFlow` 两个原测试项目编译成功，`--session-policy-tests` 通过。另将全部 16 个 Windows 壳 C# 源文件用本机 WebView2 Core/WinForms 1.0.2478.35 编译，0 警告、0 错误。正式项目的锁定还原报 NU1100，缺 WebView2 1.0.4314.35、ILLink 和运行包等。完整 publish、真实 WebView2 自检、NSIS 安装/卸载均未执行。 |
| 前端与脚本 | 38 个变更 JS/MJS 文件经 `node --check`，12 个 Python 文件经 AST 解析，15 个 JSON 文件可解码，7 个 PowerShell 脚本通过语法解析。权限、提供商和 APT 策略 Python 用例 11/11，通过；权限、剪贴板、插件视图、锁值脚本 Node 用例 17/17，通过。另以生产消费者和无 fragment 的假原生响应验证出 B2。UI 构建目录及部分 npm 缓存缺失，JSX/Vite 发布构建、GTK/Swift、Android/iOS 原生构建未验。 |

所有检查均在本地进行。依赖工具使用关闭或仅文件类型的软件源。沙箱临时目录曾拒绝测试所需的原子重命名；改用正常系统临时目录后，上表所列定向测试通过。没有请求公网、下载发行物、使用真实账号、启动生产控制器或修改业务源码。

### Go 包与原生构建边界

| 变更包目录 | 重点检查的跨文件契约 |
| --- | --- |
| 根包、`cmd/cage`、`internal/cli`、`internal/cage` | 受管工具前导、容器/VM 安装脚本组装、配置引用和双层配置保存。`assets.go`、`cmd/cage/main.go:760`、`internal/cage/config.go:93`。 |
| `cmd/cage-client`、`cmd/cage-mobile-link`、`internal/mobilelink`、`internal/mobilelink/nativeclient`、`mobile/bindings` | 桌面所有者入口、四参数 `OpenWorkbench`、服务端 JSON 证明、移动 `ViewSession`、Android 专用代理接口。见 `cmd/cage-client/main.go:93`、`cmd/cage-mobile-link/main.go:239`、`internal/mobilelink/backend.go:36`、`internal/mobilelink/nativeclient/client.go:426`。移动绑定是单独的 Go module。 |
| `internal/workbench`、`internal/loopback`、`internal/remotehost`、`internal/hostbridge` | 控制器请求、票据 audience、SSH transport、插件启动/重启、窗口/消费者协议。见 `internal/workbench/desktop.go:211`、`internal/remotehost/connector.go:291`、`internal/hostbridge/external.go:329`。Go 函数签名能够吻合，B2 的错误发生在 JSON/JS 契约。 |
| `internal/host`、`internal/hostproxy`、`internal/managedproxy`、`internal/proxyimport`、`internal/exitpolicy` | Windows DPAPI/lock、Unix 对应实现、Linux/Android 系统代理的互斥选入、`inactiveCore` 三组平台实现、TLS 规范化与出口查询参数。见 `internal/host/record_lock_unix.go:1`、`internal/hostproxy/proxy_linux.go:1`、`internal/hostproxy/proxy_android.go:21`、`internal/managedproxy/runtime_files_other.go:1`、`internal/proxyimport/surge.go:171`。 |
| `internal/appupdate`、`internal/cliconversation`、`internal/diagnostics`、`internal/testrelay`、`www/support` | 禁用更新后的导出签名、移动对话的传输错误、诊断导出、测试证书的引用范围与支持请求。见 `internal/appupdate/disabled.go:62`、`internal/cliconversation/provider.go:285`、`internal/diagnostics/secrets_export_test.go`、`internal/testrelay/server.go:17`。 |

`native_parent_windows.go` 用内核进程映像查询且关闭句柄；Linux 取 `/proc` 映像，Darwin 取 `kern.procargs2`，其他平台拒绝。安装树的身份比较在 `internal/workbench/native_parent.go:22`、行 35。`desktop/windows/Backend.cs:19`、行 69、77 给出实际后端路径、stdout 管道与父 PID，正常构建布局与比较目标一致。未发现 `CageHardened` 必须改名为另一个 exe 才能通过此检查的证据。Linux GTK/Swift 的源码审查，以及 Objective-C/Java 与 gomobile 调用的静态核对，均未替代相应系统编译器。

## 2. 16 项历史风险闭合核对表

编号沿用 `REPORT.md` 的 H1–H9、M1–M5、L1、I1。括号内是加固设计编号。表中“已彻底闭合”限定于该行的原始触发路径及被审源码。第 09 项的可信构建输入与第 06 项的 Claude 包锁分别核对。中继在表后单列。

| 历史风险 | 状态 | HEAD 证据和判断 |
| --- | --- | --- |
| H1 宿主更新（04-A） | 存在漏洞 | 加固程序的 Go、Swift、C#、GTK、UI 和 npm 常规入口已停用。见 `internal/appupdate/disabled.go:33`、`internal/appupdate/package_linux.go:9`、`desktop/Updates.swift:652`、`desktop/UpdateInstaller.swift:13`、`desktop/windows/AppUpdater.cs:17`、`desktop/linux/cage-desktop.c:539`、`packaging/linux/install-update:2`、`packaging/npm/launcher.mjs:90`。发行的 npm 平台模块仍导出可执行的安装函数；Windows 默认还可转交给已打开的旧版本窗口。见 J2。没有发现新引入的隐藏官方强制覆盖开关。 |
| H2 宿主插件（03-A） | 存在漏洞 | `internal/hostbridge/market.go:158`、`internal/hostbridge/market.go:180` 拒绝市场取图、读取和安装。`internal/hostbridge/external.go:316`、`internal/hostbridge/external.go:334`、`internal/hostbridge/host_plugin_command.go:18` 验摘要后只执行内嵌 Python。安装目录枚举、图标、视图和反向桥服务端注册仍接受其他内容。见 J1。 |
| H3 Claude Desktop APT 主钥（07-B） | 存在漏洞 | `internal/cage/repository-key.sh:4`、`internal/cage/repository-key.sh:18` 确实筛选单一主钥并复核导出。`internal/cage/claude-desktop-install.sh:25` 在特权安装前重开来宾用户可写文件。`internal/cage/claude-desktop-install.sh:30` 仅检查一个旧源文件名。见 B3、B4。 |
| H4 客机文件触发宿主执行（01-A） | 已彻底闭合 | `internal/workbench/desktop_file_open.go:112` 将 claim 归一为 reveal；本地/远程下载末端 `internal/workbench/browser_file_desktop.go:194` 与客机请求均到 `internal/workbench/desktop_file_policy.go:20`。Windows 用 `SHOpenFolderAndSelectItems`，macOS 用 `open -R --`，Linux 用 `FileManager1.ShowItems`，失败直接报错。见 `internal/workbench/desktop_file_reveal_windows.go:55`、`internal/workbench/desktop_file_reveal_unix.go:16`。Windows 剩余 `UseShellExecute=true` 的参数为枚举映射的固定网页及系统通知设置，见 `desktop/windows/MainWindow.cs:663`、`desktop/windows/MainWindow.cs:758`。客机 `gio open`、宿主启动自身应用的 `open -a` 均有独立数据来源。 |
| H5 Claude Code 跟随 npm latest（06） | 已彻底闭合 | `internal/cage/tool-versions.env:15` 为 **2.1.332**，行 16–18 的 MAIN、AMD64、ARM64 均为 128 位小写十六进制 SHA-512。`internal/cage/guest-tools.sh:103`、`internal/cage/guest-tools.sh:124` 使用精确版本，`internal/cage/publish_claude.py:17` 按私有快照重算，行 42、50、57 核对主包、唯一普通成员及 ELF 架构。受管包装器行 87 关闭自动更新。本机 npm 内容缓存未找到三个对应 blob，未独立重算真实发布包，旧客机升级也未验。 |
| H6 客机新签名者/遗留引导（08-A） | 存在漏洞 | `agent-vm.setup.sh:87` 和行 103 限制预装项并检查源。另一路 Desktop 维护、插件已存在的 vendor 源及提权交接未满足同一规则。见 B3、B4。上游可选模板仍含远程 shell，例如 `third_party/lima/templates/docker.yaml:34`、`third_party/lima/templates/faasd.yaml:41`；`internal/cli/cli.go:221` 是提示字符串。未将这些文字或可选模板计作 Cage 默认引导已执行。 |
| H7 Claude 权限/提权（02） | 存在漏洞 | 五档合法值和安全回退在 `internal/workbench/claude_permission.go:3`。`use-cage` 写字段白名单在 `internal/workbench/workspace_preferences_patch.go:11`，Agent patch 拒绝敏感键在 `internal/workbench/agent.go:525`。已保存会话模式来自宿主记录，交接遇到待批操作可降到 manual；见 `internal/workbench/cli_channel.go:691`、`internal/workbench/cli_channel.py:1047`、`internal/workbench/server.go:1025`。通用 Agent 请求与交互式项目设置仍有缺口，见 B1。 |
| H8 发布链可变输入（09） | 待填构建锁值 | `.github/workflows/release.yml:122` 的写权限 job 使用行 127、135 等可移动 Action 标签；`.github/actions/windows-toolchain/action.yml:18`、`.github/workflows/linux-build.yml:29` 仍有滚动工具或镜像。三阶段未交付完整发布链锁定。需按组织受信记录补齐提交 SHA、镜像 digest 和工具快照。 |
| H9 官网安装计划先执行在线 JS（05-A） | 已彻底闭合 | `www/public/install.sh:3`、`www/public/cage-install.sh:3` 只打印静态 JSON。`docs/guide/agent.md:31` 指向独立校验的本地助手；`www/public/agent-bootstrap.mjs:49` 中仍有用户显式执行本地助手时的版本查询与工件下载。 |
| M1 代理、配对秘密落盘（10-B） | 存在漏洞 | Windows 的 DPAPI、目的绑定、完整密文 HMAC 和普通损坏保留均有源码及隔离回归支持，见 `internal/host/seal_windows.go:19`、`internal/host/secret_file.go:240`。原 M1 的跨平台范围仍有剩余：`internal/host/seal_unix.go:19` 将明文附在未加密的摘要后，POSIX 权限承担保密；活动 Mihomo 仍需私有明文 YAML。旧二进制 seed 的迁移判别及并发状态问题见 J3、J4。 |
| M2 出口 IP 多站披露（15-B） | 存在漏洞 | `internal/cage/gate_probe.go:56` 与 `internal/managedproxy/relay.go:16` 收敛为一个出口测点；`internal/exitpolicy/location.go:39` 默认拒绝在线国家查询，行 43 拒绝重定向。代码仍把 B1 的 Agent 信任作为设置审批，不能证明 `location_ipinfo_fallback` 只能由用户开启。 |
| M3 节点 TLS、提供商 HTTP（11-A） | 存在漏洞 | YAML、分享链接、VMess、Surge、落盘节点和当前 YAML 在 `internal/managedproxy/node_tls.go:28`、`internal/managedproxy/sharelink.go:116`、`internal/managedproxy/sharelink.go:345`、`internal/proxyimport/surge.go:171`、`internal/managedproxy/applied.go:34`、`internal/managedproxy/interface.go:209` 有实际检查。移动 Runner 在 `internal/cliconversation/provider.go:104`、`internal/workbench/mobile_cli_identity.py:231` 先检查传输。交互式 CCS/终端没有走相同的凭据前置检查，见 B5。真实 Mihomo 和外部 CLI 未联调。 |
| M4 剪贴板与支持提问（13-A、16-A） | 存在漏洞 | `internal/workbench/shared_clipboard.go:342`、`internal/workbench/remote_gateway.go:258` 拒绝旧流，`desktop/windows/MainWindow.cs:610` 拒绝旧原生同步操作。`ui/src/terminal-clipboard.mjs:16` 为 OSC 52 绑定单次复制。浏览器 SSE 还有不同的写宿主剪贴板路径，见 J5。支持请求构造器只送本轮问题、证明及显式选项，见 `www/src/lib/ask-request.mjs:3`，服务端见 `www/support/main.go:268`。 |
| M5 普通浏览器与跨端口 Cookie（12-A） | 存在漏洞 | 旧 fragment 单独兑换已封，`internal/workbench/session_exchange.go:16` 验 HMAC，`internal/workbench/session_tickets.go:57` 原子消费。Go jar/拨号限完整 origin；Windows 核对父映像、标准输出管道及资源端口。见 `internal/loopback/session.go:44`、`internal/workbench/desktop_entry.go:72`、`desktop/windows/MainWindow.cs:270`。私有队列协议仍断裂，且 SSH/手机发行入口可把成对凭据写入普通输出，见 B2、J6。未观察到匿名浏览器仅凭端口或旧 fragment 取得 Cookie。 |
| L1 官网统计（16-A） | 已彻底闭合 | `www/src/components/GoogleAnalytics.astro:1` 不产生脚本；`.github/workflows/www.yml` 的 GA 注入已删除。统计清除结论限本次网站源码，线上已部署资产未访问。 |
| I1 Debian 镜像与 Mihomo 外部二进制（09） | 待填构建锁值 | `internal/vm/lima.go:455` 仅接收具有合法 SHA-512 的 genericcloud 镜像；`packaging/proxy-core.json:7` 固定代理核心源码，行 13 等固定工件。本项待补的是独立重建的输入锁及产物对应证明；现有分发文件已有摘要。原项为 INFO，未发现植入证据。 |

**中继（14-A）**　`internal/mobilelink/relay_policy.go:14` 仅允许显式 HTTPS origin；行 34 强制非数字回环目的地使用代理。`internal/mobilelink/link.go:98` 的 HTTP 单跳 RoundTrip 和行 182 的 WebSocket 均使用该策略；旧配对在 `internal/workbench/mobile_pair.go:198` 比对已批准地址。默认生产连接路径中未找到 `43.142.88.90`，`docs/guide/mobile.md:43` 仍把它写作官方默认值。用户批准地址的可信来源仍受 B1 影响。

## 3. 新发现问题与修复建议

B 为 BLOCKER，J 为 MAJOR，N 为 MINOR。修复片段用于交接，均未应用。一些片段展示新增接口的契约，新增函数由实施方在指明的边界实现。

### BLOCKER

**B1　通用 Agent 可以获得桌面设置权限。** `internal/workbench/agent.go:525` 确实保护了 `settings.patch`。但本地 Agent 客户端在 `internal/workbench/agent.go:285` 注入桌面证明，选定连接的客户端在 `internal/workbench/agent_transport.go:54` 做相同处理。通用传输在行 123 已标注发起者为 Agent；最终设置处理器 `internal/workbench/server.go:900` 仅用路径、转发标记和桌面证明鉴权，没有使用这个发起者，也漏掉 `ClaudeTerminalCommand`。定位授权的行 904 同样信任这份证明。前提是能使用宿主 Agent 管理接口且工作台允许该业务操作；受限的 Guest `use-cage` 工具自身只有六个可写偏好。结果直接影响随后启动的终端和后台披露策略。

在 `proposedWithOptions` 先保存旧启动命令，兼容旧客户端省略字段；在实际提交设置的操作锁内对最新值复核。下列判断可补现有传输，长期应让 Agent 使用独立受限身份，受保护设置只接受来自原生设置操作的授权。其中 `hasNativeSettingsGrant` 为新增的、独立于通用 Agent 证明的授权检查。此边界以宿主控制记录和 OS 用户本身可信为前提。同步从 Agent schema 去掉被拒字段，保留用户主动选择五档和自定义命令的能力。

```go
// input has inherited omitted values from the current preferences.
sensitive := input.ClaudePermissionMode != previousMode ||
    claudeTerminalCommand(input.Preferences) != previousCommand ||
    input.MobileRelay != previousRelay ||
    input.LocationIPInfoFallback != previousLocationApproval
if sensitive && (requestInitiator(r) == jobInitiatorAgent ||
    r.URL.Path != "/api/settings" ||
    r.Header.Get("X-Cage-Untrusted-Settings") != "" || !s.hasNativeSettingsGrant(r)) {
    http.Error(w, "请在原生工作台确认受保护设置", http.StatusForbidden)
    return savedProfile{}, false, false
}
```

`internal/workbench/host_cli_project.go:276` 明确保留人工 CLI 的显式参数。新终端及接续在 `internal/workbench/cli_channel.py:1138` 添加受管设置，但未排除项目与 local 设置源；行 1153 的初始模式只解决启动档位。`internal/cage/client_runtime.py:188` 主要移除 `CAGE_*`。受模型修改的项目规则、hooks 或用户可写启动环境可以改变有效审批行为。此处未取得真实 CLI 对任意项目字段优先级的证明，也未发现项目文件直接改写宿主 `workbench.json`。对模型可触发的启动使用宿主授权的模式快照、审核后的环境及明确的 `--setting-sources`；把恢复已有高权限会话和用户主动输入参数分别验收。

**B2　桌面窗口注册协议断裂，消费者持续刷新会话。** `internal/workbench/desktop_entry.go:140`、`desktop/windows/MainWindow.cs:765`、`desktop/linux/cage-desktop.c:881` 和 `desktop/Cage.swift:847` 只向页面返回干净 URL。`ui/src/agent-native.js:106` 仍要求非空 hash，失败后在行 152、156 安排下一轮；初始间隔在行 99 为 750 ms。服务端 `internal/workbench/agent_native.go:269` 所调用的 `consumeTicket` 使用默认 controller audience，而原生票据此前已由 `internal/workbench/desktop_entry.go:124` 消费。现有 UI 测试仍伪造旧 fragment。见 `ui/src/agent-native.test.mjs:19`。

在无网络的单轮契约检查中，生产消费者收到新版格式，实际结果为刷新 1 次、注册 API 调用 0 次、计划 750 ms 后重试。这样会使原生任务无人领取，并反复启动后台助手及重装 Cookie。Windows 的 `workbenchReady` 与消费者注册独立，锁屏或选择页也能确认就绪；外层自检有 180 秒上限。由此既不能断言必然死锁，也不能用一次页面 ready 证明原生队列可用。见 `ui/src/account.jsx:221`、`ui/src/remote-hosts.jsx:265`、`desktop/windows/MainWindow.cs:356`、`scripts/windows-common.ps1:277`。

新增只供已核验原生父进程使用的窗口注册操作，由原生侧取得仅用于队列、绑定窗口和 origin 的证明。前端生产者、三端壳、后端注册处理器及旧 fixture 一并更新。下面是消费者侧的目标接口；后端须用新的专用授权签发，不能接受普通 controller 票据作为窗口身份。

```js
const registration = await native("registerAgentWindow");
if (registration.origin !== getOrigin() || !registration.window_proof) {
  throw new Error("原生窗口认证失败");
}
proof = registration.window_proof;
```

**B3　APT 钥匙与部分受管安装包在提权时重新按路径取件。** `internal/cage/repository-key.sh:20` 在调用者临时目录导出并验证公钥；`internal/cage/claude-desktop-install.sh:11`、行 25 与 `agent-vm.setup.sh:75`、行 82 再由 sudo 按路径复制。能写该 Guest 用户目录的并发程序可以使最终安装的内容与已核验内容不一致。最后一次 `mv -fT` 只保证目标替换原子。`internal/cage/guest-tools.sh:220`、行 222 对 gh/code-server 的本地 deb 也存在校验后重开的窗口。Claude 的归档发布器已在其自身流程使用校验快照。

让随构建交付的可信 root helper 在 root 独占目录获取快照，只验证并发布该快照。下例为钥匙 helper 的核心，`temporary` 同时是现有 GnuPG 验证函数所用的目录；调用方用普通用户权限打开输入并通过 stdin 传入。安装目录、目标名、格式、指纹和 deb 摘要均取自受信清单。

```bash
temporary=$(mktemp -d /usr/share/keyrings/.cage-key.XXXXXXXX) || exit 1
trap 'rm -rf -- "$temporary"' EXIT
cat > "$temporary/input" || exit 1
verify_repository_key "$temporary/input" "$pin" "$temporary/verified" "$format" || exit 1
chmod 0644 "$temporary/verified" || exit 1
mv -fT -- "$temporary/verified" "$target"
```

对于 deb，在 root 独占目录以预期文件名存入相同的输入快照，并在 `apt-get install` 前对该路径执行 `sha256sum --check --status`。另有基线遗留的特权文件交接：`agent-vm.setup.sh:122`、行 124 使用固定的临时 sudoers 文件。将常量配置直接写入 root 独占暂存文件，对同一文件运行 `visudo -cf`，随后在 `/etc/sudoers.d` 同卷发布。

**B4　Desktop 安装/修复的首次 APT 操作没有完整的有效源策略。** `internal/cage/claude_desktop.go:47` 只拼接函数前导；`internal/cage/claude-desktop-install.sh:30` 通过一个固定的 `.list` 文件名决定是否换钥，行 32、35 随即更新索引和安装依赖。旧源也可能由 `.sources`、主列表、其他文件名或维护配置选择。行 38 还忽略了过滤配置刷新的错误。`internal/cage/apt_source_policy.py:18` 读取固定路径，行 21 在解析 Deb822 前剥除所有行首空白，丢失该格式的续行信息。`internal/workbench/maintenance.go:242`、行 311 则允许实际 APT 使用另一套 sourceparts。继承的插件 Desktop 维护在 `internal/workbench/linux-app-install.sh:159` 根据文本匹配认定已有 vendor 源；该分支跳过指纹核对。对于已有合法插件源，原始 `/etc/apt` 全扫还可能误拒实际已过滤的源。

在每个首次 APT 操作前，取得有效 `APT_CONFIG` 的 sourcelist/sourceparts，冻结 root 所有的源及钥匙快照，按 APT 的 Deb822 语义解析并传给随后同一次操作。Claude 的旧 ring 可以先从批准材料修复；遇到未批准的活动源应保留原件、退出。最小调用顺序示意如下，`cage_prepare_verified_apt_config` 是需要新增的实现。

```bash
ensure_gpg_from_verified_debian_source || exit 1
refresh_desktop_key || exit 1
if declare -F cage_refresh_apt_sources >/dev/null; then
  cage_refresh_apt_sources || exit 1
fi
CAGE_APT_CONFIG=$(cage_prepare_verified_apt_config) || exit 1
export CAGE_APT_CONFIG
cage_desktop_apt update || exit 1
```

**B5　交互式自定义提供商缺少发凭据前的传输校验。** 移动非交互流程冻结设置并在 `internal/workbench/mobile_cli_identity.py:284` 的认证命令前检查。交互式 CCS 在 `internal/workbench/mobile_cli.go:35` 返回调度器前缀，`internal/workbench/cli_channel.go:686` 将其带入终端，`internal/workbench/cli_channel.py:1138`、行 1159 直接运行。此路径缺少与移动 Runner 等价的最终 URL、TLS 环境和项目设置检查。仅在父进程上检查 `ANTHROPIC_BASE_URL` 也无法约束外部调度器后来加载的配置。结论是 Cage 未保证拦截；本次未启动提供商或发送凭据。

复用 `mobile_cli_identity.py` 的静态 CCS 解析和快照规则，由交互入口直接执行已核准的程序，并让认证探测及正式运行消费同一份设置。未能静态确定目的地时在凭据子进程启动前返回明确错误。示意如下。

```python
settings = static_ccs_settings(profile)
effective = {**base_env, **settings["env"]}
validate_provider_transport(effective)
# Make argv and env from this verified snapshot, without reopening the CCS profile.
binary, argv, env = build_interactive_from_snapshot(settings, effective, terminal_args)
os.execve(binary, argv, env)
```

**B6　当前检出无法完成官方构建验收。** `scripts/build-windows.ps1:28` 在构建前检查 Git 链接。`scripts/windows-common.ps1:377` 所用检查实测 26/26 不合格。`internal/workbench/server.go:40` 的资源须由 `ui/package.json:13` 生成。根模块、tailnet、NuGet 及 UI 精确依赖均须预置。扫描到 `ui/.generated` 的未解析前端导入也属于待生成资产。修复操作及命令列在第四节。此项属于构建输入和证据阻塞，无需改动业务代码、降版或创建假的嵌入页。

### MAJOR

**J1　插件执行已收敛，安装元数据和反向工具声明尚未收敛。** `internal/workbench/host_tools_api.go:220` 仍枚举并读取安装目录；行 558 允许按本地插件取图。`internal/hostbridge/external.go:79` 只对最终路径做 `Lstat`，行 82 再按路径完整读取，不能约束被替换的文件或中间目录。`internal/workbench/host_tools_views.go:122` 对宿主视图没有同一内嵌摘要门槛，虽然行 199 的 sandbox CSP 限制页面。`internal/workbench/host_tools_guest.go:239` 跳过 use-cage，却会把其他本地宿主条目写入 Guest 目录。`internal/workbench/remote_plugin_bridge.go:913` 仍列出其他主机插件；行 371 接受已认证对端声明的工具，行 232 将其注册为代理，最终调用转回对端。已核实本机反向启动在行 626 仍进入受限 `External.Start`。以上是信息暴露、文件读取和工具授权问题，没有据此认定任意宿主命令已执行。

宿主清单、静态资源、反向可分享项统一以嵌入的主机清单生成。示例代码可放在远端注册处理器中；`matchesEmbeddedTools` 必须核对工具标识、输入 schema 与绑定关系。允许的 Guest 类型单独保留。读取 Guest 图片时用 `os.OpenRoot` 将读取限定在经过检查的真正插件目录，再对同一打开句柄 `Stat` 和限长读取。

```go
for _, spec := range frame.Plugins {
    if spec.Name != workspaceControlPlugin || !matchesEmbeddedTools(spec.Tools) {
        return // reject before publishing client.plugins
    }
}
```

`internal/hostbridge/plugin_env.go:15` 使用显式环境白名单，并只另加两个控制桥变量。Windows 的 `SystemRoot` 和解释器候选目录仍来自父进程环境/当前用户安装目录，见行 19、22 及 `internal/hostbridge/shell_windows.go:220`。`-I -S` 和内嵌脚本保护加载内容，信任仍以解释器本身为前提。若把不可信父环境纳入边界，需从系统 API 取系统目录并固定批准的解释器身份。

**J2　Windows 新旧安装仍会争用目录或唤起同一个壳；npm 仍交付旧安装函数。** `packaging/windows/Cage.nsi:36` 默认使用 `CageHardened`，但行 278 在固定 D 盘覆盖为旧目录。已有官方 marker 时，行 395–399 的保护会阻止安装，未见覆盖原版的证据。`desktop/windows/Backend.cs:15` 与旧版共享默认 Profile；`desktop/windows/Program.cs:54`、行 106 的互斥体及命名管道只依赖用户和 Profile。在原版窗口已运行时，加固版能把启动请求转给原版后退出。`packaging/npm/launcher.mjs:90` 禁用了命令入口，但 `package.json:17` 分发的模块还导出可用安装操作，见 `packaging/npm/windows.mjs:86`、`packaging/npm/linux.mjs:52`、`packaging/npm/macos.mjs:61`、`packaging/npm/macos.mjs:110`。这些导出需要调用者显式调用；没有找到常规 CLI 自动调用它们的路径。

```nsis
StrCpy $INSTDIR "D:\CageHardened"
```

为加固版设独立默认 Profile 或对同 Profile 的异版占用明确报冲突。不能只改互斥体名称而让两个壳并发写同一套文件。npm 若要全面停用更新，保留兼容导出并统一拒绝，例如 `export async function installRelease() { throw new Error("此构建已关闭宿主安装及更新"); }`，对 `upgradeExisting` 同样处理。修正 `packaging/windows/README.txt:6` 的路径说明。

**J3　逐次文件锁不能防止跨进程旧快照覆盖新设置。** `cmd/cage/proxy.go:31` 读取已应用 Store，行 61、64 修改并写回；工作台的 `internal/workbench/proxy.go:348`、`internal/workbench/proxy.go:616` 也进行读改写。`internal/host/secret_file.go:212` 的读锁在返回时释放，行 240 的写锁检查现有文件可解密，却不比较调用方读取的那一版。两个合法进程可以各自成功，但来源增删或撤销信息丢失。`s.op` 仅串行化本进程。建议给 Store 写入增加带预期内容标识的条件更新，冲突后重新读取并计算；普通保存、回滚和 CLI 复用。仅比较运行 `Revision` 不足以发现未选择节点的编辑。

```go
// Inside the same record lock, before replacing the current envelope.
if sha256.Sum256(currentWire) != expectedDigest {
    return ErrStoreChanged
}
return writeVerifiedReplacement(next)
```

**J4　旧 seed 迁移无法区分任意 32 字节数据与原始身份。** `internal/host/secret_file.go:217` 识别 magic；打开 `LegacyBinary` 时行 222 跳过 JSON 形态检查。`cmd/cage-mobile-link/state.go:57` 的旧 seed 验证只看 32 字节。如果损坏数据失去文件头、又恰好剩 32 字节，程序会封装为另一身份并替换原件。保留了正确 magic 的篡改密文会被拒绝；该问题不会把代理来源或手机记录重置成空配置。

为已迁移的身份记录一次受保护的格式状态；无可信历史时将歧义文件留存，通过受信的既有公钥指纹或显式恢复流程认领旧 seed。例如在旧格式分支加 `if migrated || !matchesTrustedIdentity(raw) { return ErrSealedRecord }`。无法补取独立身份信息时应保留原件。

**J5　普通浏览器交互仍能触发 Guest → 宿主剪贴板写。** `internal/cage/browser-clipboard.mjs:14` 将 click、pointerdown、keydown 等动作都用作交互依据，行 30 监听客机剪贴板变化，行 155 向上游转交结果。`ui/src/remote-input.js:221`、行 620 在普通交互时准备复制上下文；`ui/src/main.jsx:1253` 的 SSE 消息直接进入 `receiveCopy`，后者在 `ui/src/remote-input.js:459` 校验焦点及上下文，未要求本次有复制请求，随后行 482 可写宿主。此路径要求活动窗口、匹配上下文及剪贴板版本。旧的持续宿主读取流已关闭，此处涉及反方向的一次意外写入。

在实际复制/剪切操作中发放一次凭据，限定目标、上下文及有效期；接收时原子消费，发生错误或切换时清除。保留用户在网页明确点击“复制”时的授权交互，普通点击不应自动授权。JS 侧最小门槛如下。

```js
if (!copyRequested || !valid()) return;
copyRequested = false;
const expected = await copyRevision;
if (!valid()) return;
```

此外，`ui/src/agent-native.js:90` 的原生任务转发允许任意动作名，`desktop/windows/MainWindow.cs:607` 等手动剪贴板接口本身不核验用户手势。修 B2 时应限制队列可用动作或让敏感操作交给用户确认，避免修通消费者后重新引入无人操作的读写。

**J6　远程入口对标准输出的私密性仅靠调用约定。** `cmd/cage/main.go:362` 校验命令参数后把结果写向 stdout。`internal/workbench/remote_entry.go:116` 同时填入短期票据和对应证明；这两个值足以在有效期内完成一次该 audience 的兑换。此分支需要能够读取该用户私有控制记录，设计用于 SSH 及本地手机助手。它没有像 `internal/workbench/desktop_entry.go:75` 的原生输出一样拒绝普通终端/常规文件，因而存在终端记录、重定向日志的误暴露边界。已鉴权同用户进程的权限不能推导为匿名网页的权限。

为该接口引入专用私有输出传输，保留 SSH 无 PTY 与手机助手管道。最低限度先拒绝终端及常规文件，随后对调用方/私有 IPC 作独立绑定。下面仅是输出形态检查，管道本身不能认证对端。

```go
st, err := os.Stdout.Stat()
if err != nil || st.Mode()&os.ModeNamedPipe == 0 {
    return errors.New("远程凭据仅可写入专用连接管道")
}
```

### MINOR

**N1　发布脚本的输入快照及目标路径仍有可用性条件。** `internal/cage/publish_claude.py:17` 先完整复制再验证摘要，没有对打开的输入句柄检查普通文件属性或施加与已批准包相符的大小上限。此处读取 Guest 用户缓存。行 60、77、81 也假设 `/usr/local/lib/cage-claude` 及祖先均由 root 控制；存在可写的中间目录或符号链接时，按路径复核和 chmod 不能提供目录约束。未找到由归档成员名触发的路径穿越。对正常 root 独占安装树，恶意归档字节首先必须通过锁定摘要。可在打开时使用 `O_NOFOLLOW | O_NONBLOCK`、`fstat` 核验普通文件、限长复制，再按 root 持有的目录描述符发布；去掉“校验相同后再次按路径 chmod”的分支，一律替换已设权限的暂存文件。

```python
fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
with os.fdopen(fd, "rb") as src:
    info = os.fstat(src.fileno())
    if not stat.S_ISREG(info.st_mode) or info.st_size > approved_size:
        raise ValueError("unexpected archive type or size")
    copy_at_most(src, snapshot, approved_size)
```

**N2　面向用户的提示仍指向旧产品行为。** `docs/guide/mobile.md:43` 仍推荐旧官方中继，`packaging/npm/launcher.mjs:76` 仍称 `--yes` 会确认安装。分别改为“配置自建 HTTPS 中继并选择代理”和 `console.log(updateUsage + "\n  --check  显示本构建的宿主更新策略。");`。旧 IP 只在说明/历史记录中出现，不宜据此声称运行时仍在直连。

### 锁序、敏感内存与后门复核

- `internal/host/secret_file.go:39` 成功打开锁文件后立即登记关闭，行 55 在关闭前解锁；`internal/host/secret_file.go:125` 在验证和替换前关闭暂存文件。Windows `internal/host/record_lock_windows.go:33` 的读句柄允许 share-delete，行 54 的替换只对明确的占用错误限时重试。现有跨进程迁移回归通过。在所追调用中未发现导致永久 `Rename` 拒绝的自留读句柄。
- 配对主路径为 `account.mu → phones.mu → 记录文件锁`，见 `internal/workbench/mobile_pair.go:425`、行 432、448；`mobileAuthorized` 只读已持锁的账号状态。另一条设置路径为 `s.mu → phones.mu`，见 `internal/workbench/runtime.go:783` 和 `internal/workbench/mobile_pair.go:208`。关闸在文件操作返回后异步触发，停止电源服务在释放 `phones.mu` 后等待，见 `internal/workbench/mobile_pair.go:135`、行 364。未证实反向闭环，但 `LockFileEx` 和 Unix `flock` 都可以无限等待；若另一个活进程长期占锁，持有外层业务锁的请求也会被拖住。需要有截止时间的请求应支持可取消的锁等待。
- `internal/managedproxy/runtime_files.go:71` 的生命周期锁可进入校验锁，清扫在行 145、164、165 分段持锁；Linux 子进程先通知退出再清扫，见 `internal/managedproxy/platform_linux.go:250`。Windows 用独立 wait goroutine，见 `internal/managedproxy/platform_windows.go:239`。`desktop/windows/MainWindow.cs:432` 的 `sessionInstall` 在 finally 释放。B2 是跨层协议失败，J3 是丢失更新；都不需要假设互斥锁反转来解释。
- DPAPI 使用用户范围、非交互标志和包含版本/后端/用途的 entropy。随机 32 字节 HMAC 密钥在 DPAPI 密文内，外层 HMAC 认证完整密文并以 `hmac.Equal` 比较。`internal/host/seal_windows.go:69` 保持输入存活，行 74–77 先清理系统输出再释放。已知密文损坏不会走 `managedproxy.Load` 的缺文件默认分支；`SecretFile.Save(nil)` 在删除前也要打开并验证现有记录。临时字节清理不等于把 Go 字符串、HMAC 内部状态、原生 WebView 及业务对象全部清零。`internal/managedproxy/applied.go:79` 缓存解密后的 Store；同一用户/用途的有效旧记录也没有防回滚计数器。
- 对全差异的新增字符串、外联、进程启动、TLS 例外、测试/调试环境变量、可见性与双向控制字符作了筛查。`internal/testrelay/server.go:17` 的 TLS 服务只被测试导入；`scripts/private-workbench-fixture.mjs:30` 的私有证明用于其自启的测试实例。`desktop/windows/AppUpdater.cs:31` 的测试/更新确认值只写启动回执。`agent-vm.setup.sh:343`、行 358、371 会在安装 code-server 时递归取得扩展声明的 JSON schema，这是仍然存在的 Guest 网络读取。新增地址可对应下载、显式查询、固定帮助链接、回环或测试用途。未发现新增硬编码通行凭据、蓄意后门或默认向旧中继直连的代码证据。外部二进制的实际行为、线上服务及任意未来输入没有得到本次背书。


## 4. Windows 真机首次构建前检查清单

- [ ] **确认候选版本。** 在仓库根目录记录基线、被审提交与修复提交。逐项关闭 B1–B5；J1–J6 应完成对应修复或由发布负责人明确接受具体剩余风险。保持 Claude Code 2.1.332 与三份摘要成组核对。用受信离线介质取得三个原始 tarball 后分别用 `Get-FileHash -Algorithm SHA512` 比对行 16–18。更新锁值才需要重新审计 pin 的来源。
- [ ] **恢复构建链接。** 当前检出 `core.symlinks=false`。在专用构建副本运行 `pwsh -File .\scripts\link-windows.ps1`，或使用已正确物化链接的检出。随后加载 `scripts/windows-common.ps1`，运行 `Assert-WindowsRepositoryLinks (Get-Location).Path`。本次只读复审没有改动这些占位文件。
- [ ] **备齐离线输入。** Go 根模块要求 `1.26.10`，`tools/tailnet/go.mod:3` 要求 `1.27.3`，选用能同时满足的受信本地工具链，预置各模块的精确依赖。备齐 UI 锁文件需要的 npm 内容、Node、uv/Python、.NET SDK 10.0.404、WebView2 NuGet 1.0.4314.35、10.0.15 运行包、ILLink、Windows SDK 引用包、7-Zip、QEMU/MSYS2 和 `packaging/windows/dependencies.json` 的工件。云工具包预取、QEMU wheel/源码也要有可信缓存；只设置 Go/npm 离线变量不会约束所有 PowerShell/Node 下载器。
- [ ] **选择构建环境。** 使用已登录的 x64 Windows 交互桌面、满足壳要求的系统版本及可用的本机 WebView2 Runtime。指定 NTFS 上、AppData 之外的可写自检目录。以新 Profile 和空构建输出执行首次验收，另设旧版共存及迁移样本。确认有固定 D 盘和无 D 盘两种路径都使用加固版 marker。`scripts/build-windows.ps1:25`、`scripts/windows-common.ps1:47`、`desktop/windows/Program.cs:48`。
- [ ] **先完成真实联编。** 在隔离出网、缓存齐备的构建副本使用下列命令。NuGet 使用只含受信本地源的配置；Go 继续使用原 `go.mod`/`go.sum`，关闭公网校验服务后仍按已有 `go.sum` 校验模块。UI 使用真实构建产物。任一命令非零即记录并停止放行。

  ```powershell
  $env:GOTOOLCHAIN = 'local'
  $env:GOPROXY = 'off'
  $env:GONOPROXY = 'none'
  $env:GOSUMDB = 'off'
  $env:GOVCS = '*:off'
  $env:npm_config_offline = 'true'
  $env:UV_OFFLINE = '1'
  $env:UV_PYTHON_DOWNLOADS = 'never'

  npm --prefix ui ci --offline --no-audit --no-fund
  if ($LASTEXITCODE) { throw 'UI 依赖不完整' }
  npm --prefix ui run build
  if ($LASTEXITCODE) { throw 'UI 构建失败' }
  go build -mod=readonly ./...
  if ($LASTEXITCODE) { throw 'Go 全量构建失败' }
  go test -mod=readonly ./internal/host ./internal/loopback ./internal/managedproxy ./internal/workbench ./cmd/cage-mobile-link
  if ($LASTEXITCODE) { throw '发布边界回归失败' }
  pwsh -NoProfile -File .\scripts\build-windows.ps1 -SkipUI
  if ($LASTEXITCODE) { throw 'Windows 完整构建或工作台自检失败' }
  ```

- [ ] **核对原生会话与退出。** `-SkipUI` 在这里复用上一步真实生成的 UI。构建脚本仍会发布正式 C# 项目、探测 QEMU 并运行 `Assert-WindowsWorkbench`。检查 `smoke.json` 的 `success`、`nativeBridgeReady`、`phase` 与停止结果。再确认一个无敏感数据的原生队列任务能被领取并完成、空闲时没有反复续签、后台与浏览器退出后文件可重新打开。控制器 Cookie、交换证明和配对秘密不应进入报告。补验普通浏览器旧入口、跨端口 HTTP/WS/重定向以及两次启动的原生配置隔离。
- [ ] **核对旧数据和失败路径。** 用测试副本验证正常 DPAPI 迁移、错误用户、截断/篡改、旧 seed、并发修改、临时共享占用、重启和撤销。失败时保留可恢复原件并保持业务错误可见。对单独授权的 HTTPS 中继、传输禁用选项、人工复制/粘贴、未授权设置写入及插件拒绝，使用隔离工件做端到端验收。
- [ ] **按交付范围打包。** 需要安装包时，在通过以上检查的副本运行 `pwsh -NoProfile -File .\scripts\package-windows.ps1 -SkipBuild`。该路径仍有包前自检。安装、重装与卸载在专用 Windows 测试用户上验证，加固版与官方版应分别保留快捷方式、注册表及用户数据。涉及正式签名或独立重建证据时，再验 H8/I1 对应工件和构建来源。

**复审交付边界**　本次新增文件仅为本报告。下一次评审应对照修复提交及正式锁版本的构建日志，重新裁决。
