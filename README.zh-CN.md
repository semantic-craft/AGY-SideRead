<div align="center">
  <img src="./assets/logo.svg" width="96" height="96" alt="AGY-SideRead 图标" />
  <h1>AGY-SideRead</h1>
  <p><strong>本地优先的 Antigravity MCP App 侧栏主动阅读器，统一支持 Zotero EPUB、Zotero 与本地 PDF 以及本地 Markdown。</strong></p>
  <p>在对话侧旁精读专著、论文与技术文档，跨段多锚点标注，钉住悬浮摘录卡，折叠对照上下文，并将卡片提纲直接附入对话。</p>

  <p>
    <a href="./README.md">English</a> | <strong>简体中文</strong>
  </p>

  <p>
    <a href="./LICENSE"><img src="https://img.shields.io/badge/license-MIT-b45309.svg" alt="License: MIT" /></a>
    <img src="https://img.shields.io/badge/Antigravity-MCP%20App-575047.svg" alt="Antigravity MCP App" />
    <img src="https://img.shields.io/badge/Go-1.27%2B-00ADD8.svg" alt="Go 1.27+" />
    <img src="https://img.shields.io/badge/runtime-%E5%8D%95%E4%BA%8C%E8%BF%9B%E5%88%B6%20%C2%B7%20%E6%9C%AC%E5%9C%B0%E4%BC%98%E5%85%88-2f6f4e.svg" alt="单二进制 · 本地优先" />
  </p>
</div>

**Codex 桌面版** · [安装 SideRead 与配置可选的 PDF 混合检索](codex/README.md)。手动提交混合检索时会向嵌入服务发送问题。下文的离线说明适用于 Antigravity 包。

> [!NOTE]
> AGY-SideRead 是独立维护的开源社区插件，与 Google、Antigravity 或 Zotero 官方无隶属关系。

## 界面预览

<table>
  <tr>
    <td align="center" width="33%">
      <img src="./docs/assets/preview-shelf.png" alt="SideRead Zotero 书架、集合筛选与多版本隔离" />
      <br />
      <sub><strong>书架与多格式书库</strong><br />Zotero 只读 WAL 快照、EPUB 与 PDF 筛选、续读卡与多版本标签。</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/preview-footnote.png" alt="SideRead 正文精读、原生 CSS 高亮与脚注原地预览卡" />
      <br />
      <sub><strong>精读与脚注预览</strong><br />原生 <code>CSS.highlights</code> 划线、脚注就地弹卡钉住与引文附入对话。</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/preview-dark-drawer.png" alt="SideRead 深色模式抽屉与整书 Markdown 汇总导出" />
      <br />
      <sub><strong>深色模式与卡片提纲</strong><br />跟随宿主主题、卡片分组排序与结构化 Markdown 提纲导出。</sub>
    </td>
  </tr>
</table>

<sub>以上预览截图均使用合成示例书目与元数据生成。</sub>

## 为什么做 SideRead

在 Antigravity 里一边精读学术论文、长篇专著或项目设计文档，一边与左侧助手推演讨论时，频繁切换外部阅读器和手工复制引文会打断阅读线索。AGY-SideRead 编译为零 CGO 的单一 Go 二进制文件，同时挂载到 Antigravity 右侧辅栏 `aux_pane` 与全局侧栏 `global`。

- **绝不锁死桌面版 Zotero。** 服务端按文件修改时间与字节大小缓存原子私有 WAL 快照来读取 `zotero.sqlite`，全程只读打开，不写入也不占用桌面端数据库锁。Zotero PDF 既有的高亮、笔记与框选截图会经 `itemAnnotations` 只读投影为卡片，需要改写时可一键克隆为本地卡片。
- **内置纯 Go 底座 + 可选 `darkline` 双擎 PDF 管线。** EPUB 由 `readium/go-toolkit` 解析，GFM Markdown 由 `yuin/goldmark` 解析；PDF 默认由基于 WebAssembly 的 `klippa-app/go-pdfium`（`builtin`）在零 CGO 下开箱运行，内置全书字号抽样与重复页眉页脚剥离、TeX/CJK 词边界重建、双栏阅读顺序以及标题/列表/代码块/表格/脚注/插图结构化。当本机检测到可选 `darkline` CLI 时，自动升级为 `reader.flow/1` 6 页窗口化流式重排（固定版式页无缝回退 PDFium），并对无文本层扫描件自动执行离线 OCR（优先调用 `darkline ocr --force`，macOS 无 `darkline` 时自动调用 Apple `Vision` 并持久化至 SQLite）。
- **遵循 Antigravity 严格 CSP。** 前端打包为单文件并通过 `//go:embed` 内嵌为 `pane.html`，无嵌套 `<iframe>`，不监听本地 HTTP 或 WebSocket 端口，页面配图与 PDF 截图按需编码为有界 `data:` URI，全部读写经 `visibility: ["app"]` 工具完成。

## 主动阅读四大支柱

SideRead 围绕深度文献研读的四个核心动作构建交互机制：

- **标注。** 正文基于原生 `CSS.highlights` 渲染琥珀、浅绿、天蓝、玫瑰四色划线，不破坏正文 DOM，并在 PDF 原版页配合逐行精细文本层（`.pdf-text-line`）以及重排升级后的引文上下文自动重定位。阅读器支持跨段落选区锚定，支持在 PDF 原版页视图（含保护彩色图表与照片不反相的 Oklab 语义级深色模式，以及 `130%`/`160%` 缩放按需加载的高分视口瓦片）与流式重排视图间一键切换，支持按住 `Alt` 或开启框选模式截取图表与公式区域，并将同一论点下的多处文本段、PDF 框选区域乃至跨书段落关联到同一张卡片上。
- **提取。** 选中文本、框选 PDF 图表或新建写作卡时，可将内容钉到阅读区顶层的悬浮卡片层。每张悬浮卡均支持拖拽移动、缩放尺寸、通过 `Alt+Space` 快捷键最小化到右上角停靠栏以及开启跨书钉住，切换文献后仍可在顶层对照撰写综合笔记。
- **导航。** 底栏提供 3 个折角书签槽位，单击记录当前页码或章节、段落偏移比例以及当时的正文折叠状态，再次单击即可跳回并恢复当时的折叠现场。在 PDF 原版页与流式重排视图间切换时会自动重定位当前阅读段落并亮起 2 秒左侧着陆标记（`data-sr-landed="1"`）。阅读器同时内置 `Cmd/Ctrl+F` 页内高亮查找、20 步显式跳转返回栈以及支持一键钉住为顶层卡片的章内与跨章脚注预览卡。
- **编排。** 流式正文支持一维手动段落折叠、多锚点「并排原处」中间段自动折叠，以及保留 0、1 或 2 段上下文的「仅看标注」压缩视图。卡片编排台通过 `@container` 容器查询自适应布局，在宽度不少于 `860px` 的宽屏下默认展开为左右可拖拽分栏，在窄侧栏下切换为底部非模态抽屉托盘，支持创建可选标题的卡片组、拖拽或键盘上下移动排序，并可将分组提纲复制或直接附入 AI 对话上下文。

## 快速安装

环境要求包括 Go `1.27+` 用于编译二进制文件；仅修改 `ui/` 前端源码时才需要 Node.js。

### 方式一：让 Antigravity 自动安装

把下面这段话发给 Antigravity：

```text
请帮我安装 Antigravity 插件 https://github.com/semantic-craft/AGY-SideRead ，克隆仓库后运行 ./scripts/install，校验插件清单后告诉我何时刷新 MCP 服务。
```

### 方式二：终端一键安装

```bash
git clone https://github.com/semantic-craft/AGY-SideRead.git
cd AGY-SideRead
./scripts/install
```

安装完成后重启 Antigravity 或刷新 MCP 服务，在侧边栏打开 **Plugins / SideRead**，或直接对助手说「在右侧边栏打开我的 SideRead 书架」。

<details>
<summary>安装预览、卸载与插件目录结构</summary>

- 预览安装路径与产物而不写入磁盘：
  ```bash
  ./scripts/install --dry-run
  ```
- 安装到自定义插件目录：
  ```bash
  AGY_PLUGIN_DIR=/path/to/plugins/agy-sideread ./scripts/install
  ```
- 按需将 CLI 软链到 `~/.local/bin/agy-sideread`（可通过 `AGY_CLI_BIN_DIR` 自定义目录）：
  ```bash
  ./scripts/install --link-cli
  ```
- 卸载插件并保留 `~/.gemini/antigravity/plugin_data/agy-sideread` 中的阅读进度、折叠状态与卡片数据（若 CLI 软链指向该插件二进制也会一并清理）：
  ```bash
  ./scripts/install --uninstall
  ```
- 安装到 `~/.gemini/config/plugins/agy-sideread` 后的文件布局：
  - `plugin.json`
  - `mcp_config.json`，通过 `/usr/bin/env` 启动，使宿主正确展开 `args` 中的 `${PLUGIN_ROOT}` 与 `${PLUGIN_DATA}`
  - `assets/logo.svg`
  - `skills/sideread-recommend/SKILL.md`
  - `bin/agy-sideread`

</details>

## 架构与安全边界

```mermaid
flowchart LR
  Host["Antigravity 宿主 (aux_pane 与 global)"]
  UI["内嵌单文件 pane.html (@modelcontextprotocol/ext-apps)"]
  MCP["agy-sideread (零 CGO 单二进制 stdio MCP)"]
  Zotero["Zotero 数据目录 (私有 WAL 快照与 itemAnnotations)"]
  PDF["WASM PDFium + 可选 darkline CLI / Vision OCR / Readium EPUB / Goldmark MD"]
  Store["${PLUGIN_DATA}/sideread.sqlite (进度 / 多锚点卡片 / 阅读态 / OCR 缓存 / FTS5)"]

  Host <-->|"MCP App 桥接"| UI
  UI <-->|"app-only 工具 (15)"| MCP
  Host <-->|"模型可见工具 (6)"| MCP
  MCP -->|"原子拷贝与只读查询"| Zotero
  MCP -->|"版面解析与区域裁剪"| PDF
  MCP <--> Store
```

### 目录结构

| 模块 | 路径 | 职责 |
| :--- | :--- | :--- |
| CLI 与启动入口 | [`cmd/agy-sideread`](./cmd/agy-sideread) | 参数与环境变量解析、GUI 宿主最小 `PATH` 工具目录自动补全、结构化 `--json` CLI 子命令、stdio MCP 生命周期与信号退出清理。 |
| Zotero 读取器 | [`internal/zotero`](./internal/zotero) | 私有 WAL 快照复制、EPUB 与 PDF 附件索引、集合树、`itemAnnotations` 只读读取。 |
| EPUB 管线 | [`internal/epub`](./internal/epub) | LRU 书籍缓存、HTML 与 XSS 清洗、确定性 `data-block-id` 注入、脚注识别与配图压缩。 |
| PDF 管线 | [`internal/pdf`](./internal/pdf) | 纯 Go WASM PDFium 实例池 + 可选 `darkline` `reader.flow/1` 双擎适配、离线 OCR（`darkline` / macOS Vision）、Oklab 语义深色渲染、缩放高分瓦片与行级坐标。 |
| Markdown 管线 | [`internal/markdown`](./internal/markdown) | Frontmatter 与 GFM 渲染、统一章节与目录树模型、`~/` 路径展开。 |
| 持久化与检索 | [`internal/store`](./internal/store) | 纯 Go `modernc.org/sqlite` WAL 数据库（schema v2），存储进度、多锚点卡片、折叠与书签状态、封面、`pdf_ocr_cache` 与按活跃 PDF 引擎隔离指纹的 FTS5 索引。 |
| MCP 服务层 | [`internal/mcpapp`](./internal/mcpapp) | Go MCP SDK 服务端、内嵌 `pane.html`、6 个模型可见工具、15 个 app-only 工具、标量参数宽松转型、`UntrustedDocumentBanner` 防注入信封、`--allowed-roots` 路径策略与两步 `confirmToken` 门禁。 |
| 前端界面 | [`ui/`](./ui) | TypeScript 与 Vite 构建的单文件前端，包含阅读器、PDF 双模视图（逐行文本层、Oklab 深色联动、高分视口瓦片与 2s 落点标记）、顶层悬浮卡与响应式编排台。 |

### 安全与隐私保证

- **本地离线运行。** 插件不发起任何外网连接，不包含遥测统计或云端同步，前端源码由架构测试静态扫描禁止 `fetch`、`WebSocket` 与浏览器临时存储。
- **默认严格 CSP。** 界面不使用嵌套 `<iframe>`，不加载外部样式表、字体或远程图片，文档配图及 PDF 整页、高分瓦片与裁剪区域在服务端编码为有界 JPEG/PNG `data:` URI。
- **Zotero 只读保护。** `internal/zotero/snapshot.go` 将 `zotero.sqlite`（及活跃 `-wal`/`-shm`）原子拷贝至 `${PLUGIN_DATA}/zotero-cache/` 私有快照目录（自动清理死进程孤儿快照），并以 `mode=ro` 与 `_pragma=query_only(ON)` 只读打开；由 `zotero_test.go` 校验运行中的源库文件零改动。
- **载荷预算与清洗。** 服务端剥离脚本、表单、事件属性与不安全协议；单张卡片上限 32 KiB，阅读器状态上限 64 KiB，单次 MCP 响应控制在 1 MiB 以内并自动分页。

## MCP 工具接口

AGY-SideRead 向模型暴露 **6 个模型可见工具**（控制工具列表上下文开销），同时为内嵌侧栏前端提供 **15 个 app-only 工具**。模型可见文档读取结果自动前置 `UntrustedDocumentBanner` 并附带 `_meta.untrustedContent: true`（引文与卡片提纲同时转义代码围栏与 Unicode 行分隔符），且预校验入参中间件支持对字符串化标量数字与布尔值（`"1"`、`"true"`、`"yes"`）做宽松自动转型。删除本地卡片（`sideread_act(action="delete_card")`）强制走两步确认门禁：首次不带 `confirmToken` 调用时不会修改 SQLite，只返回 `status: "confirmation_required"`、120 秒一次性 `cfm1.*` 令牌及 `impactSummary`；携带该令牌再次调用才执行永久删除。Zotero 只读标注（`zotero-ann:*`）一律拒绝修改与删除。

<details>
<summary>查看全部 21 个 MCP 工具：6 个模型可见工具与 15 个 app-only 工具</summary>

### 模型可见工具

| 工具名 | 作用 |
| :--- | :--- |
| `open_sideread` | 在侧栏打开 SideRead 书架，或定位到指定 Zotero EPUB/PDF、本地 PDF/Markdown、章节页码或搜索词。 |
| `sideread_list_library` | 检索 Zotero EPUB 与 PDF 馆藏以及最近打开的本地 PDF 或 Markdown 文档。 |
| `sideread_get_reading_context` | 读取当前在读书目的元数据、阅读进度、周边正文摘录以及可选标注内容。 |
| `sideread_set_recommendations` | 在 SideRead 书架顶置项目相关的 Zotero 与外部阅读推荐，或清空推荐。 |
| `sideread_query` | 深度领域只读查询：支持 `snapshot`（<= 64 KiB 摘要，PDF 额外返回 `pdfEngine` `"darkline"` 或 `"builtin"`）、`toc`、`chapter` 纯文本块分页、`search`、按条件过滤 `cards` 以及转义围栏的 Markdown `outline`。 |
| `sideread_act` | 深度领域状态写入：支持 `upsert_card`、两步 `confirmToken` 门禁 `delete_card`、`save_progress` 与定向局部合并 `update_reader_state`。 |

### App 内部工具 `visibility: ["app"]`

| 工具名 | 作用 |
| :--- | :--- |
| `sideread_app_bootstrap` | 加载排版与主题偏好、Zotero 集合树、推荐清单与最近阅读记录。 |
| `sideread_app_clear_recommendations` | 清空书架上顶置的项目阅读推荐。 |
| `sideread_app_list_books` | 按关键词、集合以及 EPUB、PDF、Markdown 文档类型分页查询书架并附带缓存封面。 |
| `sideread_app_open_book` | 打开馆藏条目或本地 PDF/Markdown 路径，返回目录树、进度、阅读器状态、卡片计数与首章内容。 |
| `sideread_app_get_chapter` | 按 `chapterHref` 或 `spineIndex` 读取章节 HTML、带行级 `lines` 几何的 `PDFPageLayout` 版面块以及按字节预算分页的内联标注与卡片。 |
| `sideread_app_get_asset` | 按需获取章节配图、`pdf:page:` 整页位图、`pdf:tile:<page>:<dpi>:<x0>,<y0>,<x1>,<y1>` 缩放高分视口瓦片或 `pdf:crop:` 归一化裁剪图像 `data:` URI（支持 `?theme=dark` Oklab 深色渲染）。 |
| `sideread_app_save_progress` | 持久化当前章节或页码、`blockId`、段内偏移比例与全书百分比。 |
| `sideread_app_save_prefs` | 持久化主题模式、字体族、字号与行高设置。 |
| `sideread_app_list_highlights` | 按字节预算分页拉取整书或单章划线列表。 |
| `sideread_app_upsert_card` | 新增或更新主动阅读卡片，保存角色、颜色、多处文本或 PDF 框选锚点、分组排序与悬浮几何状态。 |
| `sideread_app_delete_card` | 按 ID 删除本地主动阅读卡片，拒绝修改只读 Zotero 原生标注。 |
| `sideread_app_list_cards` | 分页拉取整书、单章或跨书全局钉住的卡片列表，自动合并 Zotero PDF 只读标注投影。 |
| `sideread_app_save_reader_state` | 持久化单书 PDF 视图模式、上下文保留窗口、仅看标注开关、段落折叠区间、折角书签与卡片分组。 |
| `sideread_app_search_book` | 执行全书或单章单页检索，3 字及以上走 FTS5 trigram，1 至 2 字回退转义 `LIKE`。 |
| `sideread_app_build_context` | 将选区引文、当前章节或按组排序的卡片提纲格式化为带出处的 Markdown 对话上下文。 |

</details>

## 结构化 CLI（`--json`）

不带子命令直接运行 `agy-sideread` 会启动 MCP stdio 服务。使用 `./scripts/install --link-cli` 安装可按需将 `agy-sideread` 软链到 `~/.local/bin`（可通过 `AGY_CLI_BIN_DIR` 指定目录），方便在终端或脚本中与 MCP 共享同一 WAL 数据库进行结构化读写：

```bash
agy-sideread schema --json
agy-sideread library --filter markdown --limit 10 --json
agy-sideread snapshot --markdown ./notes.md --allowed-roots . --json
agy-sideread query chapter --doc md:<hash> --block-start 0 --block-limit 20 --json
agy-sideread act upsert-card --doc md:<hash> --input '{"role":"synthesis","color":"amber","title":"核心论点","bodyMarkdown":"..."}' --json

# 跨进程两步删除门禁：
# 第一步向 stdout 输出带 confirmToken 的 confirmation_required JSON，退出码为 4
agy-sideread act delete-card --card-id <id> --json
# 第二步消耗 120 秒一次性令牌完成删除，退出码为 0
agy-sideread act delete-card --card-id <id> --confirm-token cfm1.<hex> --json
```

| 子命令 | 说明 |
| :--- | :--- |
| `schema` | 输出机器可读的 CLI 命令、参数、模型可见 MCP 工具与退出码表，不触碰 SQLite 或 Zotero。 |
| `library` | 检索 Zotero 与最近本地文档（`--query`、`--collection`、`--filter`、`--limit`）。 |
| `snapshot` | 获取 `<= 64 KiB` 紧凑文档快照（`--doc`、`--markdown` 或 `--pdf`）。 |
| `query <action>` | 执行 `toc`、`chapter`、`search`、`cards` 或 `outline` 查询（`--doc`、`--chapter`、`--spine`、`--block-start`、`--block-limit`、`--query`、`--scope`、`--role`、`--color`、`--group`、`--pinned`、`--mode`、`--card-ids`、`--quote`、`--note`、`--limit`、`--offset`）。 |
| `act <action>` | 执行 `upsert-card`、`delete-card`、`save-progress` 或 `update-state`（`--input -\|<json>`、`--doc`、`--card-id`、`--confirm-token`）。 |

### 确定性退出码

| 退出码 | 含义 |
| :--- | :--- |
| `0` | 执行成功。 |
| `2` | 用法错误、未知子命令、非法 JSON 或输入参数不合法。 |
| `3` | 目标文档、卡片或文件不存在。 |
| `4` | 策略拒绝（`--allowed-roots` 越界或 `zotero-readonly` 只读标注）或 `delete-card` 需要两步确认（确认 JSON 输出到 `stdout`）。 |
| `5` | 存储、SQLite、Zotero 或其他意外 I/O 错误。 |

启用 `--json` 时，普通错误会以 `{"error":"...","code":N}` 写入 `stderr` 以保持 `stdout` 干净（`delete-card` 第一步除外，其结构化确认结果输出到 `stdout` 并返回退出码 `4`）。

## 配置项

| 环境变量 | CLI 参数 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `AGY_SIDEREAD_ZOTERO_DIR` | `--zotero-dir` | `~/Zotero` | 包含 `zotero.sqlite` 的 Zotero 数据目录。 |
| `AGY_SIDEREAD_ZOTERO_LINKED_DIR` | 无 | 自动读取 Zotero `prefs.js` | Zotero `attachments:` 链接附件根目录。 |
| `AGY_SIDEREAD_DATA_DIR` | `--data-dir` | 系统配置目录下的 `agy-sideread` | 存放 `sideread.sqlite` 与私有快照 `zotero-cache/` 的目录。 |
| `AGY_SIDEREAD_HTML_PATH` | `--html-path` | 内嵌 `pane.html` | 本地前端联调时的可选 HTML 文件路径覆盖。 |
| `AGY_SIDEREAD_ALLOWED_ROOTS` | `--allowed-roots` | 不限制 | 可选的系统路径列表分隔符（Unix 为 `:`）目录白名单，对 MCP 与 CLI 打开本地 Markdown/PDF 统一生效。 |
| `AGY_SIDEREAD_DARKLINE_BIN` | 无 | 补全 `PATH` 下的 `darkline` | 可选指定 `darkline` CLI 二进制名称或绝对路径（用于 `reader.flow/1` 流式重排与 `ocr --force`）。 |
| `AGY_SIDEREAD_DISABLE_DARKLINE` | 无 | 未设置（`0`） | 设为 `1` 时禁用 `darkline` CLI 联动，强制使用内置 WASM PDFium 引擎（`builtin`）。 |
| `AGY_SIDEREAD_DISABLE_OCR` | 无 | 未设置（`0`） | 设为 `1` 时禁用无文本层扫描版 PDF 的实时离线 OCR（仍可读取 `sideread.sqlite` 中已缓存的 `pdf_ocr_cache`）。 |

## 开发与验证

本地开发需要 Go `1.27+` 与 Node.js `22+`。

```bash
./scripts/check
```

`scripts/check` 会依次执行 `go vet`、`go test -race ./...`、前端 `tsc --noEmit`、前端架构与纯函数单元测试 `node --test`、用于重新生成内嵌单文件 `pane.html` 的 `vite build`、零 CGO `-trimpath` 二进制构建以及端到端 MCP stdio 冒烟测试。

如需针对本机真实 Zotero 书库运行只读冒烟测试并验证 `zotero.sqlite` 系列文件修改时间保持不变：

```bash
AGY_SIDEREAD_REAL_ZOTERO_TEST=1 go test -race -count=1 ./internal/zotero ./internal/epub
```

## 致谢

- 服务端章节解析管线受 [cynicalight/NeoRead](https://github.com/cynicalight/NeoRead) 启发；双擎 `reader.flow/1` 结构化 PDF 流式重排、Oklab 语义级 PDF 夜间渲染、高分缩放视口瓦片与离线 OCR 管线吸收并协同了 [anomalyco/darkline](https://github.com/anomalyco/darkline) 的设计；主动阅读卡片、悬浮摘录、折角书签与段落压缩机制参考了 LiquidText 等活跃阅读与超文本文献系统研究。
- 核心依赖包括 [klippa-app/go-pdfium](https://github.com/klippa-app/go-pdfium)、[readium/go-toolkit](https://github.com/readium/go-toolkit)、[yuin/goldmark](https://github.com/yuin/goldmark)、[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite)、[modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk) 与 [@modelcontextprotocol/ext-apps](https://github.com/modelcontextprotocol/ext-apps)。

## 开源协议

[MIT](./LICENSE)
