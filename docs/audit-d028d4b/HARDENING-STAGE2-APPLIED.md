# Claude Cage 第二阶段安全加固交付报告

2026-11-30，在 `security-hardening` 上从第一阶段交付提交 `91a51e84` 继续实施。代码与回归用例提交为 `03ce5a62778abdb4be1e60e865c27a1616497c5c`，涉及 110 个文件。本文记录 11-A、08-A、05-A、06、15-B、16-A 及 Windows Python 目录排序修复。[设计评估](HARDENING-EVALUATION.md) · [第一阶段与 Windows 构建步骤](HARDENING-APPLIED.md)

**离线验收通过的范围包括 56 个 Go 顶层用例、11 个 Node 用例、11 个 Python 用例，以及 Bash 假下载器和真实 GnuPG 测试。** 其中 32 个 Go 顶层用例在源码隔离环境执行。受影响的完整 Go 模块组未能编译，原因见下文。当前仓库的 Claude Code 版本和三份 SHA-512 锁值有意留空。构建可用于安装 Claude 的发行物前，需要先执行下文的锁定命令。

## 变更及使用影响

| 边界 | 当前行为 |
| --- | --- |
| Windows 宿主插件 | 在受支持的安装根目录中按 Python 3 次版本的数值降序寻找解释器，识别新旧目录名和常见架构后缀。同一版本保持目录来源的原有优先次序。[解释器目录](../../internal/hostbridge/plugin_env.go) |
| 代理导入与存量核心 | 分享链接及其 Base64 形式、VMess JSON、Clash/Mihomo、内联 provider、Surge 转换和持久化节点均检查 TLS 选项。忽略证书、含义冲突或无法判定的校验设置产生中文原因。普通 HTTP 请求头按数据处理。混合订阅仍可导入合规节点。存量节点的 `dialer-proxy`、显式多跳路线、自动中转组及账号节点凭据使用相同阻断结果。[TLS 策略](../../internal/managedproxy/node_tls.go) · [导入](../../internal/managedproxy/import.go) |
| 路线撤销 | 已导入节点在刷新时撤销证书校验，会撤销旧 revision、关闸并停止旧核心。应用或恢复前还检查现有 `config.yaml`，包括仅供其他账号使用的节点。修复来源后，在“网络与代理”选择合规路线并重新应用。[存储](../../internal/managedproxy/store.go) · [活动配置核查](../../internal/managedproxy/applied.go) · [工作台](../../internal/workbench/proxy.go) |
| 自定义 AI 提供商 | 移动会话和结构化 Runner 采用严格 HTTPS，包括本地网关。地址须有主机和有效端口（如指定），同时拒绝 URL 凭据、查询串和片段。继承环境与最终合并快照分别验证。显式关闭 Node TLS 校验会产生独立的 `TransportDenied`，阻断认证探测和正式调用。受支持的 CCS 形式是本地 `config.json` 显式映射的绝对路径 settings 文件；需要运行分派程序才能解析的配置拒绝启动。自定义提供商若无法安全冻结，首轮直接结束。已核验的官方订阅沿用原有历史身份和单轮规则。[客机身份解析](../../internal/workbench/mobile_cli_identity.py) · [Runner](../../internal/cliconversation/provider.go) |
| 客机预装 | VM、容器及独立安装脚本的标准可选集为 `python,node,chromium,gh,claude,code-server`。mise 使用已有的固定摘要安装器。Rustup、mise、Claude、OpenCode、Vibe、code-server 旧远程引导路径、在线扩展、无锁 npx MCP 与可选全局 npm 安装已裁剪。非批准组件在包管理前报错。[CLI 选择](../../internal/cli/setup.go) · [安装脚本](../../agent-vm.setup.sh) |
| APT 信任 | 使用临时 GNUPGHOME 检查输入只含一个核准主钥，允许该主钥的子钥。按完整主指纹导出，复核后原子替换。NodeSource 绑定本次要求提供的 `6F71F525282841EEDAF851B42F59B5F99B1BE0B4`。预检核对活动的 list/deb822 签名配置，允许绑定 Debian 归档钥匙串的发行包源，以及绑定至规定来源与指纹的 NodeSource/Claude Desktop。缺批准材料的第三方源会阻止严格工具安装。用户原有的软件源文件保留，错误指出需处理的配置。[来源规则](../../internal/cage/apt_source_policy.py) · [单主钥校验](../../internal/cage/repository-key.sh) |
| Claude 包与禁更 | 首装和工具维护共用精确版本、主包 SHA-512 与当前架构原生包 SHA-512。冷缓存用固定 npm 包名和版本构造 tarball URL；热缓存重新验摘要。发布器在私有快照上重新校验归档，检查包名、版本、主包的架构依赖、原生包布局和 ELF 架构，从已核准归档提取独立程序。复用前比较实际程序字节。升级、降级或修复使用 root 管理的版本目录与原子启动器替换，失败时先前发布的启动器可继续使用。客机环境、账号包装器、额度子进程、共享通道和发布的启动器注入 `DISABLE_AUTOUPDATER=1`。受管 Claude 策略仍使用第一阶段的白名单字段。[安装与缓存](../../internal/cage/guest-tools.sh) · [归档发布器](../../internal/cage/publish_claude.py) |
| 出口隐私 | 环境、账号节点和客机诊断通过各自选定代理向 `https://ipv4.icanhazip.com/` 各采样一次。节点测速及自动中转池也使用该 origin。超时、错误响应及重定向结束本轮。先本地核查大陆 IPv4 网段；未命中时仍需匹配的国家证据。用户可在“设置 → 网络与代理”开启“允许通过 ipinfo.io 查询出口国家”。关闭该项时在线定位为零，开启后一次最多访问 ipinfo.io。结果仅提供国家和时区，精细区域规则在缺证据时保持关闸。缓存限定相同出口地址与配置指纹；撤回授权会清除缓存并关闭活动环境外网。[出口采样](../../internal/cage/gate_probe.go) · [国家查询](../../internal/exitpolicy/location.go) · [网络指南](../guide/network.md) |
| 官网安装与答疑 | 两个旧 shell 入口只打印需要独立验证本地资产的静态说明。生产构建禁用 GA4。答疑仅发送本轮问题、页面验证票据和 `collect: false`，用户主动勾选时另带本轮联网检索标志。旧对话可在浏览器中查看。服务端按严格结构解码、限制请求体为 64 KiB，历史、截图、日志及客户端学习开关均不会到达模型或学习队列。已审核知识可供查询，旧飞书队列不会由严格服务自动投递。显式公开 Issue 保留原确认流程。后端落盘复用仓库的跨平台目录同步实现，解决了 Windows 上重命名成功后因目录 fsync 报错而使正常回归失败的问题。[浏览器负载](../../www/src/lib/ask-request.mjs) · [服务端](../../www/support/main.go) · [安装指南](../guide/agent.md) |

## 构建前锁定真实 Claude Code

在有网络的受信维护机上，从本仓库根目录运行以下 PowerShell。输入准备审查和分发的精确 `X.Y.Z` 版本。脚本需要支持内置 `fetch` 的 Node.js，项目约定为 Node.js 20 或以上。

```powershell
$claudeVersion = Read-Host '输入要锁定的 Claude Code 精确版本 X.Y.Z'
node scripts/pin-claude-version.mjs $claudeVersion
if ($LASTEXITCODE -ne 0) { throw 'Claude Code 锁定失败' }
git diff -- internal/cage/tool-versions.env
```

脚本只访问官方 npm registry 的指定版本元数据与三个精确 tarball，拒绝重定向，并对下载的字节计算 SHA-512、逐一比对 `dist.integrity`。三份全部成功后一次性更新 `CAGE_CLAUDE_VERSION`、`CAGE_CLAUDE_MAIN_SHA512`、`CAGE_CLAUDE_AMD64_SHA512`、`CAGE_CLAUDE_ARM64_SHA512`。检查 diff 中三个摘要各有 128 个十六进制字符，复核该版本的发布来源与包布局，然后将锁文件纳入构建提交。这里建立的是对具体发行字节和 registry 完整性信息的锁定，独立发布者签名仍需独立核验。[锁定脚本](../../scripts/pin-claude-version.mjs) · [锁文件](../../internal/cage/tool-versions.env)

**锁值编译进 Cage。** 更新锁文件后重新构建客户端。新环境使用常规 setup；已有 Linux 客机在主动维护窗口通过新客户端执行 `cage update-tools`，或使用工作台的环境工具更新入口。已有客机在该操作完成后才可认定为已切换至本次锁定的原生包。Windows 客户端的完整构建命令、依赖目录和可选 NSIS 步骤见第一阶段报告。[Windows 源码构建](HARDENING-APPLIED.md#本地构建-windows-x64-客户端)

## 离线测试结果

测试在 Windows amd64、Go 1.27.4、Node 24.13.0、Python 3.11.8 和 Git for Windows 的 Bash/GnuPG 上执行。Go 使用 `GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`GOVCS=*:off`。各行 Go 数字统计顶层用例，子用例单独说明，重复验证只计一次。

| 执行方式 | 结果 | 实际验证 |
| --- | --- | --- |
| 直接运行 Go 包和源文件 | **24 通过，1 跳过** | `exitpolicy` 7、`cliconversation` 6、官网 `www/support` 8、`durable` 1、根包预装白名单 1、宿主解释器排序 1。另有 26 个子用例通过。跳过项需显式配置真实 Claude CLI。官网测试向生产 /ask 处理器提交旧版敏感字段，假票据与假模型走完知识缺口复核，实际学习目录新增文件数为 0。 |
| Go 离线源码隔离 | **32 通过** | `managedproxy` 27、Surge 1、出口采样 1、工作台 3；另有 80 个子用例通过。使用仓内实现及原测试，覆盖混合订阅、内联/嵌套 TLS、磁盘重载、多跳传播、活动核心、刷新撤销、原有协议转换、单测点拒绝、定位及模型侧偏好限制。隔离工程使用本机缓存的 YAML v3.0.4 与 Go 安装目录自带的 HTTP 头校验包，宿主 ACL/控制套接字路径及外部核心诊断使用测试替身。 |
| Node | **11 通过** | 三份 tarball 完整性、坏字节/错来源拒绝和旧锁保留、答疑字段、静态引导入口、GA 零脚本、已有本地下载助手。真实 fetch 与 socket.connect 均由测试守卫拒绝，公共连接尝试计数为 **0**。 |
| Python | **11 通过** | 提供商及更新环境 4、APT 来源策略 1、第一阶段权限/账号/工作台插件回归 6。18 组来源与不合规传输组合中，auth status、原始命令回退和正式进程启动次数均为 **0**。静态 HTTPS CCS 用例只调用一次模拟的官方认证命令。 |
| Bash 安装与下载 | **20 项通用脚本断言通过**，另通过归档安装场景 | 本地构造主包和 Linux 两种架构的归档，假下载器复制本地文件。覆盖空锁、冷/热缓存、篡改已安装程序、主包/架构包错摘要、升降级、未审核依赖、错误 ELF 架构、失败保留旧启动器。锁定的版本号仅存在于测试临时目录。通用安装检查中的 jq、zsh 相关分支因本机工具缺失跳过。 |
| 真实 GnuPG 与生成脚本 | **通过** | 临时主钥及签名子钥通过；错钥、两种混入顺序、混合秘密主钥、空/短指纹被拒。测试了 ASCII 与二进制导出、原子替换，以及短指纹导致下载次数为 **0**。分别对生成的 VM、容器工具、update-tools 脚本做 Bash 语法检查和空锁执行，三个入口均在调用下载器、sudo 或 APT 前退出。两个官网脚本均实际运行并只返回静态 JSON。 |

**完整模块与实机边界。** 尝试了 `go test ./internal/workbench ./internal/cage ./internal/managedproxy ./internal/proxyimport ./internal/hostbridge ./internal/cli ./cmd/cage`。当前模块缓存缺少仓库要求的 YAML v3.0.5、x/net v0.60.0 等依赖，本地检出也没有编译工作台需要嵌入的 `internal/workbench/web/*`。完整模块组在编译准备阶段停止。已检查改动 Go 文件的语法、导入与局部变量，JSX/TypeScript 语法、14 个设置翻译文件及 `git diff --check` 通过。官网 Astro 依赖未安装、对应版本未命中本机 npm 缓存，本次未生成 dist。未运行真实 registry、发行包、Debian APT、Mihomo 实例、已登录 Claude、真实代理测点、完整 Windows 安装包或生产官网。公网连接数为零的结论限于本次测试进程及其本地替身。

部分 Windows 沙箱用例在本地硬链接和 MSYS 命名对象创建时遇到权限限制。对应测试获准在沙箱外复核，网络守卫和本地测试输入继续生效。官网全包测试最初遇到 Windows 目录同步错误，改用项目已有的跨平台同步函数后，该包 8 项全部通过。

### 在具备依赖缓存的开发机复验

以下入口使用本地测试夹具。在根目录配置离线 Go 后执行，保持真实 CLI、真实代理及核心联调的可选测试变量未设置。Bash 测试可在 Linux，或能运行相应工具的 Git Bash 中执行。

```powershell
$env:GOTOOLCHAIN = 'local'
$env:GOPROXY = 'off'
$env:GOSUMDB = 'off'
$env:GOVCS = '*:off'
go test ./internal/exitpolicy ./internal/cliconversation ./www/support ./internal/durable
go test -run TestOnlyReviewedGuestPreinstallNames .
go test internal/hostbridge/plugin_env.go internal/hostbridge/plugin_env_version_test.go
node --test scripts/pin-claude-version.test.mjs scripts/agent-bootstrap.test.mjs
python -I -B internal/workbench/provider_transport_test.py -v
python -I -B internal/workbench/permission_hardening_test.py -v
python -I -B tests/test_apt_source_policy.py -v
```

```bash
bash tests/setup-script.sh
bash tests/claude-pinned-install.sh
bash tests/claude-desktop-keyring.sh
```

## 实施提交的完整文件清单

下表按 `git diff --name-status 91a51e84 03ce5a62` 生成。A 表示新增，M 表示修改。报告及第一阶段报告中的索引链接随后单独提交。

| 仓库目录 | 文件 |
| --- | --- |
| `.github/workflows` | M [www.yml](../../.github/workflows/www.yml) |
| `.` | M [AGENT-USE.md](../../AGENT-USE.md)　M [agent-vm.setup.sh](../../agent-vm.setup.sh)　M [assets.go](../../assets.go)　M [setup_recovery_test.go](../../setup_recovery_test.go)　M [setup_script_test.go](../../setup_script_test.go) |
| `cmd/cage` | M [main.go](../../cmd/cage/main.go)　M [proxy.go](../../cmd/cage/proxy.go) |
| `docs/guide` | M [agent.md](../../docs/guide/agent.md)　M [network.md](../../docs/guide/network.md) |
| `internal/cage` | M [account_egress.go](../../internal/cage/account_egress.go)　A [apt_source_policy.py](../../internal/cage/apt_source_policy.py)　M [claude-account.py](../../internal/cage/claude-account.py)　M [claude-desktop-install.sh](../../internal/cage/claude-desktop-install.sh)　M [claude_desktop_test.go](../../internal/cage/claude_desktop_test.go)　M [client_runtime.py](../../internal/cage/client_runtime.py)　M [exit_probe_dial_failure_test.go](../../internal/cage/exit_probe_dial_failure_test.go)　M [exit_probe_interface_test.go](../../internal/cage/exit_probe_interface_test.go)　M [gate_probe.go](../../internal/cage/gate_probe.go)　M [gate_probe_test.go](../../internal/cage/gate_probe_test.go)　M [guest-env.sh](../../internal/cage/guest-env.sh)　M [guest-tools.sh](../../internal/cage/guest-tools.sh)　M [guest.go](../../internal/cage/guest.go)　M [guest_versions_test.go](../../internal/cage/guest_versions_test.go)　A [publish_claude.py](../../internal/cage/publish_claude.py)　A [repository-key.sh](../../internal/cage/repository-key.sh)　M [tls_split_conn_test.go](../../internal/cage/tls_split_conn_test.go)　M [tool-versions.env](../../internal/cage/tool-versions.env) |
| `internal/cli` | M [setup.go](../../internal/cli/setup.go)　M [setup_test.go](../../internal/cli/setup_test.go) |
| `internal/cliconversation` | M [provider.go](../../internal/cliconversation/provider.go)　M [provider_test.go](../../internal/cliconversation/provider_test.go)　A [transport_test.go](../../internal/cliconversation/transport_test.go) |
| `internal/exitpolicy` | M [location.go](../../internal/exitpolicy/location.go)　M [location_test.go](../../internal/exitpolicy/location_test.go) |
| `internal/hostbridge` | M [plugin_env.go](../../internal/hostbridge/plugin_env.go)　A [plugin_env_version_test.go](../../internal/hostbridge/plugin_env_version_test.go) |
| `internal/managedproxy` | M [applied.go](../../internal/managedproxy/applied.go)　M [core.go](../../internal/managedproxy/core.go)　M [dial_failure_core_test.go](../../internal/managedproxy/dial_failure_core_test.go)　M [import.go](../../internal/managedproxy/import.go)　M [interface.go](../../internal/managedproxy/interface.go)　M [local_node.go](../../internal/managedproxy/local_node.go)　M [node_endpoint.go](../../internal/managedproxy/node_endpoint.go)　A [node_tls.go](../../internal/managedproxy/node_tls.go)　A [node_tls_test.go](../../internal/managedproxy/node_tls_test.go)　M [protocol_core_test.go](../../internal/managedproxy/protocol_core_test.go)　M [relay.go](../../internal/managedproxy/relay.go)　M [sharelink.go](../../internal/managedproxy/sharelink.go)　M [sharelink_test.go](../../internal/managedproxy/sharelink_test.go)　M [store.go](../../internal/managedproxy/store.go)　M [websocket_core_test.go](../../internal/managedproxy/websocket_core_test.go) |
| `internal/proxyimport` | M [surge.go](../../internal/proxyimport/surge.go)　M [surge_test.go](../../internal/proxyimport/surge_test.go) |
| `internal/workbench` | M [agent.go](../../internal/workbench/agent.go)　M [agent_test.go](../../internal/workbench/agent_test.go)　M [claude_terminal_test.go](../../internal/workbench/claude_terminal_test.go)　M [cli_channel.py](../../internal/workbench/cli_channel.py)　M [environment_versions.go](../../internal/workbench/environment_versions.go)　M [exit_country_test.go](../../internal/workbench/exit_country_test.go)　M [location_test.go](../../internal/workbench/location_test.go)　M [mobile_cli_e2e_test.go](../../internal/workbench/mobile_cli_e2e_test.go)　M [mobile_cli_identity.go](../../internal/workbench/mobile_cli_identity.go)　M [mobile_cli_identity.py](../../internal/workbench/mobile_cli_identity.py)　M [mobile_cli_identity_test.go](../../internal/workbench/mobile_cli_identity_test.go)　M [network_recovery_test.go](../../internal/workbench/network_recovery_test.go)　A [provider_transport_test.py](../../internal/workbench/provider_transport_test.py)　M [proxy.go](../../internal/workbench/proxy.go)　M [proxy_delay_test.go](../../internal/workbench/proxy_delay_test.go)　M [proxy_interface.go](../../internal/workbench/proxy_interface.go)　M [remote_gateway.go](../../internal/workbench/remote_gateway.go)　M [runtime.go](../../internal/workbench/runtime.go)　M [safety.go](../../internal/workbench/safety.go)　M [server.go](../../internal/workbench/server.go)　M [settings.go](../../internal/workbench/settings.go) |
| `scripts` | A [pin-claude-version.mjs](../../scripts/pin-claude-version.mjs)　A [pin-claude-version.test.mjs](../../scripts/pin-claude-version.test.mjs) |
| `tests` | M [claude-desktop-keyring.sh](../../tests/claude-desktop-keyring.sh)　A [claude-pinned-install.sh](../../tests/claude-pinned-install.sh)　M [setup-script.sh](../../tests/setup-script.sh)　A [test_apt_source_policy.py](../../tests/test_apt_source_policy.py) |
| `ui/src/locales` | M [am.json](../../ui/src/locales/am.json)　M [ar.json](../../ui/src/locales/ar.json)　M [be.json](../../ui/src/locales/be.json)　M [es.json](../../ui/src/locales/es.json)　M [fa.json](../../ui/src/locales/fa.json)　M [fr.json](../../ui/src/locales/fr.json)　M [ko.json](../../ui/src/locales/ko.json)　M [my.json](../../ui/src/locales/my.json)　M [prs.json](../../ui/src/locales/prs.json)　M [ps.json](../../ui/src/locales/ps.json)　M [ru.json](../../ui/src/locales/ru.json)　M [so.json](../../ui/src/locales/so.json)　M [ti.json](../../ui/src/locales/ti.json)　M [zh-TW.json](../../ui/src/locales/zh-TW.json) |
| `ui/src` | M [settings.jsx](../../ui/src/settings.jsx) |
| `www/public` | M [cage-install.sh](../../www/public/cage-install.sh)　M [install.sh](../../www/public/install.sh)　M [llms.txt](../../www/public/llms.txt) |
| `www/scripts` | M [check-site.mjs](../../www/scripts/check-site.mjs) |
| `www/src/components` | M [GoogleAnalytics.astro](../../www/src/components/GoogleAnalytics.astro) |
| `www/src/lib` | M [agent-chat.ts](../../www/src/lib/agent-chat.ts)　A [ask-request.d.mts](../../www/src/lib/ask-request.d.mts)　A [ask-request.mjs](../../www/src/lib/ask-request.mjs) |
| `www/src/pages` | M [ask.astro](../../www/src/pages/ask.astro)　M [privacy.astro](../../www/src/pages/privacy.astro) |
| `www/support` | M [README.md](../../www/support/README.md)　M [learning.go](../../www/support/learning.go)　M [main.go](../../www/support/main.go)　A [privacy_test.go](../../www/support/privacy_test.go) |
