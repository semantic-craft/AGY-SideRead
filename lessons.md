# 项目教训

实现、评审或验收前阅读相关条目；用户纠正、返工或漏验暴露可复用教训后补记。

### Zotero WAL 只读打开仍触碰 `-shm` mtime

**严禁直接对 `~/Zotero/zotero.sqlite` 建立 SQLite 连接；必须先按 `(mtime, size)` 复制 `zotero.sqlite`、`-wal` 与 `-shm` 到 `${PLUGIN_DATA}/zotero-cache/` 后再只读打开快照。**

- 标签：`#zotero #sqlite #边界`
- 起因与后果：阶段 1 用 `modernc.org/sqlite` 以 `file:.../zotero.sqlite?mode=ro&_pragma=query_only(ON)` 直连 WAL 模式 Zotero 原库，实测虽只读查询成功，但 `zotero.sqlite-shm` 的 `mtime` 仍被改写，存在与运行中 Zotero 桌面端争抢 WAL-index 风险。
- 修复与证据：`internal/zotero/snapshot.go` 实现原子快照复制与 `(mtime, size)` 变更校验；`internal/zotero/zotero_test.go` 回归断言原库 `zotero.sqlite`、`-wal`、`-shm` 三文件 `mtime` 零变化。
- 正确做法（Done right）：所有对外部活跃 WAL SQLite 的只读消费都经由私有临时快照副本读取。
- 验证点：运行 `go test -race -count=1 ./internal/zotero`，确认快照前后原库三文件 `mtime` 完全一致。
- 复发记录：Seen 1x (2026-12-03)；阶段 1 实测探针检出。

### Antigravity 插件 `mcp_config.json` 仅在 `args` 展开 `${PLUGIN_ROOT}`

**原生二进制 MCP Server 需通过 `"command": "/usr/bin/env"` 并将 `"${PLUGIN_ROOT}/bin/agy-sideread"` 放在 `args[0]`，不要把 `${PLUGIN_ROOT}` 写在 `command` 字段。**

- 标签：`#mcp-app #plugin #部署`
- 起因与后果：阶段 3 首次挂载 `~/.gemini/config/plugins/agy-sideread/mcp_config.json` 时把 `${PLUGIN_ROOT}/bin/agy-sideread` 写在 `command` 字段，经 `GetAllPlugins` RPC 查实 `command` 未被展开，导致服务未拉起、侧栏未出现入口。
- 修复与证据：改为 `"command": "/usr/bin/env"` + `"args": ["${PLUGIN_ROOT}/bin/agy-sideread", "--data-dir=${PLUGIN_DATA}"]` 并调用 `RefreshMcpServers` 后，`agy-sideread` 立即启动且左侧栏与侧栏 `+ -> Plugins` 均出现 `SideRead`。
- 正确做法（Done right）：凡依赖 `${PLUGIN_ROOT}` 的二进制入口均经 `/usr/bin/env`（或 `bash`）在 `args` 中展开。
- 验证点：调用 `GetAllPlugins` 核对 `args` 已展开为真实路径，并用 `pgrep -fl agy-sideread` 确认进程存活。
- 复发记录：Seen 1x (2026-12-03)；阶段 3 真实插件挂载检出。

### Antigravity 侧栏重载时过早落盘会覆盖已保存的 `blockId`

**首次恢复已保存进度时必须经 `requestAnimationFrame` + `ResizeObserver` 重试滚动定位，并在 `restoringProgrammatically` 或 `viewport.clientHeight <= 0` 期间禁止 `flush()` 覆盖 `reading_progress`。**

- 标签：`#mcp-app #验收 #进度持久化`
- 起因与后果：阶段 3 在真实 Antigravity 侧栏关闭再重开 `SideRead` 时，虽然正确恢复到了 `ch011`，但同步 `restore()` 运行过早且 400ms 后无条件 `flush()` 把库里的 `b48 (86.6%)` 覆盖回了 `b0 (83.3%)`；独立浏览器 mock 测试未复现此真实宿主时序。
- 修复与证据：`ui/src/reader.ts` 增加 `scheduleRestore`（双 rAF）与 `ResizeObserver` 监听，并对初始恢复与 `restoringProgrammatically` 加写保护。
- 正确做法（Done right）：所有 MCP App 侧栏持久化状态必须在真实 Antigravity 侧栏执行“关闭 Tab -> 重开 Tab -> 查 SQLite”端到端实测。
- 验证点：在真实 Antigravity 侧栏滚动到章内中段后关闭并重开 `SideRead` 标签页，核对视觉位置与 `sideread.sqlite` 中 `block_id` 一致。
- 复发记录：Seen 1x (2026-12-03)；阶段 3 `cua-driver` 实机重载测试检出。

### `<dialog showModal()>` 内触发 `execCommand('copy')` 回退不能把 `<textarea>` 挂在 `document.body`

**当剪贴板 API 不可用而回退到隐藏 `<textarea>` + `document.execCommand('copy')` 时，必须把临时 `<textarea>` 挂载到 `document.querySelector('dialog[open]') ?? document.body`，否则打开模态抽屉时 `body` 下节点处于 `inert` 状态无法获得焦点导致复制失败。**

- 标签：`#ui #dialog #剪贴板`
- 起因与后果：V1.1 在高亮抽屉（原生 `<dialog showModal()>`）新增「复制全部 MD」按钮时，Chromium 360px 渲染复验检出剪贴板 API 被拒绝后原 `copyFallback` 挂到 `document.body` 的 `<textarea>` 无法选中文本。
- 修复与证据：`ui/src/reader.ts` 将 `copyFallback` 容器改为 `document.querySelector('dialog[open]') ?? document.body`，并在严格 CSP + 真实用户手势点击下实测通过。
- 正确做法（Done right）：凡在模态 `<dialog>` 内可能调用的 DOM 焦点回退（剪贴板、隐藏输入框）均挂入当前打开的 `<dialog>` 容器。
- 验证点：打开高亮抽屉后通过真实鼠标点击触发「复制全部 MD」，确认按钮切换为 `已复制` 且无错误横幅。
- 复发记录：Seen 1x (2026-12-03)；V1.1 渲染复验检出。
