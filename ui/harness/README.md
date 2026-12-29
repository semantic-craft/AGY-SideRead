# SideRead 开发宿主

## Overview

在本地浏览器中用 iframe 加载阅读面板。宿主页模拟桌面端消息，Node 服务把工具调用转给真实的 Go 子进程，便于单独排查 UI 与 MCP 服务的交互。

## 验收 AGY 插件

运行 `./scripts/check` 会临时安装插件，通过本地宿主启动阅读器，检查 AGY 的 `aux_pane` 和 `global` 入口，并逐字节核对返回的面板与本次构建。要交互检查已有安装或发布包，可任选一条命令，在浏览器打开输出的 `HARNESS_URL`，完成后按 Ctrl+C。

```sh
node ui/harness/host-server.mjs --agy-plugin "$HOME/.gemini/config/plugins/agy-sideread"
node ui/harness/host-server.mjs --agy-plugin dist/release/plugins/agy
```

仅使用可信的插件目录。`--agy-plugin` 根据 `mcp_config.json` 选择安装版的 `bin/agy-sideread` 或发布包的 `scripts/reader`。阅读器使用临时数据目录和空书库，不继承用户的路径覆盖或检索程序。面板只能来自插件。此模式不能与 `--binary`、`--html`、`--data-dir`、`--zotero-dir` 合用。

自动验收不启动 Antigravity。用临时 `HOME`、`CFFIXED_USER_HOME` 或全新桌面配置启动它，可能在同步其他插件登录信息时弹出钥匙串对话框。桌面专属交互需在已有登录会话中另行验证。

## Interface

- 从仓库根目录启动 `node ui/harness/host-server.mjs`。默认使用 `./bin/agy-sideread` 和系统分配的端口，可传 `--binary`、`--port`、`--html`、`--data-dir`、`--zotero-dir`。启动后读取标准输出的 `HARNESS_URL`。[host-server.mjs:parseCli] [host-server.mjs:main]
- `GET /` 加载宿主页，`GET /pane.html` 返回面板，`GET /health` 检查 HTTP 服务。普通开发模式下，面板内容在启动时从 `ui://sideread/pane.html` 读取，取不到时尝试读取磁盘 HTML。[host-server.mjs:main] [host-server.mjs:PANE_URI]
- 在宿主页等待 `await window.__sidereadHarness.ready` 后，可用 `setTheme` 切换主题、`openTarget` 打开书架或文档、`callTool` 调用工具，并从 `events` 查看交互记录。就绪信号来自面板的初始化通知，书籍可能仍在加载。[host.html:__sidereadHarness] [host.html:resolveReady]

## Invariants

- 服务只监听 `127.0.0.1`。`POST /rpc` 接收 `{name, arguments}`，请求体上限为 2 MiB，只转发 `open_sideread` 和以 `sideread_app_` 开头的工具。[host-server.mjs:main] [host-server.mjs:MAX_RPC_BODY_BYTES] [host-server.mjs:isAllowedTool]
- 宿主页只处理来自面板 iframe 的 JSON-RPC 消息。`ui/update-model-context`、`ui/message`、`ui/open-link` 只记录事件并返回空对象。验证实际对话和外链行为仍需使用真实宿主。[host.html:record] [host.html:postToFrame]

## Side Effects

- `tools/call` 经 stdio 调用子进程，可实际写入阅读数据。默认传入临时数据目录和不存在的 Zotero 路径。普通开发模式下子进程继承环境，非空的 `AGY_SIDEREAD_DATA_DIR`、`AGY_SIDEREAD_ZOTERO_DIR`、`AGY_SIDEREAD_HTML_PATH` 会覆盖对应参数。[host-server.mjs:StdioMcpClient] [host-server.mjs:main] [cmd/agy-sideread/main.go:resolveConfig]
- 收到 `SIGINT` 或 `SIGTERM` 时关闭 HTTP 服务和子进程，仅清理宿主自行创建的临时目录。[host-server.mjs:shutdown] [host-server.mjs:cleanupTemp]

## Verification

在仓库根目录运行 `npm --prefix ui test`。联调前用 `./scripts/check` 构建面板与二进制，再启动开发宿主，打开输出的地址并检查 `events` 中的初始化和工具调用。完成后按 Ctrl+C 退出。

## 键盘与工作区回归

先构建阅读器和内嵌页面。在安装了 Python Playwright 和 Chromium 的环境中，从仓库根目录执行 `python3 ui/harness/check_workspace.py`。使用其他 Chromium 可设置 `CHROMIUM_PATH`。该测试使用合成 Markdown、临时数据目录和真实 Go 进程，退出时关闭浏览器和开发宿主。它不读取个人书库，也不代替桌面端验证。

测试脚本均从仓库根目录运行。除延迟回包测试外，先用 `./scripts/check` 构建 Go 阅读器和页面。

| 命令 | 验证范围 |
| --- | --- |
| `python3 -B ui/harness/check_workspace.py` | 抽屉、搜索、字体、分隔条、选区和浮卡焦点 |
| `python3 -B ui/harness/check_workbench_order.py` | 延迟回包期间的编排台编辑，使用模拟保存回调 |
| `python3 -B ui/harness/check_order_readback.py` | 键盘和拖放排序、取消、移组、解散和重载 |
| `python3 -B ui/harness/check_panel.py` | 原面板调用、显式配对、去重、双面板隔离、删除确认和撤销 |
| `python3 -B ui/harness/check_pdf_controls.py` | 合成 PDF 的模式、缩放、原版与重排选文、高亮恢复 |

`requestPanel(method, params)` 向面板发送宿主请求。仅在显式传入 `--workspace-test` 时允许额外转发 `sideread_act` 的 `workspace` 指令。请仅对隔离测试库启用这个选项。
