# 官网使用答疑

访客从首页或使用手册进入 `/ask/`。对话历史保存在本机浏览器。答疑服务仅处理当轮问题；用户在本轮主动开启联网后，服务可用该问题检索 Microsoft Learn 和中文维基百科。

## 更新规则

生产服务每次接受提问时读取 `/opt/cage-support/rules.md`。可以在本机编辑 Markdown，然后用以下命令应用。临时文件和目标文件位于同一目录，替换完成后下一次提问就会使用新规则。

```sh
ssh token-link-server 'set -eu; tmp=$(mktemp /opt/cage-support/rules.XXXXXX); cat > "$tmp"; chmod 644 "$tmp"; mv "$tmp" /opt/cage-support/rules.md' < 官网答疑规则.md
```

## 更新程序和知识库

在仓库根目录执行以下命令。将生成的程序、语料及其提交标识同步到服务器的 `/opt/cage-support/`，再重启 `cage-support.service`。语料取自指定提交，包含使用手册和应用源码。源码引用指向该提交的具体行。访客询问实现细节时，服务会将产品用语转换为代码检索词，优先匹配问题中点名的函数或配置项，并读取相邻代码段，以覆盖跨段的分支和返回值。

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o /tmp/server ./www/support
bash www/support/build-corpus.sh origin/main /tmp/corpus.tar.gz
```

首次安装时创建空的 `/opt/cage-support/rules.md`，并将 `TOKEN_LINK_API_KEY` 写入仅 root 可读的 `/etc/cage-support/model.env`。服务调用 `api.token-link.shop` 的 `deepseek-flash`。将同目录的 systemd 单元安装到 `/etc/systemd/system/`。

官网发送提问或确认发布 Issue 时，在正式页面取得专用的 Turnstile 票据。答疑服务通过本机 18156 端口的验证服务核对域名、操作和票据使用状态，通过后才执行请求。浏览器仅能读取公开的站点配置。外部代理只向公众开放答疑和客服页面路由，验证服务的 `/local/` 路径保留给本机进程。

HTTPS 入口 `https://token-link.shop/cage-support/ask` 将该路径改写为 `/ask` 并转发至 `127.0.0.1:18152`。代理必须用连接对端 IP 覆盖 `X-Real-IP`。服务每个来源 IP 每小时接受 20 次请求，全部访客每天合计 600 次，同时处理 5 个问题。计数以 UTC 整点和自然日为界，服务重启会重置计数。

## 现有知识库与 Issue

严格版可引用已审核的知识库条目。新访客问题只用于当轮答复，服务端忽略旧客户端携带的学习标志、历史、截图和日志，也不会启动旧版飞书问题投递任务。部署时保留已有知识目录。

访客要求反馈时，助手根据已知信息整理草稿。访客编辑并确认后，项目机器人向 Lee-xeo/Claude-Cage 创建公开 Issue，页面显示编号和链接。待确认草稿 24 小时内有效。每个来源 IP 每个 UTC 自然日最多代发 3 条，全站合计 25 条。服务使用本地提交记录处理重复点击和结果不明的重试。

GitHub App 只需安装到上述仓库，配置 Issues 读写权限。将含数值字段 `id` 和 PEM 字符串字段 `pem` 的 `github-app.json` 放在服务的工作目录，由 root 拥有并允许服务组读取（0640）。短期安装令牌只申请此仓库的 Issues 权限。提交记录保存在知识库同级的 `issue-drafts/`。
