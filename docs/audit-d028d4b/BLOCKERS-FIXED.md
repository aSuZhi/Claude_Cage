# 最终增量复审修复对照

审计基线为 `a0c62ac34094dba39d4560ee4090bcbe6c24a6d1`，分支为 `security-hardening`。本次提交覆盖报告第 3 节的 13 项代码与文档问题。[独立复审原报告](FINAL-VERIFY-REPORT.md)

| 编号 | 修复及核验入口 |
| --- | --- |
| B1 | Agent 使用独立证明。设置处理器在操作锁内继承省略值并检查变更，任务实际执行时再次核对。原生设置授权绑定控制器和来源，拒绝 Agent、转发不可信标记和探测路径修改敏感值。Agent 写入 schema 同步收窄。受管终端使用宿主保存的权限模式、受限环境、独立设置快照和指定的 MCP 配置。五档模式、接续降级及人工 CLI 显式参数有各自的测试。见 `agent_transport_test.go`、`claude_terminal_test.go`、`permission_hardening_test.py`。 |
| B2 | 三端壳向后端助手传递自己的窗口 UUID 和当前 origin。助手核验父映像、父 PID、输出管道及私有控制记录，然后用专用授权注册。领取和完成使用窗口证明，回执只能由原领取窗口提交。前端直接调用 `registerAgentWindow`，注册失败停止轮询，连续授权失败最多续签一次。`TestNoFragmentWindowConsumerContract` 用生产 JS、实际 Go 队列和回环 HTTP 验证无 fragment 的领取及回执。 |
| B3 | 公钥与本地 deb 从已打开的 stdin 进入 root 专用目录。钥匙在同目录核验单一主钥、导出并发布，deb 在安装使用的同一快照上校验 SHA-256。sudoers 常量在目标卷生成，`visudo -cf` 成功后原子替换。`tests/test_privileged_staging.sh` 覆盖输入路径替换、错误摘要、多主钥和 sudoers 校验失败保留原件。 |
| B4 | 维护入口自身的 Debian 准备步骤、首次安装、Desktop 修复和插件安装均在 APT 操作前建立有效源快照。解析有效 sourcelist/sourceparts、Deb822 续行、签名环及本地镜像列表。APT 使用 root 准备的配置和公开可读的已验证钥匙。缺少 GnuPG 时只用签名绑定的 Debian 快照引导。已有插件源按 URI 与指纹核对。见 `tests/test_apt_source_policy.py`。 |
| B5 | `ccs 配置名` 作为配置选择传递，静态解析并冻结用户与 CCS 设置，校验 HTTPS、TLS 及动态凭据来源后直接启动获准 CLI。恢复检查与账号认证使用同一组已核验的设置参数。Linux 交互启动使用密封 memfd。`provider_transport_test.py` 检查 HTTP、关闭 TLS、缺少地址和动态配置均启动零个凭据子进程，并检查修改原文件不能改变已获取的设置。 |
| J1 | 宿主枚举、图片、视图和分享统一使用核验后的内嵌 `use-cage` 元数据及资源。允许的 Guest 资源用 `os.OpenRoot` 约束目录，在同一文件句柄上检查类型、大小并限长读取。反向桥在登记前核对插件归属、唯一工具名和整组 MCP 描述符。见 `market_test.go`、`host_tools_views_test.go`、`remote_plugins_test.go`。 |
| J2 | Windows 两种自动安装目录均使用 `CageHardened`。壳、完整 CLI、客户端及 Agent 的默认配置使用 `.claude-cage-hardened`，唤醒、更新管道及互斥体均与原版隔离。npm 三端保留兼容导出，调用安装或升级立即报错。见 `hardened-policy.test.mjs`、`macos.test.mjs` 和 `test-windows-shell-offline.ps1`。 |
| J3 | 代理 Store 保留读取时的密文 SHA-256，普通保存、创建和补偿回滚在同一记录锁内比较预期版本。冲突返回可识别的错误，调用方可重新加载后提交。`TestSecretFileConcurrentCAS` 用四个独立进程验证仅一方成功。`TestStoreConditionalSavesAndRollback` 覆盖未选节点编辑和过期回滚。 |
| J4 | 常规读取保留歧义裸 seed。旧身份须经 `recover-identity --state DIRECTORY --identity-pin VERIFIED_ORIGINAL_FINGERPRINT` 核对独立取得的原公钥指纹。成功后持久化密封格式记录，已迁移身份的损坏文件不能再次认作旧 seed。见 `sealed_state_test.go`。 |
| J5 | 宿主写剪贴板需要有期限、绑定当前目标和上下文的显式复制或剪切请求，接收端在首次等待前消费。网页复制按钮通过宿主确认界面传递，普通点击不授予写权限。原生队列仅允许客户端偏好、目录选择、通知状态及设备状态查询。见 `browser-clipboard.test.mjs`、`remote-input.test.mjs`、`agent-native.test.mjs`。 |
| J6 | SSH 和手机助手入口在签发前检查实际输出句柄，JSON 最终写入同一个管道。普通文件及字符设备被拒绝。见 `remote_entry_pipe_test.go`。 |
| N1 | 以 `O_NOFOLLOW | O_NONBLOCK` 开启下载缓存，`fstat` 检查普通文件，复制期间持续执行主包 64 MiB、原生包 512 MiB 的上限。发布器检查目录所有者和权限，通过目录描述符将已设权限的暂存文件原子替换为二进制或启动器。见 `test_publish_claude.py` 和 `claude-pinned-install.sh`。 |
| N2 | 手机指南改为配置自建 HTTPS 中继及代理。npm 更新帮助说明 `--check` 的实际行为。`hardened-policy.test.mjs` 覆盖两处提示。 |

## 本次离线证据

- Windows .NET SDK 10.0.404 使用本机 WebView2 1.0.2478.35 引用编译全部 16 个壳源码文件，0 警告、0 错误。可用 `pwsh -File scripts/test-windows-shell-offline.ps1 -WebView2Directory <本机引用目录>` 复现。
- 在独立 Go 测试模块运行生产代码和定向测试，实际使用 Windows DPAPI、DACL、文件锁和父映像检查。授权、队列、管道、插件和 Store 的定向联编只引入所需源码，使用本机已有的 `x/sys v0.38.0`、MCP SDK v0.8.0 和隔离的控制器或存储依赖。跨语言队列测试用父管道替代壳桥，领取和完成走真实 HTTP。
- 运行 Node 原生队列、剪贴板和 npm 策略用例，以及 Python 权限、提供商和 APT 策略用例。Windows 跳过仅适用 macOS 的应用签名探测及 Linux/POSIX 专有文件系统用例。Bash 用例使用真实 GnuPG 与临时测试钥匙，APT、dpkg 和 visudo 使用本地替身。归档事务用例使用本地生成的两种架构包，Windows 使用测试暂存目录。测试仅使用本地文件、子进程及回环连接。
- 原报告的 Git blob 为 `5c94eece79c90603d0caed199bb50b4009eeaf27`。`internal/cage/tool-versions.env` 的 Git blob 与被审提交同为 `512ee56afa5e8b145df1ed512cb80d23d4bbb3bc`，保留 Claude Code 2.1.332 及三条既有 SHA-512。

## 真机交接

原模块的 `go test -mod=readonly` 在包准备阶段退出 1。离线缓存缺少锁定版本的模块，工作台也缺少真实 `web/*` 嵌入产物。正式 Go/NuGet 发布联编、WebView2/GTK/Swift 真壳联调、真实 Debian APT 安装及 NSIS 新旧版共存验收仍由 B6 构建副本执行。当前分支保留原模块锁和 Git 链接形态。真机步骤沿用原报告第 4 节。
