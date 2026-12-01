# Claude Cage 最终修复与放行复审 · f4ec67c7 · 2026-12-02

**[PASS - 源码与锁版本联编放行]** 本次签字适用于 `security-hardening@f4ec67c79b9b3c20943fb49e38ac1545ce3fa306`。上轮 X1–X7 的四项 BLOCKER 和三项 MAJOR 均已修复并复核。旧容器归档、交换提交、丢失删除回执、Windows 断点续删及存储恢复交互均有对应回归。本次源码范围内没有仍阻止放行的已确认问题。

## 放行对象与历史

修复依据是 `37e87fe665be38757d175d89327914775b320e28` 的 BLOCK 签字。开始开发时，工作树唯一改动是该轮已经交付的复审报告。先以 `6e34a374` 原样归档，再提交代码、界面及回归修复 `f4ec67c7`。本章节以下的 **249,200 字节**与归档逐字节相同，SHA-256 为 `249d15e86a2a74ac499394d809ac852832f200e6c735e062a4837055008a800d`。`go.mod`、`go.sum`、`internal/cage/tool-versions.env` 均与上轮候选逐字节一致。

## X1–X7 闭合证据

| 发现 | 修复、对照与复核结果 |
| --- | --- |
| **X1 · 已登记的原容器改名** | **闭合。** 删除要求完整不可变 ID。原名缺席、删除回执丢失或引擎报告成功后，都按原 ID 查询整个引擎，查询覆盖停止及改名对象。原对象仍在、名称由其他 ID 占用或查询失败时保留清单及迁移凭据。正反用例同时检查实际传给引擎的删除 ID。 `internal/containerenv/reset.go:348`、`internal/containerenv/reset.go:369`、`internal/containerenv/identity_test.go:113`。 |
| **X2 · 旧归档没有引擎 ID** | **闭合。** 未绑定旧清单只能诊断，不能凭当前占名者删除、交换或证明密钥可以退役。受信任的原生窗口可输入从原始记录取得的完整容器 ID。后端在生命周期锁内核实名字、profile 身份、停止状态及预期 ID 后才保存绑定，并清除旧的库存证明。新增入口也受网关和 Agent 的原生权限检查。桌面编译产物覆盖未绑定时禁用操作、提交 ID、重新加载状态再开放操作。Linux 专用用例还覆盖错误 ID、普通会话及重试，该测试二进制已交叉编译。 `internal/containerenv/reset.go:270`、`internal/workbench/device_reset.go:1561`、`internal/workbench/device_reset.go:1600`、`internal/workbench/device_reset_archive.go:452`、`internal/workbench/remote_gateway.go:256`、`ui/src/environment-device-reset.jsx:575`。 |
| **X3 · 交换期间活动名或归档名变化** | **闭合。** 停机前固定原活动 ID，移交启动时携带目标 ID。在发布、消费和反向补偿时，生命周期锁内核验活动容器、交换归档及已移走的源名称。宿主清单写入之后、消费源记录之前再核对一次。测试覆盖成功、启动失败、仅配置归档及多个时点的身份变化，冲突分支保留现场，不清除原归档依据。 `internal/containerenv/reset.go:219`、`internal/containerenv/reset.go:236`、`internal/workbench/device_reset_archive.go:348`、`internal/workbench/device_reset_archive.go:414`、`internal/workbench/device_reset_archive.go:425`。 |
| **X4 · 续删清掉后来出现的同名文件** | **闭合。** 首次删除持久记录授权对象清单的摘要和长度，按固定目录句柄及载荷身份核对后移除。删除原载荷后另行持久标记 `RootOnly`，此阶段只允许原空根收尾。原名字下出现新 `state`、新本地条目、替换文件或保留 mtime 的原地改写均被保留。多名硬链接另有内容校验，普通虚拟磁盘只读元数据。真实 Windows 句柄回归覆盖正常重试、出现新数据、部分删除及清单发布中断。旧删除记录缺少子项证明时保留无法核实的内容。 `internal/cage/storage_removal.go:32`、`internal/cage/storage_removal.go:137`、`internal/cage/storage_history.go:897`、`internal/cage/storage_history.go:962`、`internal/cage/storage_history_test.go:420`。 |
| **X5 · 终态回执和活动索引之间中断** | **闭合。** 在继续迁移或将活动存储脱离之前，按原 Key 补齐已持久结算的索引更新。先核实所有同路径登记，再统一清理对应映射。测试令物理删除、终态回执成功而活动索引写回失败，随后分别执行正式路径复用和存储脱离。已删除的记录不再重现，旧 Key 重试也保留新的路径代际。 `internal/cage/storage.go:596`、`internal/cage/storage.go:929`、`internal/cage/storage_history.go:805`、`internal/cage/storage_history_test.go:683`。 |
| **X6 · 存储恢复和续删互相阻塞** | **闭合。** 恢复模式保留原有接口权限。显式本机重建将未完成删除的原 Key 预先持久写入其活动索引，随该索引脱离。恢复读取时核对重新计算的原 Key、路径和账本动作，成功后可通过原生窗口继续同一操作。用真实 Windows 目录占用中断删除，再引入原管理助手不可用的迁移日志，经工作台正式重建入口解除恢复状态。原 Key 随后可完成续删、重试并清除对应列表行。 `internal/cage/storage.go:938`、`internal/cage/storage_history.go:433`、`internal/workbench/environment_storage_windows_test.go:44`。 |
| **X7 · 不可逆删除已提交但回执丢失** | **闭合。** 发出删除命令前写入 `deleting`、原 A、预期替代容器及需要移除的宿主配置摘要。按 ID 核实 A 已消失且替代 ID 正确后，继续结算。无法确认时保留意图，用户可在原生界面重试。回归覆盖回执丢失、引擎暂时不可用、删除假成功、宿主收尾中断及配置被替换。 `internal/workbench/device_reset.go:1683`、`internal/workbench/device_reset.go:1695`、`internal/workbench/device_reset_transaction_test.go:233`、`ui/src/environment-device-reset.jsx:590`。 |

## 离线联编与全包回归

| 验收项 | 本轮结果 |
| --- | --- |
| 完整和浅检出的 Go 测试 | 从本机 `file://` 创建深度一独立检出，核验同一候选 SHA、仅一个物理提交对象、无 alternates，补齐已核验的同版本忽略资产。正式 `TestDeviceResetPythonScript` 在浅仓独立通过。两处分别执行 `go test -mod=readonly -count=1 . ./cmd/... ./internal/... ./www/support`，附加 `-json` 仅供计数。完整和浅检出均首轮退出 0，均为 **49 个包通过、8 个包无测试文件、0 失败**。顶层用例分别为 1,653 通过、121 跳过和 1,652 通过、122 跳过。差异仅为浅仓的 `TestRunningRecordRejectsUnreadableStartTime` 因已退出子进程的 PID 被复用而跳过。浅仓单独复跑仍触发该条件，完整检出该项通过。浅仓末态仍干净且只有一个提交对象。 |
| Windows 控制器与交叉编译 | Go 1.27.4，Windows/amd64 主模块、命令及内部包编译通过。按正式版本、标签、trimpath 及链接参数生成的 `cage.exe` 内含完整候选 SHA、`vcs.modified=false`，两项资产自检均退出 0。Windows/arm64 全包以及 Darwin/arm64 的 `internal/cage`、`internal/containerenv` 均编译通过。Linux/amd64 的 cage、containerenv、workbench 测试二进制交叉编译通过。 |
| 嵌入 Linux 程序与模板 | 按 Windows 打包脚本相同的架构、CGO、trimpath 及链接参数重编，三个嵌入 gzip 的解压字节均与对应程序相同。Lima guestagent/amd64 的 SHA-256 为 `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992`，tailnet/amd64 为 `f7103622f4c4705e8a9a86fc43862cb6e761ca908d697f81a1c4286d960cb16b`，tailnet/arm64 为 `25968771f3d8698928da53decef1d3f563f02570ad2ad6f5f6454efe6f17844b`。完整及浅检出均核对 127 份模板，包含 24 个按目标内容核验的链接。 |
| UI 与浏览器 | `npm --prefix ui test` **320/320 通过**。独立副本按锁离线安装并重建，36 份 Web 资源及清单一致。因 PATH 缺少 uv，使用本机 Python 执行同一 noVNC 补丁。清单 SHA-256 为 `63cbcfc4898a681cf23643c6a907924a298a9a4ce45d140f686137986782647b`。编译产物在本机 Chromium 的归档身份绑定、删除重试、存储副本按 Key 操作冒烟中通过，外部页面请求为 0。 |
| Python、C# 和补充检查 | 两套 Python 专项合计 **27 通过、4 项按平台或权限跳过**。Windows C# 壳使用 .NET SDK 10.0.404，以 Release、win-x64、`--no-restore`、`-t:Rebuild` 重建，**0 警告、0 错误**。WebView2 1.0.4314.35、ILLink 10.0.15 的版本和还原图摘要与锁文件相同。修复涉及的三个 Go 包通过 `go vet`，候选控制器额外通过移动端本机回环集成用例。 |

**签字边界。** 本次为源码与锁版本联编放行。容器故障注入使用一次性宿主文件、测试引擎及真实事务代码，Windows 句柄行为在本机实测。实际 Podman/Docker、真实 Debian 13 冷启动、宿主掉电及 NSIS 安装包仍属部署验收。缺少可信原始容器 ID 的旧归档会保留，操作员取得原始记录后才能在原生窗口绑定。审查全程使用离线工具与锁定缓存，临时检出、测试资料和验证进程均已清理。

以下逐字节保留 `6e34a374` 归档的 249,200 字节历史报告。

---

# Claude Cage 最终签字复审 · 37e87fe6 · 2026-12-02

**[BLOCK] 暂缓源码与锁版本联编放行。** W1、W2、W4 的原故障已闭合。W3 的整机重建已绑定原容器 A 和新建容器 N，W5 的同路径异卷正常结算、W6 的空目录正常续删也已通过。相邻的归档、续删和恢复分支仍有 **4 项 BLOCKER、3 项 MAJOR**。最严重的实测结果包括误删另一容器、原容器仍存在时退役其解密凭据，以及删除意图创建后才出现的新文件。

## 提交链与归档完整性

审查前 `git status --short --untracked-files=all` 为空。当前分支为 `security-hardening`，提交链为 `ae569a74e1fc0898766e50505c74bdb5a525f72e` → `a57f890a8938f9c6bf8b7c174a7e4b12027e738a` → `37e87fe665be38757d175d89327914775b320e28`。中间提交仅为本报告增加 66 行。将上轮实际交付的 16,580 字节章节与此前 216,073 字节历史重新拼接，结果与归档、候选报告及审查前工作树逐字节相同。归档共 **232,653 字节**，SHA-256 为 `50d526a2d78ac1c5211d3d3535740837d12e92d7e49a0cef3bbf599ad5b6eb7f`，其历史后缀 SHA-256 为 `65850901926b17152681c9953c8ac40584331545b5e15fafab4b05b5bdd95fe9`。

候选提交共修改 **23 个已有文件，新增文件 0 个**，增加 1,465 行、删除 266 行。已审阅 CLI、存储身份与账本、容器引擎、工作台和 UI 的完整差异，以及对应测试。以下文件在 `ae569a74`、候选提交与本轮工作树之间逐字节一致。

| 受保护文件 | SHA-256 |
| --- | --- |
| `go.mod` | `c1f0f8719024911bb83e0c2014e7aedfc31bbfbf5ec6318484b04ae8de2b93b1` |
| `go.sum` | `3e96e10d51aa59154b9ed59fe415df39a0aef9b025c8d56df70a156d34673a0f` |
| `internal/cage/tool-versions.env` | `4e4c4701190f9f42f2ca7873d56a8a8d385268ca3bc88a429a4e9cce57b24174` |

## W1–W6 逐项核对

| 上轮事项 | 本次签字核验 |
| --- | --- |
| **W1 · 全格式同级改名** | **已闭合。** 同级扫描现在只要求有目录 ID。完整登记、仅有 `DirectoryID` 的旧登记分别实测，改名后活动取钥及磁盘账户记录均保留旧钥，显式注销报告新名字并拒绝。改回原名后载荷仍与原件一致。另用真实 Windows C、D 两卷取得目录句柄身份，旧登记拒绝另一卷的空父目录。 `internal/cage/storage_history.go:193`、`internal/cage/storage_history.go:236`、`internal/cage/storage_history.go:254`、`internal/cage/storage_history.go:263`。 |
| **W2 · 绑定登记 Key 并防止跨代重放** | **原问题已闭合。** 原生接口要求 64 个小写十六进制字符。Key 包含登记来源、迁移身份、角色、路径和持久目录身份。UI 在确认和提交中使用被选中的 Key。正式迁移复用同一路径的回归通过，无 Key 请求受拒，重放相同旧 Key 只结算原回执，新一代文件保留。终态回执与活动索引分开写入时的异常见 X5。 `internal/workbench/storage.go:232`、`ui/src/environment-storage.jsx:88`、`internal/cage/storage_history.go:369`、`internal/cage/storage_history.go:695`、`internal/workbench/storage_keyrings_test.go:286`。 |
| **W3 · 容器全链路身份** | **重建原例通过，归档交换与显式删除未闭合。** 创建回执 N 传入启动及网络工作进程。可逆重建在生命周期锁内核验 A/N 后发布清单，不可逆清理先核验两端再按 A 的 ID 删除。独立更换活动名或归档名，正反对照验证重建拒绝提交，C 未被停止或删除，意图保留。归档交换和显式删除只在部分阶段获得同等保护，见 X1–X3。不可逆清理已提交但回执丢失时另有 X7。 `internal/workbench/runtime.go:316`、`internal/containerenv/worker.go:97`、`internal/containerenv/reset.go:218`、`internal/workbench/device_reset.go:1193`、`internal/workbench/device_reset.go:1209`、`internal/workbench/device_reset.go:1220`。 |
| **W4 · 私有备份的共享排除** | **已闭合。** 两种身份格式下，`StoragePrivatePaths` 均保留原名并纳入实际新路径，`validateWorkspace` 拒绝新目录本身及其父、子目录。同级目录句柄无法核验时，候选保守拒绝准入。该项只运行路径检查，没有实际共享或传输私有内容。 `internal/cage/storage.go:199`、`internal/cage/storage.go:205`、`internal/workbench/settings.go:348`、`internal/workbench/environment_storage_windows_test.go:44`。 |
| **W5 · 同路径异卷逐份结算** | **原布局已闭合。** 两份正式生成的脱离清单在同一逻辑路径下仍返回两个不同 Key。独立样本中，错选 Key 遭拒，处理第一份后旧 Key 重试不动第二份，手动删除第二份后按其 Key 注销成功。正式工作台回归同时核实最后一份结算前的信封保留。编译后 UI 对同路径行分别显示标识、独立确认并提交完整 Key。中断后已结算行重新进入列表的情况见 X5。 `internal/cage/storage_history.go:431`、`internal/cage/storage_history.go:590`、`internal/workbench/storage_keyrings_test.go:335`、`ui/src/environment-storage.jsx:76`、`ui/src/environment-storage.jsx:116`。 |
| **W6 · Windows 末次目录移除受阻** | **原空目录重试通过，续删边界仍有 X4、X6。** 用真实 Windows 句柄阻止末次目录移除。载荷及标记已经删除时，账本保持 `deleting`，退役信封继续保留。释放句柄且原根保持为空，同 Key 的普通重试完成目录移除、写入 `delete` 并允许退役。 `internal/cage/storage_history.go:447`、`internal/cage/storage_history.go:727`、`internal/cage/storage_history.go:748`、`internal/cage/storage_history.go:762`、`internal/workbench/environment_storage_windows_test.go:38`。 |

## 阻止签字的对称分支与修复落点

**X1 · BLOCKER　新格式容器归档的登记名缺席时，仍把显式删除判为成功。** 清单已绑定容器 ID A。A 移到另一个名字后，按原名查空，显式删除分支直接返回成功。实测引擎没有收到删除 A 的操作，工作台却移除了宿主清单，并完成旧钥退役。A 仍存在，归档中的 GNOME 样本只用已退役口令可解。应按 A 的不可变 ID 核查实际存在性，或取得此前针对 A 的持久删除回执。有 A 而登记名不符时保留清单及信封。 `internal/containerenv/reset.go:266`、`internal/containerenv/reset.go:270`、`internal/workbench/device_reset.go:1565`、`internal/workbench/device_reset.go:1569`、`internal/workbench/device_reset.go:1577`。

**X2 · BLOCKER　缺少引擎 ID 的合法旧清单可删除或还原后来占用同名的容器。** 旧归档 A 改名，另一个同 profile 容器 C 占用旧归档名。旧格式没有 `ContainerEngineID`，验证只在该字段非空时比较不可变 ID。显式删除向引擎发出的实际参数为 C 的 ID，A 的宿主清单和退役信封也被清除。交换对照同样接受了 C。新格式同名异 ID 的控制样本正确拒绝。应为未绑定的旧清单设置可信身份核实流程，验证完成前保留现场，禁止按当前名字处置另一份文件系统。 `internal/workbench/device_reset_keyrings.go:442`、`internal/workbench/device_reset_archive.go:239`、`internal/workbench/device_reset_archive.go:241`、`internal/containerenv/reset.go:276`、`internal/containerenv/reset.go:282`。

**X3 · BLOCKER　已绑定 ID 的容器交换在发布和消费归档前没有最后核对。** 带 ID 的 B 已在预检和还原时通过核验。独立对照在随后移动宿主配置时模拟引擎名称所有者变化，B 被保存在另一个名字下，C 占据活动名。正式交换函数仍返回成功，活动容器为 C、宿主配置为 B，原 B 的宿主索引已被删除。后续正常取钥退役了仍被 B 的原密文使用的旧钥。普通启动入口也没有接收本次交换的 B。应将最后的双 ID 核对、交换清单发布和原清单消费纳入同一受控提交阶段，将预期活动 ID 继续传至启动。身份不符时保留源清单、退役信封与诊断意图。 `internal/workbench/device_reset_archive.go:324`、`internal/workbench/device_reset_archive.go:331`、`internal/workbench/device_reset_archive.go:353`、`internal/workbench/device_reset_archive.go:361`、`internal/workbench/device_reset.go:1340`。

**X4 · BLOCKER　删除重试会清掉原授权完成载荷删除后才出现的新文件。** 在 W6 的真实句柄中断点，原备份根已经为空，标记已删除。释放句柄后，在原根恢复一份新的 `state` 子树及一个此前不存在的文件。界面仍允许续删，使用原 Key 请求重试后，新文件被实际删除，删除回执完成并销毁退役信封。Key 正确绑定了根，但程序只检查子项名称，无法识别新出现的子项。应持久区分“尚有原载荷”和“只剩空根收尾”。在后者只核实并移除原空目录，遇到新内容即保留。需要继续递归删除时，应绑定原待删子项身份。 `internal/cage/storage_history.go:100`、`internal/cage/storage_history.go:846`、`internal/cage/storage_history.go:852`、`internal/cage/storage_history.go:869`、`internal/cage/storage_history.go:876`、`internal/cage/storage_history.go:884`。

**X5 · MAJOR　终态回执已落盘、活动索引尚未写回时，已结算记录可重新出现。** 用 Windows 句柄阻止活动索引最后一次替换，确认物理删除和终态回执都已完成。在此状态下经正式迁移复用原路径，旧请求不能删除新备份，但新 Key 的正常删除完成后，列表会多出另一个 Key 的缺席记录。如果直接将旧存储脱离，原已删除登记也会换成新的脱离 Key 重新进入列表。重试已完成的 Key 无法清除该行，需再次人工注销。应在迁移或脱离前，依据持久终态回执幂等修复活动索引。对同路径所有行完成判断后再清理共用的身份映射。 `internal/cage/storage.go:585`、`internal/cage/storage.go:617`、`internal/cage/storage.go:909`、`internal/cage/storage.go:953`、`internal/cage/storage_history.go:777`、`internal/cage/storage_history.go:783`。

**X6 · MAJOR　存储需要恢复时，未完成的删除与本机重建互相阻塞。** 真实 Windows 目录句柄令原生删除停在 `deleting`，释放句柄后引入仓内既有的“原客机管理助手不可用”的存储恢复日志。此时相同 Key 的原生续删被 HTTP 409 拦截。正常存储恢复要求原助手，本机重建则要求先完成该冷备份删除。三条入口均实测，意图和数据保护仍在，但受支持的本机恢复流程无法继续。这是操作准入相互依赖，不是线程互斥锁死锁。应允许恢复模式仅续行已持久授权且身份匹配的删除，或在脱离时安全保留同一未完成操作的身份，使重建后能继续结算。 `internal/cage/storage.go:897`、`internal/cage/storage.go:909`、`internal/workbench/storage.go:56`、`internal/workbench/server.go:681`、`internal/workbench/jobs_service.go:51`、`internal/workbench/device_reset.go:907`。

**X7 · MAJOR　不可逆清理确实删除了原 A，但丢失删除回执后会长期卡在暂存状态。** 此时归档名也已缺席，但引擎实际已删除 A，新容器 N 完整。错误返回使工作台转入恢复 A 的分支，随后因为找不到 A 而保留 `staging` 清单。实测用户再按归档 ID 请求清理会遭拒，未决清单持续阻止旧钥退役。应在不可逆删除前持久记录目标 A、新容器 N 和删除阶段。重启或丢包后按 ID 对账，确认 A 已不存在且 N 正确才完成宿主结算。若只是名字变化，按 X1 保留记录。 `internal/workbench/device_reset.go:1152`、`internal/workbench/device_reset.go:1209`、`internal/workbench/device_reset.go:1557`、`internal/containerenv/reset.go:270`。

## 锁版本离线验收实测

| 验收项 | 本轮结果 |
| --- | --- |
| 完整检出与浅检出 | 本机文件传输创建 `--depth=1 --single-branch --no-local --no-tags` 副本，物理提交对象和可见提交数均为 1，无 alternates，缺少 `1e0339c5`。补齐本机已有的忽略嵌入资产后，在浅仓自身编译并运行。浅仓 `TestDeviceResetPythonScript` 首轮退出 0。两个检出的全包命令均使用 `-mod=readonly -count=1 . ./cmd/... ./internal/... ./www/support`，另加 `-json` 统计。两处均首轮退出 0，均为 **49 个包通过、8 个包无测试文件、0 失败**。完整检出顶层用例 1,644 通过、121 跳过。浅检出 1,643 通过、122 跳过。唯一差异为浅仓的 `TestRunningRecordRejectsUnreadableStartTime` 因子进程 PID 复用跳过，单独按 `-count=1` 复跑通过。浅仓测试后仍干净、无 alternates 且只有一个提交对象。 |
| UI 与 Web | Node 24.13.0，`npm --prefix ui test` **320/320 通过，0 跳过**。库外副本按锁离线安装。因 PATH 缺少 uv，使用本机 Python 执行仓内同一 noVNC 补丁。36 个资源逐项匹配，两份完整清单字节一致，SHA-256 为 `5dd40e1fd5fd75621475ea631260a9c5c424fa3be57a4dc4c2270e3b1934b05f`。独立重建产物的两个浏览器冒烟脚本通过，外部页面请求 0。 |
| Python | `device_reset_test.py` 共 21 项，20 通过、1 项因 Windows 符号链接权限跳过。`desktop-keyring.test.py` 共 10 项，7 通过、3 项因 Linux procfs、多 UID 或 flock 要求跳过。两套均退出 0。另独立运行历史 v1 写入器，首份和后续清单改名前终止子进程的两个样本均可恢复原 GNOME 字节。 |
| Windows、Darwin 及平台编译 | Go 1.27.4。Windows/amd64 主模块、命令和内部包编译通过，Windows/arm64 同一全包范围交叉编译通过。Darwin/arm64 的 `internal/cage`、`internal/containerenv` 及存储平台文件编译通过。本轮 Darwin 结果限于指定包。Linux/amd64 的 cage、containerenv、workbench 测试二进制均可交叉编译。 |
| 控制器与内嵌程序 | 标准控制器及采用正式 Windows build tags、版本和链接参数的控制器均带完整候选 SHA、`vcs.modified=false`，各自运行 `verify-vm-assets`、`verify-web-assets` 均退出 0。按正式脚本独立重编三个 Linux 程序并核对控制器内实际 gzip 解压字节。Lima guestagent/amd64 SHA-256 为 `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992`，tailnet/amd64 为 `ebf1f3ce82abd9fae91bd224591e32493370a391153ae6d65cefb00a5347e43e`，tailnet/arm64 为 `14742ad506f4e0abeb4c708c93f7e4611fcaeae912d9b4c425c610204f6e1e7f`。两个 tailnet 均核对了干净候选版本戳。两处检出的 127 个 Lima 模板均匹配 Git 内容，含 24 个按目标内容核验的链接。 `scripts/build-windows.ps1:87`、`scripts/build-windows.ps1:107`。 |
| C# 原生壳 | .NET SDK 10.0.404。使用本机 NuGet 缓存执行 Release、win-x64、`--no-restore`、`EnableWindowsTargeting=true` 和 `-t:Rebuild`，**0 警告、0 错误**。还原资产记录中的 WebView2 1.0.4314.35、ILLink 10.0.15 版本和内容摘要均与锁文件相符。 |

本轮设置 `GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`GOVCS=*:off`，Git Bash 优先于 System32，三个临时目录变量均在 AppData 外的无空格短路径。浅仓测试期间禁止 Git 传输。独立诊断通过仓库外的临时 Go overlay 运行。X1–X3 使用真实宿主文件、候选事务函数或原样提取的引擎判定，以及内存引擎或本地引擎输出替身。X7 同样采用引擎模型。X4–X6 使用真实 Windows 临时文件与句柄，X6 的不可恢复迁移日志来自仓内恢复夹具。没有运行真实 Linux 容器或操作实际用户数据。临时目录和验证进程已清理，工作区仅更新本报告，未创建 Git 提交。

## 外部打包与部署前检查清单

- [ ] 在 Windows 打包副本物化所需链接，准备 MSYS2、7-Zip、QEMU 源码依赖、NSIS 和 WebView2 Runtime，执行完整构建、自检、安装、启动及卸载验收。
- [ ] 在真实 Debian 13 Lima 和 rootless 引擎冷启动。记录原容器、新容器与占位容器的不可变 ID，分别演练重建、交换、旧归档删除及成功提交边界。
- [ ] 在持久卷上实测同级改名、不同介质共用路径、持有 Windows 句柄时恢复新数据，以及已进入删除状态后再遇存储恢复的组合故障。

外部封装与真实部署单独验收。本次源码裁决依据 X1–X7。以下逐字节保留 a57f890a 的 232,653 字节归档全文。

---

# Claude Cage 最终签字复审 · ae569a74 · 2026-12-02

**[BLOCK] 暂缓源码与锁版本联编放行。** 完整身份记录的同级改名、旧卷离线时的普通删除、容器回滚时的并发占位，以及深度一检出的历史用例已有修复证据。仍有 **3 项 BLOCKER、3 项 MAJOR**。其中，仍存在的旧备份失去解密能力，同一原生删除请求重放后删除了下一代备份，以及不可逆重建在容器身份已经变化时仍删除数据并报告成功。

## 提交链与归档完整性

审查开始时 `git status --short --untracked-files=all` 为空，当前分支为 `security-hardening`。提交链为 `40551f00d7b476e7d4ed33354e22968a83659952` → `5cd0ce3cb25fd2284d79077f7bcc54d4ce4a75c5` → `ae569a74e1fc0898766e50505c74bdb5a525f72e`。中间提交仅在本报告增加 64 行。将上轮实际交付的 18,087 字节章节与此前 197,986 字节历史拼接，结果与归档、候选提交中的报告和审查前工作树逐字节一致。归档共 **216,073 字节**，SHA-256 为 `65850901926b17152681c9953c8ac40584331545b5e15fafab4b05b5bdd95fe9`。其 197,986 字节后缀的 SHA-256 为 `b02beef2c5139640334fda7909df8efdb145efa05bdddf379f54b0a0ee02703d`。

候选修改 32 个已有文件，增加 1,213 行、删除 306 行，新增文件数为 0。复审覆盖存储清单、锁与结算、容器引擎读写和工作台调用、UI、测试及 14 份语言目录。每份语言目录增加相同的 3 个键，原有键值保留。以下文件在 `40551f00`、候选提交与工作树之间逐字节一致。

| 受保护文件 | SHA-256 |
| --- | --- |
| `go.mod` | `c1f0f8719024911bb83e0c2014e7aedfc31bbfbf5ec6318484b04ae8de2b93b1` |
| `go.sum` | `3e96e10d51aa59154b9ed59fe415df39a0aef9b025c8d56df70a156d34673a0f` |
| `internal/cage/tool-versions.env` | `4e4c4701190f9f42f2ca7873d56a8a8d385268ca3bc88a429a4e9cce57b24174` |

## V1–V6 闭合核对

| 项目 | 判定与证据 |
| --- | --- |
| **V1 · 登记冷备份在同一父目录改名** | **完整记录通过，旧记录仍有 W1。** 对完整身份记录，改名后实际活动 Desktop 取钥、历史扫描和重新加载账户均保留登记与退役信封。显式注销被拒并提示改名后的目录名，改回原名后可正常列出与处理。删去旧版本原本没有的父目录身份字段后，同级扫描失效。 `internal/cage/storage_history.go:193`、`internal/cage/storage_history.go:216`、`internal/cage/storage_history.go:398`、`internal/workbench/storage_keyrings_test.go:125`。 |
| **V2 · 普通删除与仅注销** | **上轮原问题已闭合。** 对仅有目录 ID 的旧记录，原卷离线露出空父目录时，原生普通删除作业失败，重新读盘仍有退役信封，原密文未改。卷接回、目录重新出现时，`missing_only=true` 也拒绝注销。真正手动删除后再从本机原生窗口确认，登记与旧钥均正常结算。不同代际重用相同路径时，删除请求仍有 W2。 `internal/cage/storage_history.go:467`、`internal/cage/storage_history.go:579`、`internal/workbench/storage.go:219`、`internal/workbench/storage_keyrings_test.go:160`。 |
| **V3 · 重建回滚的不可变 ID** | **原回滚缺陷闭合，成功提交分支仍有 W3。** 独立引擎对照中，A 已归档但改名回执丢失、活动名被 C 占用时，C 和 A 均保留，原生意图目录仍在。没有停止或删除 C。得到 N 的完整创建回执后再发生错误，补偿只清理 N，A 和原配置恢复。直接调用 `createStopped` 也核对了完整、短、空回执，以及检查或 `storage.json` 失败时返回的 ID。 `internal/containerenv/prepare.go:109`、`internal/containerenv/access.go:251`、`internal/containerenv/reset.go:149`、`internal/workbench/device_reset.go:1133`、`internal/workbench/device_reset.go:1140`。 |
| **V4 · 单提交离线检出** | **历史对象依赖已闭合。** 从本机仓库以仅限 file 的传输新建深度一检出，逐项确认相同 HEAD、浅仓标记、可见和物理提交对象均为 1、没有 alternates，且无法解析 `1e0339c5`。只补齐本机已有的忽略资产。浅仓直接运行正式 `TestDeviceResetPythonScript` 退出 0。内置用例保留两处中断、两种日志状态、载荷与权限、只读枚举及持锁处理断言。另在库外运行 `1e0339c5` 实际写入器，两处中断后五项批次操作均可继续，恢复的 GNOME 字节一致。两次浅检出全包测试的结果分别记录于下。 `internal/workbench/device_reset_test.py:223`、`internal/workbench/device_reset_test.py:249`、`internal/workbench/device_reset_test.py:255`、`internal/workbench/device_reset_test.py:280`、`internal/workbench/device_reset_test.go:43`。 |
| **V5 · 脱离活动存储的恢复副本** | **不同路径的原场景通过，逐份结算仍有 W2、W5、W6。** 实际迁移产生的脱离清单能进入存储状态与原生界面。两份不同路径副本的对照中，删除第一份后仍有未决副本，手动删除第二份并明确注销后历史清空。账本保留 `delete` 和 `unregister` 两类回执。仓内工作台测试验证未全部结算时继续保留旧钥，最后一份结算后退役。 `internal/cage/storage_history.go:282`、`internal/cage/storage_history.go:411`、`internal/cage/storage_history.go:557`、`internal/workbench/storage_keyrings_test.go:281`、`ui/src/environment-storage.jsx:109`。 |
| **V6 · 挂载实例变化** | **原判定问题在源码及元数据对照中闭合。** 比较卷内目录身份、父目录身份、原始标记及挂载拓扑关系。同一身份及标记、仅历史数字挂载 ID 改变且拓扑相同，原生删除和手动删除后的明确注销均成功并允许退役。拓扑不同或父目录身份不同则拒绝，直接移除独立挂载根也有明确拦截。测试使用真实 Windows 目录和可控挂载元数据。真实 Linux 卸载、重挂验收列在清单中。 `internal/cage/storage_history.go:81`、`internal/cage/storage_history.go:90`、`internal/cage/storage_history.go:190`、`internal/cage/storage_history.go:633`、`internal/cage/storage_history_test.go:222`。 |

## 阻止签字的发现与最小修复

**W1 · BLOCKER　有目录 ID 的旧备份在同级改名后仍可被错误注销。** 代码把“枚举同级并比对 `DirectoryID`”放在 `ParentDirectoryID != ""` 条件之内。`e77f48af` 合法登记有前者而无后者。独立样本只对同一外部冷备份改名，普通取钥仍保留旧钥，但界面随后允许注销且没有改名提示。正式原生 `missing_only=true` 作业成功，重新加载账户时退役信封已经消失。同级目录内原 GNOME 密文完整，只有旧口令可以解开。相同操作在完整登记上能提示实际新名字并拒绝注销。应将已知目录 ID 的同级查找独立于父目录字段是否存在，并对不可核实的结果保留登记。 `internal/cage/storage_history.go:193`、`internal/cage/storage_history.go:198`、`internal/cage/storage_history.go:215`、`internal/cage/storage_history.go:435`、`internal/cage/storage_history.go:529`。

**W2 · BLOCKER　上一代的原生删除请求可重放并实际删除同路径的新备份。** 界面只传路径和动作。旧回执只在当前没有未结算匹配项时生效。使用正式迁移创建并删除路径 X 的旧备份，验证回执落盘，再经正式迁移复用 X 生成标记及载荷均不同的新备份。重放相同删除请求后，作业再次成功，新一代独有的文件被删除。宿主目录身份检查所依据的是操作时的最新登记，无法证明它就是用户确认的那一份。应在列表和原生确认中携带不可变登记代际，提交时在锁内核对，重试只返回对应旧操作的结果。 `ui/src/environment-storage.jsx:86`、`internal/workbench/storage.go:224`、`internal/cage/storage_history.go:499`、`internal/cage/storage_history.go:503`、`internal/cage/storage_history.go:513`、`internal/cage/storage_history.go:543`。

**W3 · BLOCKER　不可逆容器重建的成功分支没有把启动和最终删除绑定到本次事务的 ID。** `PrepareFresh` 返回 N 后，通用启动按当时的运行态处理。清理 A 时只传归档名，删除函数重新查询该名并删除当时查到的 ID。使用实际重建函数和候选删除逻辑的引擎模型，正常对照只删除 A。模拟另一引擎操作在成功窗口调换名字，在活动名指向 C 的样本中仍报告成功并删除 A，在归档名指向 C 的样本中实际删除 C。两例宿主意图都被清除。此对照的前提是另一个同配置的容器能在该窗口占据相应名称，未在真实 Linux 引擎上注入故障。应让启动及成功提交核对 N，让不可逆清理在生命周期锁内仅接受预检的 A，最终按 A 的不可变 ID 删除。任一身份不符时保留现场。 `internal/workbench/device_reset.go:1182`、`internal/workbench/device_reset.go:1187`、`internal/workbench/device_reset.go:1195`、`internal/containerenv/reset.go:227`、`internal/containerenv/reset.go:237`。

**W4 · MAJOR　改名后的登记冷备份未进入项目共享的私有目录排除清单。** 完整身份记录已能发现并提示改名后的实际位置，私有目录 API 仍只返回登记旧名。独立调用正式 `validateWorkspace`，对外部冷备份实际新位置的准入检查返回成功。验证止于本地准入结果，没有创建共享或传输备份。应让身份核实得到的实际位置也参与项目目录重叠校验，并保留对原登记路径的保护。 `internal/cage/storage_history.go:216`、`internal/cage/storage.go:185`、`internal/cage/storage.go:201`、`internal/workbench/storage_paths.go:38`、`internal/workbench/settings.go:348`。

**W5 · MAJOR　不同介质的恢复副本共用一个逻辑路径时，不能逐份结算。** 两份实际生成的脱离清单具有不同来源和目录身份。复原历史上可能存在的同路径异卷布局后，后台枚举能区分这两个来源，界面却按路径合并为一行并禁用操作。接入任一原盘时，普通删除因两个身份不同而遭拒。两份数据实际删除后，分别接回各自父目录也无法逐份明确注销。应按不可变登记来源展示、授权和写入回执，只在证明多个登记指向同一个物理副本时合并物理删除。 `internal/cage/storage_history.go:441`、`internal/cage/storage_history.go:446`、`internal/cage/storage_history.go:503`、`internal/cage/storage_history.go:530`、`internal/cage/storage_history.go:534`、`ui/src/environment-storage.jsx:114`。

**W6 · MAJOR　Windows 最后一次删除目录失败后，重试失去核验标记。** 在真实临时冷备份上，用一个不共享删除权限的目录句柄制造短暂占用。首次普通删除已清空载荷并移除 `.cage-storage-id`，在最后移除目录时失败。释放句柄后重复请求仍因标记缺失而失败。状态显示目录存在，无诊断，删除和注销均不可用。此时人工移除空目录再明确注销仍有恢复机会，但正常重试无法完成原操作。应先持久记录与原目录身份及代际绑定的删除意图，以便核实仅剩原空目录时安全收尾。 `internal/cage/storage_history.go:94`、`internal/cage/storage_history.go:425`、`internal/cage/storage_history.go:648`、`internal/cage/storage_history.go:655`、`internal/cage/storage_history.go:663`。

## 锁版本离线验收

| 验收项目 | 本轮结果 |
| --- | --- |
| Windows Go 与控制器 | Go 1.27.4。Windows/amd64 完整检出的 `go build -mod=readonly . ./cmd/... ./internal/...` 退出 0。标准控制器与采用正式 Windows 标签、版本、trimpath 及链接参数的控制器均带完整候选 SHA 和 `vcs.modified=false`。两者分别执行 `verify-vm-assets`、`verify-web-assets` 均退出 0。Windows/arm64 的同一全包范围亦已离线交叉编译，退出 0。 |
| 三份内嵌 Linux 程序及模板 | 按正式脚本的架构、CGO、trimpath、链接参数离线重编，与控制器内实际 gzip 解压结果逐字节一致。Lima guestagent/amd64 SHA-256 为 `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992`，tailnet/amd64 为 `9e8a19efb90942ae06f29eafd51122d01835766020934d6e69ceb3c304765b45`，tailnet/arm64 为 `7a8e302d6503ca09e2aa48f5500d95673b842a40f46398dd9dbf2b10e53cbf41`。两个 tailnet 均核对了候选 SHA 和干净标志。完整及浅检出的 127 份模板均与 Git 内容匹配，包含解析到目标内容的 24 个链接。 `scripts/build-windows.ps1:87`、`scripts/build-windows.ps1:107`。 |
| Darwin/arm64 | `internal/cage`、`internal/containerenv` 两个完整包及本轮关注的存储平台文件交叉编译成功。完整 `cmd/cage` 另按项目要求启用 CGO 并实测，退出 1，`runtime/cgo` 报告找不到 C 编译器 `clang`。本机未完成完整 macOS 控制器的链接验收。 `Makefile:42`、`scripts/build-app.sh:52`。 |
| UI 与 Web 资源 | Node 24.13.0，`npm --prefix ui test` **320/320 通过，0 跳过**。库外副本按锁 `npm ci --offline`，因 PATH 缺少 uv，使用本机 Python 执行仓内同一 noVNC 补丁。36 个重建资源与嵌入资源逐项一致，两份清单字节相同，SHA-256 为 `f675298b40b147cd9b18c17212e2d33386a1653221be69d1bce80bb0e5786025`。缓存 Chromium 的归档界面、独立副本结算、取消、普通删除及明确注销冒烟通过，外部页面请求为 0。 |
| Python 专项 | `device_reset_test.py` 的 21 项中 20 通过，1 项因 Windows 符号链接权限跳过。`desktop-keyring.test.py` 的 10 项中 7 通过，3 项需要真实 Linux procfs、多 UID 或 flock。两套均退出 0。 |
| 完整检出 Go 全包回归 | `go test -mod=readonly -count=1 . ./cmd/... ./internal/... ./www/support`，另加 `-json` 统计。**49 个包通过，8 个无测试文件，0 失败**。顶层 1,633 项通过、122 项跳过。 |
| 浅检出 Go 专项与全包回归 | 在浅仓本身编译和运行。指定的 Python 包装用例首轮退出 0。全包首轮退出 1，48 个包通过、8 个无测试文件、1 个包失败。唯一失败的顶层用例是 `TestBootstrapDNSReplacementPreflightsCandidateCoreAndPreservesIsolation`，其中不可达候选分支在 `internal/workbench/dns_settings_test.go:325` 观察到活动门控为关闭。该用例随后单独连续运行三次均通过。在首轮结束后单独重跑同一浅仓全包，退出 0，49 个包通过、8 个无测试文件、0 失败，顶层 1,633 项通过、122 项跳过。复跑后仍只有一个提交对象，浅仓工作树干净。 首次失败的原因未确定，历史对象缺失错误未再出现。 |
| Windows 原生壳 | .NET SDK 10.0.404。Release、win-x64、`--no-restore`、`EnableWindowsTargeting=true`、`-t:Rebuild` 实测 **0 警告、0 错误**。实际还原图中的 WebView2 1.0.4314.35、ILLink 10.0.15 版本及记录的内容摘要均与锁文件相符。 |

验证使用本机对象和锁版本缓存，设置 `GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`GOVCS=*:off`。Git Bash 优先于 System32，三个临时目录变量均指向 AppData 之外的无空格短路径。创建浅仓只允许本机文件传输，运行浅仓测试时禁用 Git 传输。独立容器结果使用内存引擎和临时宿主文件，卷切换使用临时目录或挂载元数据对照。源码增量中的测试专用环境输入仅出现在测试文件。已清理本轮临时目录与验证进程，工作区仅更新本报告，未创建 Git 提交。

## 外部打包与部署前检查清单

- [ ] Windows 打包副本核验仓库链接，准备 MSYS2 UCRT64、7-Zip、QEMU 源码及依赖、NSIS 和 WebView2 Runtime，完成 QEMU 编译、`build-windows.ps1`、`Assert-WindowsWorkbench`、`package-windows.ps1` 与安装、启动、卸载验收。
- [ ] 使用具备 Apple SDK 和 Darwin C 工具链的环境完成 macOS/arm64 全控制器链接。真实 Debian 13 Lima 与 rootless 容器分别冷启动，验证实际 UID、挂载拓扑、GNOME 密钥环和持久卷重挂。
- [ ] 在真实引擎上记录原容器、新建容器与并发占位者的不可变 ID，覆盖创建、启动、回滚和不可逆清理。外部卷演练覆盖同级改名、同路径异代、同路径异卷和被占用目录的删除收尾。

本次源码裁决由 W1–W6 决定，外部打包和真实部署单独验收。以下完整保留 5cd0ce3c 归档的 216,073 字节历史原文。

---

# Claude Cage 最终签字复审 · 40551f00 · 2026-12-02

**[BLOCK] 暂缓源码与锁版本联编放行。** 当前完整 Git 检出的指定构建与回归全部通过。U1、U3、U5、U6 的原始故障场景已闭合。U2 在原挂载父目录被替换时能保住旧钥，U4 在活动名空闲时能安全补偿丢失的回执。仍有 **4 项 BLOCKER、2 项 MAJOR**。两条备份路径可在旧密文仍存在时退役密钥，容器重建回滚可删除并发出现的另一容器，同一提交的深度一检出还有确定的发布测试失败。

## Git 与归档完整性

审查前 `git status --short --untracked-files=all` 为空。分支为 `security-hardening`，提交链为 `e77f48afda967e4820eb1e06ea8da361cfd11a93` → `97d65f8be25cdd9a7d276ffa3682417aab9b6813` → `40551f00d7b476e7d4ed33354e22968a83659952`。中间提交仅为本报告增加 66 行。用上轮实际交付的 18,425 字节章节和此前 179,561 字节历史重组，所得 **197,986 字节**与归档、候选提交及审查前工作树逐字节相同，SHA-256 为 `b02beef2c5139640334fda7909df8efdb145efa05bdddf379f54b0a0ee02703d`。其中历史后缀的 SHA-256 为 `d33939596e93934e7f1afb136ffd08cd1f4dc1668998780203750ea64999e036`。

候选提交修改 34 个已有文件，增加 1,056 行、删除 170 行，新增文件数为 0。已查看完整增量，包括正常及异常路径、回归夹具、UI 和 14 份语言目录。各语言目录均增加相同的两条提示，既有键值保留。以下文件在 `e77f48af`、候选提交和审查工作树之间逐字节一致。

| 受保护文件 | SHA-256 |
| --- | --- |
| `go.mod` | `c1f0f8719024911bb83e0c2014e7aedfc31bbfbf5ec6318484b04ae8de2b93b1` |
| `go.sum` | `3e96e10d51aa59154b9ed59fe415df39a0aef9b025c8d56df70a156d34673a0f` |
| `internal/cage/tool-versions.env` | `4e4c4701190f9f42f2ca7873d56a8a8d385268ca3bc88a429a4e9cce57b24174` |

## U1–U6 逐项签字核对

| 上轮发现 | 核验结果 |
| --- | --- |
| **U1 · 活动集合盘点** | **原问题已闭合。** 首次轮换及加载盘点版本低于 2 的在途记录时，宿主先保留退役信封并设置 `InventoryPending`。有退役信封的迁移，须有完整活动回执、待迁集合为空且无历史批次，才写入已证清代际。普通 v2 账户已无退役信封时沿用其现有代际。独立复跑“删除专属账号后直接升级”和“升级后新建整机归档再还原”，两条路径都在重新登记前保留磁盘信封。登记同一 ID 后，实际 Python 盘点和宿主密码学使原 GNOME 条目换密一次，新口令可解，旧口令遭拒。仓内回归另覆盖旧在途记录及已有缓存证明后的再次盘点。 `internal/workbench/account_rekey.go:424`、`internal/workbench/account_store.go:122`、`internal/workbench/desktop_keyring.go:414`、`internal/workbench/desktop_keyring.go:423`、`internal/workbench/device_reset_keyrings.go:241`、`internal/workbench/desktop_inventory_test.go:192`。 |
| **U2 · 原卷、父目录与注销** | **原空挂载点样本通过，整体仍未闭合。** 四项身份均已写入新登记。原父目录被另一空目录替换后，旧钥和登记保留，未核实原父目录的注销遭拒。原卷重新出现后，正式删除可以结算。对无绑定旧记录，独立 HTTP 对照验证普通会话返回 403，本机 `missing_only=true` 在目录重现时拒绝注销并保留原件，真正手动删除后才成功注销。普通删除与注销的另一分支、同父目录改名、脱离活动存储的恢复记录和 Linux 重挂载仍有 V1、V2、V5、V6。 `internal/cage/storage_history.go:24`、`internal/cage/storage_history.go:45`、`internal/cage/storage_history.go:106`、`internal/workbench/storage.go:219`、`internal/workbench/storage.go:237`、`ui/src/environment-storage.jsx:74`。 |
| **U3 · 旧版已证清归档** | **已闭合。** 独立调用 `6f43964c` 实际的 Lima 写入器、序列化器和读取器。旧清单带 `clean_keyrings=true` 和旧格式代际，不含 `inventory_version`。候选将它列为 `ready`，不会用该旧证明批准退役。在两个独立样本中分别完成显式删除和受保护还原。还原前重新登记待迁作用域，恢复后原条目可用新口令解开。 `6f43964c:internal/workbench/device_reset.go:750`、`internal/workbench/device_reset_keyrings.go:259`、`internal/workbench/device_reset_keyrings.go:293`、`internal/workbench/device_reset_keyrings.go:435`、`internal/workbench/desktop_inventory_test.go:298`。 |
| **U4 · 容器重建丢失回执** | **原单容器样本通过，并发条件有 V3。** 现在先持久记录归档名，回滚在新的有界上下文中查询活动容器和归档 ID。活动名空闲时，原 A 及配置能够复位，再清理意图。状态查询失败、归档查询失败、伪成功和配置同步失败的仓内回归均保留未确认现场。检测到活动名已属于其他 ID 的分支仍调用可替换该容器的恢复入口。 `internal/workbench/device_reset.go:1115`、`internal/workbench/device_reset.go:1122`、`internal/workbench/device_reset.go:1130`、`internal/workbench/device_reset.go:1149`、`internal/workbench/device_reset_transaction_test.go:63`。 |
| **U5 · 原生 v1 暂存日志** | **恢复逻辑已闭合，新增回归的检出依赖见 V4。** 通过固定描述符检查日志和载荷的属主、类型、链接及权限。正式条目须与临时清单相容，实际载荷集合须精确匹配，新增项在原 HOME 中须确认持久缺席。只读枚举保留临时日志，持锁变更才发布正式清单并清理残留。独立运行 `1e0339c5` 原写入器，在第一份及后续正式清单改名前终止子进程。两种状态的检查、历史查询、重置、还原和删除均可继续，恢复的 GNOME 文件与初始字节相同。原位置冲突、日志冲突、硬链接等歧义样本均遭拒并保留载荷。 `internal/workbench/device_reset.py:263`、`internal/workbench/device_reset.py:312`、`internal/workbench/device_reset.py:348`、`internal/workbench/device_reset.py:357`、`internal/workbench/device_reset_files.py:109`、`internal/workbench/device_reset_test.py:282`。 |
| **U6 · 仅有客机配置的归档** | **已闭合。** 没有活动容器时，源配置进入有载荷标志的 `ready` 归档。候选对配置进行有界读取、严格解码和结构校验。独立通过实际工作台整机还原入口，使用两份正式配置和仅报告“无容器”的本机引擎替身，核对目标配置被还原、原配置可列出且可证清、随后可显式删除，启动调用次数为 0。仓内测试还覆盖配置目录同步失败后的回滚。 `internal/workbench/device_reset_archive.go:239`、`internal/workbench/device_reset_archive.go:341`、`internal/workbench/device_reset_keyrings.go:445`、`internal/workbench/device_reset_keyrings.go:521`、`internal/workbench/device_reset.go:1304`、`internal/workbench/device_reset.go:1528`。 |

## 阻止签字的六项发现

**V1 · BLOCKER　同一父目录内改名即可使仍存在的登记冷备份失去解密能力。** 代码核实父目录和卷身份后，只根据旧名字缺席就把该备份排除在退役判定外。独立样本通过两次正式存储迁移产生冷备份。仅将原目录改为同级另一个名字，用 Windows 目录句柄读出的卷序列号及文件 ID 与登记值完全相同。一次正常活动 Desktop 取钥随后销毁了磁盘中的退役信封。改回原名后，正式存储 API 又列出同一备份，原密文逐字节完整，只有旧口令能解。期间没有删除或注销请求。应将原名缺席作为待核查状态，通过原目录身份定位改名后的副本，或凭可验证的实际删除记录、原生明确注销来批准不可逆退役。 `internal/cage/storage_history.go:106`、`internal/cage/storage_history.go:144`、`internal/cage/storage_history.go:284`、`internal/workbench/device_reset_keyrings.go:574`、`internal/workbench/desktop_keyring.go:401`。

**V2 · BLOCKER　普通删除请求可在旧备份所在卷离线时变成注销，并错误报告删除成功。** `e77f48af` 格式只登记了 `DirectoryID`，没有完整父目录和挂载身份。该目录在线时界面提供“删除存储备份”。在展示后让原卷离线、原路径露出空父目录，再提交原样的本机原生普通删除请求，其中没有 `missing_only`。独立实测作业成功、登记消失并退役旧钥。重新接入原卷后，原文件仍在且仅旧口令可解。单独的“我已从原盘手动删除”确认没有发生。原因是普通删除和仅注销在身份不完整时使用同一个弱缺席判断。普通删除应核对并实际清理登记的对象，原卷无法核实时返回可重试错误。仅在明确的注销分支使用旧记录确认流程。 `internal/cage/storage_history.go:293`、`internal/cage/storage_history.go:323`、`internal/cage/storage_history.go:329`、`internal/cage/storage_history.go:340`、`internal/workbench/storage.go:236`、`ui/src/environment-storage.jsx:86`。

**V3 · BLOCKER　容器重建补偿仍可删除并发占用活动名的其他容器。** 原容器 A 已改名且回执丢失时，代码虽然查到了活动 ID，却仅凭“归档 ID 是 A”调用 `RestoreArchive`。此时本次重建尚未调用 `PrepareFresh`。如果活动名已由另一个已停止的 C 占用，内层恢复会暂存 C、恢复 A，然后按 C 的 ID 删除 C。事后复核只看到 A 已复位，于是宿主清理意图。在实际重建函数与候选中原样提取的 `restoreStoppedArchive` 组合测试中，无并发的对照保住 A。有并发时删除记录明确指向 C。引擎及并发时序使用内存替身，宿主意图和配置使用真实临时文件。应在归档改名阶段只允许原 A 已复位，或使用带 A 的不可变 ID 且要求活动名空闲的恢复入口。后续阶段如需移走新建容器，应核对由本次事务创建并记录的替代 ID。 `internal/workbench/device_reset.go:1127`、`internal/workbench/device_reset.go:1131`、`internal/workbench/device_reset.go:1163`、`internal/containerenv/reset.go:99`、`internal/containerenv/reset.go:155`、`internal/containerenv/reset.go:214`、`internal/containerenv/prepare.go:45`。

**V4 · BLOCKER（发布回归）　深度一检出无法运行正式 workbench 测试。** 新 Python 测试直接执行 `git show 1e0339c5:internal/workbench/device_reset.py`。正式 Go 测试会调用整套 Python 用例。Linux 和 macOS 发布工作流的 checkout 步骤未要求获取完整历史，之后均运行 workbench 测试。仅用本地文件传输建立同一候选的深度一检出，确认候选 SHA 相同、只有一个提交、所需 Python 文件字节相同。本轮编译的原样 `TestDeviceResetPythonScript` 在该目录退出 1，唯一错误为 Git 退出 128 并报告 `invalid object name '1e0339c5'`。本机完整历史检出通过。应把最小历史写入器或带内容摘要的历史格式样本作为可离线读取的测试输入，或让每个受支持的测试检出明确提供所需对象。保留原有兼容性断言。 `internal/workbench/device_reset_test.py:227`、`internal/workbench/device_reset_test.go:43`、`.github/workflows/linux-build.yml:52`、`.github/workflows/linux-build.yml:103`、`.github/workflows/macos-build.yml:30`、`.github/workflows/macos-build.yml:77`。

**V5 · MAJOR　已脱离活动存储的迁移恢复记录会无限期阻止旧钥退役，且无法从原生窗口结算。** 在真实 `MoveStorage` 子进程完成数据复制、尚未切换存储时将其终止。在目标卷离线时执行正式恢复，程序持久创建 `storage-recovery-archive-*`。随后接回并真正手动删除目标副本。历史枚举仍将该目录作为无身份的待核查副本。存储页面只列当前 `r.Backups`，原生明确注销同一路径也因未登记在这张表而失败。活动 GNOME 已换密、待迁作用域为空，重开账户仍可见旧信封。应在存储界面标识恢复归档中的未决副本，并将明确注销持久结算到对应来源记录。磁盘离线或用户尚未确认时继续保留旧钥。 `internal/cage/storage.go:808`、`internal/cage/storage.go:813`、`internal/cage/storage_history.go:205`、`internal/cage/storage_history.go:218`、`internal/cage/storage_history.go:284`、`internal/cage/storage_history.go:319`、`internal/cage/storage.go:238`。

**V6 · MAJOR　同一 Linux 文件系统以新的挂载实例 ID 重挂时，完整登记没有重新绑定或显式结算路径。** Linux 从 `statx` 取得的是本次挂载的 `STATX_MNT_ID`。如果重挂后的 ID 与旧记录不同，即使备份与父目录的文件系统身份均相同，正常删除仍拒绝操作。在实际手动删除备份以后，旧挂载 ID 又使缺席验证失败。界面只为身份字段不完整的记录提供注销，因此这份完整的旧绑定无法结算。独立元数据对照固定两个目录身份和文件字节，只改变历史记录中的两个数字挂载 ID，已验证正常删除及手动删除后的两个清理入口均拒绝，退役信封持续保留。这是对该分支的验证，真实 Linux 重挂列入部署清单。应区分可跨挂载识别的卷身份与单次操作防跨挂载的 ID，为核实原卷和目录后的重新绑定提供持久流程。 `internal/cage/storage_volume_linux.go:13`、`internal/cage/storage_history.go:91`、`internal/cage/storage_history.go:129`、`internal/cage/storage_history.go:330`、`internal/cage/storage_history.go:382`、`internal/cage/storage.go:243`。

## 锁版本离线验收实测

| 验收项目 | 本轮结果 |
| --- | --- |
| UI 与 Web 资源 | Node 24.13.0。`npm --prefix ui test` **320/320 通过，0 跳过**。独立副本使用 `npm ci --offline`。PATH 缺少 uv，使用本机 Python 执行仓内同一 noVNC 补丁，再运行 xterm、Vite 和构建校验。36 个资源逐项相同，两份清单字节一致，清单 SHA-256 为 `72159d1ec0c1cfd31a0b882d22b6cf93311b8bf2c88fefd77ec742838d8e9c81`。重建产物的归档诊断、删除和仅注销的确认及取消均通过本机 Chromium 冒烟测试，外部页面请求为 0。 |
| Python 专项 | 完整历史检出中，`device_reset_test.py` 共 21 项，20 通过、1 项因 Windows 符号链接权限跳过。`desktop-keyring.test.py` 共 10 项，7 通过、3 项因需要真实 Linux procfs、多 UID 或 flock 跳过。两套退出码均为 0。浅检出的差异见 V4。 |
| Windows Go 与 Darwin 平台文件 | Go 1.27.4，Windows/amd64。`go build -mod=readonly . ./cmd/... ./internal/...` 退出 0。Darwin/arm64 的 `storage_unix.go` 与 `storage_mount_notlinux.go` 共同编译通过。独立编译了标准临时控制器和采用正式 Windows 标签、版本 0.2.2、trimpath 及链接参数的控制器。两者均带完整候选 SHA 及 `vcs.modified=false`，分别执行 `verify-vm-assets`、`verify-web-assets` 均退出 0。 |
| 三份内嵌 Linux 程序 | 按正式脚本指定的架构、CGO、trimpath 和链接参数重编。三个压缩成员均在实际控制器中，解压字节与各自重编结果相同。Lima guestagent/amd64 SHA-256 为 `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992`，tailnet/amd64 为 `731540a9a4b5c451c8445b01f77f80c13d9f1c07b7e76a5c6c44405709183e94`，tailnet/arm64 为 `267373458bf8bc10ef4f6c4fb8218e7fad741072d46a5c2545141d3badb17716`。两个 tailnet 版本戳均对应干净候选。另核实 127 份 Lima 模板和 24 个模板链接目标。`scripts/build-windows.ps1:87`、`scripts/build-windows.ps1:107`。 |
| Go 全量回归 | 完整历史检出运行 `go test -mod=readonly -count=1 . ./cmd/... ./internal/... ./www/support`，仅另加 `-json` 用于统计，退出 0。**49 个包通过，8 个包无测试文件，0 失败**。顶层用例 1,628 通过、122 跳过。另用刚编译的控制器启用默认跳过的移动回环集成用例并通过。cage、workbench 的 Linux/amd64 测试二进制交叉编译通过。库外诊断和深度一对照单独统计。 |
| Windows 原生壳 | .NET SDK 10.0.404。`dotnet build desktop/windows/Cage.Windows.csproj -c Release -r win-x64 --no-restore -p:EnableWindowsTargeting=true -t:Rebuild` 退出 0，**0 警告、0 错误**。`project.assets.json` 内 WebView2 1.0.4314.35 及 ILLink 10.0.15 的版本和记录的内容摘要均与项目锁文件一致。 |

证据使用本地 Git 对象、锁版本缓存、一次性数据和本机回环。已设置 `GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`GOVCS=*:off`，Git Bash 位于 System32 之前，`TEMP`、`TMP`、`GOTMPDIR` 使用 AppData 外的无空格短路径。V1 的物理目录比对采用已打开的 Windows 句柄。V2 用两个临时父目录模拟挂载点切换。V3 未调用真实容器引擎。V4 从本仓库以仅限 file 的传输创建独立浅检出，未发起远端 CI。临时 overlay 仅映射仓内原本不存在的测试文件名。专用临时目录及验证进程已清理，工作区仅更新本报告，未创建 Git 提交。

## 外部打包与部署前检查清单

- [ ] 在 Windows 打包副本核验仓库链接，准备 MSYS2 UCRT64、7-Zip、QEMU 源码和依赖、NSIS 及 WebView2 Runtime，再执行 QEMU 编译、`build-windows.ps1`、`Assert-WindowsWorkbench`、`package-windows.ps1` 与安装、启动、卸载验收。
- [ ] 在真实 Debian 13 Lima、rootless 容器和持久卷分别冷启动。验证真实 UID、挂载点、GNOME 密钥环、v1 清单恢复及仅配置归档的往返。使用同一外接卷实际卸载、重挂并重启宿主，记录卷、目录及挂载身份。
- [ ] 在真实容器引擎记录原容器、归档和并发实例的不可变 ID，演练改名回执丢失、活动名另有持有者、元数据写失败及恢复后的配置一致性。

外部工具链和真实部署单独验收。本次源码裁决依据 V1–V6。以下完整保留 97d65f8b 归档的 197,986 字节历史原文。

---

# Claude Cage 最终签字复审 · e77f48af · 2026-12-01

**[BLOCK] 暂缓源码与锁版本联编放行。** 指定的 Windows 离线编译、资产核验及全量回归均通过。源码仍有 **3 项 BLOCKER、3 项 MAJOR**。其中两项会让宿主在仍有旧密钥环时销毁退役信封，另一项会让上一版正常创建的整机归档在升级后无法还原。六项均有源码定位和独立样本，真实引擎与文件系统的验证边界列于下文。

## Git 与归档完整性

审查前 `git status --short --untracked-files=all` 输出为空。当前分支为 `security-hardening`。提交链为 `6f43964c945b658ae1ac759d325ec8eb3e6451a9` → `7804158bda8604815f36ae81ae6cebd643e6fb64` → `e77f48afda967e4820eb1e06ea8da361cfd11a93`。中间提交只为本报告增加 64 行。将上轮实际签发的 17,018 字节章节与原有 162,543 字节历史拼接，所得 **179,561 字节**与归档、候选提交中的报告以及审查前工作树逐字节相同。归档 SHA-256 为 `d33939596e93934e7f1afb136ffd08cd1f4dc1668998780203750ea64999e036`，其 162,543 字节历史后缀的 SHA-256 为 `2b9e27b2b5e47ab5edf874fcfa21a0a8ad1bf9c94f88c90ddd7ff8b6cd6de5e4`。

候选修复提交与归档提交之间共改动 48 个路径，增加 2,539 行、删除 354 行。已核对 Go、Python、UI、夹具及语言目录的完整增量。14 份语言目录各增加相同的 5 个键，原值保留。以下三个文件在 `6f43964c`、候选提交及本轮工作树之间逐字节相同。

| 受保护文件 | SHA-256 |
| --- | --- |
| `go.mod` | `c1f0f8719024911bb83e0c2014e7aedfc31bbfbf5ec6318484b04ae8de2b93b1` |
| `go.sum` | `3e96e10d51aa59154b9ed59fe415df39a0aef9b025c8d56df70a156d34673a0f` |
| `internal/cage/tool-versions.env` | `4e4c4701190f9f42f2ca7873d56a8a8d385268ca3bc88a429a4e9cce57b24174` |

## T1–T5 与暂存目录附记闭合核对

| 上轮发现 | 本轮签字核验 |
| --- | --- |
| **T1 · 无作用域清单的旧归档** | **上轮样本已闭合，完整退役条件仍有 U1、U3。** 以 `505ab202` 的实际 Lima 写入函数制作旧归档。候选还原前持久设置 `InventoryPending` 并清空 `Settled`。受控通道报告宿主已删除的账号，重开账户记录后旧信封仍在。重新登记同一个账号 ID 后，原 GNOME 条目用新口令解开，旧口令失效，信封正常退役。仓内用例另验证默认、账号及插件三类路径、缺失或重复的回执字段，以及客机报告本身不能授权未知账号。 `internal/workbench/device_reset_keyrings.go:35`、`internal/workbench/device_reset_keyrings.go:292`、`internal/workbench/desktop_keyring.go:230`、`internal/workbench/desktop_keyring.go:428`、`internal/workbench/device_reset.py:457`、`internal/workbench/desktop_inventory_test.go:16`。 |
| **T2 · 冷备份与退役** | **部分闭合。** 直接迁移和工作台迁移均先取账户的 Desktop 历史锁，再取环境存储锁。读取当前登记、待提交日志和 `storage-recovery-archive-*` 时采用共享存储锁。登记的未证清备份会保留旧钥，具有代际证明的备份还要核对目录身份及两种目录布局。正常原生删除和已核实路径上的手动删除回归通过。独立 HTTP 夹具核实普通会话、远端原生身份、Agent 标记和不受信任写入均得 403。本机原生视图进入参数校验。编译后 UI 的取消与确认也通过。离线卷判断仍有 U2。 `internal/cage/storage.go:503`、`internal/cage/storage_history.go:143`、`internal/cage/storage_history.go:206`、`internal/cage/storage_history.go:243`、`internal/workbench/device_reset_keyrings.go:566`、`internal/workbench/storage.go:219`、`internal/workbench/remote_gateway.go:342`、`internal/workbench/storage_keyrings_test.go:69`。 |
| **T3 · 容器交换误删目标** | **上轮误删路径已闭合。** 严格交换校验原活动容器与目标归档的不可变 ID，并要求活动名空闲。若 B 已变为活动容器，回滚先将 B 归回原名并按 ID 验证，才允许恢复 A。仓内两层事务测试覆盖 `storage.json` 写失败、后续配置移动失败和归回原名失败。最后一种情况下保留两侧现场，不继续覆盖 B。相邻的整机重建回执丢失和无活动容器时的成功交换仍有 U4、U6。 `internal/containerenv/reset.go:50`、`internal/containerenv/reset.go:103`、`internal/containerenv/reset.go:162`、`internal/containerenv/reset.go:206`、`internal/workbench/device_reset_archive.go:271`、`internal/workbench/device_reset_archive.go:287`、`internal/containerenv/restore_archive_test.go:54`、`internal/workbench/device_reset_transaction_test.go:55`。 |
| **T4 · 接管旧批次后的清单中断** | **上轮 `.manifest-*` 故障已闭合。** 独立测试使用了三个版本的实际代码。首先由`1e0339c5` 的实际写入器产生 v1 批次，`6f43964c` 接管后在清单替换前中断，候选读回同一批次。检查、历史查询、重置、还原和删除五项均可继续。只读查询保留暂存文件，持锁变更清理残留，原密钥环字节成功还原。当前实现检查普通文件身份、属主、权限、单链接、大小、挂载和变更时间。原生 v1 写入阶段的另一种日志格式见 U5。 `internal/workbench/device_reset_files.py:127`、`internal/workbench/device_reset_files.py:138`、`internal/workbench/device_reset.py:293`、`internal/workbench/device_reset.py:309`、`internal/workbench/device_reset.py:816`、`internal/workbench/device_reset_test.py:181`。 |
| **上轮第 40 行附记 · 含载荷的 `.stage-*`** | **已闭合。** 只读和持锁变更均先检查暂存目录。对置于暂存名下的完整批次，五项操作均返回 `unverified_staged_payload`，密文保留，历史查询也不会签发空集合回执。仅有可验证初始化文件的首份清单中断仍可正常恢复。 `internal/workbench/device_reset.py:316`、`internal/workbench/device_reset.py:354`、`internal/workbench/device_reset_test.py:223`。 |
| **T5 · 宿主空初始化与活动取钥** | **上轮故障已闭合。** 引擎状态和源路径预检位于归档意图发布之前，首份清单在 `.stage-<id>` 内写入后才发布最终名。持锁清理器复核零载荷及关联容器，保留不确定状态。列表呈现诊断，UI 禁用相应操作。宿主归档异常时，已经完成换密的活动 Desktop 在首次及重试时均可取钥，重新加载账户仍保留退役信封。对上一版合法清单的误诊和一种成功交换留下的暂存记录分别见 U3、U6。 `internal/workbench/device_reset_archive.go:52`、`internal/workbench/device_reset_archive.go:132`、`internal/workbench/device_reset.go:432`、`internal/workbench/desktop_keyring.go:399`、`internal/workbench/desktop_inventory_test.go:191`、`ui/src/environment-device-reset.jsx:559`。 |

## 阻止签字的六项发现

**U1 · BLOCKER　首次升级或新版归档还原时，宿主可忽略已经收到的活动密钥环清单。** v1 解锁只用宿主名册初始化迁移记录，`InventoryPending` 默认关闭。新版归档也能仅凭该标志关闭而写入 `InventoryVersion=1`。退役逻辑虽然收到客机的 `active_scopes`，却只在 `InventoryPending` 已开启时使用它。独立样本先经正式接口删除宿主专属账号，保留客机上该账号的旧 GNOME 集合，再分别执行首次升级，以及升级后用候选写入器重建并还原整机。两条路径的实际 Python 回执都明确列出该账号。完成默认作用域后，磁盘上的退役信封已被删除。重新登记同一 ID 后，字节未变的原条目仍只有旧口令可解。应让首次升级和缺少完整盘点证明的在途记录进入待盘点状态，取得完整受控回执后才签发归档代际。对尚未登记的客机作用域保留信封，待宿主重新授权后换密。 `internal/workbench/claude_accounts_http.go:340`、`internal/workbench/account_rekey.go:424`、`internal/workbench/device_reset_keyrings.go:215`、`internal/workbench/device_reset_keyrings.go:292`、`internal/workbench/desktop_keyring.go:383`、`internal/workbench/desktop_keyring.go:416`。

**U2 · BLOCKER　外接卷离线后，仍存在的挂载父目录可被误认作备份已删除。** `storageBackupAbsent` 只核对当前父目录在两次查询之间身份相同，以及当前路径下没有备份。它没有证明这个父目录属于备份登记时的卷。独立样本通过两次正式存储迁移创建已登记冷备份。原备份可见、以及其父目录整体不可见时，旧钥都得以保留。用稳定的空父目录模拟卸载后露出的挂载点，正式存储 API 随即不再列出备份。一次普通 Desktop 取钥便使退役信封从账户文件消失。恢复原目录后，同一路径再次被列为备份，原始 GNOME 密文仍只有旧口令能打开。整个过程未对该外部冷备份发起删除。应在登记时绑定原卷与父目录身份，并将无法验证的缺失保留为未知。对旧记录应依据可确认的显式清理结果进行注销。 `internal/cage/storage_history.go:24`、`internal/cage/storage_history.go:78`、`internal/cage/storage_history.go:234`、`internal/cage/storage_history.go:264`、`internal/cage/storage.go:238`、`internal/cage/storage.go:587`、`internal/workbench/desktop_keyring.go:416`。

**U3 · BLOCKER　上一版合法的已证清整机归档，在本版被当作损坏归档。** `6f43964c` 会写出 `clean_keyrings=true` 和有效的 `key_generation`，其清单没有 `inventory_version`。候选把这一组合直接判为无效。独立运行旧版 Lima 归档函数、序列化函数和读取函数，确认带实例载荷的归档在原版为 `ready`。候选把同一目录列为 `incomplete`，还原及显式删除均遭拒，载荷仍完整。迁移兼容性应把“旧证明不能作为退役依据”和“归档可以在保护下还原”分别处理。保留原身份及载荷校验，将这种合法旧格式降为待盘点，并在还原前重记作用域。 `6f43964c:internal/workbench/device_reset.go:84`、`6f43964c:internal/workbench/device_reset.go:918`、`6f43964c:internal/workbench/device_reset_keyrings.go:214`、`internal/workbench/device_reset_keyrings.go:437`、`internal/workbench/device_reset_keyrings.go:499`、`internal/workbench/device_reset.go:432`、`internal/workbench/device_reset.go:1260`、`internal/workbench/device_reset.go:1498`。

**U4 · MAJOR　容器重建时，引擎已经改名而回执丢失，宿主会清除仅有的归档索引。** 重建调用 `ArchiveCurrentIf` 后，只在函数返回成功时设置 `archivedContainer`。若引擎已将原容器 A 改到归档名而调用方收到错误，回滚会跳过容器恢复。宿主配置移回成功后，整个意图目录被删除。使用候选重建函数的事务分支和一次丢失回执的内存引擎，实际宿主目录与列表都被清空。引擎中 A 仍在归档名下，活动名为空，恢复调用次数为零。应在不确定回执后按预检时的不可变 ID 同时核查活动名和归档名，确认 A 所在位置、完成补偿后再清理宿主记录。无法核对时保留可诊断的意图。 `internal/containerenv/reset.go:70`、`internal/containerenv/reset.go:73`、`internal/workbench/device_reset.go:1109`、`internal/workbench/device_reset.go:1115`、`internal/workbench/device_reset.go:1124`、`internal/workbench/device_reset.go:1135`、`internal/workbench/device_reset.go:1139`。

**U5 · MAJOR　历史 v1 写入器自身中断留下的 `manifest.json.tmp` 仍会阻塞全部批次操作。** 这是早于本次增量的真实磁盘格式，与已修复的接管后 `.manifest-*` 残留不同。v1 写入器先将载荷移出 HOME，再以固定临时名更新清单。独立运行其原代码，分别在第一份和第二份清单改名前终止子进程。两次临时清单都列有已移动的原密钥环，文件字节完整。候选在首例因缺少正式清单拒绝，在次例因正式清单尚未列入新增载荷而返回 `unlisted_batch_payload`。检查、历史查询、重置、还原、删除五项均无法继续。应为原生 v1 暂存格式提供恢复流程，按目录句柄、属主、原位置与实际载荷核对正式和临时清单，只接续可唯一判定的移动。有歧义时保留数据和旧钥。 `1e0339c5:internal/workbench/device_reset.py:396`、`1e0339c5:internal/workbench/device_reset.py:464`、`1e0339c5:internal/workbench/device_reset.py:477`、`internal/workbench/device_reset.py:264`、`internal/workbench/device_reset.py:293`、`internal/workbench/device_reset.py:302`。

**U6 · MAJOR　没有活动容器但仍有合法客机配置时，成功交换会留下永久待核查记录。** 工作台把原配置 A 移入交换目录并在内存中设置 `HasGuestProfile`。若活动容器不存在，结束分支既不提交配置备份，也不清理或结算这份意图。使用生产交换函数、真实配置文件和内存引擎实测，操作返回成功，目标容器 B 及配置 B 均已就位。配置 A 留在交换目录，磁盘清单仍为 `staging` 且声称没有配置载荷。列表只能显示待核查，显式删除接口拒绝，宿主归档也一直无法证清。应为合法的“仅有配置”情形定义持久终态，保存正确的载荷标志，并提供匹配的还原或显式清理入口。 `internal/workbench/device_reset_archive.go:259`、`internal/workbench/device_reset_archive.go:266`、`internal/workbench/device_reset_archive.go:322`、`internal/workbench/device_reset_archive.go:327`、`internal/workbench/device_reset.go:1503`、`internal/workbench/device_reset_keyrings.go:552`。

## 锁版本离线构建与全量回归

| 验收项目 | 本轮结果 |
| --- | --- |
| UI 测试与独立重建 | Node 24.13.0。`npm --prefix ui test` **320/320 通过，0 跳过**。库外副本使用 `npm ci --offline` 按锁安装。因 PATH 缺少 uv，使用本机 Python 运行同一 noVNC 补丁，再执行仓内 xterm、Vite 和构建校验。**36 个资源**的名称、字节摘要及两份清单完整一致。清单 SHA-256 为 `3b40cc6d61382ac8e216ebbd53bfe454af25b70bba6955ce73e28dacb72f34a5`。缓存 Chromium 运行本轮两份 UI 冒烟脚本通过，覆盖三种运行时的诊断行、按钮禁用以及冷备份删除确认，外部页面请求为 0。 |
| Python 专项 | `internal/workbench/device_reset_test.py` 共 19 项，18 通过、1 项因 Windows 符号链接权限跳过。`internal/workbench/desktop-keyring.test.py` 共 10 项，7 通过、3 项分别需要真实 Linux procfs、多 UID 和 flock。两套均退出 0。 |
| Go 主模块与控制器 | Windows/amd64，Go 1.27.4。`go build -mod=readonly . ./cmd/... ./internal/...` 退出 0。临时控制器带完整候选 SHA 及 `vcs.modified=false`，实际运行 `cage.exe verify-vm-assets` 和 `cage.exe verify-web-assets` 均退出 0。127 份 Lima 模板与 Git 字节匹配，含按目标内容核验的 24 个链接。 |
| 三份嵌入 Linux 程序 | 按 `scripts/build-windows.ps1:87` 和 `scripts/build-windows.ps1:107` 的架构、CGO、trimpath 及链接参数独立重编，并比对实际控制器内 gzip 的解压字节。Lima guestagent/amd64 SHA-256 为 `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992`，tailnet/amd64 为 `2163f825b5d79e45de70f382942aaa02038e1e17f0c9e3f99ed6989757cdd5a9`，tailnet/arm64 为 `e9960fc4e2bf3c3b20ea4b6ffd70fa7ef568f9f80f286c9644227cabca11fc4d`。两份 tailnet 的完整候选 SHA 及干净标志均已核对。 |
| Go 全量回归 | 用户指定的 `go test -mod=readonly -count=1 . ./cmd/... ./internal/... ./www/support` 加 `-json` 仅供统计，退出 0。**49 个包通过，8 个包无测试文件，0 失败**。顶层用例 1,622 通过、122 跳过。另用刚编译的控制器启用默认跳过的移动回环集成用例，通过。库外审计夹具单独计数。 |
| Windows 原生壳 | .NET SDK 10.0.404。`dotnet build desktop/windows/Cage.Windows.csproj -c Release -r win-x64 --no-restore -p:EnableWindowsTargeting=true -t:Rebuild` 退出 0，**0 警告、0 错误**。`project.assets.json` 中 WebView2 1.0.4314.35 及 ILLink 10.0.15 的版本与内容摘要均和锁文件相符。 |

**平台与证据边界。** Linux/amd64 的 cage、containerenv、workbench 三个测试二进制交叉编译通过。另做的 Darwin/arm64 无 CGO 整包交叉编译因既有 Virtualization/FSEvents 依赖而失败，本轮改动的 Darwin 存储平台文件已单独编译通过。原生 macOS 构建需要 Apple SDK 和 CGO。U1–U3 使用实际宿主文件、Go 密码学或历史归档读写器。U1 的客机盘点由仓内实际 Python 助手在 Windows 文件描述符适配器上执行。U2 用两个临时父目录隔离验证挂载点身份变化。U4 在库外保留候选重建事务分支并注入内存引擎，U6 直接调用候选交换函数并使用内存引擎。U5 的旧写入器和子进程终止均实际执行。

本轮使用本机缓存，`GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`GOVCS=*:off` 均已设置。Git Bash 优先于 System32，`TEMP`、`TMP`、`GOTMPDIR` 指向 AppData 外的无空格短路径。兼容性和故障夹具只存在于专用临时目录，Go overlay 的虚拟测试文件未写入仓库。临时目录和本轮验证进程已清理。仓库仅更新本报告，未创建 Git 提交。

## 外部打包与部署前检查清单

- [ ] 在 Windows 打包副本物化所需仓库链接，准备 MSYS2 UCRT64、7-Zip、QEMU 源码及锁定依赖、NSIS、WebView2 Runtime。完成 QEMU 编译、`build-windows.ps1`、`Assert-WindowsWorkbench`、`package-windows.ps1` 及安装、启动与卸载验收。
- [ ] 在真实 Debian 13 Lima 与 rootless 容器分别冷启动，使用实际 UID、挂载和 GNOME 集合验证已删除账号重新登记、批次接管和旧日志中断恢复。以真实外接卷演练卸载、同一路径重新挂载及卷重新接入。
- [ ] 在持久化容器引擎上记录原活动 ID、目标归档 ID 与两份配置摘要，分别演练改名回执丢失、`storage.json` 写失败、归回原名失败和无活动容器的还原。

外部工具链和真实部署按上述清单另行验收。本轮阻止源码签字的是 U1–U6。以下完整保留 7804158b 归档的 179,561 字节历史原文。

---

# Claude Cage 最终签字复审 · 6f43964c · 2026-12-01

**[BLOCK] 暂缓源码与锁版本联编放行。** 指定的 Windows 离线编译、资产校验、UI、Python 及 Go 回归均通过。源码仍有 **3 项 BLOCKER、2 项 MAJOR**。新版归档中的默认、账号及插件密钥环均能换密。上版归档遗漏的账号和正式存储迁移保留的冷备份，在本轮两个独立样本中都留下了仅能用已退役口令打开的 GNOME 密文。另有容器交换失败时误删恢复目标、旧批次中断后无法重试，以及空宿主归档阻塞密钥交付的问题。

## 复审对象与归档完整性

审查前 `git status --short --untracked-files=all` 为空。当前分支为 `security-hardening`，提交链为 `505ab202ec01674ed2f0ba3c9646cada216b699f` → `619985bc4a91449693ec042a1edec3f620339f34` → `6f43964c945b658ae1ac759d325ec8eb3e6451a9`。中间提交的唯一差异是本报告增加 67 行。用上轮实际交付的 16,674 字节章节和 145,869 字节历史重组后，与归档、候选提交和审查前工作树中的 **162,543 字节逐字节相同**。其 SHA-256 为 `2b9e27b2b5e47ab5edf874fcfa21a0a8ad1bf9c94f88c90ddd7ff8b6cd6de5e4`。本轮章节之前的归档全文作为连续字节保存在本章节之后。

修复提交覆盖 42 个路径，增加 1,687 行、删除 183 行。已对照完整差异检查 Go 与 Python 生产代码、UI、配套测试和预览夹具。14 份语言目录各新增两条升级提示，原有键值均保留。以下文件在 `505ab202`、候选和工作树之间逐字节相同。

| 受保护文件 | SHA-256 |
| --- | --- |
| `go.mod` | `c1f0f8719024911bb83e0c2014e7aedfc31bbfbf5ec6318484b04ae8de2b93b1` |
| `go.sum` | `3e96e10d51aa59154b9ed59fe415df39a0aef9b025c8d56df70a156d34673a0f` |
| `internal/cage/tool-versions.env` | `4e4c4701190f9f42f2ca7873d56a8a8d385268ca3bc88a429a4e9cce57b24174` |

## S1–S6 闭合核对

| 项目 | 核验结果与证据 |
| --- | --- |
| **S1 · 宿主整机归档与退役** | **部分闭合。** 活动换密、Guest 批次操作、Lima 和容器重建、交换还原及显式删除共用历史文件锁。宿主按固定目录句柄限长读清单，核查目录身份、清单字段、代际及载荷成员。还原未证清归档前先持久登记已知作用域。用候选写入器制作含三个真实格式 GNOME 集合的归档，默认、专属账号及插件各换密一次，各自的新口令均成功解密，旧口令均遭拒，最后正常退役。离线和在线删除最后一份未证清归档的仓内回归通过。未覆盖的旧清单、冷备份和失败事务见 T1–T3、T5。 `internal/workbench/desktop_keyring.go:207`、`internal/workbench/device_reset_keyrings.go:57`、`internal/workbench/device_reset_keyrings.go:158`、`internal/workbench/device_reset_keyrings.go:285`、`internal/workbench/device_reset_keyrings.go:411`、`internal/workbench/device_reset_keyrings.go:505`、`internal/workbench/device_reset.go:847`、`internal/workbench/device_reset.go:1270`、`internal/workbench/device_reset.go:1549`。 |
| **S2 · 旧版分类目录** | **正常升级路径闭合，中断恢复有 T4。** 独立运行 `1e0339c5` 的实际写入器生成 v1 清单与载荷，在 Windows 夹具中提供旧 `umask 0022` 对应的 POSIX 模式。历史查询识别 `default`，遇到原位置有新文件时保留副本，接管后分类目录归一为 `0700`。清出目标后恢复的字节与原样本一致，另一份旧批次可正常删除。新批次 `0755`、可写旧目录及异常属主的拒绝用例通过。 `1e0339c5:internal/workbench/device_reset.py:463`、`internal/workbench/device_reset.py:207`、`internal/workbench/device_reset.py:240`、`internal/workbench/device_reset.py:254`、`internal/workbench/device_reset_test.py:138`、`internal/workbench/device_reset_test.py:391`。 |
| **S3 · 挂载身份** | **已闭合。** 固定授权根的设备号和挂载 ID，子目录继承这对值并在打开后核验。普通叶文件以 `O_PATH | O_NOFOLLOW` 打开并核验身份。分别改变中间 `.local` 和单文件的挂载 ID，两次均在预检阶段拒绝，先列入的其他数据也保留。Windows 上实测的是挂载元数据夹具。 `internal/workbench/device_reset_files.py:37`、`internal/workbench/device_reset_files.py:46`、`internal/workbench/device_reset_files.py:96`、`internal/workbench/device_reset_files.py:187`、`internal/workbench/device_reset_files.py:268`、`internal/workbench/device_reset_test.py:168`。 |
| **S4 · 普通文件硬链接** | **已闭合。** 接管、清单读取、载荷预检、改名前后遍历以及删除前复核均检查相应普通文件的链接计数。使用实际同卷硬链接的回归验证了拒绝枚举和清理，以及改名后新出现第二个名字时保留数据并回滚。 `internal/workbench/device_reset.py:216`、`internal/workbench/device_reset.py:310`、`internal/workbench/device_reset_files.py:114`、`internal/workbench/device_reset_files.py:203`、`internal/workbench/device_reset_files.py:215`、`internal/workbench/device_reset_files.py:275`、`internal/workbench/device_reset_test.py:187`。 |
| **S5 · 第一份清单发布** | **原中断点已闭合。** 新批次先在暂存目录写入、同步首份清单，再发布最终名称并同步根目录，随后才移动载荷。实际子进程停在首份清单改名前，既有批次仍可查询、还原和删除，重试重置成功。安全暂存项由重置或删除操作清理；还原操作会略过该项。旧批次后续清单的不同中断点见 T4。 `internal/workbench/device_reset.py:314`、`internal/workbench/device_reset.py:348`、`internal/workbench/device_reset.py:745`、`internal/workbench/device_reset.py:752`、`internal/workbench/device_reset.py:788`、`internal/workbench/device_reset_test.py:220`。 |
| **S6 · 恢复码能力协商** | **已闭合。** 工作负载清单和账户视图均声明确认能力。网关先验证原生调用身份，再按连接能力决定是否转发。旧本机和远端工作负载返回各自的升级操作说明，四个受保护操作的上游调用数为零。实际编译后的页面在旧视图下未签发，在异常响应缺少代际时未发确认请求；同版本首次确认失败后保存屏幕上的码，第二次确认成功。普通 Agent 的命名及通用 HTTP 路径拒绝恢复码操作。 `internal/workbench/remote_entry.go:68`、`internal/workbench/account_store.go:213`、`internal/workbench/remote_gateway.go:325`、`internal/workbench/remote_gateway.go:350`、`internal/workbench/agent_transport.go:196`、`internal/workbench/account_reissue_test.go:18`、`ui/src/client-context.mjs:16`、`ui/src/account.jsx:65`、`ui/src/account.jsx:463`。 |

## 阻止签字的五项发现

**T1 · BLOCKER　旧格式整机归档还原后，已移除账号的密钥环会失去换密能力。** `505ab202` 的归档结构没有 `legacy_scopes`。候选合并当前账号名册、已知和待迁列表及归档声明，并强制加回 `default`。若专属账号在归档后、升级前已从宿主删除，这些列表都没有它。独立夹具使用从旧提交取出的原归档结构和 Lima 写入函数，调用正式账号删除、升级、交换还原及取钥路径。实测只重记了 `default`；完成该作用域后，宿主删除退役信封。把同一账号 ID 重新登记后，恢复出的原 GNOME 条目仍只有旧口令能打开。应为缺少完整清单的旧归档持久记录“尚待核实”的状态，在可信控制通道完成存量集合盘点并核对宿主身份前保留退役信封。 `505ab202:internal/workbench/device_reset.go:82`、`505ab202:internal/workbench/device_reset.go:898`、`internal/workbench/claude_accounts_http.go:340`、`internal/workbench/device_reset_keyrings.go:265`、`internal/workbench/desktop_keyring.go:382`。

**T2 · BLOCKER　正式存储迁移保留的冷备份没有参与旧钥退役判定。** 存储迁移把冷备份登记到 `storageRecord.Backups`，工作台也向用户显示其路径。归档退役只查当前 `state/device-reset-archives`。独立夹具调用实际 `cage.MoveStorage` 复制一份可恢复整机归档，再在新存储上还原并完成活动密钥环换密。新存储中的条目能用新口令打开，交换归档已证清，宿主随后退役。此时正式存储 API 仍返回冷备份路径，其中的归档密文逐字节完整，只有已退役口令可解。应将已登记的历史存储副本纳入同一代际记录，保持其迁移、明确清理及退役判定的一致性。 `internal/cage/storage.go:529`、`internal/cage/storage.go:544`、`ui/src/environment-storage.jsx:88`、`internal/workbench/device_reset_keyrings.go:286`、`internal/workbench/device_reset_keyrings.go:505`、`internal/workbench/desktop_keyring.go:367`。

**T3 · BLOCKER　容器已成功改名、宿主记录写入失败时，交换回滚会删除待恢复的容器。** 目标归档 B 成功改名为活动容器后，`recordStorage` 仍可能报错。工作台把这份错误交给 `undoSwap` 恢复原活动容器 A。第二次 `RestoreArchive` 会先移除当前名字指向的 B，再把 A 改回活动名。单次元数据写失败即可让 B 的容器文件系统丢失。独立模型直接编译候选的交换分支、归档和还原函数，替换引擎与操作系统锁，用两个虚构容器 ID 核对结果。正常对照保留两个 ID；在首次改名后令 `storage.json` 发布失败，仅剩 A，删除记录指向 B。底层错误语义在父版本已存在，本次改为按 `current.Exists` 暂存后，也影响缺少旧身份标签的容器。应记录引擎改名的提交点，并按容器 ID 将 B 安全归回原名后再还原 A。 `internal/workbench/device_reset.go:1326`、`internal/workbench/device_reset.go:1339`、`internal/workbench/device_reset.go:1346`、`internal/containerenv/reset.go:101`、`internal/containerenv/reset.go:105`、`internal/containerenv/reset.go:109`、`internal/containerenv/prepare.go:117`。

**T4 · MAJOR　已接管的旧批次在后续清单替换前中断，会阻塞全部批次操作。** 还原旧批次会在 `.legacy-*` 内更新清单，生产写入器先创建并同步 `.manifest-*`。读取代码只为新批次接纳这个临时名字。对旧写入器生成的 `0755` 样本，在接管并同步临时清单后、替换旧清单前终止子进程。重启后旧清单和密钥环样本均完整，但 `inspect`、`keyring_history`、`reset`、`restore`、`delete_batch` 五项全部返回 `unlisted_batch_data`。应在已固定的接管目录内识别合法写入残留，验证属主、类型、挂载、权限和单链接，以已提交的清单恢复，随后在持锁变更中清理残留。 `internal/workbench/device_reset_files.py:131`、`internal/workbench/device_reset_files.py:141`、`internal/workbench/device_reset_files.py:144`、`internal/workbench/device_reset.py:293`、`internal/workbench/device_reset.py:299`、`internal/workbench/device_reset.py:827`。

**T5 · MAJOR　宿主交换可留下无法列出或删除的空归档，并阻塞活动 Desktop 取钥。** 容器交换先创建最终 ID 目录，再查引擎状态并写首份清单。通过正式整机还原入口，使本地引擎状态查询失败，实际留下了一个无清单的空目录。列表隐藏它，按已知 ID 显式删除也被拒绝。迁移中的最后一个活动集合已完成密文改写，但宿主清单核验的错误使取钥失败；在相同中断目录样本中再次取钥仍失败，退役信封保留。Lima 重建及交换也存在创建目录后才发布首份清单的窗口。应先完成可提前执行的检查，用私有暂存目录持久发布首份意图，并支持持锁处理可证明为空的初始化残留。含载荷或身份不明的目录应保留并向用户显示可诊断状态。 `internal/workbench/device_reset.go:429`、`internal/workbench/device_reset.go:913`、`internal/workbench/device_reset.go:1297`、`internal/workbench/device_reset.go:1301`、`internal/workbench/device_reset.go:1387`、`internal/workbench/device_reset.go:1555`、`internal/workbench/device_reset_keyrings.go:441`、`internal/workbench/desktop_keyring.go:251`。

**异常备份状态的附记。** 只读枚举遇到名字合法的 `.stage-*` 就跳过，变更路径发现其中有未知载荷时保留目录并继续。在独立夹具中，将一份真实已提交的 Guest 批次置于该名字下，历史查询返回空集合，文件仍在。这个目录布局由夹具构造，候选写入器的正常发布顺序不会产生它。若导入或修复备份可能留下这种布局，应让代际查询报告“存在待核验载荷”。普通首份清单中断的结论见 S5。 `internal/workbench/device_reset.py:314`、`internal/workbench/device_reset.py:354`、`internal/workbench/device_reset.py:486`。

## 锁版本离线联编与回归实测

| 验收项 | 本轮结果 |
| --- | --- |
| UI | Node 24.13.0。原样执行 `npm --prefix ui test`，**320/320 通过，0 跳过**。独立副本以 `npm ci --offline` 安装锁定包。PATH 缺少 uv，使用本机 Python 执行同一 noVNC 补丁，再运行仓内 xterm、Vite 和构建校验步骤。36 个资源逐文件匹配，两个完整清单字节相同，清单 SHA-256 为 `bda5364eca0ab2578829d04f0cfb273b18986ba3806908fbd4304406f9a4e4b3`。已用缓存 Chromium 对重建产物运行恢复码冒烟测试，外部页面请求为 0。 |
| Python 专项 | `internal/workbench/device_reset_test.py` 共 15 项，14 通过、1 项因 Windows 创建符号链接所需权限跳过。`internal/workbench/desktop-keyring.test.py` 共 10 项，7 通过、3 项因需要真实 Linux procfs、多 UID 或 flock 跳过。两套均退出 0。 |
| Go 编译与资产入口 | Windows/amd64，Go 1.27.4。`go build -mod=readonly . ./cmd/... ./internal/...` 退出 0。临时 `cage.exe` 的版本戳为完整候选 SHA，`vcs.modified=false`。实际运行 `verify-vm-assets` 和 `verify-web-assets` 均退出 0。127 个 Lima 模板与 Git 内容逐项相同，包含解析到目标的 24 个链接。 |
| Linux 嵌入程序 | 按打包脚本参数离线重编，并比对控制器内实际压缩字节的解压结果。Lima guestagent/amd64 的 SHA-256 为 `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992`，tailnet/amd64 为 `01556feb6e5b7c93321815f0a51aa46b6141c7e540842e298164f3996c434279`，tailnet/arm64 为 `11e8c5830905d0cb8050fc9416701a3b7ec7cbec3a6e11ebd8347a984a30dea3`。两份 tailnet 均内含候选 SHA 和干净工作树标志。 |
| Go 全包回归 | `go test -mod=readonly -count=1 . ./cmd/... ./internal/... ./www/support` 加 `-json` 统计，退出 0。**49 个包通过，8 个包无测试文件，0 失败**。顶层用例 1,609 通过、122 跳过。另用本轮控制器启用默认跳过的移动端本机回环集成用例，单独通过。含容器专项的 workbench Linux/amd64 测试二进制交叉编译通过。 |
| Windows 原生壳 | .NET SDK 10.0.404。`dotnet build desktop/windows/Cage.Windows.csproj -c Release -r win-x64 --no-restore -p:EnableWindowsTargeting=true -t:Rebuild` 退出 0，**0 警告、0 错误**。实际还原资产的 WebView2 1.0.4314.35 和 ILLink 10.0.15 版本及内容摘要均与项目锁文件相符。 |

本轮使用本机缓存，设置 `GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`GOVCS=*:off`，Git Bash 位于 System32 之前。三个临时目录变量均使用 AppData 外的无空格短路径。独立兼容性夹具仅位于临时目录；Go overlay 只增加库外夹具的虚拟文件名。T1、T2 和新版三作用域对照执行了实际宿主文件操作及 GNOME 密码学，VM 启停与 SSH 使用替身。T3 使用内存引擎验证事务，Windows 构建未执行 Linux 专用容器测试。T4 使用实际旧写入器及子进程中断，POSIX 元数据和目录描述符使用仓内 Windows 适配器。专项诊断单独统计。增量未发现新增生产测试授权开关或公网目标。临时目录已清理，工作树仅更新本报告，未创建 Git 提交。

## 外部打包与部署前检查清单

- [ ] 在 Windows 打包副本核验仓库链接和嵌入资产，准备 MSYS2 UCRT64、7-Zip、QEMU 源码依赖、NSIS 及 WebView2 Runtime。完成 QEMU 编译、`build-windows.ps1`、`Assert-WindowsWorkbench`、`package-windows.ps1` 和安装、启动、卸载验收。
- [ ] 在真实 Debian 13 Lima 和 rootless 容器分别冷启动。核对实际 mount ID、单文件挂载、硬链接、真实 UID 和读租约，演练旧批次接管及断电重启。
- [ ] 在真实持久卷上验证旧写入器归档、迁移存储冷备份，以及容器已改名后宿主元数据写失败。验收时分别核对原容器 ID、归档 ID 和可解密的原 GNOME 条目。

上述外部环境留待打包与部署阶段验收。本次源码裁决由 T1–T5 决定。以下为 619985bc 归档的完整历史原文。

---

# Claude Cage 最终增量安全复审与编译放行报告

## 最终签字复审 · 505ab202 · 2026-12-01

**[BLOCK] 暂缓源码与锁版本联编放行。** 指定的 Windows Go、UI、C# 构建和全包测试均通过。R1 的插件重装、R3 的停服失败处理、R4 的锁目录隔离，以及 R5 的同版本恢复码确认已有对应证据。仍有 **3 项 BLOCKER、3 项 MAJOR**。其中最严重的已验证结果是整机归档可以成功恢复原密文，但宿主已经销毁了唯一能打开它的旧口令。

### Git 与归档完整性

审查开始时 `git status --short` 输出为空。候选是 `security-hardening@505ab202ec01674ed2f0ba3c9646cada216b699f`，其直接父提交为 `2206b7a498ab501ee0df1555bbc8dffefde7f993`。该父提交相对 `1e0339c5` 只改动本报告。用上轮实际交付的签字章节与原有历史重新组装后，与归档 **145,869 字节逐字节相同**，归档 SHA-256 为 `12034bcd3a97586adb11498926d2a7c2e887f895ac0ab06f126349786514f1e9`。本次修复提交涉及 45 个路径，新增 2,069 行、删除 611 行。以下源码行号均指候选提交，旧版本证据另行标明。

| 受保护文件 | `1e0339c5`、候选提交与审查工作树相同的 Git blob |
| --- | --- |
| `go.mod` | `060fcbc4949af97b97e054221ff2fad2594cad13` |
| `go.sum` | `1ba6536289df56d5a65cbbbde10632ab4542a376` |
| `internal/cage/tool-versions.env` | `512ee56afa5e8b145df1ed512cb80d23d4bbb3bc` |

### R1–R6 逐项核对

| 上轮发现 | 签字核对结果 | 源码及运行证据 |
| --- | --- | --- |
| R1 · 已移除插件 | **已闭合。** 活动与已移除目录均按元数据枚举。 | 固定目录及子目录句柄，核对身份和修改时间，限长读取清单，验证归档名由插件名和合法时间后缀组成。移除改名与轮换清单共用账户文件锁，共享冲突在 500 ms 窗口内重试。已运行真实 Windows 共享冲突测试，以及相同插件和应用 ID 重装后解开原 GNOME 条目的回归。 `internal/hostbridge/external.go:120`、`internal/workbench/account_rekey.go:229`、`internal/workbench/account_rekey.go:277`、`internal/workbench/account_rekey.go:328`、`internal/workbench/host_tools_api.go:300`、`internal/workbench/desktop_history_test.go:78`。 |
| R2 · 历史密钥环退役与还原 | **当前 Guest 内可读批次的原例已修，整体仍未闭合。** | `.desktop-history.lock` 覆盖活动集合换密、批次变更和退役判定。还原前先持久记录旧作用域，再由 Guest 重算将返回的作用域集合。对照实测中，陈旧的批准集合触发 `restore_generation_changed`，未移动文件。与实际清单相符的批准集合能恢复原样本。宿主整机归档遗漏见 S1，真实旧批次目录格式见 S2。 `internal/workbench/desktop_keyring.go:206`、`internal/workbench/device_reset_keyrings.go:50`、`internal/workbench/device_reset_keyrings.go:86`、`internal/workbench/device_reset_keyrings.go:113`、`internal/workbench/device_reset.py:408`、`internal/workbench/device_reset.py:723`、`internal/workbench/desktop_history_test.go:112`。 |
| R3 · 停服失败后继续移动 | **原问题已闭合。** | 枚举和停止错误、超时、仍有主进程或写入者均在移动前中止。代码核对加载状态、活动状态、MainPID、ControlPID 和非空 cgroup 的 `populated`。独立只读对照中，`populated 1` 被判为未静默。历史批次独有的实例也进入排他锁集合。 `internal/workbench/device_reset.py:433`、`internal/workbench/device_reset.py:445`、`internal/workbench/device_reset.py:505`、`internal/workbench/device_reset.py:530`、`internal/workbench/device_reset_test.py:312`、`internal/workbench/device_reset_test.py:339`。 |
| R4 · 无关 UID 占用生命周期锁 | **源码与权限模型闭合。** | 配置阶段拒绝与其他非 root 账号共用的工作组。锁根及锁对象要求 root 所有、工作 GID、模式 `0750`。Shell 和 Python 校验已打开的描述符与命名对象一致后取锁。Windows 上的组别、模式及身份夹具通过，真实 Linux 跨 UID 访问测试列入部署清单。 `internal/cage/guest-control.sh:27`、`internal/cage/desktop-lifecycle.sh:15`、`internal/cage/desktop-lifecycle.sh:23`、`internal/workbench/desktop-keyring.py:40`、`internal/workbench/device_reset.py:483`、`internal/workbench/desktop-keyring.test.py:303`。 |
| R5 · 恢复码丢包和确认 | **同版本已闭合，跨版本交互有 S6。** | 签发时持久保留重领提示。当前代际摘要与原生控制视图校验均通过后才清除提示。过期确认失败，当代确认可重试。零字节响应、重启、Agent 命名及通用 HTTP 拒绝、旧工作负载解锁响应过滤均有回归。无头浏览器还核实确认失败时保留屏幕上的码，重试成功才离开。 `internal/workbench/account_recovery.go:49`、`internal/workbench/account_recovery.go:54`、`internal/workbench/account_recovery.go:97`、`internal/workbench/account.go:55`、`internal/workbench/agent_transport.go:195`、`internal/workbench/remote_gateway.go:251`、`internal/workbench/account_reissue_test.go:105`、`ui/src/account.jsx:455`。 |
| R6 · 特权备份与旧区接管 | **原备份根随 HOME 名称替换的问题已修，完整边界仍未闭合。** | 新区使用 root:root `0700`，目录链以 `O_DIRECTORY | O_NOFOLLOW` 打开并复核身份。旧根检查属主和权限，预检后改名至保护区并复验。创建工作用户子目录和写特定旧清单时切换并回读 FSUID/FSGID。最终改名和删除仍依赖 root 下的句柄边界，`file_identity` 不重置补充组。S2–S5 说明兼容性、挂载、链接及崩溃恢复的剩余缺口。 `internal/workbench/device_reset.py:130`、`internal/workbench/device_reset.py:161`、`internal/workbench/device_reset.py:177`、`internal/workbench/device_reset.py:207`、`internal/workbench/device_reset_files.py:59`、`internal/workbench/device_reset_files.py:130`、`internal/workbench/device_reset_files.py:178`。 |

### 阻止签字的问题与修复落点

**S1 · BLOCKER　整机归档中的旧密钥环没有参与退役判定。** 宿主的还原接口分别接受 `batch` 和 `archive`。只有前者查询当前 Guest 的历史批次并重记待迁作用域。整机归档留在宿主，当前 Guest 可以合法返回空清单，触发最后一个退役信封删除。独立夹具建立了可被宿主列为 `ready` 的 Lima 归档，成功迁移当前实例的密钥环，再调用正式整机归档还原函数。还原文件与原密文逐字节相同，后续取钥未触发换密，仅旧口令可解。宿主换密、历史查询和目录交换逻辑均实际执行，VM 启停与 SSH 使用替身。应在退役前核对宿主可还原环境及其密钥代际，将整机切换纳入同一事务，直到依赖旧代际的归档已迁移或经用户明确删除。 `internal/workbench/desktop_keyring.go:349`、`internal/workbench/desktop_keyring.go:370`、`internal/workbench/device_reset_keyrings.go:24`、`internal/workbench/device_reset.go:1153`、`internal/workbench/device_reset.go:1178`、`internal/workbench/device_reset.go:1246`、`internal/workbench/device_reset.go:1300`。

**S2 · BLOCKER　上版合法生成的 `0755` 分类子目录会阻断旧批次升级。** 上版写入器把恢复根和批次目录设为 `0700`，创建批次内部的分类目录时使用 `mkdir` 默认模式。采用 `umask 0022` 时，该分类目录是 `0755`，其上层仍是 root 私有目录。本轮独立运行上版写入器生成真实 v1 清单和载荷，在 Windows 文件系统夹具中提供这组 POSIX 元数据。候选的历史扫描和还原均返回 `unsafe_directory_owner_or_mode`。只把分类目录模式改为 `0700`，同一清单立即可读、同一载荷还原成功。当前仓内兼容测试主要把新写入器生成的目录改名为旧目录，因此遗漏了旧模式。应在已固定并验证的私有父目录内识别只读开放、无组写及其他人写权限的合法旧分类目录，安全接管后归一化，继续拒绝不可信属主和链接。旧版写入见 `1e0339c5:internal/workbench/device_reset.py:463`。候选证据位于 `internal/workbench/device_reset.py:254`、`internal/workbench/device_reset.py:274`、`internal/workbench/device_reset_files.py:77`、`internal/workbench/desktop_history_test.go:167`。

**S3 · BLOCKER　清理目标的中间路径可以跨挂载边界而通过预检。** `relative_parent` 打开 HOME 到目标父目录的组件时未比对挂载 ID。递归遍历从已经打开的目标父目录取 `st_dev`，只在向下进入目录时比对 `mnt_id`。只读预检夹具给 HOME 和中间的 `.local` 指定不同挂载 ID 15、72，所有者和路径均合法。预检仍把密钥环纳入计划，实际比较只看到了 72。不可逆重置随后会递归清理已选中的目录，可能影响另一个挂载卷上的文件。此检查未实际挂载或删除数据。应从授权 HOME 或备份根保存挂载身份，逐组件和叶对象使用固定句柄验证，整份计划通过后才允许移动或删除。 `internal/workbench/device_reset_files.py:167`、`internal/workbench/device_reset_files.py:219`、`internal/workbench/device_reset_files.py:227`、`internal/workbench/device_reset.py:618`、`internal/workbench/device_reset.py:628`、`internal/workbench/device_reset.py:688`。

**S4 · MAJOR　载荷普通文件的硬链接计数未校验。** 清单和清单暂存文件要求 `st_nlink == 1`，载荷只检查普通文件或目录、属主及设备。在只读元数据夹具中，同属主的普通文件报告 `st_nlink=2`，生产载荷校验仍成功。若另一个名字留在受保护区外，后续写入会改变备份所指的同一文件。应在接管、移动前及移动后对每个普通文件检查链接计数，或按产品约定生成经验证的独立副本。 `internal/workbench/device_reset.py:261`、`internal/workbench/device_reset.py:284`、`internal/workbench/device_reset_files.py:90`、`internal/workbench/device_reset_files.py:180`、`internal/workbench/device_reset_files.py:221`。

**S5 · MAJOR　首份清单提交前中断会阻塞整个 Guest 的批次管理。** 新批次先以最终名称可见，再通过临时文件发布第一份 `manifest.json`。在临时样本中，将写入进程停在首份清单文件同步之后、改名之前。原业务文件尚未移动，重启后的检查、历史查询、重试重置及删除该未完成批次，四项都因缺少 `manifest.json` 失败。枚举会验证所有非空批次，因此其他正常批次也会受到这个残留目录影响。应在独立暂存目录完成并同步首份清单后再发布批次名，或为可证明尚无载荷的初始化状态提供幂等恢复。 `internal/workbench/device_reset_files.py:107`、`internal/workbench/device_reset_files.py:117`、`internal/workbench/device_reset_files.py:120`、`internal/workbench/device_reset.py:299`、`internal/workbench/device_reset.py:681`、`internal/workbench/device_reset.py:784`。

**S6 · MAJOR　新桌面连接仍受支持的旧协议工作负载后，保存恢复码页面无法正常完成。** 新 UI 无条件发送 `recovery-confirm`。上版合法签发响应含恢复码但无代际字段，其服务端也没有确认路由。新旧两端均声明远程协议版本 1。用当前编译后的 UI 和上版响应格式在本地浏览器验证，用户勾选已保存后连续两次确认均为 HTTP 404，页面继续显示恢复码。此项是混合版本交互回归，同版本的确认与 Agent 保密边界通过。应在签发前协商确认能力，对不兼容的端给出可执行的升级提示，保留新协议严格的代际确认。 `internal/remotehost/connector.go:63`、`internal/remotehost/types.go:11`、`ui/src/account.jsx:73`、`ui/src/account.jsx:140`、`ui/src/account.jsx:455`。旧版路由和响应分别见 `1e0339c5:internal/workbench/account.go:51`、`1e0339c5:internal/workbench/account.go:157`。

### 锁版本离线构建与回归记录

| 验收项 | 本次实测 |
| --- | --- |
| Go 编译与测试 | Windows/amd64，Go 1.27.4。`go build -mod=readonly . ./cmd/... ./internal/...` 退出 0。指定全包测试使用 `-mod=readonly -count=1`，另加仅用于统计的 `-json`，首轮退出 0。**49 个包通过、8 个包无测试文件、0 失败**。顶层用例 1,603 通过、122 跳过。另启用临时控制器运行默认跳过的移动回环集成测试，通过。Linux/amd64 同范围生产包及 cage、workbench 平台测试二进制交叉编译通过。 |
| 资产校验入口 | Git 树及工作树均无 `./scripts/verify-vm-assets`、`./scripts/verify-web-assets`。按正式打包脚本，实际运行临时 `cage.exe verify-vm-assets` 与 `cage.exe verify-web-assets`，两项均退出 0。控制器内嵌完整候选提交及 `vcs.modified=false`。127 个 Lima 模板逐一匹配 Git 内容，含 24 个按目标内容核验的链接。 `cmd/cage/main.go:171`、`cmd/cage/main.go:188`、`scripts/build-windows.ps1:124`。 |
| UI | Node 24.13.0。原样 `npm --prefix ui test` **318/318 通过，0 跳过**。库外临时副本按锁离线安装并重建，36 个实际资源的名称、SHA-256 均与嵌入目录及两份清单相符。PATH 缺少 uv，使用本机 Python 执行同一 noVNC 补丁。编译后的桌面恢复码确认、失败重试、法语提示和俄语手机入口均通过，外部页面请求 0。 |
| Windows 原生壳 | `dotnet build desktop/windows/Cage.Windows.csproj -c Release -r win-x64 --no-restore -p:EnableWindowsTargeting=true -t:Rebuild` 退出 0，**0 警告、0 错误**。SDK 10.0.404。以 NuGet 读取器核实 WebView2 1.0.4314.35、ILLink 10.0.15，缓存包内容摘要及实际还原图与锁文件一致。 |
| 平台与夹具边界 | 变更的 2 个 Shell、7 个 Python 和 14 个 JSON 文件通过语法核验。密钥环 Python 套件在 Windows 上 7 项通过、3 项按 Linux 平台跳过，包括真实多 UID、flock 和 procfs 测试。上文分别标明生产函数实测、POSIX 元数据夹具、浏览器兼容性夹具及真机待验事项。 |

| 嵌入 Linux 程序 | 解压后的 SHA-256 | 来源 |
| --- | --- | --- |
| Lima guestagent · amd64 | `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992` | 从干净候选按正式参数重建，逐字节匹配控制器内的实际 gzip 解压结果。该依赖模块命令自身无 VCS 标记。 |
| tailnet · amd64 | `c42005e48b7b25d264667c0971bce2459c1180d1aa7f3083f6e9b4c180ba8dc2` | 重建一致，内嵌完整候选提交及 `vcs.modified=false`。 |
| tailnet · arm64 | `f1c34084a73fdb8c527781ac60d5648dcc24339a3f634364d4d3d021a4ec9ef6` | 重建一致，内嵌完整候选提交及 `vcs.modified=false`。 |

宿主换密与设备批次操作先取得历史锁，随后取账户互斥锁及磁盘锁。正常 Guest 回执等待期间已释放账户互斥锁，历史锁继续串行化变更。本次未确认这些调用之间存在锁序循环。生产重置助手嵌入正式文件操作与写入者检查源码，Windows 文件描述符适配器由测试加载。增量中未发现新增生产测试授权开关或非预期公网地址。 `internal/workbench/desktop_keyring.go:213`、`internal/workbench/desktop_keyring.go:233`、`internal/workbench/device_reset_keyrings.go:50`、`internal/workbench/device_reset.go:295`。

### 外部打包与部署前检查清单

- [ ] 在 Windows 构建副本物化 26 个 Git 链接，准备 MSYS2 UCRT64、7-Zip、QEMU 源码及依赖、NSIS 和 WebView2 Runtime，运行 `build-windows.ps1`、`package-windows.ps1` 及安装、并存启动、卸载自检。
- [ ] 在真实 Debian 13 Lima 与 rootless 容器分别冷启动新装及旧环境。验证工作用户和 `cage-browser` 的实际主组、补充组与锁访问权限，检查 procfs 可见性、cgroup.events、读租约、真实文件系统的挂载 ID 及目录同步行为。
- [ ] 用真实 GNOME 集合覆盖旧版写入器产生的批次、主机整机归档、分挂载 HOME，以及保存和还原中断后的处理。核实恢复后的历史条目仍可解密，并验证同版本与兼容旧版本原生窗口的恢复码交付。

本轮使用本机锁定缓存、`GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`GOVCS=*:off`，Git Bash 优先于 System32，三个临时目录变量均指向 AppData 外的无空格短路径。全程无公网请求，未使用真实账户凭据。本次 BLOCK 由上述源码问题决定，外部封装和真实 Debian 冷启动单独验收。仓库仅更新本报告，未创建 Git 提交。以下保留上轮归档原文。

---

## 最终签字复审 · 1e0339c5 · 2026-12-01

**[BLOCK] 源码暂缓签字。** 指定的锁版本编译、资产校验和全包回归全部通过。普通 Agent 解锁已停止返回恢复码，noVNC 特权解释器与 SSH 公钥算法自检均已修复。仍有 **2 项 BLOCKER、4 项 MAJOR**。宿主以活动密钥环的迁移结果决定何时销毁退役密钥，遗漏了已移除插件和可还原批次仍依赖的旧口令。两条路径均在一次性样本上确认。

候选为 `security-hardening@1e0339c5024f3950a8182787af9efae7b0191ced`。从 `0f729f62` 到 `b481b368` 只归档报告。写入本章前，工作树干净，报告的 **129,417 字节**与归档 blob `52ccb54f018e963d6f73e67fb1c808f74adf369f` 完全一致，SHA-256 为 `287f2599aa923f30b04efe5e62559fe35b665de2a4b1729128c8c39bf26871c8`。复核范围为 `b481b368..1e0339c5` 的 94 个路径及其实际调用方。以下行号指候选提交。

### 七项历史发现签字核对

| 项目 | 结论 | 证据 |
| --- | --- | --- |
| A1 · 迁移清单 | **原共享冲突与默认实例漏项已修，历史插件仍有 R1** | 未移除、未重定向的默认实例纳入待检。插件枚举使用 `os.OpenRoot`，读取清单时按子目录再次固定句柄，核对文件身份、大小和修改时间，拒绝多余 JSON。Windows 共享冲突按 20 ms 间隔在 500 ms 窗口内重试。实测持续独占时 v1 账户字节不变，释放后能纳入插件和默认实例。轮换只扫描当前 `plugins` 目录。 `internal/workbench/account_rekey.go:221`、`internal/workbench/account_rekey.go:250`、`internal/workbench/account_rekey.go:265`、`internal/workbench/account_rekey.go:286`、`internal/hostbridge/plugin_files.go:70`、`internal/workbench/account_rekey_windows_test.go:16`。 |
| A2 · 改名后同步、回执丢失 | **活动文件上的原故障已闭合，退役仍漏掉可还原副本 R2** | 写入及重试读取都同步已打开的文件，从最近现存目录向上同步至工作 HOME 并回查名称。缺失路径也需同步并再次验证。宿主校验 `CAGE-KEYRING/2` 的作用域、文件身份字段和密文摘要。故障测试中，只要同步继续失败，重读就不发回执。 `internal/workbench/desktop-keyring.py:84`、`internal/workbench/desktop-keyring.py:232`、`internal/workbench/desktop-keyring.py:251`、`internal/workbench/desktop_keyring.go:249`、`internal/workbench/desktop-keyring.test.py:171`。 |
| A3 · 并发保存与生命周期 | **活动文件的原覆盖窗口已修，批量操作及锁权限仍有 R3、R4、R6** | 三类启动器、会话与停止入口使用同一组锁。换密在持锁后查询单元和活动写入者。助手在已打开文件上取得读租约，原件和候选通过禁止覆盖的改名发布。旧文件备份名记录新旧密文摘要。回归覆盖并发写入方抢先保存及仅备份名称持久化两种情况。 `internal/cage/desktop-lifecycle.sh:9`、`internal/cage/claude_desktop.go:41`、`internal/workbench/desktop-keyring.py:96`、`internal/workbench/desktop-keyring.py:120`、`internal/workbench/desktop-keyring.py:129`、`internal/workbench/desktop-keyring.py:204`。 |
| A4 · 恢复码换代提示 | **普通解锁已闭合，显式发码的交付仍有 R5** | 带旧恢复授权的 v1 账户升级时清除旧信封，持久置位 `RecoveryReissueRequired`。普通解锁、重启及错误密码均不会清除此提示。编译后的桌面账户菜单、设置页及解锁页均显示了提示。 `internal/workbench/account_rekey.go:369`、`internal/workbench/account_store.go:196`、`internal/workbench/account_store.go:361`、`internal/workbench/account_reissue_test.go:93`、`ui/src/account.jsx:403`、`ui/src/account.jsx:512`。 |
| A5 · Agent 输出与恢复码权限 | **已闭合** | 创建、生成和恢复重设均在工作负载及转发入口校验原生桌面控制视图。Agent 的命名与通用请求入口都拒绝这三项。转发旧版本普通解锁成功响应时先按公开状态结构重建 JSON，再输出或保存。普通解锁回归验证响应没有恢复码字段或旧码。 `internal/workbench/account.go:12`、`internal/workbench/account.go:18`、`internal/workbench/account.go:55`、`internal/workbench/agent_transport.go:89`、`internal/workbench/agent_transport.go:140`、`internal/workbench/agent_transport.go:195`、`internal/workbench/remote_gateway.go:325`、`internal/workbench/remote_gateway.go:404`。 |
| C1 · 特权 Python | **已闭合** | 从本轮 `cage.exe` 实际导出的 services 脚本第 12160 行确认，noVNC 补丁使用 `sudo /usr/bin/env -C / /usr/bin/python3 -I -`。services 与 tools 最终脚本均通过语法检查。生成脚本隔离回归及拒绝缺失边界的对照用例均通过。 `internal/cage/guest.go:225`、`internal/cage/guest-start.sh:206`、`deploy/cloud/build-guest.sh:110`、`internal/workbench/privileged_python_test.go:42`、`internal/workbench/privileged_python_test.go:103`。 |
| E1 · SSH 算法边界 | **已闭合** | 三角色各检查四个来源。算法清单须唯一、可解析、允许实际公钥，出现任何指定后缀的证书算法即拒绝。RSA 公钥按 SHA-2 签名算法核对。Lima 从已校验的密钥对取类型，容器传入本机私钥导出的公钥类型。仓内策略回归验证了十二个上下文，并拒绝缺少部署算法及混入证书算法的有效配置夹具。 `internal/cage/guest-control.sh:187`、`internal/cage/guest-control.sh:202`、`internal/cage/guest-control.sh:223`、`internal/cage/guest-control.sh:240`、`internal/vm/lima.go:756`、`internal/containerenv/access.go:39`、`internal/containerenv/access.go:81`、`internal/cage/control_policy_test.go:65`。 |

### 阻止签字的发现与修复落点

**R1 · BLOCKER　移除后重装的插件 Desktop 无法解锁原有密钥环。** 正常移除会把插件清单保存在宿主 `plugins-removed`，产品保留客机用户目录中的登录数据。迁移只枚举当前已安装清单。独立测试先移除有效插件，确认其宿主归档清单仍在，再升级账户并完成唯一剩余的默认作用域。重装相同插件和应用 ID 后，宿主直接发放新口令，换密回调调用 0 次，原 GNOME 样本不能用该口令解密。应按宿主可验证的移除或替换记录保留相应作用域，在核验旧集合已迁移或已明确删除后再退役。归档清单仅供读取元数据，无需启动归档插件。 `internal/workbench/host_tools_api.go:284`、`internal/workbench/host_tools_api.go:292`、`internal/workbench/host_tools_api.go:504`、`internal/workbench/linux-app-remove.sh:65`、`internal/workbench/desktop_apps.go:54`、`internal/workbench/account_rekey.go:265`、`internal/workbench/desktop_keyring.go:222`。

**R2 · BLOCKER　设备重置保留的历史密钥环在恢复后只认已退役口令。** 可恢复重置把默认密钥环和账号 Desktop 目录移入恢复批次，恢复时将原字节移回。宿主待办只记录作用域，不记录其中仍可恢复的密钥环副本。独立测试先归档一个旧账户的 GNOME 密文样本，再成功迁移同一账户的另一个活动样本。随后用产品的可恢复重置腾出原位置，恢复第一个样本。恢复报告成功，原始密文逐字节一致，仅旧口令可以打开，宿主的退役信封已清除。测试使用生产 Go 换密状态机、Python 重置和还原函数。SSH 回执由夹具提供，所有操作依次完成。应在退役判定中计入可还原批次及其密钥代际，迁移或经用户明确丢弃相关副本后再清除退役材料。 `internal/workbench/device_reset.py:144`、`internal/workbench/device_reset.py:204`、`internal/workbench/device_reset.py:464`、`internal/workbench/device_reset.py:549`、`internal/workbench/desktop_keyring.go:230`、`internal/workbench/desktop_keyring.go:334`。

**R3 · MAJOR　停止 Desktop 失败后，批量重置与还原仍移动数据并报告成功。** 长期运行的服务取得实例共享锁后关闭批量锁描述符。批量操作能取得总锁，随后依赖 systemd 停服。现有枚举和停止命令均忽略失败，移动前也不复核单元状态。将服务管理器的枚举与停止都设为失败后，生产函数仍移动了临时文件，重置和还原均返回 `ok`。实际服务继续写入时，备份可能不一致。应区分已确认不存在的单元与枚举、停服失败，确认相关服务和写入者已退出后才移动文件。 `internal/cage/desktop-lifecycle.sh:23`、`internal/workbench/device_reset.py:272`、`internal/workbench/device_reset.py:316`、`internal/workbench/device_reset.py:417`、`internal/workbench/device_reset.py:526`、`internal/workbench/device_reset.py:622`。

**R4 · MAJOR　同一 Guest 中的无关 UID 也有权限占用 Desktop 生命周期锁。** 锁目录创建并校验为 root 所有、模式 `0755`。正式实现本身以只读方式打开这些目录，再在描述符上取得共享或排他 `flock`。在 Linux 本地 `/run` 文件系统上，无关 UID 也具有同样的打开权限，持有总锁可阻止正常启动、换密及批量重置。这个结论来自权限位、文件打开方式及锁调用的静态核对，影响为 Guest 内可用性。应把锁放在仅 root 和受信工作账号可访问的目录，或通过受控服务交接锁描述符，并验证浏览器等其他服务身份没有访问权限。 `internal/cage/desktop-lifecycle.sh:4`、`internal/cage/desktop-lifecycle.sh:16`、`internal/cage/desktop-lifecycle.sh:20`、`internal/cage/desktop-lifecycle.sh:22`、`internal/workbench/device_reset.py:617`、`internal/cage/guest-services.sh:103`。

**R5 · MAJOR　原生窗口未收到任何恢复码字节时，重新登记提示仍会消失。** 显式发码先写新信封及待办，再清除待办，随后 HTTP 处理器才写响应。UI 的“我已安全保存”只更新页面状态。一次性 v1 账户完成普通解锁后，在合法原生生成请求的响应写入处模拟连接关闭，实际交付 0 字节。重开同一账户后 `recovery_ready=true`、`recovery_reissue_required=false`。用户仍可凭密码重新生成。该故障发生在显式发码阶段，普通 Agent 解锁的输出已通过 A5 核验。应让既有“已安全保存”操作确认对应的发码代际，未确认时重开仍显示待办，无需持久保存明文。 `internal/workbench/account_recovery.go:66`、`internal/workbench/account_recovery.go:76`、`internal/workbench/account.go:154`、`internal/workbench/server.go:783`、`ui/src/account.jsx:137`、`ui/src/account.jsx:449`。

**R6 · MAJOR　可恢复重置的特权文件操作没有固定备份根目录。** 本轮新增的总锁包住了一条既有 root 路径。备份根位于工作用户可改名的 HOME 下，首次准备时通过路径执行 `mkdir(exist_ok=True)`、`chmod`，没有先用不跟随链接的句柄验证目录及属主。还原时，路径检查从该备份根的子项开始。总锁只能约束遵守协议的程序。若工作用户目录中的备份根已被替换，特权操作可能作用于预期备份树以外的 Guest 文件。本项为静态发现，未执行越权文件操作。应把新备份根放入 root 管理的父目录，通过已验证的目录句柄访问、改权限和移动，并在接纳旧备份前验证目录身份与清单。 `internal/workbench/device_reset.go:286`、`internal/workbench/device_reset.py:69`、`internal/workbench/device_reset.py:204`、`internal/workbench/device_reset.py:429`、`internal/workbench/device_reset.py:517`、`internal/workbench/device_reset.py:623`。

### 离线编译、资产与回归实测

| 验收项 | 结果 |
| --- | --- |
| Go 联编与全包回归 | Windows/amd64，Go 1.27.4。`go build -mod=readonly . ./cmd/... ./internal/...` 退出 0。`go test -mod=readonly -count=1 -json . ./cmd/... ./internal/... ./www/support` 首轮退出 0，`-json` 用于计数。**49 个包通过、8 个包无测试文件、0 失败**。顶层用例 1,600 通过、122 跳过。另以本次控制器启用默认跳过的移动端隔离工作台回环测试，实测通过。 |
| UI 与交互 | Node 24.13.0。原样 `npm --prefix ui test` **318/318 通过，0 跳过**。独立临时副本按锁离线安装依赖，执行 noVNC、xterm、Vite 及完整性校验。PATH 中缺少 uv，使用本机 Python 执行同一 noVNC 补丁。**36 个文件**的名称与 SHA-256 逐一匹配，两份完整性清单均相符。使用本地无头 Chromium 运行仓内页面回归，桌面重新登记提示、法语字典和俄语手机入口均通过，外部页面请求 0。 |
| 控制器与 Guest 资产 | 临时 `cage.exe verify-vm-assets`、`cage.exe verify-web-assets` 均退出 0。控制器记录完整候选提交和 `vcs.modified=false`。三份 gzip 均在该控制器中找到，解压后与正式参数重建的程序逐字节一致。127 个 Lima 模板与 Git 内容一致，其中 24 个按链接目标核验。 |
| Windows 原生壳 | .NET SDK 10.0.404。`dotnet build desktop/windows/Cage.Windows.csproj -c Release -r win-x64 --no-restore -p:EnableWindowsTargeting=true -t:Rebuild` 退出 0，**0 警告、0 错误**。NuGet 读取器计算的 WebView2 1.0.4314.35、ILLink 10.0.15 包内容摘要和还原资产图均与锁文件一致。 |
| 平台边界 | 同范围 Linux/amd64 生产包及含 Linux 专属用例的 cage、workbench 测试程序交叉编译通过。密钥环 Python 套件在 Windows 实际执行 6 项通过，真实 procfs、flock 的 2 项按平台跳过。11 份变更 shell 和 10 份 Python 源文件通过语法检查。 |

| 内嵌 Linux 程序 | 解压后的 SHA-256 | 来源证据 |
| --- | --- | --- |
| Lima guestagent · amd64 | `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992` | 该依赖模块命令自身未内嵌 VCS 标记，产物与干净候选重建逐字节相同。 |
| tailnet · amd64 | `2486c4ce9bdbac0675a38f6787b37ca47670b19cd2ff9cb912ea78f4f826583e` | 重建一致，内嵌候选提交，`vcs.modified=false`。 |
| tailnet · arm64 | `558774469465c73d2b9b99db13aa8905dd74d3649633203292d72bffe7bb45be` | 重建一致，内嵌候选提交，`vcs.modified=false`。 |

**锁序及测试边界。** 宿主在账户锁和磁盘锁外等待 SSH，回写前重验账户 epoch 与磁盘代际。Guest 常规顺序为总锁、实例锁、转换锁或集合句柄，本轮未确认受管启动和停止互相永久等待。此次确认的是 R3 的停服判定、R4 的锁权限及 R6 的备份目录边界。新增固定账户样本只由测试及 smoke 脚本引用，临时生产控制器中未检出该样本原文或其测试密码字面量。增量审查未发现新增生产调试授权开关或非预期公网目的地。 `internal/workbench/desktop_keyring.go:217`、`internal/workbench/desktop_keyring.go:233`、`internal/cage/desktop-lifecycle.sh:14`、`internal/cage/desktop-lifecycle.sh:28`。

### 真机打包与部署验收清单

- [ ] Windows 构建副本物化 26 个 Git 链接，准备 MSYS2 UCRT64、7-Zip、QEMU 源码及依赖、NSIS 和 WebView2 Runtime。执行 `build-windows.ps1`、`package-windows.ps1` 及安装、启动、并存、卸载自检。
- [ ] 真实 Debian 13 的 Lima 和 rootless 容器分别冷启动新装及 v1 环境。用真实 GNOME 集合验证默认、账号、插件 Desktop 的启停、并发保存、SSH 中断、断电重启、插件重装和旧批次恢复。检查真实 procfs 可见性及底层文件系统读租约。仓内 GNOME 测试替换了服务、进程与锁位置检查。 `internal/workbench/desktop_keyring_linux_test.go:45`、`internal/workbench/desktop-keyring-users.py:52`。
- [ ] 用实际部署的公钥执行三角色、四来源的 `sshd -T -C` 并建立连接。以工作用户、浏览器及系统账号核实锁权限，确认停服失败时不移动数据，验证无关进程存活时仍能在现有容器权限边界内完成正常迁移。

本轮使用本机锁定缓存，设置 `GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`GOVCS=*:off`。Git Bash 位于 System32 前，TEMP、TMP、GOTMPDIR 均指向 AppData 外的无空格短目录。全程无公网请求，未使用真实账户凭据。真机打包及 Debian 冷启动留待部署验收，本次 BLOCK 由上述代码问题决定。仓库仅更新本报告，未创建提交。以下保留上轮归档原文。

---

## 最终签字复审 · 0f729f62 · 2026-12-01

**[BLOCK] 源码暂缓签字。** 指定的 Go、UI、C# 离线构建与回归全部通过。新版本已停止向 Desktop 发送宿主主密钥，Lima 自动启动和中继 EOF 租约也已修复。仍有 **3 项 BLOCKER、4 项 MAJOR**。其中两种迁移故障会使已有密钥环失去可用口令。另一个阻断项是 Guest 服务安装与更新时仍从工作用户目录启动特权 Python。

候选为 `security-hardening@0f729f62511721960b506bfeb2bb785482351a09`。从 `3ac5d8e0` 到 `0e0e2a31` 仅变更上轮报告。开工时报告的 113,612 字节与归档 blob `dabd4990cb3d3219f4bf076550311aa419be4da2` 完全相同。本轮核对 `0e0e2a31..0f729f62` 的 74 个路径、生成的 Guest 脚本及实际调用方。构建和产物取证均在写本章前的干净工作树上完成。下列行号指候选提交。

### A–E 签字核对

| 上轮发现 | 本次结论 | 代码与实测依据 |
| --- | --- | --- |
| A · 宿主主密钥、授权域及 Desktop 换密 | **主密钥隔离已修，旧数据迁移未闭合** | v2 使用新随机账户密钥，以不同认证域封装密码、设备和恢复码。保险箱与插件机密在账户文件锁内重封，`.rekey` 按变更前后摘要向前恢复。默认、账号、插件 Desktop 分别取得按作用域以 HMAC-SHA256 派生的口令，宿主执行 GNOME 密文换密。三个启动入口和 root 目录中的会话程序已核对。仓内回归验证旧密钥无法打开两类新宿主密文。独立测试确认 v1 的恢复、信任、自动及生物识别授权信封均不能通过对应 v2 认证。遗留问题见 A1–A5。 `internal/workbench/account_rekey.go:26`、`internal/workbench/account_rekey.go:270`、`internal/workbench/account_rekey.go:391`、`internal/workbench/desktop_keyring.go:43`、`internal/workbench/claude_desktop.go:117`、`internal/workbench/account_desktops.go:202`、`internal/workbench/desktop_apps.go:560`、`internal/cage/claude_desktop.go:56`。 |
| B · Lima 自动启动、探测和环境交接 | **已闭合** | 自动 `control-run`、启动探针和服务启动均走 `Control: true`。Lima 选择 `cage-control`，关闭共享控制套接字、转发和 PTY。控制 worker 清理环境并禁用用户启动文件。测试观察到自动启动发布环境时登录钩子执行 0 次，显式 `shell` 仍执行工作账号登录钩子。 `internal/cli/options.go:125`、`internal/cli/probe.go:65`、`internal/cli/start.go:772`、`cmd/cage/main.go:784`、`internal/vm/lima.go:889`、`internal/vm/lima.go:923`、`internal/cli/control_start_test.go:19`。 |
| C · 手动剪贴板及同类特权 Python | **手动文件入口已修，另有同类阻断项 C1** | 压缩助手从 `/` 以绝对路径和 `-I` 启动，Guest 主程序也切换到 `/`。APT 快照等同类调用已修。候选控制器生成的 services 脚本中仍有一处以 sudo 调用未隔离的 Python。 `internal/workbench/shared_clipboard.go:43`、`internal/cage/shared-clipboard.py:8`、`agent-vm.setup.sh:65`、`internal/workbench/shared_clipboard_test.go:23`。 |
| D · 中继跨 UID 生命周期 | **已闭合** | 宿主在撤销租约时关闭 SSH stdin。中继等待 EOF，解除事件监听，关闭 UDP 和流监听器，取消已接受的流任务后等待关闭。原来的跨 UID procfs 空闲判断已移除。以真实回环监听器和模拟时钟越过 95 秒，连接仍可用，EOF 后已连接且阻塞的对端收到关闭。 `internal/workbench/account_network.go:334`、`internal/cage/account-relay.py:208`、`internal/cage/account-relay.py:224`、`internal/cage/account-relay.py:237`、`internal/cage/account-relay-lease.test.py:16`。 |
| E · SSH 有效策略 | **转发与来源覆盖已修，认证算法漏验 E1** | 三个角色各检查四种来源。控制角色总禁转发，relay 和 maint 显式启用各自所需转发并限制 `PermitListen`。仓内测试确认单一来源上的总开关、监听范围和认证来源冲突会被拒绝。公钥算法限制未纳入最终判定。 `internal/cage/guest-control.sh:139`、`internal/cage/guest-control.sh:146`、`internal/cage/guest-control.sh:153`、`internal/cage/guest-control.sh:186`、`internal/cage/control_policy_test.go:20`。 |

### 阻止签字的发现与修复落点

**A1 · BLOCKER　插件清单暂时不可读会永久漏掉已有 Desktop。** `legacyDesktopScopes` 对已安装插件清单的读取错误直接继续，轮换随即按缩小的清单决定是否保留退役密钥。用真实 Windows 独占读句柄暂时锁住一次性配置中的有效清单，轮换仍成功。句柄关闭后，原样清单再次被识别，但该作用域已无迁移记录，宿主直接返回新口令，原 GNOME 样本无法解密。另有旧版兼容边界，默认 Desktop 能在完成账号绑定前创建密钥环，而绑定、标签等字段当时可以为空。应区分已确认不适用与读取失败，清单不完整时保留可重试状态。旧版默认实例应以宿主已知实例、持久使用记录或用户确认解决歧义，继续限制 Guest 自报的作用域。 `internal/workbench/account_rekey.go:234`、`internal/workbench/account_rekey.go:257`、`internal/workbench/account_rekey.go:306`、`internal/workbench/desktop_keyring.go:201`、`internal/workbench/desktop_registry.go:62`、`internal/workbench/desktop_registry.go:377`、`internal/cage/claude-desktop-session.sh:54`。

**A2 · BLOCKER　客机改名成功、目录同步失败后，重试会提前销毁退役密钥。** Guest 在 `os.replace` 后同步父目录。若同步报错，或 SSH 在两步之间断开，新文件可能对当前进程可读。重试的读分支没有同步目录。宿主看到新口令能解密就直接删除最后的待迁作用域。如果随后掉电并恢复到原目录项，旧文件仍需要已经退役的口令。生产 Go 状态机在“可见版本已改、持久版本仍旧”的故障夹具中执行了两次读、一次写，已删除最后一个退役信封。生产 Python 读分支在独立夹具中的目录同步次数为 0。应增加可重试的持久化确认，在同一目录句柄上校验当前密文、同步文件及父目录、返回确认摘要，再允许宿主退役。 `internal/workbench/desktop-keyring.py:78`、`internal/workbench/desktop-keyring.py:93`、`internal/workbench/desktop_keyring.go:145`、`internal/workbench/desktop_keyring.go:242`、`internal/workbench/desktop_keyring.go:274`。

**C1 · BLOCKER　Guest 服务安装和组件更新仍从工作用户目录启动 root Python。** `browserServices()` 内嵌的 noVNC 补丁仍以 `sudo python3 -` 启动，补丁开头导入标准库。维护单元的工作目录是工作用户 HOME。在默认 sudo 工作目录行为下，只需能写入该目录，就可能影响特权进程的模块解析。该路径由安装和组件更新自动使用。本轮从实际编出的 `cage.exe` 导出 services 脚本，确认第 12088 行仍为旧调用。以干净目录和普通解释器检查，标准输入模式包含当前目录，`-I` 模式排除当前目录。影响位于 Guest，核验仅检查生成命令和搜索路径。应把此处改为 `sudo /usr/bin/env -C / /usr/bin/python3 -I - "$cage_novnc_root"` 并对最终生成的脚本做回归断言。 `internal/cage/guest.go:225`、`internal/cage/novnc-patch.py:3`、`internal/cage/guest.go:254`、`internal/cage/guest.go:488`、`internal/cage/guest-control.sh:101`、`internal/workbench/maintenance.go:373`。

**A3 · MAJOR　SHA-256 检查和替换之间仍可能覆盖并发保存。** 服务状态在取得目录锁之前读取一次。启动器的 `launch.lock` 和换密助手的目录锁各自独立，GNOME 的一般写入方也不受这个目录锁约束。最后一次 `snapshot` 与 `os.replace` 之间若出现合法保存，助手会覆盖该保存并给出成功回执。用未改动的 Python 函数和内存文件系统夹具安排这一次写入，确认新内容被覆盖。应让启动、停止、换密共享实例生命周期锁，取得锁后再确认服务及写入者已停止。无法排除其他写入者时应保留可恢复的原版本并报告冲突。 `internal/workbench/desktop-keyring.py:58`、`internal/workbench/desktop-keyring.py:70`、`internal/workbench/desktop-keyring.py:91`、`internal/workbench/linux-account-desktop.sh:47`、`internal/workbench/linux-app-desktop.sh:15`。

**A4 · MAJOR　宿主能恢复轮换事务，但不能恢复新恢复码的交付。** v1 账户已有恢复码时，首次普通密码解锁会生成新的恢复授权。账户记录一旦发布，旧码即失效。若随后持久化步骤报错，调用方收到错误和空码。重开工作台能恢复两类密文，但 v2 解锁不再返回新码，状态仍显示已有恢复方式。一次性配置的故障注入确认了这四项结果。用户掌握密码时仍可重新生成。应持久标记“需重新交付或登记恢复码”，在已认证的前台完成确认，异常重启后继续提示。 `internal/workbench/account_rekey.go:300`、`internal/workbench/account_rekey.go:357`、`internal/workbench/account_rekey.go:363`、`internal/workbench/account_store.go:194`、`internal/workbench/account_store.go:379`、`internal/workbench/account_recovery.go:44`。

**A5 · MAJOR　首次升级的普通 Agent 解锁会把长期恢复码写入机器输出。** 已有恢复方式的 v1 账户通过受支持的本机 Agent 解锁时，标准成功响应新增完整 `recovery_key`。Agent 传输原样返回成功 JSON，CLI 将其编码到 stdout。私有输入保护了用户交给本次解锁的密码，却没有保护这项新增输出，采集命令结果的调用方可一并保存恢复码。这条链需要有效本机控制器和正确密码。代码核验覆盖处理器到 stdout，本轮未使用真实凭据。普通解锁应只返回状态和需要在前台完成恢复码登记的提示，完整恢复码经用户明确选择的私有交付通道显示。 `internal/workbench/agent.go:61`、`internal/workbench/account.go:83`、`internal/workbench/account.go:122`、`internal/workbench/agent_transport.go:185`、`internal/workbench/agent_transport.go:202`、`internal/agentcli/cli.go:64`、`internal/agentcli/cli.go:316`。

**E1 · MAJOR　SSH 自检忽略已声明的公钥算法边界。** 配置声明排除用户证书，但检查器没有读取有效的 `pubkeyacceptedalgorithms`。用原检查器分别核对允许新装 Ed25519 密钥及只允许 RSA-SHA2-512 的两组有效输出，两者都在全部 12 个上下文退出 0。后者不能用新装时分配的 Ed25519 密钥登录。相同漏项也使自检无法证明证书排除规则已经生效，证书是否实际可用还取决于系统的 CA 信任配置。应检查有效算法列表既支持实际部署的密钥又排除证书，并在现有十二组来源回归中覆盖算法冲突。 `internal/cage/guest-control.sh:130`、`internal/cage/guest-control.sh:191`、`internal/cage/guest-control.sh:208`、`third_party/lima/pkg/sshutil/sshutil.go:354`、`internal/containerenv/access.go:27`。

### 离线联编、资产来源与回归

| 验收项 | 实际结果 |
| --- | --- |
| 锁版本 Go 联编 | Windows/amd64，Go 1.27.4。`go build -mod=readonly . ./cmd/... ./internal/...` 退出 0。临时 `cage.exe` 标记完整候选提交及 `vcs.modified=false`。同时完成 Linux/amd64 同范围交叉联编及含 Linux 专属用例的 cage、workbench 测试二进制编译。 |
| 全包 Go 测试 | `go test -mod=readonly -count=1 -json . ./cmd/... ./internal/... ./www/support` 首轮退出 0，`-json` 仅用于统计。**49 个包通过、8 个包无测试文件、0 失败**。顶层用例 1,591 通过、122 跳过。覆盖 A–E 的 12 个指定相关用例均实际通过。 |
| UI 及 36 个资源 | Node 24.13.0。原样 `npm --prefix ui test` **317/317 通过，0 跳过**。在临时副本按锁离线安装，使用本机 Python 执行同一 noVNC 补丁（PATH 缺少 uv）。首次副本遗漏上层语言表，补入候选的 `internal/uilocale/languages.json` 后重建成功。36 个文件的名称、SHA-256 和两份完整性清单逐项相符。Vite 给出包体积提示。 |
| 嵌入验证 | 临时 `cage.exe verify-vm-assets`、`cage.exe verify-web-assets` 均退出 0。127 个 Lima 模板与 Git 内容一致，其中 24 个模板链接按目标字节核验。三个实际 gzip 均在控制器中定位到，并与按正式参数重建的 Linux 产物逐字节比对。 |
| Windows 原生壳 | .NET SDK 10.0.404。`dotnet build desktop/windows/Cage.Windows.csproj -c Release -r win-x64 --no-restore -p:EnableWindowsTargeting=true -t:Rebuild` 退出 0，**0 警告、0 错误**。用 SDK 的 NuGet 读取器核实缓存包，WebView2 1.0.4314.35、ILLink 10.0.15 的内容摘要与锁文件一致。 |
| 补充证据 | 12 份变更 Shell 脚本和 8 份 Python 源文件通过语法检查。中继回环测试独立运行通过。库外 Go overlay 中的四项临时检查分别验证了清单共享冲突、换密同步中断、恢复码交付中断和跨版本授权域；前面三项记录了候选的缺陷。 |

| Guest 程序 | 解压后的 SHA-256 | 提交来源 |
| --- | --- | --- |
| Lima guestagent · linux/amd64 | `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992` | 与干净候选重建字节相同。依赖模块命令自身未内嵌 VCS 标记。 |
| tailnet · linux/amd64 | `d3f3420f8f858c90196ace47c62703fe203307abf6b7413db990d4216c674aae` | 重建一致，完整候选提交，`vcs.modified=false`。 |
| tailnet · linux/arm64 | `199e8d59e39e09a0bf8f2e6586ff8c1b0283f6a2fe7b88b52eb140b72ab6cd5b` | 重建一致，完整候选提交，`vcs.modified=false`。 |

**并发与内存。** 宿主调用顺序为账户互斥锁、跨进程文件锁；SSH 换密在两把锁外执行，回写前复核 epoch 和磁盘摘要。此次差异中未确认宿主锁序反转。GNOME 解析器检查魔数、算法、长度、属性类型、AES 分块及 KDF 轮数。换密验证原格式的内部校验值、重新加密后的明文一致性，并清理显式明文切片与派生缓冲。Go 的 JSON 解码字符串及密码库内部对象仍由运行时管理。新增测试夹具限于测试入口，未发现生产调试授权开关或新增非预期公网目的地。 `internal/workbench/account_rekey.go:135`、`internal/workbench/account_rekey.go:374`、`internal/workbench/desktop_keyring.go:60`、`internal/workbench/desktop_keyring.go:126`、`internal/workbench/desktop_keyring.go:180`、`internal/workbench/desktop_keyring.go:209`。

### 真机打包与部署验收清单

- [ ] Windows 构建副本物化 26 个 Git 链接，准备 MSYS2 UCRT64、7-Zip、QEMU 源码与依赖、NSIS 和 WebView2 Runtime。执行 `build-windows.ps1`、`package-windows.ps1` 和安装自检，验证启动、并存安装及卸载。
- [ ] 真实 Debian 13 Lima 及容器分别冷启动新装与 v1 升级环境。用私有 D-Bus 和真实 GNOME 密钥环验证三类 Desktop 的历史条目、换密并发保存及异常重启后的可恢复性，运行 Linux 专属 GNOME 与 sshd 测试。
- [ ] 用实际部署公钥和三角色检查四个来源的有效 SSH 策略及连接。跨 UID 会话越过原 90 秒检查点后再断开 SSH，确认监听器和已有流释放。在服务安装和组件更新的生成脚本上复核 C1。

本轮使用 `GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`GOVCS=*:off`，Git Bash 优先，TEMP、TMP 和 GOTMPDIR 均为 AppData 外的无空格短路径。全程无公网请求。真机封装和 Debian 冷启动留待部署验收；本次 BLOCK 由上述代码问题决定。仓库内仅更新本报告，未创建提交。以下保留上轮归档原文。

---

## 最终签字复审 · 3ac5d8e0 · 2026-12-01

**[BLOCK] 源码暂缓签字。** 指定的 Go、UI、C# 构建和回归门槛全部通过。上轮的代理部分写入、Windows 停用闸门、Lima 私钥核验及剪贴板回执改名问题均已闭合。签字仍受两处凭据交接问题阻断。Guest Desktop 收到可逆编码的宿主账户数据密钥，工作台自动启动 Lima 时仍通过工作账号登录 shell 传送环境文件。另有三项影响手动文件传输、账号中继或 SSH 策略自检的重要问题。

候选为 `security-hardening` 的 `3ac5d8e07ee0d47fe8ed6e85ee878feaeea09a0f`。从 `6f40c197` 到 `c856908b` 仅归档上轮报告，归档 blob 为 `cf7fa426920ae0d5af2d548ac408f6a957db7859`。本轮核对 `c856908b..3ac5d8e0` 的 82 个变更路径及实际调用方。构建与资产比对在写报告前的干净工作树上完成。以下行号均指候选提交。

### 上轮未决项核对

| 项目 | 结论 | 核验依据 |
| --- | --- | --- |
| 受管登录、身份检查与 CLI 解析 | **上轮直接入口已修，完整凭据交接仍有阻塞** | 登录和普通 `claude` 会话均按 `managed` 选择 `cage-control`，普通交互 shell 保留工作账号。登录、默认快照及用量命令使用绝对 Python、`-I` 和 `--controlled-v2`，去掉了旧的登录 Bash。对已绑定的交互会话，实际运行的版本化监管器先核验助手版本 2，再用 `--cage-frozen-interactive` 调用助手。这个最终 argv 没有字面上的 `--controlled-v2`。支持的 Debian 路径中，账号、手机和会话探测均使用受保护安装位置解析 CLI。见下文 A、B。 `internal/workbench/terminal_service.go:400`、`internal/workbench/terminal_service.go:496`、`internal/workbench/terminal_service.go:699`、`internal/workbench/terminal_service.go:709`、`internal/workbench/cli_channel.py:1118`、`internal/workbench/cli_channel.py:1181`、`internal/workbench/mobile_cli_identity.py:365`、`internal/cage/claude-account.py:2709`。 |
| 默认账号环境、SSH 角色与中继 | **纯数据解析和专用 SSH 分流已实现，仍有运行态缺口** | dotenv 只接受文字赋值，配置文件用不跟随末级链接的非阻塞句柄限读 1 MiB。协议、TLS 及动态凭据配置均有检查。中继与维护分别使用 `cage-relay`、`cage-maint`。受限命令按固定参数分词，root 入口检查参数数量、ID、nonce、认证模式及 socket 属主。独立 UID 引入的存活判定问题和策略自检漏项见 D、E。 `internal/cage/client_runtime.py:34`、`internal/cage/client_runtime.py:98`、`internal/cage/client_runtime.py:111`、`internal/cage/client_runtime.py:155`、`internal/cage/guest-control.sh:68`、`internal/cage/guest-control.sh:80`、`internal/workbench/guest_link.go:102`、`internal/workbench/maintenance.go:431`。 |
| 来源库部分写入回滚 | **已闭合** | 原子替换成功后，即使父目录同步失败也返回 `Replaced=true` 及确切候选信封。工作台保存、激活及 CLI 重绑定均按实际发布状态进入条件回滚，恢复信封后再按字节条件恢复主配置。第二次目录同步失败仍报告未确认。实际运行的故障注入覆盖这三个入口、恢复再失败、过期写入和核心启动前失败。 `internal/host/secret_file.go:117`、`internal/host/secret_file.go:157`、`internal/host/secret_file.go:221`、`internal/managedproxy/store.go:262`、`internal/managedproxy/runtime_files.go:96`、`internal/workbench/proxy_exit_policy.go:65`、`internal/workbench/proxy.go:688`、`cmd/cage/proxy.go:83`。 |
| Windows 已停闸门 | **已闭合** | `offlineGateDial` 限于拨号阶段，在 Windows 识别 Winsock 10061。未创建及关闭后遗留的实际 AF_UNIX socket 均正确归类。拨号权限拒绝、读取阶段 10061 和活动端点 HTTP 403 均保留错误。 `internal/cage/gate_control.go:312`、`internal/cage/gate_control.go:334`、`internal/cage/gate_offline_windows_test.go:15`。 |
| Lima 密钥与 0061 补丁 | **已闭合** | 目录锁内以 `Lstat`、`O_NONBLOCK`、同一打开对象的 `Stat` 及 64 KiB 上限检查两份文件。带口令的私钥直接拒绝。普通密钥比较公钥后，再对 32 字节随机挑战签名验签。8 个并发首次读取、种子损坏、加密和超限测试通过。旧补丁逆应用后再应用新 0061，得到的源码与 HEAD 逐字节相同。Unix FIFO 用例已交叉编译，留待 Linux 执行。 `third_party/lima/pkg/sshutil/sshutil.go:281`、`third_party/lima/pkg/sshutil/sshutil.go:338`、`third_party/lima/pkg/sshutil/sshutil.go:382`、`third_party/lima/pkg/sshutil/sshutil.go:392`、`third_party/lima/pkg/sshutil/sshutil.go:399`、`internal/vm/control_identity_test.go:81`、`internal/vm/control_identity_unix_test.go:15`。 |
| Windows 剪贴板回执稳定性 | **已闭合** | 写句柄关闭后以 `durable.ReplaceFile` 发布。上轮偶发的并发 Publish/Release 用例和两个 Windows 读句柄用例分别重复 10 次，共 30/30 通过。C 项涉及客机 Python 助手。 `internal/clipboardfiles/ownership.go:187`、`internal/durable/durable_windows.go:16`、`internal/clipboardfiles/ownership_windows_test.go:11`、`internal/clipboardfiles/ownership_windows_test.go:46`。 |

### 阻止签字的证据与修复落点

A、B、C 是沿本轮改动的入口追踪到的既有缺口。D 随中继 UID 的变更出现，E 位于本轮新增的策略自检中。

**A · BLOCKER　宿主账户数据密钥被用作客机密钥环口令。** 此次修改了三个 Desktop 启动入口的 SSH 传输。沿修改后的调用继续追踪，`desktopKey()` 对宿主的 32 字节 `a.key` 做 Base64 编码，直接交给默认 Desktop、账号 Desktop 和插件 Desktop。相同的 `a.key` 还是宿主密码保险箱及插件秘密的派生根。客机的工作用户服务接收该口令，账号及插件 Desktop 的会话程序还位于该用户可写的目录。受保护 SSH 可以保护传输，接收端得到的值仍能还原宿主密钥。独立内存夹具用一次性随机密钥确认了字节相等，全程未读取真实账户或保险箱。利用该根密钥读取宿主数据仍需取得对应密文。应为客机密钥环使用独立随机密钥或按用途、实例派生的子密钥，并为既有密钥环提供迁移路径。密钥复用早于本提交，在本轮改动的启动链上仍然可达。 `internal/workbench/account_store.go:416`、`internal/workbench/account_store.go:424`、`internal/workbench/vault_store.go:63`、`internal/workbench/host_plugin_settings.go:82`、`internal/workbench/claude_desktop.go:138`、`internal/workbench/account_desktops.go:233`、`internal/workbench/desktop_apps.go:600`、`internal/workbench/linux-account-desktop.sh:332`、`internal/workbench/linux-app-desktop.sh:239`。

**B · BLOCKER　自动启动 Lima 仍在工作账号的登录 shell 中交接环境。** 工作台的 `vm-start` 会进入 CLI 的 `afterBoot`。它读取共享环境文件，并在配置适用时合并项目环境。探测再把内容写入旧 `VM.Shell` 的 stdin。Lima 用配置中的工作用户名登录，并显式执行其登录 shell。已安装的 zsh 启动文件还会加载客机的 `.agent-vm.env`。因此，在配置了提供商凭据的环境中，启动代码可以先于新的纯数据检查器接触这次交接。工作台会自动触发这个流程。环境文件按设计交给工作用户，缺口在于交接过程也执行了该用户可改的启动代码。在仓内假 VM 上走正常启动参数，以一项无敏感内容的环境值验证，旧 Shell 探测收到一次该内容。真实 SSH 选用的用户和 shell 由生产源码核实。应让 Cage 的自动探测、环境同步和启动探针使用专用无启动文件通道，并保留显式人工 shell 的现有语义。 `internal/workbench/runtime.go:521`、`cmd/cage/main.go:739`、`internal/cli/options.go:112`、`internal/cli/start.go:621`、`internal/env/project.go:119`、`internal/cli/probe.go:61`、`internal/vm/lima.go:903`、`internal/vm/lima.go:916`、`agent-vm.setup.sh:217`。

**C · MAJOR　手动剪贴板文件助手仍在用户可写目录启动特权 Python。** 手动文件导入、导出已走控制 SSH，worker 会先进入工作用户的 HOME。后续以 sudo 运行的 Python `-c` 引导器没有 `-I`，在降权处理文件之前即导入 Python 模块。默认解释器搜索路径因此可能包含工作用户能写的当前目录。影响限于 Guest，前提是该目录可被修改且实际执行手动文件操作。默认容器已授予工作用户 sudo。这里关注只有写文件能力的主体。检查仅核对生产命令及干净目录中解释器的搜索路径，未加载替换模块。应在该引导器启用 `/usr/bin/python3 -I` 并选用可信工作目录。后台连续剪贴板接口继续返回 403。 `internal/cage/guest-control.sh:45`、`internal/workbench/shared_clipboard.go:42`、`internal/workbench/shared_clipboard.go:117`、`internal/workbench/shared_clipboard.go:341`、`internal/workbench/shared_clipboard.go:367`、`internal/workbench/shared_clipboard.go:404`、`internal/cage/shared-clipboard.py:287`。

**D · MAJOR　新中继 UID 会把看不到的活动进程当成空闲。** 中继现在降为 `cage-relay`，业务进程以工作 UID 进入相同网络命名空间。中继每 90 秒通过其他 PID 的 `/proc/<pid>/ns/net` 判断是否还需要服务，并忽略全部 `OSError`。在跨 UID 的命名空间链接不可读时，即使业务进程和控制连接都活着，也会退出并关闭中继。用未修改的生产 `main()` 替换时钟、监听器与 procfs 条件进行对照：目标可读时持续到控制连接结束。仅将目标读取结果改为权限拒绝，第一次超时就关闭了四个监听器，控制连接尚未收到 EOF。这是故障分支实测，实际 Debian 命名空间联调列在下方。应由控制连接或显式会话租约决定生命周期，对不可读状态保留服务，无需给中继增加跨用户调试权限。 `internal/cage/guest-control.sh:85`、`internal/workbench/account_network.go:527`、`internal/cage/account-relay.py:224`、`internal/cage/account-relay.py:231`、`internal/workbench/account_network.go:357`。

**E · MAJOR　SSH 策略自检可放过无法转发的配置。** 脚本为 relay 和 maint 检查了 ForceCommand、TTY 和各自的转发类型，但仅为 control 核对总开关 `DisableForwarding`。向原检查器分别提供两套模拟的有效配置输出，两者仅在转发角色是否受到总禁令上不同，两次均退出 0。后一种配置无法提供所需转发。自检也只采样一个回环连接上下文，并未核对已声明的 `AuthorizedKeysCommand none`、`AuthenticationMethods publickey`、`GatewayPorts no` 等共同边界。因此遇到先匹配的系统策略时，自检成功不足以证明角色确已按声明生效。本次测试使用 sshd 输出夹具，未观察到默认镜像允许未授权登录。应同时验证两个转发角色的总开关、认证来源及绑定范围，并在实际连接来源对应的上下文运行 `sshd -T -C`。 `internal/cage/guest-control.sh:125`、`internal/cage/guest-control.sh:137`、`internal/cage/guest-control.sh:150`、`internal/cage/guest-control.sh:183`、`internal/cage/guest-control.sh:188`、`internal/cage/guest-control.sh:200`。

### 离线验证与资产来源

| 验收项 | 本次实测 |
| --- | --- |
| Go 联编与全包测试 | Windows/amd64，Go 1.27.4。`go build -mod=readonly . ./cmd/... ./internal/...` 退出 0。指定范围按 `-count=1` 执行，加 `-json` 记录结果，**49 个包通过、8 个包无测试文件、0 失败**。顶层用例 1,580 通过、121 跳过。Git Bash 优先，TEMP、TMP、GOTMPDIR 指向 AppData 之外的无空格短目录，关闭 Go 模块、公网校验和 VCS 下载。三个模块的锁版本 `go mod verify` 全部通过。Linux/amd64 的同范围生产源码也交叉联编通过。 |
| 临时控制器与 Guest 资产 | `cage.exe verify-vm-assets`、`cage.exe verify-web-assets` 均退出 0。控制器报告目标提交及 `vcs.modified=false`。三个 gzip 的实际字节均存在于此控制器。Lima 的 127 个嵌入模板与当前 Git 内容逐一一致，其中 24 个模板文件链接按目标内容核验。 |
| UI | Node 24.13.0，原样 `npm --prefix ui test` **317/317 通过，0 跳过**。临时副本按锁离线安装依赖。PATH 中缺少 uv，直接用本机 Python 执行同一 noVNC 补丁，再执行仓库的 xterm 准备、Vite 和完整性校验。重建的 36 个实际文件与嵌入目录的文件名和 SHA-256 全部一致。 |
| Windows 原生壳 | `dotnet build desktop/windows/Cage.Windows.csproj -c Release -r win-x64 --no-restore -p:EnableWindowsTargeting=true -t:Rebuild` 退出 0，**0 警告、0 错误**。SDK 10.0.404。WebView2 1.0.4314.35 与 ILLink 10.0.15 的实际缓存包、NuGet 内容摘要和编译资产图均匹配锁文件。 |
| 额外检查 | 账号控制、权限和提供商传输三组 Python 用例共 18 通过、1 跳过。控制与中继 shell、云镜像脚本及打包 JS 语法检查通过。Linux 专属 sshd 和 FIFO 测试已编译，未在此 Windows 宿主运行。 |

三份 Guest 二进制均按正式打包参数从干净 `3ac5d8e0` 重建，以下 SHA-256 针对解压后的实际字节。 `scripts/build-windows.ps1:87`、`scripts/build-windows.ps1:107`。

| 程序 | SHA-256 | 提交证据 |
| --- | --- | --- |
| Lima guestagent · linux/amd64 | `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992` | 与干净 HEAD 重建逐字节相同。作为替换到 `third_party/lima` 的依赖命令构建，产物自身没有 VCS 标记。 |
| tailnet · linux/amd64 | `32dbdf45efa11c1a59e452138374320de05f8426b0d59f45cc2a409059565da3` | 重建一致，内嵌完整目标提交，`vcs.modified=false`。 |
| tailnet · linux/arm64 | `cd02fff453e72639e5651a4fa7bbd0424a14fd74f1aad1fd530147817e75eaa2` | 重建一致，内嵌完整目标提交，`vcs.modified=false`。 |

**SSH 与并发边界。** `internal/workbench` 的普通业务命令已集中到控制账号。其余直接使用工作账号的 SSH 调用包括用户显式 shell、浏览器的固定目标 `-W` 连接和宿主工具的 `-N` 转发。后两者不请求远程命令，宿主工具令牌另由控制通道写入。relay 的原始 SSH 请求禁用通配扩展，分词后重新验证固定格式。维护角色仅接受固定命令。三角色各有 root 管理的授权文件和选项，control 禁用转发。未在该参数分派中发现命令注入，也未在本轮事务路径确认锁序反转或永久句柄泄漏。测试夹具未发现生产启用入口。Lima、容器配置和云部署包清单均引用本次的控制脚本与中继程序。 `internal/workbench/browser_ssh.go:17`、`internal/workbench/host_tools.go:246`、`internal/workbench/host_tools.go:671`、`internal/cage/guest-control.sh:68`、`internal/cage/guest-control.sh:92`、`internal/cage/guest-control.sh:161`、`internal/cage/guest.go:273`、`internal/vm/lima.go:756`、`internal/containerenv/access.go:136`、`deploy/cloud/build-guest.sh:92`、`scripts/bundle-cloud-kit.mjs:49`。

### 独立的真机打包与部署验收

- [ ] 在真实 Debian 13 的 Lima 及容器上验证新装、旧环境冷启动、三角色的实际 `sshd -T`、真实 sudoers 和公钥轮换。让跨 UID 的长会话跨过 90 秒检查点，验证中继继续工作、关闭时回收。
- [ ] 使用最终提交生成三份 Guest 二进制、UI 资源与云部署包。若使用外部预制 `CAGE_CLOUD_KIT`，另核验包的来源、内含脚本和目标提交。 `scripts/bundle-cloud-kit.mjs:23`。
- [ ] 在 Windows 构建副本物化 26 个 Git 链接，准备 MSYS2 UCRT64、7-Zip、QEMU 源码及依赖、NSIS 和 WebView2 Runtime。运行 `build-windows.ps1`、`package-windows.ps1` 及安装自检，验证窗口生命周期、固件、并存安装和卸载。上述真机步骤未计入本轮源码阻断原因。 `scripts/build-windows.ps1:227`、`scripts/package-windows.ps1:63`、`scripts/test-windows-install.ps1:78`。

本轮没有公网请求，没有使用真实账号凭据。仓库内仅更新本报告，未修改业务源码、未创建 Git 提交。以下为 `c856908b` 归档的历史原文。

---

## 最终签字复审 · 6f40c197 · 2026-12-01

**[BLOCK] 暂缓源码放行。** Windows Go 和 C# 锁版本联编通过，UI 原样测试 317/317 通过。Go 全包首轮遇到一次 Windows 文件改名失败，按指定原命令完整复跑后为 0 失败。仍阻止签字的是 Guest 账号操作中可执行工作用户代码的路径，以及代理事务在部分写入失败后留下不一致状态。Windows 停用闸门的错误分类也有可重复的回归。

被审分支为 `security-hardening`，目标为 `6f40c197751618fd0935364732399b874a3fae3e`。从 `94abe5a0` 到 `afccb611` 只归档了上轮报告，报告 blob 为 `bee0a75a4df17a2f740091c646c3b6c7ca02cd29`。本次核对 `afccb611..6f40c197` 的 60 个变更路径及相关生产调用方。构建和资产比对均在写报告前、跟踪工作树干净时执行。以下源码行号指本次目标提交。

### 六项签字核对

| 上轮发现 | 本轮结论 | 已核实的生产行为与证据 |
| --- | --- | --- |
| 1 · 宿主工具授权与恢复 | **已闭合** | 原生写入同时检查调用来源、转发标记及原生证明。网关在使用自身凭据前检查，工作负载在写入处再检查。Agent 的命名操作和原始 POST 均拒绝恢复设置与安装 Tailscale。普通读取可继续，但不会因此启动远端插件同步。恢复作业继承当时有效的全部六项敏感值，在事务写偏好前再执行 `checkAgentPreferences`。直接写入拒绝及排队后撤权回归通过。 `internal/workbench/trusted_login.go:60`、`internal/workbench/remote_gateway.go:251`、`internal/workbench/remote_gateway.go:322`、`internal/workbench/agent_transport.go:89`、`internal/workbench/agent_transport.go:190`、`internal/workbench/host_tools_api.go:439`、`internal/workbench/server.go:1036`、`internal/workbench/runtime.go:763`。 |
| 2 · Linux Guest 控制启动链 | **部分闭合，仍有安全阻塞** | 共享探测、单次回退、通道安装和常规会话 PTY 已改用 `cage-control`。登录终端、默认账号检查和部分手机官方账号执行仍依赖工作用户启动文件或可写目录。详见下文。 `internal/workbench/guest_link.go:91`、`internal/workbench/guest_link.go:135`、`internal/workbench/cli_channel.go:118`、`internal/workbench/cli_channel.go:256`、`internal/workbench/terminal_service.go:494`。 |
| 3 · UI 会话续期 | **已闭合** | 同源原生续期、并发合并、连续 401、带 fragment 的旧答复均有原样通过的断言。旧答复在兑换或重放前被拒绝。独立重建的 36 个资源与工作树嵌入清单及实际文件逐一匹配。 `ui/src/api.js:24`、`ui/src/api.test.mjs:68`、`ui/src/api.test.mjs:122`、`ui/src/api.test.mjs:141`。 |
| 4 · 出口策略跨进程保存 | **旧写覆盖已修，发布后报错仍未闭合** | 生命周期锁内重读并比较完整预期配置，节点信封与主配置分别条件写入。主配置回滚比较本次发布的确切字节。过期进程和最后一步失败的既有用例均通过。来源库自身改名成功后报错，仍会跳过回滚。 `internal/workbench/proxy_exit_policy.go:43`、`internal/workbench/proxy_exit_policy.go:65`、`internal/cage/config_update.go:31`、`internal/cage/config_update.go:64`、`internal/workbench/proxy_policy_transaction_test.go:114`。 |
| 5 · CLI 重绑定与旧核心清退 | **常规失败和旧代际清退已修，仍有两条错误路径** | 来源库保存成功后，CLI 对枚举、同步、启动失败统一关闸并条件恢复，核心成功启动才返回成功。工作台清退在事务内重验文件身份和退役原因后才关闸、停核心。既有跨进程和关闸用例通过。来源库部分写入和 Windows 离线端点分类见下文。 `cmd/cage/proxy.go:83`、`cmd/cage/proxy.go:93`、`cmd/cage/proxy.go:116`、`internal/workbench/proxy.go:1024`、`internal/managedproxy/runtime_files.go:131`、`internal/workbench/proxy_migration_test.go:134`。 |
| 6 · Lima 首次密钥生成与核验 | **首次并发故障已闭合，损坏或锁定私钥的核验有保留** | 存在性检查、生成、公钥解析及配对比较均在目录锁内。8 个并发首次调用取得同一公钥，缺失、无效及取自另一密钥对的公钥均被拒绝，原私钥得以保留。在临时目录对上轮 vendored 文件逆应用旧 0061 再应用新 0061，得到的文件与 HEAD 逐字节相同。 `third_party/lima/pkg/sshutil/sshutil.go:304`、`third_party/lima/pkg/sshutil/sshutil.go:337`、`third_party/lima/pkg/sshutil/sshutil.go:357`、`internal/vm/control_identity_test.go:19`、`patches/lima/0061-keygen-in-config-directory.patch:76`。 |

### 仍影响放行的代码路径

**BLOCKER · 发现 2，受管登录和身份检查仍会执行工作用户选择的代码。**

- 工作台发起官方账号登录时建立 `claude-login` 终端。该类型属于受管终端，但只有建立了会话记录的 `claude` 类型使用控制账号 PTY。登录分支仍以工作账号发起 SSH，固定路径的账号助手启动前，工作账号的 zsh 已读取用户启动文件。默认账号的快照和用量查询即使从控制账号进入，还会显式执行交互式登录 Bash。 `internal/workbench/code_terminal_login.go:38`、`internal/workbench/host_cli_login.go:120`、`internal/workbench/terminal_service.go:400`、`internal/workbench/terminal_service.go:481`、`internal/workbench/terminal_service.go:497`、`internal/workbench/terminal_service.go:709`、`agent-vm.setup.sh:217`。
- 手机接续已使用固定 Python，但官方账号策略会再调用账号助手的普通 `run` 分支。该助手优先搜索工作用户的程序目录，只有带冻结交互标记的分支才强制选择系统 CLI。选择了账号专属节点时，中继的 SSH 启动也仍使用工作账号，其中 Windows 分支通过同一连接交付本地中继的认证令牌。这些路径使控制账号本身的目录保护无法覆盖整次操作。影响以客机工作用户能改动自己的文件为前提，本次没有使用真实账号或观察到凭据泄露。 `internal/workbench/mobile_cli_adopt.go:48`、`internal/workbench/mobile_cli_identity.py:434`、`internal/cage/claude-account.py:85`、`internal/cage/claude-account.py:2634`、`internal/cage/claude-account.py:2691`、`internal/workbench/account_network.go:298`、`internal/workbench/account_network.go:332`。
- 修复应按“是否处理受管账号或凭据”选择控制入口，覆盖登录、身份查询和接续。账号助手应按可信安装位置解析 CLI，所需用户配置作为受校验的数据读取。需转发的账号中继应有独立限权通道，并保留 Lima 控制密钥的转发限制。普通用户终端可继续加载自己的启动文件。

**MAJOR · 发现 4、5，来源库改名成功、目录同步失败时，两份记录会分裂。** `ReplacePrivate` 先原子替换，再同步父目录。若同步返回错误，密封层清除候选信封并返回错误，调用方尚未取得可用于条件恢复的候选版本。主配置的回滚对象已考虑这种“文件已发布但持久化未确认”的情况，来源库尚未作同等处理。 `internal/host/secret_file.go:146`、`internal/host/secret_file.go:200`、`internal/managedproxy/store.go:262`、`internal/cage/config_update.go:52`、`internal/workbench/proxy_exit_policy.go:65`、`cmd/cage/proxy.go:83`。

在临时 Profile 上用 Go overlay 仅令来源库的目录同步返回一次错误，实际保留了文件改名。**工作台**返回失败，来源库已经记录候选出口策略，主配置仍为旧策略。**CLI** 返回失败，核心未启动，来源库代际已变，主配置原字节未变，随后普通 `cage.Load` 失败。该注入覆盖 Unix 上可能发生的 I/O 错误，Windows 的 `SyncDir` 为无操作。应从存储层返回“是否已替换”和确切候选信封，持生命周期锁按候选摘要条件恢复，并区分回滚成功与持久化仍未确认。 `internal/durable/durable_unix.go:11`、`internal/durable/durable_windows.go:11`、`internal/workbench/proxy_exit_policy.go:82`、`cmd/cage/proxy.go:87`。

**MAJOR · 发现 5，Windows 误判已停止的闸门，使代理无法重绑定。** 在本机通过生产 `GateClient.Status` 分别访问从未创建的 Unix socket 路径，以及监听器关闭后保留名称的路径。两次底层均返回 Winsock **10061**，两次均未被识别为 `ErrGateOffline`。保留有效闸门记录的旧实例因此会被计作关闸失败，妨碍启动，也会影响对回滚结果的报告。应在 Windows 实现中识别拨号阶段的 `WSAECONNREFUSED`，保留对访问拒绝、鉴权失败和活动闸门异常的严格处理。 `internal/cage/gate_control.go:308`、`cmd/cage/proxy.go:104`、`cmd/cage/proxy.go:148`。

**MINOR · 发现 6，公钥字段一致不足以证明私钥可用。** 正常未加密密钥有配对检查。对于需要口令的 OpenSSH 私钥，代码取 `PassphraseMissingError.PublicKey`，这是未解锁容器的公开字段。本机以一对合法的临时加密密钥验证，底层解析报告需要口令，Lima 仍返回一条已接受的公钥。另经核对，本次锁定的 `x/crypto v0.58.0` 在解析 Ed25519 私钥时复制已有私钥表示，Go 1.27.4 的 `PrivateKey.Public()` 读取其中存储的公钥部分。现有比较不能排除种子损坏而公钥部分未变。该结论关乎密钥完整性与无人值守 SSH 可用性，没有观察到未授权登录。建议对可用 signer 执行一次本地签名验签，或对 Ed25519 从种子重新推导。需要解锁时应保留原文件并报告状态。锁内读取新引入的私钥文件也应限定普通文件及大小，避免特殊文件长时间占用目录锁。 `third_party/lima/pkg/sshutil/sshutil.go:341`、`third_party/lima/pkg/sshutil/sshutil.go:346`、`third_party/lima/pkg/sshutil/sshutil.go:353`、`internal/workbench/guest_link.go:78`、`go.mod:130`。

### 离线联编与资产来源

| 验收项 | 独立实测结果 |
| --- | --- |
| Go 主模块 | Go 1.27.4，Windows/amd64。`go build -mod=readonly . ./cmd/... ./internal/...` 退出 0。临时 `cage.exe` 的两项 `verify-vm-assets`、`verify-web-assets` 均退出 0，控制器构建信息含完整 HEAD 和 `vcs.modified=false`。主模块、tailnet、mobile/bindings 的原锁文件离线 `go mod verify` 均通过。 |
| Go 全包回归 | 首轮使用 `-json` 保留用例结果，48 个包通过、1 个包失败、8 个包无测试文件。`TestCacheConcurrentPublishCannotRecreateAReleasedReceipt` 的 Publish 分支在 Windows 改名时报 `Access is denied`。同一用例随即 10/10 通过。再按指定原命令 `go test -mod=readonly -count=1 . ./cmd/... ./internal/... ./www/support` 完整复跑，退出 0，**49 个包通过，8 个无测试文件，0 失败**。夹具和生产写入所在包相对上轮无改动，首次失败的占用者未确定。可复用仓内有界替换逻辑跟进，现有证据不能判定发生回执复活或永久句柄泄漏。 `internal/clipboardfiles/ownership_test.go:138`、`internal/clipboardfiles/ownership.go:186`、`internal/durable/durable_windows.go:16`。 |
| UI | Node 24.13.0，原样 `npm --prefix ui test` **317 通过、0 失败、0 跳过**。在临时副本以 `npm ci --offline` 按锁安装 103 个包。本机 PATH 缺少 uv，直接以本机 Python 运行仓库同一 noVNC 补丁，再执行 xterm 准备、Vite 8.3.5 和仓库完整性检查。两边 36 个实际文件逐一计算 SHA-256，文件名及摘要全部一致。 |
| C# 原生壳 | `dotnet build desktop/windows/Cage.Windows.csproj -c Release -r win-x64 --no-restore -p:EnableWindowsTargeting=true -t:Rebuild` 退出 0，**0 警告、0 错误**。SDK 10.0.404。NuGet 读取器核对了锁文件、编译资产图和缓存包内容，WebView2 1.0.4314.35、ILLink 10.0.15 均匹配。 |

三份 gzip 的原始字节均在此次生成的 `cage.exe` 中找到。下表为解压后二进制的 SHA-256。三项均按 Windows 构建脚本的参数，从干净的目标 HEAD 独立重建并逐字节匹配。 `scripts/build-windows.ps1:87`、`scripts/build-windows.ps1:107`。

| 嵌入程序 | SHA-256 | 嵌入程序自身的 `go version -m` |
| --- | --- | --- |
| Lima guestagent · linux/amd64 | `3432b29b173cbb81507ff15a0681ed5ededc540c6c42b438b64acb60b2a80992` | 显示 `github.com/lima-vm/lima/v2 v2.0.0 => ./third_party/lima`。按正式命令从主模块构建被替换的依赖命令，产物没有 `vcs.revision` 或 `vcs.modified` 字段。可签认其与干净 HEAD 的重建一致，不能签认该文件自带这两个字段。 |
| tailnet · linux/amd64 | `b91408911e347cb3c51ee3833d25b04fa84bb59f8dae0e7135c9937a8760cd16` | `vcs.revision=6f40c197751618fd0935364732399b874a3fae3e`，`vcs.modified=false`。 |
| tailnet · linux/arm64 | `ce92ac3a9ec3ba7bda78d49362b37b5878628b617b115bee7bbe6c99816f0d3a` | 同一完整提交，`vcs.modified=false`。 |

### 新代码的权限、锁序与验收边界

- **Guest 和云镜像。** 安装脚本逐级检查控制目录为 root 所有、组与其他用户不可写，在私有暂存目录发布登录器和 worker。系统账号的直接 sudo 规则只允许以选定工作用户运行固定 worker，规则经 `visudo` 校验。worker 使用清空的环境与不读取启动文件的 Bash。此授权仍继承工作 UID 自身的权限，云镜像给工作用户配置了 Guest 内的免密 sudo。Lima 注入从验证结果取算法与公钥数据，使用 shell 引用和 yq 字符串引用，附加 `restrict,pty`。真实 yq 回归验证了重复升级仅保留一个控制 provision，并保留其他 provision。 `internal/cage/guest-control.sh:14`、`internal/cage/guest-control.sh:38`、`internal/cage/guest-control.sh:46`、`internal/cage/guest-control.sh:58`、`internal/vm/lima.go:309`、`internal/vm/lima.go:757`、`internal/vm/control_identity_test.go:79`、`deploy/cloud/Dockerfile.guest:22`。
- **镜像一致性证据。** 控制器内嵌脚本与目标 Git blob 字节一致。Dockerfile、云镜像上下文和现场生成的部署包均引用同一脚本。容器运行时由引擎以 UID 0 配置两账号，向 root 管理的共用 SSH 文件写入宿主提供的公钥。容器用例实际检查了规则与密钥替换，sshd 重载和 host key 生成使用替身。独立控制通道用例运行了登录器和 worker，UID 切换与远端探测使用夹具；本机未在真实 Debian 镜像中验证 PAM、sudoers 或 sshd。显式选择的外部 `CAGE_CLOUD_KIT` 只核其随附摘要，未在此处绑定本次提交或脚本内容，预制包需另核来源。 `internal/containerenv/access.go:79`、`internal/containerenv/access.go:133`、`internal/workbench/guest_control_login_test.go:101`、`deploy/cloud/Dockerfile.guest:42`、`deploy/cloud/build-guest.sh:92`、`deploy/cloud/build-guest.sh:150`、`scripts/bundle-cloud-kit.mjs:23`、`scripts/bundle-cloud-kit.mjs:49`。
- **锁与生产开关。** 代理写入按生命周期锁、记录锁顺序执行，主配置回滚在同一配置锁下比较原字节及候选字节。本次检查的安全检查路径在保存出口策略前已释放 `safetyOp`，没有确认新增锁序反转。新增测试替身位于测试文件，代理核心和网卡选择函数在生产入口指向正式实现。增量中未发现供运行时启用的测试授权、TLS 跳过开关或新增公网联络目标。 `internal/cage/config_update.go:64`、`internal/workbench/safety.go:718`、`internal/workbench/safety.go:763`、`internal/workbench/proxy.go:1025`、`cmd/cage/proxy.go:19`。

### 源码修复后单列的真机打包清单

- [ ] 在最终干净提交重跑上述锁版本验收。用真实 Debian Guest 覆盖新装和既有 Lima/容器冷启动、受管登录、手机继承账号、专属节点中继以及密钥轮换，核对实际部署包与脚本来源。
- [ ] 在构建副本物化并自检 26 个 Git 链接，准备 MSYS2 UCRT64、7-Zip、NSIS、WebView2 Runtime 和已核验的第三方离线工件。
- [ ] 在交互式 Windows x64 桌面运行 `scripts/build-windows.ps1`、`scripts/package-windows.ps1` 和 `scripts/test-windows-install.ps1`，分别验 QEMU 与固件、工作台窗口启动和退出、加固版并存安装及卸载。本次签字裁决独立于这些尚未执行的打包步骤。 `scripts/build-windows.ps1:227`、`scripts/package-windows.ps1:63`、`scripts/test-windows-install.ps1:78`。

本次未发起公网请求，业务源码未改动，未创建 Git 提交。以下保留 `afccb611` 中的上轮报告原文及其历史章节。

---

## 最终增量复审 · 94abe5a0 · 2026-12-01

**[BLOCK] 源码暂缓放行。** 锁版本 Windows Go 联编、两项嵌入资产校验、Go 全包回归和 C# Release 重建均通过。独立重建的 36 个 UI 资源也逐一匹配。阻断来自宿主工具授权、Guest 探测启动链、代理跨进程一致性，以及仓库中仍然失败的两项 UI 会话续期回归。MSYS2 和 7-Zip 属于后续封装阶段，未计入本裁决。

被审分支为 `security-hardening`，HEAD 为 `94abe5a00934cf8e8c484e5120d82a1c4b4a2747`。相对 `56333d1c` 共有 130 个变更路径。`7a49cc2d` 仅归档上次报告，业务修复为 `9f27ac61` 和 `94abe5a0`。上次报告的 Git blob 为 `147ca05c37731489f2c558191e23e3fd9b2f0863`。本节行号指该 HEAD。全程使用本机源码、缓存和测试夹具，涉及网络协议的验证使用回环连接。

### 上次未决项的核验结果

| 项目 | 裁决 | 本次证据 |
| --- | --- | --- |
| B1 · Agent 权限 | 补丁入口已闭合，宿主工具授权仍开放 | `settings.patch` 从显式 schema 取可写字段，递归按键精确匹配。在持有 `s.op` 的作业内核对六项敏感值，写偏好时在 `s.mu` 下再核对。用户仍可主动选择五档模式，空值或非法既存值回到 `default`。本次缺口涉及宿主工具总开关、停用清单及其授权，直接的模式和启动命令补丁已被拒绝。见发现 1。 `internal/workbench/agent.go:555`、`internal/workbench/agent.go:625`、`internal/workbench/jobs.go:155`、`internal/workbench/runtime.go:772`、`internal/workbench/claude_permission.go:3`。 |
| 上轮新增 · 慢请求持锁 | 已闭合 | `saveSettings` 在等操作锁前完成 64 KiB、10 秒限额的读取和解码。作业执行时基于当时的设置重新合并、鉴权。真实回环连接读取超时及慢请求期间可获得操作锁的回归均通过。 `internal/workbench/settings_request.go:14`、`internal/workbench/settings_request.go:34`、`internal/workbench/settings_request.go:40`、`internal/workbench/server.go:977`、`internal/workbench/server.go:1003`。 |
| B3 · Guest Desktop archive | 已闭合 | 安装计划核对已审核插件内容摘要，从该快照取清单与 resolver。当前架构须有固定 SHA-256，resolver 报告的冲突摘要会被拒绝。root 从标准输入复制到私有临时文件，校验后在同一句柄上检查成员及链接再解包。setuid 仅授给清单指定的 `chrome-sandbox`，最后原子切换 `current`。 `internal/workbench/desktop_app_sources.go:53`、`internal/workbench/desktop_app_sources.go:81`、`internal/workbench/linux-app-install.sh:14`、`internal/workbench/linux-app-install.sh:211`、`internal/workbench/desktop_archive.py:39`、`internal/workbench/desktop_archive.py:106`、`internal/workbench/desktop_archive.py:138`。 |
| B4 · 云客机 services | 已闭合 | 独立进程以 `/bin/zsh -f` 进入，模板转入 `/bin/bash -p -se`，在首次包操作前建立自己的源、密钥及 lists 快照，用同一配置 update/install，退出时清理。工作台维护入口也先建立 Debian 快照。 `deploy/cloud/build-guest.sh:118`、`cmd/cage/main.go:768`、`internal/cage/guest.go:228`、`internal/cage/apt_source_policy.py:208`、`internal/cage/guest-setup.sh:3`、`internal/workbench/maintenance.go:436`。 |
| B5 · active/handoff | helper 替换已闭合，外层启动链仍开放 | 核心、终端辅助程序和提供商策略均来自版本目录，检查 root 所有权与写权限，使用绝对路径的隔离 Python。active/handoff 走同一策略，旧 HOME 缓存已退出选择路径。SSH 到该程序之间仍有用户控制的启动代码。见发现 2。 `internal/workbench/cli_channel.go:94`、`internal/workbench/cli_channel.go:198`、`internal/workbench/cli_channel.py:739`、`internal/workbench/cli_channel.py:753`。 |
| J1 · 插件文件及安装 | 上轮列出的文件读取与安装缺口已闭合 | Guest 打包与 resolver 均打开目录句柄，在已打开的普通文件上检查类型、大小并限长读取。归档同步发布前校验实际安装清单，草稿只接收 Guest，目录安装核验内嵌宿主插件，反向桥仍核对冻结描述符。宿主执行器从内嵌字节启动 `use-cage`。插件内容准入与发现 1 的操作者授权各自生效。 `internal/hostbridge/plugin_files.go:62`、`internal/workbench/host_tools_guest.go:83`、`internal/workbench/desktop_apps.go:96`、`internal/hostbridge/archive.go:230`、`internal/hostbridge/catalog.go:87`、`internal/workbench/plugin_drafts.go:669`、`internal/workbench/remote_plugin_bridge.go:381`、`internal/hostbridge/host_plugin_command.go:18`。 |
| J3 · 代理代际与回滚 | `applyProxy` 主路径已闭合，其他生产写入仍有缺口 | 在生命周期锁内 CAS 成功后才关闸、停核心。失败可按候选密文摘要恢复先前信封，经验证后逐字节重发。跨进程旧写、败方保持现有运行代际、精确密文恢复的既有用例通过。另见发现 4、5。 `internal/workbench/proxy.go:675`、`internal/workbench/proxy.go:683`、`internal/workbench/proxy.go:691`、`internal/workbench/proxy.go:699`、`internal/managedproxy/runtime_files.go:81`、`internal/host/secret_file.go:330`。 |
| B6 · 正式锁版本构建 | 已通过本次指定的 Go、资产及 C# 验收 | Windows 锁版本已实际联编。Vite 产物与 Go 嵌入内容一致，链接物化与撤销在真实本地副本完成。独立 UI 测试门槛仍有失败，见发现 3。 |

### 仍需修复的发现

1. **BLOCKER · 普通 Agent 可更改仅应由用户批准的宿主工具权限。** 专用设置入口区分 Agent 与原生窗口，但宿主工具管理入口使用的 `hasPluginControlView` 接受普通 Agent 证明。已认证、账户可用的本机 Agent 可以改变总开关、插件启停及已打开项目的长期命令授权。历史快照恢复也接受普通 Agent 调用。`settings.restore` 只继承当前模式、启动命令、中继及定位授权，随后把快照中的 `HostTools` 和 `HostPluginsOff` 随整份偏好写回。旧快照保留不同值时，用户后来撤回的工具开关可能恢复。两条路径均从源码确认，未操作真实主机授权。修复时对写授权的分支要求原生窗口证明并拒绝 Agent 发起者，在恢复作业内从当前记录继承全部六项，再将 `checkAgentPreferences` 交给最终写入检查。只读状态查询可以继续服务普通 Agent。证据见 `internal/workbench/agent.go:67`、`internal/workbench/agent.go:287`、`internal/workbench/trusted_login.go:33`、`internal/workbench/trusted_login.go:62`、`internal/workbench/host_tools_api.go:439`、`internal/workbench/host_tools_api.go:465`、`internal/workbench/host_tools_api.go:349`、`internal/workbench/server.go:1032`、`internal/workbench/runtime.go:644`、`internal/workbench/runtime.go:776`。

2. **BLOCKER · Linux Guest 会话探测在可信 helper 之前经过工作用户的 shell。** 基础环境把工作账号的默认 shell 设为 zsh，并在工作用户可写的启动文件中加载环境和执行初始化。共享探测通道以该账号的普通 SSH 远程命令启动 Python，单次回退也通过相同账号。外层 shell 已经开始执行时，内层才有机会清除环境或启用 `-I`。在工作用户能修改自身启动文件的威胁模型下，root 目录中的 helper 只能保证后半段的代码来源。实际回归验证了 helper 选择，本次未使用真实供应商凭据。应让身份探测和接续从无用户启动脚本的受控服务或专用控制账号进入，将共享连接及回退同时迁移，并保留用户自己的交互 shell。证据见 `internal/cli/setup.go:363`、`agent-vm.setup.sh:193`、`agent-vm.setup.sh:217`、`agent-vm.setup.sh:224`、`internal/workbench/guest_link.go:86`、`internal/workbench/guest_link.go:131`、`internal/workbench/cli_channel.go:241`、`internal/workbench/cli_channel.go:256`。

3. **BLOCKER（回归门槛）· 两项 UI 续期测试仍依赖已淘汰的票据交接。** 仓库原样 `npm test` 运行 316 项，314 通过、2 失败。两个夹具在原生刷新答复中返回含 fragment 的 URL，其中一个还要求网页再兑换一次。生产 JS 会拒绝这种答复；Windows 壳在返回干净 URL 前已自行安装会话。在临时副本仅把夹具改为模拟原生安装成功并返回干净 URL，两个用例均通过。应在仓库同步更新测试，继续断言并发只刷新一次、操作最多重试一次、连续 401 有界，以及含票据 URL 被拒绝。本次未观察到生产壳向网页交出票据。证据见 `ui/src/api.test.mjs:68`、`ui/src/api.test.mjs:103`、`ui/src/api.test.mjs:123`、`ui/src/api.js:32`、`ui/src/api.js:60`、`desktop/windows/MainWindow.cs:775`。

4. **MAJOR · 出口策略的双文件保存仍可覆盖其他进程已提交的代际。** `saveExitPolicyConfig` 先读取旧配置和节点，再写 `config.json`，之后才通过 `Store.Save` 加生命周期锁做 CAS。若另一个进程已在此间成功激活新代际，本次 CAS 会拒绝旧节点，但错误分支会把更早的完整 `config.json` 再次写回。结果可以是配置文件与已经生效的节点信封版本不一致，导致拒绝联网。应把重读、代际比较、节点和配置写入放在一次 `WithRuntimeTransaction` 内，失败时只撤销本事务已经发布的版本。设置、启动和安全检查均有生产调用。证据见 `internal/workbench/proxy_exit_policy.go:39`、`internal/workbench/proxy_exit_policy.go:51`、`internal/workbench/proxy_exit_policy.go:55`、`internal/managedproxy/store.go:243`、`internal/workbench/runtime.go:483`、`internal/workbench/runtime.go:757`、`internal/workbench/safety.go:762`。

5. **MAJOR · CLI 代理重绑定在启动核心前就可能留下已提交的新代际。** `proxy-start` 的前两个错误出口会恢复旧信封，成功写入配置后，枚举闸门失败、向活跃闸门同步失败或核心启动失败会直接返回。此时磁盘已记录新代际，却没有对应的运行成功保证。建议把核心启动成功设为提交点，在此之前的失败统一条件恢复旧信封及配置，保持受影响闸门关闭并标明恢复状态。工作台开机清退旧路线也应在同一锁内重验观察到的代际后再关相应的闸门，现有条件检查只保护停核心。证据见 `cmd/cage/proxy.go:68`、`cmd/cage/proxy.go:78`、`cmd/cage/proxy.go:84`、`cmd/cage/proxy.go:91`、`cmd/cage/proxy.go:97`、`internal/workbench/proxy.go:1017`、`internal/workbench/proxy.go:1022`、`internal/managedproxy/runtime_files.go:145`。

6. **MINOR · Lima 首次并发生成 SSH 身份会让部分调用失败。** 密钥存在性在目录锁外检查。先后获得锁的调用都可能进入生成分支，已有密钥会触发重复生成错误。用当前 vendored 包、真实本机 keygen 和空的临时 `LIMA_HOME` 发起 4 个并发首次读取，1 个成功、3 个报告密钥已存在，随后单独读取成功。当前增量正确修复了 MSYS 路径转换，这个锁边界在基线上已经存在。将密钥对的检查、按需生成和公钥读取放在同一目录锁内，遇到不完整密钥对时保留现有私钥并报告。证据见 `third_party/lima/pkg/sshutil/sshutil.go:299`、`third_party/lima/pkg/sshutil/sshutil.go:307`、`third_party/lima/pkg/sshutil/sshutil.go:321`、`third_party/lima/pkg/sshutil/sshutil.go:331`。

恢复作业可从当前记录一次性继承六项授权，并复用现有的写前检查。宿主工具专用写入口仍需单独修正操作者授权。

```go
s.mu.Lock()
current := s.preferences
s.mu.Unlock()
v.Preferences.ClaudePermissionMode = current.ClaudePermissionMode
v.Preferences.ClaudeTerminalCommand = current.ClaudeTerminalCommand
v.Preferences.MobileRelay = current.MobileRelay
v.Preferences.LocationIPInfoFallback = current.LocationIPInfoFallback
v.Preferences.HostTools = current.HostTools
v.Preferences.HostPluginsOff = current.HostPluginsOff
if err := s.applySettings(v, false, false, checkAgentPreferences); err != nil {
    return err
}
```

### 实际离线构建与回归

| 验收项 | 本次运行结果 |
| --- | --- |
| 锁版本 Go | Windows/amd64，`C:\Program Files\Go\bin\go.exe` 1.27.4。`go build -mod=readonly . ./cmd/... ./internal/...` 退出 0。临时 `cage.exe` 的 `go version -m` 报告目标完整提交及 `vcs.modified=false`，含 `x/sys v0.49.0` 和 `shellescape v1.6.1`。主模块、`tools/tailnet`、`mobile/bindings` 的 `go mod verify` 均通过。使用 `GOTOOLCHAIN=local`、`GOPROXY=off`、`GOSUMDB=off`、`GOVCS=*:off`，未替换依赖版本。 |
| Go 全包测试 | `go test -count=1 -json -mod=readonly . ./cmd/... ./internal/... ./www/support` **退出 0**。49 个包通过，另 8 个包无测试文件。按顶层用例计，1,558 通过、123 跳过、0 失败。含子测试的通过/跳过事件分别为 2,766/136。Git Bash 位于 System32 之前，TEMP、TMP、GOTMPDIR 使用 AppData 外的短路径。首轮选用含空格的目录，使部分 Bash 夹具和 Lima 路径检查失败，改用短路径后完整重跑。首次运行误生成的夹具文件经内容核对后已清理。 |
| 嵌入资产与子模块 | 临时 `cage.exe verify-vm-assets`、`cage.exe verify-web-assets` 均退出 0。按打包脚本参数重建的 Linux/amd64 Lima guestagent 与预热二进制 SHA-256 相同。两个预热 tailnet 的构建标记为 `9f27ac61`，与该提交在临时副本的重建逐字节一致。两笔修复之间 `tools/tailnet` 无差异，当前 HEAD 的 Linux/amd64、arm64 均另行构建通过，正式封装应纳入该 HEAD 的产物。`mobile/bindings` 的 Android/arm64 Go 包编译通过，此项不含 Android 安装包。 |
| UI 锁与测试 | 临时副本按 `ui/package-lock.json` 执行 `npm ci --offline`，安装 103 个包。Node 24.13.0。本机 PATH 缺少 `uv`，正式 `npm run build` 在 noVNC 准备步骤中退出。随后以本机 Python 直接运行同一份无第三方依赖的 noVNC 补丁，继续执行仓库的 xterm 准备、锁版本 Vite 和完整性检查。36 个资源的名称和 SHA-256 全部匹配本次 Go 嵌入版本。仓库原样测试仍有发现 3 的两项失败。 |
| Windows 原生壳 | `dotnet build desktop/windows/Cage.Windows.csproj -c Release -r win-x64 --no-restore -p:EnableWindowsTargeting=true` 退出 0，再以 `-t:Rebuild` 强制重编也是 **0 警告、0 错误**。SDK 10.0.404。用 SDK 自带 NuGet 读取器核验 WebView2 1.0.4314.35 和 ILLink 10.0.15 的包内容完整性及锁文件 `contentHash`。原生会话策略测试 `--session-policy-tests` 通过，覆盖入口、HTTP、WebSocket origin 和资源访问。 |
| 文件、脚本与测试隔离 | 临时本地 Git 副本中的 26 个占位符全部成功物化，`Assert-WindowsRepositoryLinks` 通过，`-Undo` 后副本干净。Python 归档 3/3、APT 5/5、权限与探测 7/7 通过，覆盖的是本地夹具。权限夹具的硬链接一度被受限进程拒绝，随后在本机权限下复跑通过。生产命令的 `go list -mod=readonly -deps ./cmd/...` 不含 `internal/testrelay` 或 `internal/testutil`。 |

**锁与测试钩子。** Windows 的 `MoveFileEx` 只对共享、锁定及访问错误进行约一秒的有界重试，写句柄在发布前关闭，检查读取允许 delete sharing。记录锁通过 `defer` 解锁并关闭。保存和恢复均先检查当前记录，DPAPI 解密、用途绑定及 HMAC 校验失败会中止写入，回滚还检查恢复信封并清除临时明文。未在新增路径确认互斥锁反序死锁或永久占用改名句柄。前述 J3 问题发生在锁范围以外的状态读写。测试中继只在显式调用 `testrelay.New(t, …)` 的测试进程注册夹具 CA，未见生产命令引入这个根或启用跳过校验。Windows 前置条件跳过变量的生产默认值为 false，赋真位于测试文件。新增和修改的生产代码中未发现另一个调试授权开关或新增公网目的地。证据见 `internal/durable/durable_windows.go:25`、`internal/host/secret_file.go:31`、`internal/host/secret_file.go:132`、`internal/host/record_lock_windows.go:26`、`internal/host/seal_windows.go:37`、`internal/testrelay/server.go:24`、`internal/mobilelink/relay_policy_test.go:18`、`internal/cli/setup.go:43`。

### 16 项历史风险在本次 HEAD 的适用情况

| 历史项 | 当前结论与证据 |
| --- | --- |
| H1 宿主更新 | 加固版 Go、C#、Swift、GTK、UI、npm 的既有禁用策略沿用，增量未改更新出口。Windows 安装共存仍待真机验。 `internal/appupdate/disabled.go:33`、`desktop/windows/AppUpdater.cs:17`、`desktop/Updates.swift:652`、`desktop/linux/cage-desktop.c:541`、`packaging/npm/launcher.mjs:76`。 |
| H2 宿主插件 | 内容与运行时白名单已闭合，操作者对宿主工具的授权仍有发现 1 的缺口。 `internal/hostbridge/host_plugin_command.go:48`、`internal/workbench/host_tools_api.go:439`。 |
| H3 Desktop APT 主钥 | 原主钥交接按当前提交闭合，单一主钥核对后从特权暂存区发布，服务步骤使用冻结密钥。 `internal/cage/repository-key.sh:30`、`internal/cage/apt_source_policy.py:139`。 |
| H4 客机文件触发宿主执行 | 既有受管路径以文件管理器定位项目。Windows 的 Shell 启动参数来自固定引用映射和系统设置，未见本轮新增接受客机文件名的宿主打开入口。 `internal/workbench/desktop_file_reveal_windows.go:55`、`internal/workbench/desktop_file_reveal_unix.go:16`、`desktop/windows/MainWindow.cs:670`。 |
| H5 Claude 跟随 latest | 现有精确版本 2.1.332 和三份 SHA-512 均保留，安装器按锁取件。本机 npm 内容缓存未命中这三个原包，未重算上游发布包。 `internal/cage/tool-versions.env:15`、`internal/cage/publish_claude.py:49`。 |
| H6 Guest 供应链 | 上轮列出的归档、APT 主钥和 services 分阶段安装缺口已闭合。Debian 系统钥匙环仍是发行版信任根。本次没有运行真实 Debian 包维护脚本。 `internal/cage/guest.go:231`、`internal/cage/apt_source_policy.py:208`、`internal/workbench/desktop_archive.py:138`。 |
| H7 权限模式 | 五档、默认询问、直接补丁及接续沿用可信模式的实现已核对。宿主工具授权与 Guest 启动前置条件见发现 1、2。 `internal/workbench/claude_permission.go:10`、`internal/workbench/agent.go:555`。 |
| H8 发布链可变输入 | 本机三模块和 UI/C# 锁版本结果已记录。发布工作流的可移动 Action 引用仍沿用历史结论，由发布流程补齐来源锁定。 `.github/workflows/release.yml:127`。 |
| H9 远程引导 | 默认官网安装入口继续输出静态计划，未见增量恢复宿主远程 shell 引导。 `www/public/install.sh:3`、`www/public/cage-install.sh:3`。 |
| M1 敏感数据落盘 | Windows 密封、损坏拒写及原信封恢复有实际回归支持。Unix 后端仍依赖文件权限提供保密，运行中的代理仍需读取私有配置。 `internal/host/seal_windows.go:19`、`internal/host/seal_unix.go:19`、`internal/host/secret_file.go:330`。 |
| M2 出口定位 | 原有定位开关在本次六字段检查内，恢复时继承当前授权。在线回退仍需显式开启。 `internal/workbench/agent.go:555`、`internal/workbench/server.go:1035`、`internal/exitpolicy/location.go:39`。 |
| M3 TLS 与明文提供商 | 节点和活动配置仍检查跳过校验标志，提供商快照在发凭据前检查协议。Linux Guest 探测的执行来源仍受发现 2 影响。 `internal/managedproxy/node_tls.go:28`、`internal/managedproxy/applied.go:31`、`internal/workbench/mobile_cli_identity.py:51`。 |
| M4 剪贴板与隐私 | 后台连续共享仍关闭，手动复制按上下文消费。原直连中继 IP 在 HEAD 的跟踪文件中仅命中四份历史审计材料。 `internal/workbench/shared_clipboard.go:340`、`ui/src/remote-input.js:477`、`internal/mobilelink/relay_policy_test.go:92`。 |
| M5 原生会话 | 原生会话策略测试通过，未见增量恢复外部浏览器兑换或跨端口放行。合法远程管道的对端身份仍沿用上轮 J6 边界。续期测试契约见发现 3。 `internal/workbench/session_exchange.go:8`、`internal/loopback/session.go:44`、`internal/workbench/remote_entry.go:83`。 |
| L1 官网统计 | 增量未重新引入统计脚本，沿用源码侧闭合结论。 `www/src/components/GoogleAnalytics.astro:1`。 |
| I1 外部二进制与镜像 | 已独立重建上列三份仓库可构建的 Guest 二进制。外部镜像及 Mihomo 的独立来源证明沿用历史待补状态。 `packaging/proxy-core.json:7`、`internal/vm/lima.go:455`。 |

### 源码修复后单独执行的 Windows 真机打包验收

- [ ] 在包含修复的干净构建副本重跑上述 Go、UI 和 C# 检查。设置 AppData 外、无空格的短临时路径，Git Bash 置于 System32 之前。记录最终 HEAD，并将该 HEAD 重建的 UI、Lima、amd64/arm64 tailnet 纳入封装。
- [ ] 对构建副本执行 `scripts/link-windows.ps1` 和 `Assert-WindowsRepositoryLinks`。备齐 MSYS2 UCRT64、支持所需格式的 7-Zip、NSIS、WebView2 Runtime、完整 UI 构建使用的 uv，以及锁定的 QEMU 源码和第三方压缩包。离线打包还需预置云工具包资源。 `scripts/build-qemu-windows.ps1:27`、`scripts/build-windows.ps1:43`、`scripts/build-windows.ps1:79`。
- [ ] 在有交互桌面的 Windows x64 机器使用独立 Profile 和输出目录运行 `scripts/build-windows.ps1`，再运行 `scripts/package-windows.ps1`。保留 QEMU/固件检查和 `Assert-WindowsWorkbench` 的结果，包括干净 URL 启动、续期、退出及临时控制器回收。 `scripts/windows-common.ps1:259`、`scripts/package-windows.ps1:63`。
- [ ] 用生成的 NSIS 包执行 `scripts/test-windows-install.ps1`，验证 `CageHardened` 的 D 盘及 LocalAppData 安装目录、注册表、旧版共存、卸载和用户数据保留。此次离线源码复审未运行整包构建、安装或卸载。 `packaging/windows/Cage.nsi:32`、`packaging/windows/Cage.nsi:278`、`scripts/test-windows-install.ps1:78`。

---

以下保留 `7a49cc2d` 归档的历史章节及各自的行号。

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
