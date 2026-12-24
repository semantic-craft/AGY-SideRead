# SideRead 开发宿主

## Overview

在本地浏览器中用 iframe 加载阅读面板。宿主页模拟桌面端消息，Node 服务把工具调用转给真实的 Go 子进程，便于单独排查 UI 与 MCP 服务的交互。

## Interface

- 从仓库根目录启动 `node ui/harness/host-server.mjs`。默认使用 `./bin/agy-sideread` 和系统分配的端口，可传 `--binary`、`--port`、`--html`、`--data-dir`、`--zotero-dir`。启动后读取标准输出的 `HARNESS_URL`。[host-server.mjs:parseCli] [host-server.mjs:main]
- `GET /` 加载宿主页，`GET /pane.html` 返回面板，`GET /health` 检查 HTTP 服务。面板内容在启动时从 `ui://sideread/pane.html` 读取，取不到时尝试读取磁盘 HTML。[host-server.mjs:main] [host-server.mjs:PANE_URI]
- 在宿主页等待 `await window.__sidereadHarness.ready` 后，可用 `setTheme` 切换主题、`openTarget` 打开书架或文档、`callTool` 调用工具，并从 `events` 查看交互记录。就绪信号来自面板的初始化通知，书籍可能仍在加载。[host.html:__sidereadHarness] [host.html:resolveReady]

## Invariants

- 服务只监听 `127.0.0.1`。`POST /rpc` 接收 `{name, arguments}`，请求体上限为 2 MiB，只转发 `open_sideread` 和以 `sideread_app_` 开头的工具。[host-server.mjs:main] [host-server.mjs:MAX_RPC_BODY_BYTES] [host-server.mjs:isAllowedTool]
- 宿主页只处理来自面板 iframe 的 JSON-RPC 消息。`ui/update-model-context`、`ui/message`、`ui/open-link` 只记录事件并返回空对象。验证实际对话和外链行为仍需使用真实宿主。[host.html:record] [host.html:postToFrame]

## Side Effects

- `tools/call` 经 stdio 调用子进程，可实际写入阅读数据。默认传入临时数据目录和不存在的 Zotero 路径。子进程继承环境，非空的 `AGY_SIDEREAD_DATA_DIR`、`AGY_SIDEREAD_ZOTERO_DIR`、`AGY_SIDEREAD_HTML_PATH` 会覆盖对应参数。[host-server.mjs:StdioMcpClient] [host-server.mjs:main] [cmd/agy-sideread/main.go:resolveConfig]
- 收到 `SIGINT` 或 `SIGTERM` 时关闭 HTTP 服务和子进程，仅清理宿主自行创建的临时目录。[host-server.mjs:shutdown] [host-server.mjs:cleanupTemp]

## Verification

在仓库根目录运行 `npm --prefix ui test`。联调前用 `./scripts/check` 构建面板与二进制，再启动开发宿主，打开输出的地址并检查 `events` 中的初始化和工具调用。完成后按 Ctrl+C 退出。
