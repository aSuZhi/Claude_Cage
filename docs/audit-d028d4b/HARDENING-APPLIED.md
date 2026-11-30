# Claude Cage 0.2.2 第一阶段安全加固交付报告

三阶段汇总、Windows DPAPI 和原生会话验收见[第三阶段收官报告](HARDENING-STAGE3-APPLIED.md)。供应链锁定和 TLS 加固见[第二阶段实施与离线验收](HARDENING-STAGE2-APPLIED.md)。

## 交付与验收结论

2026-11-30，分支 `security-hardening`。业务源码基线为 `d028d4b`，从已提交评估报告的干净提交 `3d9173dd` 建分支。实施提交为 `c48ca9185dcdbc20a0c86a93d51701a64fb0aef9`，共 164 个文件，新增 20 个、修改 143 个、删除 1 个。完整清单在末节。[设计依据](HARDENING-EVALUATION.md)

**六项实施范围均已落入源码，当前验收为离线定向回归及隔离验证通过。** 已验证宿主文件只定位、插件零市场请求、模型不能写权限设置、指定账号和自动接续的参数，以及 Windows 更新器拒绝任何新事务。完整 Go 模块测试被本机工具链版本检查拦下。Windows 完整 GUI/NSIS 构建、真实 Claude 账号、移动设备和三端文件管理器仍待实机验收。本次未下载安装依赖，也未连接公网做测试。

## 已实现的行为

| 项目 | 生效位置与行为 | 保留的流程 |
| --- | --- | --- |
| 01-A 宿主文件 | 控制器将合法 claim 的动作报告为 reveal。桌面请求和下载列表共用最终定位函数，旧客户端传 open 也只定位。Windows 使用 Shell 选中项目，macOS 使用 Finder 定位，Linux 的 FileManager1.ShowItems 失败即返回错误。下载列表只显示一个定位按钮。[Go 边界](../../internal/workbench/desktop_file_policy.go) · [下载列表](../../ui/src/browser-downloads.jsx) | chooser、文件/目录选择、另存为和远程下载先保存均有独立路径。仍允许用户在系统文件管理器中自行决定后续操作。 |
| 03-A 插件 | 市场列表、刷新、图标、安装及 Guest 目录生成均不读取远程索引或旧市场缓存。客机工作室仅列本地已装项目。所有宿主 MCP 启动，包括反向桥、重启和项目切换，均核验内置 use-cage 的内容摘要。即使目录在验证后变化，实际交给 Python 的也是应用内嵌字节。[启动边界](../../internal/hostbridge/host_plugin_command.go) · [本地目录](../../internal/workbench/host_tools_guest.go) | 内置 commands 保留原有操作授权，cage-plugin 在 Guest 中运行。use-cage 使用经解析的绝对 Python 3 路径、隔离模式及最小环境，另收取本实例的控制桥 URL 和短期令牌。没有从宿主继承云密钥、代理变量或个人 shell 配置。 |
| 02 定制权限模式 | 移除 Claude、Codex、OpenCode、Vibe 默认的无条件放行参数和编辑器写入。Claude 的受管模板仅保留 fullscreen 和 channelsEnabled。code-server 允许用户选 bypass，初始模式为 default。工作台将权限、官方启动器身份、选定账号和自动接续策略分开处理。[工作台设置](../../internal/workbench/settings.go) · [账号与接续](../../internal/workbench/cli_channel.go) | 保留显式 CLI 参数、手动切换和已有自定义启动命令。仅官方交互式启动器使用工作台权限档。额度探测、登录与非交互 Runner 继续使用各自的参数。 |
| 04-A 宿主更新 | Go 的检查、下载和 About 均在创建网络客户端前返回 disabled。三端壳及 UI 不做周期检查；Windows 的无签名接管、安装 helper、Linux 提权更新 helper 及 npm 包装器的更新/自动安装后备路径已关闭。Windows 自用构建使用独立安装标记、注册表项和快捷方式。[Go 更新入口](../../internal/appupdate/disabled.go) · [Windows 更新器](../../desktop/windows/AppUpdater.cs) | About 仍显示本地版本和提交。用于关闭控制器和完成构建烟测的 prepare-update 仍可工作。Guest 工具维护和用户手动安装自编译包保留。 |
| 13-A 手动剪贴板 | 主工作台、独立账号桌面不再创建 300 ms 轮询或持续双向流。默认、账号和插件桌面在启动 Guest 流前拒绝请求，桌面网关也拦截旧控制端的流。三端拒绝旧的原生同步读写动作。终端 OSC 52 写入须对应一次新鲜的用户复制操作，插件页面复制须由用户确认。[Go 流入口](../../internal/workbench/shared_clipboard.go) · [手动输入](../../ui/src/remote-input.js) | 用户主动粘贴文本、复制文本/图片、传图、选文件和拖放保留。独立桌面传图绑定在原 broker 的 transfer ID 和桌面所有者上。取消传输时若文件系统暂时占用写句柄，会在关闭后重试清理该请求的目录。 |
| 14-A 自建中继 | 无默认公网中继。新码显式编码中继，旧码省略地址时拒绝。主机建房、手机查房、WS 加入均要求 HTTPS。非回环中继要求有效代理，系统代理或 NO_PROXY 返回直连时停止。HTTP 与 WS 使用相同的选路规则。没有保存且批准的地址时不建房。旧设备目的地不匹配时暂停，令牌不会转发给新地址。[中继策略](../../internal/mobilelink/relay_policy.go) · [配对与恢复](../../internal/workbench/mobile_pair.go) | 重新保存正确的自建地址后可生成配对码。Android 读取系统 ProxySelector，iOS 和 CLI 也须选用相同的已批准地址。允许对数字回环地址使用本机 HTTPS，此方式不会暴露公网出口。实际代理服务仍可看到其客户端地址。 |
| 07-B Claude Desktop APT 键 | 下载完整输入后，在私有 GnuPG 目录中验证恰有一个主证书且其完整指纹匹配，仅导出该证书并再次检查。以同目录临时文件原子替换 signed-by 所用文件。修复已有安装时先收紧已登记的 vendor keyring，再运行 APT。[安装脚本](../../internal/cage/claude-desktop-install.sh) · [离线密钥用例](../../tests/claude-desktop-keyring.sh) | 保留合法签名子钥、amd64/arm64 和原有 APT 签名检查，不使用在线密钥服务器取得测试材料。 |

## 权限模式怎么用

进入原生工作台 **设置 → 通用 → Claude 权限模式**，保持“Claude 终端启动命令”为 `claude`，选档后保存并新建 Claude 终端。可以照常指定账号和选择自动接续。五个标签和高风险提示已接入中文及仓内全部 14 份其他语言目录。[设置组件](../../ui/src/settings.jsx) · [模式列表](../../ui/src/claude-permission.mjs)

| 保存值 | 新建官方交互终端的行为 |
| --- | --- |
| `default` | 出厂默认，按 Claude 的正常权限规则询问。 |
| `acceptEdits` | 允许 Claude 按其编辑模式处理文件编辑。其他操作按该模式的规则判断。 |
| `plan` | 使用 Claude 的计划模式。 |
| `auto` | 使用上游支持的自动审批模式。 |
| `bypassPermissions` | 跳过逐工具审批，设置页会显示高风险提示，只适合用户明确选择的可信项目。 |

- **单次覆盖**可使用 `cage claude --permission-mode plan` 或 `cage claude --dangerously-skip-permissions`。显式模式优先。传给交互式官方 CLI 的 `--allow-dangerously-skip-permissions` 用于开放会话选择，实际初始模式由独立参数确定。支持这些模式的 Claude 版本可继续用会话菜单或 Shift+Tab 切换。
- **账号接续**保留原始官方 launcher 和账号包装器。新会话记录当时的工作台档位，已创建的会话不会因为后来修改工作台默认值而被自动提升。接续中有待人工决定的请求时，恢复进程使用 manual。自定义 shell 命令和 CCS 保留自己的启动语义。上游客户端实际展示哪些菜单仍取决于其版本和组织策略。
- **后台查询**不会继承该交互偏好。额度查询继续发送空工具集的 `get_usage`，并核对账号及超时。显式的无终端输入、`--print` 以及认证子命令沿用原参数。
- **权限归属**由受信工作台设置入口检查。内置 `workspace_update_preferences` 仍可修改显示等普通偏好，不能写 `claude_permission_mode` 或以任意终端命令间接提升权限。Agent 的通用 settings.patch 同样拒绝敏感键。环境配置回滚保留当前权限模式、启动命令和已批准中继。[插件接口](../../internal/hostbridge/defaults/use-cage/server.py) · [服务端白名单](../../internal/workbench/workspace_preferences_patch.go)
- **旧 Guest**仅迁移可识别的 Cage 旧模板。管理员定制策略保留，旧的单一权限模板允许原有手机历史完成一次单向身份重绑。提供商、账号或其他绑定材料改变时仍拒绝。对于包含其他手写配置的旧 Codex/Vibe/OpenCode 文件，不凭相似字段自动重写。

## 已执行的验证

| 验证 | 结果与证据边界 |
| --- | --- |
| Node 定向回归 | **94 项，92 通过，2 跳过，0 失败。** 覆盖手动复制/粘贴、终端与账号桌面状态、插件页面权限、五档多语言标签、Guest 下载保存/失败恢复和 npm 启动器。测试进程使用非回环网络拦截，记录的公网连接尝试为 0。跳过的是 Unix 可执行 shell 夹具，以及 NTFS 无法代表的 Linux 0600 权限位断言。下载/重试业务断言在 Windows 执行。 |
| Go 离线源码隔离验证 | **21 通过，1 跳过，0 失败。** workbench 6、hostbridge 6、appupdate 1、mobilelink 3、cliconversation 5 通过。使用已装 Go 1.26.1，在临时 GOPATH 中编译实际源码或原样抽出的函数、类型和仓内测试，未改项目 go.mod。已覆盖指定账号和自动接续、显式 CLI 优先级、模式白名单、插件摘要与最小环境、被改目录不影响实际执行字节、市场/更新零请求、直连拒绝发生在拨号之前，以及非交互 Runner。真实 Claude CLI 专项因没有指定经验证的可执行文件跳过。 |
| Python 权限与插件 | **6 项通过。** 五档逐一验证指定账号的新会话和带未决授权的交接。真实 Guest 启动函数使用捕获 argv 的 exec 替身。另验两代受管模板、迁移失败、允许的单向身份重绑、换提供商拒绝、额度参数以及模型写权限失败。真实内置 Python 插件以隔离模式通过 stdio 处理请求，成功访问临时回环控制桥。 |
| Guest 文件 broker | **4 项通过。** 原始上传字节与名称、目录 chooser、图片焦点与清理、上传中途取消分别验证。Windows Python 缺少 UnixStreamServer，运行这些纯 broker 用例时仅给未用到的 Unix 套接字类提供了导入替身，未启动 D-Bus 或 Guest 服务。 |
| GnuPG 与 Shell | **真实 GnuPG 离线通过**单主钥带签名子钥、错误主钥、两种混合顺序四种情况。使用临时密钥，拒绝输入不替换已验证输出。仓库 setup 替身测试 **15 通过、0 失败**。缺 jq 和 zsh 的脚本子组按原条件跳过。未执行实际 APT 安装或访问供应商站点。 |
| Windows 更新器 | 使用 PowerShell 自带的 .NET 10.0.14 与 Roslyn 编译并执行 UpdateFlow 项目的 **8 个仓库 C# 源文件**。检查、下载、完成与直接 installer 入口返回禁用，发布者探测计数为 0。独立编译时为缺少的 SDK GeneratedRegex 生成器提供了由原正则构造的等价实现，正式项目源码和签名验证代码未因此替换。 |
| 静态检查 | Go 语法、格式、导入及本地符号引用检查通过。34 个改动的 JavaScript/JSX 文件解析通过，7 个 PowerShell 脚本、7 个 C# 文件语法检查通过，Git 差异空白检查通过。 |

**未完成的真实环境验收。** 标准仓库命令 `go test ./internal/workbench ./internal/hostbridge ./internal/mobilelink ./internal/appupdate ./internal/cli ./cmd/cage` 在编译前返回 `go.mod requires go >= 1.26.10 (running go 1.26.1; GOTOOLCHAIN=local)`。本机也没有 global.json 指定的 .NET SDK 10.0.404。本次没有生成 Windows 完整安装包，没有验证 WebView2/NSIS 安装、macOS/Linux 原生壳、iOS/Android 真机配对或真实 Claude 服务端账号。测试中遇到 Windows 沙箱阻止临时文件的原子重命名/硬链接及 MSYS 对象创建，相关用例在获准的本地临时目录重跑，仍保持离线。

### 在匹配的开发环境复验

以下命令均从仓库根目录运行。先准备锁定依赖缓存，并在禁止公网出站的环境执行，保留回环供本地 fixture 使用。真实供应商或 VM 的可选测试不要设置对应的 LIVE/E2E 环境变量。

```powershell
$env:GOTOOLCHAIN = 'local'
$env:GOPROXY = 'off'
$env:GOSUMDB = 'off'
$env:GOVCS = '*:off'
go test ./internal/workbench ./internal/hostbridge ./internal/mobilelink ./internal/appupdate ./internal/cliconversation ./internal/cli ./cmd/cage ./cmd/cage-mobile-link
node --test ui/src/claude-permission.test.mjs ui/src/remote-input.test.mjs ui/src/shared-clipboard.test.mjs ui/src/account-desktop-state.test.mjs ui/src/desktop-text-input.test.mjs ui/src/terminal-clipboard.test.mjs ui/src/terminal-menu-state.test.mjs ui/src/plugin-view-host.test.mjs internal/cage/browser-downloads.test.mjs scripts/npm-launcher.test.mjs
python -I -B -X utf8 internal/workbench/permission_hardening_test.py -v
& 'C:\Program Files\Git\bin\bash.exe' --noprofile --norc tests/claude-desktop-keyring.sh
pwsh -NoProfile -File .\scripts\test-windows-update-flow.ps1
```

## 本地构建 Windows x64 客户端

1. 在有交互桌面的 Windows 10/11 x64 上检出本分支。准备 PowerShell 7、能满足主模块与 tailnet 模块的 Go 工具链（两模块分别要求 1.26.10 与 1.27.3）、.NET SDK **10.0.404**、Node/npm、uv 与可用 Python、7-Zip 和 MSYS2 UCRT64。可选 NSIS 打包另需 makensis。仓库构建脚本会检查真实符号链接、目录权限与可执行的桌面会话。[Windows 构建说明](../windows.md) · [Windows 工具清单](../../.github/actions/windows-toolchain/action.yml)
2. 将 smoke 临时目录放在 AppData 之外、当前用户可写、路径无空格的本地 NTFS 目录。下例使用当前用户目录下的 `CageBuild`。如应用要求完全离线构建，事先准备 Go/npm/NuGet、QEMU/wheels、Windows 依赖和 Linux 云部署包所需缓存；云包的 Linux Mihomo 预取使用仓库的 `_output/linux-deps`。原构建脚本在缓存缺失时会尝试取包，仅设置 GOPROXY 不会阻断所有下载器。[Windows 依赖锁](../../packaging/windows/dependencies.json) · [云包输入](../../scripts/bundle-cloud-kit.mjs)
3. 以下命令生成自用未签名构建。如需安装包，在首次启动构建目录中的应用之前打包，避免把运行后生成的 CageData 混入发行物。

```powershell
Set-Location 'C:\Users\asuzh\Desktop\Claude Cage\Claude-Cage'
$buildRoot = Join-Path $env:USERPROFILE 'CageBuild'
$env:RUNNER_TEMP = Join-Path $buildRoot 'tmp'
$env:CAGE_MSYS2_ROOT = 'C:\msys64'
New-Item -ItemType Directory -Force -Path $env:RUNNER_TEMP | Out-Null
$appDir = Join-Path $buildRoot 'app'
$depsDir = Join-Path $buildRoot 'deps'
pwsh -NoProfile -File .\scripts\build-windows.ps1 -OutputDirectory $appDir -DependencyCache $depsDir
if ($LASTEXITCODE -ne 0) { throw 'Windows 构建未完成' }

# 可选，生成 NSIS 未签名安装包
pwsh -NoProfile -File .\scripts\package-windows.ps1 -SkipBuild -AppDirectory $appDir -DependencyCache $depsDir -OutputDirectory (Join-Path $buildRoot 'release')
```

构建成功可从 PowerShell 启动 `& (Join-Path $appDir 'Cage.exe')`。使用 `& (Join-Path $appDir 'resources\cage.exe') update --check` 查看该构建的禁用状态。加固版安装标记为 `io.github.lee-xeo.claude-cage.hardened`，NSIS 默认安装到 `%LOCALAPPDATA%\Programs\CageHardened`。若已有官方版，两者的命令名均为 cage，在控制台使用绝对路径可明确选择本次构建。宿主更新已禁用，日后升级由用户重新构建或手动安装经审核的版本完成。[构建入口](../../scripts/build-windows.ps1) · [打包入口](../../scripts/package-windows.ps1)

## 实施提交的完整文件清单

下表来自 `git diff --name-status --no-renames 3d9173dd c48ca918`。A 表示新增，M 表示修改，D 表示删除。目录相对于仓库根。此交付报告另以文档提交保存。

| 目录 | 文件 |
| --- | --- |
| `.` | M [agent-vm.setup.sh](../../agent-vm.setup.sh)　M [setup_script_test.go](../../setup_script_test.go) |
| `cmd/cage-client` | M [main.go](../../cmd/cage-client/main.go) |
| `cmd/cage-mobile-link` | M [main.go](../../cmd/cage-mobile-link/main.go)　M [profile_relay_test.go](../../cmd/cage-mobile-link/profile_relay_test.go) |
| `cmd/cage` | M [terminal-path.ps1](../../cmd/cage/terminal-path.ps1)　M [update.go](../../cmd/cage/update.go) |
| `desktop` | M [Cage.swift](../../desktop/Cage.swift)　M [UpdateInstaller.swift](../../desktop/UpdateInstaller.swift)　M [Updates.swift](../../desktop/Updates.swift)　M [UpdatesTests.swift](../../desktop/UpdatesTests.swift) |
| `desktop/linux` | M [cage-desktop.c](../../desktop/linux/cage-desktop.c) |
| `desktop/windows.tests` | M [AppUpdaterTests.cs](../../desktop/windows.tests/AppUpdaterTests.cs)　M [CliUpdateTests.cs](../../desktop/windows.tests/CliUpdateTests.cs)　M [Program.cs](../../desktop/windows.tests/Program.cs) |
| `desktop/windows.update-tests` | M [Program.cs](../../desktop/windows.update-tests/Program.cs) |
| `desktop/windows` | M [AppUpdater.cs](../../desktop/windows/AppUpdater.cs)　M [MainWindow.cs](../../desktop/windows/MainWindow.cs)　M [UpdateInstaller.cs](../../desktop/windows/UpdateInstaller.cs) |
| `internal/appupdate` | M [about.go](../../internal/appupdate/about.go)　A [disabled.go](../../internal/appupdate/disabled.go)　M [network_test.go](../../internal/appupdate/network_test.go)　M [package_linux.go](../../internal/appupdate/package_linux.go)　M [update.go](../../internal/appupdate/update.go)　M [update_test.go](../../internal/appupdate/update_test.go)　M [waiting_test.go](../../internal/appupdate/waiting_test.go) |
| `internal/cage` | M [browser-downloads.test.mjs](../../internal/cage/browser-downloads.test.mjs)　M [claude-desktop-install.sh](../../internal/cage/claude-desktop-install.sh)　M [desktop-files.py](../../internal/cage/desktop-files.py)　M [guest-env.sh](../../internal/cage/guest-env.sh)　M [storage_default.go](../../internal/cage/storage_default.go)　M [storage_default_test.go](../../internal/cage/storage_default_test.go) |
| `internal/cli` | M [commands.go](../../internal/cli/commands.go) |
| `internal/hostbridge/defaults/use-cage` | M [plugin.json](../../internal/hostbridge/defaults/use-cage/plugin.json)　M [server.py](../../internal/hostbridge/defaults/use-cage/server.py) |
| `internal/hostbridge` | M [external.go](../../internal/hostbridge/external.go)　M [external_test.go](../../internal/hostbridge/external_test.go)　A [host_plugin_command.go](../../internal/hostbridge/host_plugin_command.go)　A [host_plugin_command_test.go](../../internal/hostbridge/host_plugin_command_test.go)　M [manifest_test.go](../../internal/hostbridge/manifest_test.go)　M [market.go](../../internal/hostbridge/market.go)　M [market_test.go](../../internal/hostbridge/market_test.go)　A [plugin_env.go](../../internal/hostbridge/plugin_env.go)　A [plugin_env_test.go](../../internal/hostbridge/plugin_env_test.go)　M [shell_windows.go](../../internal/hostbridge/shell_windows.go) |
| `internal/hostproxy` | A [proxy_android.go](../../internal/hostproxy/proxy_android.go)　M [proxy_linux.go](../../internal/hostproxy/proxy_linux.go)　M [proxy_linux_test.go](../../internal/hostproxy/proxy_linux_test.go) |
| `internal/mobilelink` | M [link.go](../../internal/mobilelink/link.go)　M [link_test.go](../../internal/mobilelink/link_test.go)　M [pair.go](../../internal/mobilelink/pair.go)　M [pair_test.go](../../internal/mobilelink/pair_test.go)　A [relay_policy.go](../../internal/mobilelink/relay_policy.go)　A [relay_policy_test.go](../../internal/mobilelink/relay_policy_test.go) |
| `internal/testrelay` | A [server.go](../../internal/testrelay/server.go) |
| `internal/workbench` | M [agent.go](../../internal/workbench/agent.go)　M [agent_test.go](../../internal/workbench/agent_test.go)　A [claude_permission.go](../../internal/workbench/claude_permission.go)　A [claude_permission_test.go](../../internal/workbench/claude_permission_test.go)　M [claude_terminal_test.go](../../internal/workbench/claude_terminal_test.go)　M [cli_channel.go](../../internal/workbench/cli_channel.go)　M [cli_channel.py](../../internal/workbench/cli_channel.py)　M [cli_channel_test.go](../../internal/workbench/cli_channel_test.go)　M [cli_channel_test.py](../../internal/workbench/cli_channel_test.py)　M [default_and_draft_plugins_test.go](../../internal/workbench/default_and_draft_plugins_test.go)　M [desktop_file_open.go](../../internal/workbench/desktop_file_open.go)　M [desktop_file_open_test.go](../../internal/workbench/desktop_file_open_test.go)　A [desktop_file_policy.go](../../internal/workbench/desktop_file_policy.go)　A [desktop_file_policy_test.go](../../internal/workbench/desktop_file_policy_test.go)　M [desktop_file_reveal_unix.go](../../internal/workbench/desktop_file_reveal_unix.go)　M [host_cli.go](../../internal/workbench/host_cli.go)　M [host_cli_project.go](../../internal/workbench/host_cli_project.go)　M [host_tools.go](../../internal/workbench/host_tools.go)　M [host_tools_api.go](../../internal/workbench/host_tools_api.go)　M [host_tools_cli_test.go](../../internal/workbench/host_tools_cli_test.go)　M [host_tools_guest.go](../../internal/workbench/host_tools_guest.go)　M [host_tools_restart_test.go](../../internal/workbench/host_tools_restart_test.go)　M [host_tools_test.go](../../internal/workbench/host_tools_test.go)　M [image_input.go](../../internal/workbench/image_input.go)　M [mobile_cli_e2e_test.go](../../internal/workbench/mobile_cli_e2e_test.go)　M [mobile_cli_identity.py](../../internal/workbench/mobile_cli_identity.py)　M [mobile_cli_identity_test.go](../../internal/workbench/mobile_cli_identity_test.go)　M [mobile_cli_store.go](../../internal/workbench/mobile_cli_store.go)　M [mobile_desktop_upload_test.go](../../internal/workbench/mobile_desktop_upload_test.go)　M [mobile_pair.go](../../internal/workbench/mobile_pair.go)　M [mobile_pair_test.go](../../internal/workbench/mobile_pair_test.go)　M [mobile_transcript_browser_test.go](../../internal/workbench/mobile_transcript_browser_test.go)　A [permission_hardening_test.py](../../internal/workbench/permission_hardening_test.py)　M [plugin_drafts.go](../../internal/workbench/plugin_drafts.go)　M [remote_gateway.go](../../internal/workbench/remote_gateway.go)　M [remote_plugin_bridge.go](../../internal/workbench/remote_plugin_bridge.go)　M [remote_plugins_test.go](../../internal/workbench/remote_plugins_test.go)　M [runtime.go](../../internal/workbench/runtime.go)　M [server.go](../../internal/workbench/server.go)　M [settings.go](../../internal/workbench/settings.go)　M [shared_clipboard.go](../../internal/workbench/shared_clipboard.go)　M [shared_clipboard_test.go](../../internal/workbench/shared_clipboard_test.go)　M [terminal_service.go](../../internal/workbench/terminal_service.go)　M [workspace_control.go](../../internal/workbench/workspace_control.go)　M [workspace_control_test.go](../../internal/workbench/workspace_control_test.go)　A [workspace_preferences_patch.go](../../internal/workbench/workspace_preferences_patch.go)　A [workspace_preferences_patch_test.go](../../internal/workbench/workspace_preferences_patch_test.go) |
| `mobile/android/src/io/github/leexeo/cage/mobile` | M [MainActivity.java](../../mobile/android/src/io/github/leexeo/cage/mobile/MainActivity.java) |
| `mobile/bindings` | M [client.go](../../mobile/bindings/client.go)　A [proxy_android.go](../../mobile/bindings/proxy_android.go) |
| `mobile/ios/CageMobile` | M [CageMobile.swift](../../mobile/ios/CageMobile/CageMobile.swift) |
| `packaging/linux` | M [install-update](../../packaging/linux/install-update) |
| `packaging/npm` | M [launcher.mjs](../../packaging/npm/launcher.mjs)　M [windows.mjs](../../packaging/npm/windows.mjs) |
| `packaging/windows` | M [Cage.nsi](../../packaging/windows/Cage.nsi) |
| `scripts` | M [build-windows.ps1](../../scripts/build-windows.ps1)　M [ci-windows-build.ps1](../../scripts/ci-windows-build.ps1)　M [npm-launcher.test.mjs](../../scripts/npm-launcher.test.mjs)　M [package-windows.ps1](../../scripts/package-windows.ps1)　M [test-windows-install.ps1](../../scripts/test-windows-install.ps1)　M [test-windows-installation-files.ps1](../../scripts/test-windows-installation-files.ps1)　M [test-windows-update-flow.ps1](../../scripts/test-windows-update-flow.ps1) |
| `tests` | A [claude-desktop-keyring.sh](../../tests/claude-desktop-keyring.sh)　M [setup-script.sh](../../tests/setup-script.sh) |
| `ui/scripts` | M [about-settings-smoke.mjs](../../ui/scripts/about-settings-smoke.mjs)　M [app-update-retry-smoke.mjs](../../ui/scripts/app-update-retry-smoke.mjs)　M [app-update-ui-smoke.mjs](../../ui/scripts/app-update-ui-smoke.mjs)　M [browser-download-panel-smoke.mjs](../../ui/scripts/browser-download-panel-smoke.mjs)　M [browser-files-smoke.mjs](../../ui/scripts/browser-files-smoke.mjs)　M [input-paste-order-smoke.mjs](../../ui/scripts/input-paste-order-smoke.mjs)　M [private-browser-paste-smoke.mjs](../../ui/scripts/private-browser-paste-smoke.mjs)　M [remote-workbench-smoke.mjs](../../ui/scripts/remote-workbench-smoke.mjs)　M [shared-clipboard-smoke.mjs](../../ui/scripts/shared-clipboard-smoke.mjs) |
| `ui/src` | M [about-settings.jsx](../../ui/src/about-settings.jsx)　M [account-desktop-state.mjs](../../ui/src/account-desktop-state.mjs)　M [account-desktop-state.test.mjs](../../ui/src/account-desktop-state.test.mjs)　M [account-desktops.jsx](../../ui/src/account-desktops.jsx)　D `app-updates.jsx`　M [browser-downloads.jsx](../../ui/src/browser-downloads.jsx)　A [claude-permission.mjs](../../ui/src/claude-permission.mjs)　A [claude-permission.test.mjs](../../ui/src/claude-permission.test.mjs)　M [host-plugins.jsx](../../ui/src/host-plugins.jsx)　M [image-transfer.js](../../ui/src/image-transfer.js)　M [main.jsx](../../ui/src/main.jsx)　M [mobile-pair-settings.jsx](../../ui/src/mobile-pair-settings.jsx)　M [plugin-view-host.mjs](../../ui/src/plugin-view-host.mjs)　M [plugin-view-host.test.mjs](../../ui/src/plugin-view-host.test.mjs)　M [remote-input.js](../../ui/src/remote-input.js)　M [remote-input.test.mjs](../../ui/src/remote-input.test.mjs)　M [settings.jsx](../../ui/src/settings.jsx)　M [shared-clipboard.mjs](../../ui/src/shared-clipboard.mjs)　M [shared-clipboard.test.mjs](../../ui/src/shared-clipboard.test.mjs)　M [terminal-clipboard.mjs](../../ui/src/terminal-clipboard.mjs)　M [terminal-clipboard.test.mjs](../../ui/src/terminal-clipboard.test.mjs)　M [views.jsx](../../ui/src/views.jsx) |
| `ui/src/locales` | M [am.json](../../ui/src/locales/am.json)　M [ar.json](../../ui/src/locales/ar.json)　M [be.json](../../ui/src/locales/be.json)　M [es.json](../../ui/src/locales/es.json)　M [fa.json](../../ui/src/locales/fa.json)　M [fr.json](../../ui/src/locales/fr.json)　M [ko.json](../../ui/src/locales/ko.json)　M [my.json](../../ui/src/locales/my.json)　M [prs.json](../../ui/src/locales/prs.json)　M [ps.json](../../ui/src/locales/ps.json)　M [ru.json](../../ui/src/locales/ru.json)　M [so.json](../../ui/src/locales/so.json)　M [ti.json](../../ui/src/locales/ti.json)　M [zh-TW.json](../../ui/src/locales/zh-TW.json) |
