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
    <img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8.svg" alt="Go 1.24+" />
    <img src="https://img.shields.io/badge/runtime-%E5%8D%95%E4%BA%8C%E8%BF%9B%E5%88%B6%20%C2%B7%20%E6%9C%AC%E5%9C%B0%E4%BC%98%E5%85%88-2f6f4e.svg" alt="单二进制 · 本地优先" />
  </p>
</div>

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
- **纯 Go 统一文档底座。** EPUB 由 `readium/go-toolkit` 解析，GFM Markdown 由 `yuin/goldmark` 解析，PDF 由基于 WebAssembly 的 `klippa-app/go-pdfium` 在进程内完成版面段落聚合、原版页渲染与图表区域裁剪，全程无需安装外部工具链或 CGO 依赖。
- **遵循 Antigravity 严格 CSP。** 前端打包为单文件并通过 `//go:embed` 内嵌为 `pane.html`，无嵌套 `<iframe>`，不监听本地 HTTP 或 WebSocket 端口，页面配图与 PDF 截图按需编码为有界 `data:` URI，全部读写经 `visibility: ["app"]` 工具完成。

## 主动阅读四大支柱

SideRead 围绕深度文献研读的四个核心动作构建交互机制：

- **标注。** 正文基于原生 `CSS.highlights` 渲染琥珀、浅绿、天蓝、玫瑰四色划线，不破坏正文 DOM。阅读器支持跨段落选区锚定，也支持在 PDF 原版页视图中按住 `Alt` 或开启框选模式截取图表与公式区域，并将同一论点下的多处文本段、PDF 框选区域乃至跨书段落关联到同一张卡片上。
- **提取。** 选中文本、框选 PDF 图表或新建写作卡时，可将内容钉到阅读区顶层的悬浮卡片层。每张悬浮卡均支持拖拽移动、缩放尺寸、通过 `Alt+Space` 快捷键最小化到右上角停靠栏以及开启跨书钉住，切换文献后仍可在顶层对照撰写综合笔记。
- **导航。** 底栏提供 3 个折角书签槽位，单击记录当前页码或章节、段落偏移比例以及当时的正文折叠状态，再次单击即可跳回并恢复当时的折叠现场。阅读器同时内置 `Cmd/Ctrl+F` 页内高亮查找、20 步显式跳转返回栈以及支持一键钉住为顶层卡片的章内与跨章脚注预览卡。
- **编排。** 流式正文支持一维手动段落折叠、多锚点「并排原处」中间段自动折叠，以及保留 0、1 或 2 段上下文的「仅看标注」压缩视图。卡片编排台通过 `@container` 容器查询自适应布局，在宽度不少于 `860px` 的宽屏下默认展开为左右可拖拽分栏，在窄侧栏下切换为底部非模态抽屉托盘，支持创建可选标题的卡片组、拖拽或键盘上下移动排序，并可将分组提纲复制或直接附入 AI 对话上下文。

## 快速安装

环境要求包括 Go `1.24+` 用于编译二进制文件；仅修改 `ui/` 前端源码时才需要 Node.js。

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
- 卸载插件并保留 `~/.gemini/antigravity/plugin_data/agy-sideread` 中的阅读进度、折叠状态与卡片数据：
  ```bash
  ./scripts/install --uninstall
  ```
- 安装到 `~/.gemini/config/plugins/agy-sideread` 后的文件布局：
  - `plugin.json`
  - `mcp_config.json`，通过 `/usr/bin/env` 启动，使宿主正确展开 `args` 中的 `${PLUGIN_ROOT}` 与 `${PLUGIN_DATA}`
  - `assets/logo.svg`
  - `bin/agy-sideread`

</details>

## 架构与安全边界

```mermaid
flowchart LR
  Host["Antigravity 宿主 (aux_pane 与 global)"]
  UI["内嵌单文件 pane.html (@modelcontextprotocol/ext-apps)"]
  MCP["agy-sideread (零 CGO 单二进制 stdio MCP)"]
  Zotero["Zotero 数据目录 (私有 WAL 快照与 itemAnnotations)"]
  PDF["纯 Go WASM PDFium / Readium EPUB / Goldmark MD"]
  Store["${PLUGIN_DATA}/sideread.sqlite (进度 / 多锚点卡片 / 阅读态 / FTS5)"]

  Host <-->|"MCP App 桥接"| UI
  UI <-->|"app-only 工具 (16)"| MCP
  Host <-->|"模型可见工具 (3)"| MCP
  MCP -->|"原子拷贝与只读查询"| Zotero
  MCP -->|"版面解析与区域裁剪"| PDF
  MCP <--> Store
```

### 目录结构

| 模块 | 路径 | 职责 |
| :--- | :--- | :--- |
| CLI 与启动入口 | [`cmd/agy-sideread`](./cmd/agy-sideread) | 参数与环境变量解析、stdio MCP 生命周期管理、信号退出清理。 |
| Zotero 读取器 | [`internal/zotero`](./internal/zotero) | 私有 WAL 快照复制、EPUB 与 PDF 附件索引、集合树、`itemAnnotations` 只读读取。 |
| EPUB 管线 | [`internal/epub`](./internal/epub) | LRU 书籍缓存、HTML 与 XSS 清洗、确定性 `data-block-id` 注入、脚注识别与配图压缩。 |
| PDF 管线 | [`internal/pdf`](./internal/pdf) | 纯 Go WASM PDFium 实例池、流式重排段落合并、双视图坐标归一化、原版页与裁剪渲染。 |
| Markdown 管线 | [`internal/markdown`](./internal/markdown) | Frontmatter 与 GFM 渲染、统一章节与目录树模型、`~/` 路径展开。 |
| 持久化与检索 | [`internal/store`](./internal/store) | 纯 Go `modernc.org/sqlite` WAL 数据库，存储进度、多锚点卡片、折叠与书签状态、封面与 FTS5 索引。 |
| MCP 服务层 | [`internal/mcpapp`](./internal/mcpapp) | Go MCP SDK 服务端、内嵌 `pane.html`、3 个模型可见工具与 16 个 app-only 工具。 |
| 前端界面 | [`ui/`](./ui) | TypeScript 与 Vite 构建的单文件前端，包含阅读器、PDF 双模视图、顶层悬浮卡与响应式编排台。 |

### 安全与隐私保证

- **本地离线运行。** 插件不发起任何外网连接，不包含遥测统计或云端同步，前端源码由架构测试静态扫描禁止 `fetch`、`WebSocket` 与浏览器临时存储。
- **默认严格 CSP。** 界面不使用嵌套 `<iframe>`，不加载外部样式表、字体或远程图片，文档配图与 PDF 裁剪区域在服务端压缩为有界 JPEG `data:` URI。
- **Zotero 只读保护。** 代码级 AST 架构测试强制校验仅有快照模块以 `mode=ro` 与 `query_only(ON)` 打开 `${PLUGIN_DATA}/zotero-cache/` 下的副本，绝不触碰运行中的 `zotero.sqlite`。
- **载荷预算与清洗。** 服务端剥离脚本、表单、事件属性与不安全协议；单张卡片上限 32 KiB，阅读器状态上限 64 KiB，单次 MCP 响应控制在 1 MiB 以内并自动分页。

## MCP 工具接口

<details>
<summary>查看全部 19 个 MCP 工具：3 个模型可见工具与 16 个 app-only 工具</summary>

### 模型可见工具

| 工具名 | 作用 |
| :--- | :--- |
| `open_sideread` | 在侧栏打开 SideRead 书架，或定位到指定 Zotero EPUB/PDF、本地 PDF/Markdown、章节页码或搜索词。 |
| `sideread_list_library` | 检索 Zotero EPUB 与 PDF 馆藏以及最近打开的本地 PDF 或 Markdown 文档。 |
| `sideread_get_reading_context` | 读取当前在读书目的元数据、阅读进度、周边正文摘录以及可选标注内容。 |

### App 内部工具 `visibility: ["app"]`

| 工具名 | 作用 |
| :--- | :--- |
| `sideread_app_bootstrap` | 加载排版与主题偏好、Zotero 集合树与最近阅读记录。 |
| `sideread_app_list_books` | 按关键词、集合以及 EPUB、PDF、Markdown 文档类型分页查询书架并附带缓存封面。 |
| `sideread_app_open_book` | 打开馆藏条目或本地 PDF/Markdown 路径，返回目录树、进度、阅读器状态、卡片计数与首章内容。 |
| `sideread_app_get_chapter` | 按 `chapterHref` 或 `spineIndex` 读取章节 HTML、PDF 页面版面块以及页内内联卡片。 |
| `sideread_app_get_asset` | 按需获取章节配图、`pdf:page:` 整页位图或 `pdf:crop:` 归一化区域裁剪图像 `data:` URI。 |
| `sideread_app_save_progress` | 持久化当前章节或页码、`blockId`、段内偏移比例与全书百分比。 |
| `sideread_app_save_prefs` | 持久化主题模式、字体族、字号与行高设置。 |
| `sideread_app_upsert_highlight` | 新增或更新单锚点文本划线与边注，并与本地卡片表保持双向同步。 |
| `sideread_app_delete_highlight` | 按 ID 删除本地划线记录。 |
| `sideread_app_list_highlights` | 按字节预算分页拉取整书或单章划线列表。 |
| `sideread_app_upsert_card` | 新增或更新主动阅读卡片，保存角色、颜色、多处文本或 PDF 框选锚点、分组排序与悬浮几何状态。 |
| `sideread_app_delete_card` | 按 ID 删除本地主动阅读卡片，拒绝修改只读 Zotero 原生标注。 | |
| `sideread_app_list_cards` | 分页拉取整书、单章或跨书全局钉住的卡片列表，自动合并 Zotero PDF 只读标注投影。 |
| `sideread_app_save_reader_state` | 持久化单书 PDF 视图模式、上下文保留窗口、仅看标注开关、段落折叠区间、折角书签与卡片分组。 |
| `sideread_app_search_book` | 执行全书或单章单页检索，3 字及以上走 FTS5 trigram，1 至 2 字回退转义 `LIKE`。 | |
| `sideread_app_build_context` | 将选区引文、当前章节或按组排序的卡片提纲格式化为带出处的 Markdown 对话上下文。 |

</details>

## 配置项

| 环境变量 | CLI 参数 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `AGY_SIDEREAD_ZOTERO_DIR` | `--zotero-dir` | `~/Zotero` | 包含 `zotero.sqlite` 的 Zotero 数据目录。 |
| `AGY_SIDEREAD_ZOTERO_LINKED_DIR` | 无 | 自动读取 Zotero `prefs.js` | Zotero `attachments:` 链接附件根目录。 | |
| `AGY_SIDEREAD_DATA_DIR` | `--data-dir` | 系统配置目录下的 `agy-sideread` | 存放 `sideread.sqlite` 与私有快照 `zotero-cache/` 的目录。 |
| `AGY_SIDEREAD_HTML_PATH` | `--html-path` | 内嵌 `pane.html` | 本地前端联调时的可选 HTML 文件路径覆盖。 |

## 开发与验证

本地开发需要 Go `1.24+` 与 Node.js `22+`。

```bash
./scripts/check
```

`scripts/check` 会依次执行 `go vet`、`go test -race ./...`、前端 `tsc --noEmit`、前端架构与纯函数单元测试 `node --test`、用于重新生成内嵌单文件 `pane.html` 的 `vite build`、零 CGO `-trimpath` 二进制构建以及端到端 MCP stdio 冒烟测试。

如需针对本机真实 Zotero 书库运行只读冒烟测试并验证 `zotero.sqlite` 系列文件修改时间保持不变：

```bash
AGY_SIDEREAD_REAL_ZOTERO_TEST=1 go test -race -count=1 ./internal/zotero ./internal/epub
```

## 致谢

- 服务端章节解析管线受 [cynicalight/NeoRead](https://github.com/cynicalight/NeoRead) 启发，主动阅读卡片、悬浮摘录、折角书签与段落压缩机制参考了 LiquidText 等活跃阅读与超文本文献系统研究。
- 核心依赖包括 [klippa-app/go-pdfium](https://github.com/klippa-app/go-pdfium)、[readium/go-toolkit](https://github.com/readium/go-toolkit)、[yuin/goldmark](https://github.com/yuin/goldmark)、[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite)、[modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk) 与 [@modelcontextprotocol/ext-apps](https://github.com/modelcontextprotocol/ext-apps)。

## 开源协议

[MIT](./LICENSE)
