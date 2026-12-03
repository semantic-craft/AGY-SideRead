<div align="center">
  <img src="./assets/logo.svg" width="96" height="96" alt="AGY-SideRead 图标" />
  <h1>AGY-SideRead</h1>
  <p><strong>本地优先的 Antigravity MCP App 侧栏阅读器，专为 Zotero EPUB 藏书与本地 Markdown 设计。</strong></p>
  <p>紧挨着左侧对话精读学术专著与设计文档：原地预览脚注、无侵入 DOM 划线批注，并将引文或全书笔记一键附入对话。</p>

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
      <sub><strong>书架与多版本隔离</strong><br />Zotero 只读 WAL 快照、集合筛选、续读卡与同条目多版本标签。</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/preview-footnote.png" alt="SideRead 正文精读、原生 CSS 高亮与脚注原地预览卡" />
      <br />
      <sub><strong>精读与脚注原地预览</strong><br />原生 <code>CSS.highlights</code> 划线、脚注原地弹卡与一键附入对话。</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/preview-dark-drawer.png" alt="SideRead 深色模式高亮抽屉与整书 Markdown 汇总导出" />
      <br />
      <sub><strong>深色模式与整书笔记导出</strong><br />跟随宿主主题、跨章边注管理、一键复制或附全书 MD 到对话。</sub>
    </td>
  </tr>
</table>

<sub>以上预览截图均使用合成示例书目与元数据生成。</sub>

## 为什么做 SideRead

在 Antigravity 里一边读长篇专著、法学文献或项目规格文档，一边和左侧 AI 推演讨论时，反复切换外部阅读器和手动复制粘贴会不断打断思路。AGY-SideRead 以零 CGO 单二进制的方式直接嵌入 Antigravity 右侧辅栏（`aux_pane`）和全局侧栏（`global`）：

- **绝不锁死桌面版 Zotero**：通过按 `(mtime, size)` 缓存的原子私有 WAL 快照读取 `zotero.sqlite`，全程严格只读，不写入也不持有桌面端数据库锁。
- **贴合 Antigravity 默认严格 CSP**：通过 `//go:embed` 内嵌单文件 `pane.html`，无嵌套 `<iframe>`，不启动本地 HTTP/WebSocket 端口，章节配图经 `data:` URI 按需加载，全部数据经 `visibility: ["app"]` 工具流转。
- **打通“精读 -> 划线 -> 引证 -> 讨论”闭环**：用原生 `CSS.highlights` 渲染多色高亮与边注而不改写正文 DOM，点脚注原地弹卡查证，随时将选段、脚注、当前章节或全书批注汇总成带出处的 Markdown 附给左侧对话。

## 快速安装

环境要求：Go `1.24+`（用于从源码编译单二进制；仅修改 `ui/` 前端时才需要 Node.js）。

### 方式一：直接让 Antigravity 帮你安装

把下面这句话发给 Antigravity 即可：

```text
请帮我安装 Antigravity 插件 https://github.com/semantic-craft/AGY-SideRead ：克隆仓库后运行 ./scripts/install，校验插件清单后告诉我何时刷新 MCP 服务。
```

### 方式二：终端一键安装

```bash
git clone https://github.com/semantic-craft/AGY-SideRead.git
cd AGY-SideRead
./scripts/install
```

安装后重启 Antigravity 或刷新 MCP 服务器，在侧边栏打开 **Plugins -> SideRead**，或直接对 Antigravity 说：*“在右侧边栏打开我的 SideRead 书架”*。

<details>
<summary>安装预览（--dry-run）、卸载与插件目录结构</summary>

- 预览安装路径与产物，不写入磁盘：
  ```bash
  ./scripts/install --dry-run
  ```
- 安装到自定义插件目录：
  ```bash
  AGY_PLUGIN_DIR=/path/to/plugins/agy-sideread ./scripts/install
  ```
- 卸载插件（保留 `~/.gemini/antigravity/plugin_data/agy-sideread` 中的阅读进度与划线笔记）：
  ```bash
  ./scripts/install --uninstall
  ```
- 安装到 `~/.gemini/config/plugins/agy-sideread` 后的目录结构：
  - `plugin.json`
  - `mcp_config.json`（通过 `/usr/bin/env` 启动，确保 Antigravity 正确展开 `args` 中的 `${PLUGIN_ROOT}` 与 `${PLUGIN_DATA}`）
  - `assets/logo.svg`
  - `bin/agy-sideread`

</details>

## 核心特性

- **只读 Zotero EPUB 书库**：通过私有 WAL 快照索引 `storage:` 托管附件与 `attachments:` 链接附件，支持层级集合筛选、同父条目多版本标签隔离（中英文版进度与高亮互不串味）、封面缩略图缓存与续读卡片。
- **EPUB 与 Markdown 统一单层阅读面**：EPUB 由 `github.com/readium/go-toolkit` 解析，GFM Markdown 由 `github.com/yuin/goldmark` 解析，统一清洗为带确定性 `data-block-id` 锚点、目录树、响应式表格和自适应 `data:` 配图的阅读 DOM。
- **脚注与跨章内链原地预览卡**：点击章内或跨章脚注/参考文献链接时在底部就地弹卡预览，兼容 `<aside>`、尾注以及 `<dt> + <dd>` 术语/文献条目，支持跳到原处、复制和直接附到对话。
- **跳转历史栈（返回原处）**：自动记录最近 20 次显式跳转来源（目录、全书搜索、高亮定位、内链、切章），平时隐身，仅在跳走后于底栏出现“返回原处”按钮。
- **无侵入高亮、边注与整书导出**：基于原生 CSS Custom Highlight API（`CSS.highlights`）渲染，高亮与进度实时持久化到 `${PLUGIN_DATA}/sideread.sqlite`（WAL 模式），大批量高亮自动分批分页加载，支持一键复制全书 Markdown 笔记或整包附到对话。
- **全书与本章检索**：3 字符及以上走 SQLite FTS5 trigram 索引，1-2 字符中英文查询自动回退转义 `LIKE` 精确匹配，覆盖 `<dt>`/`<dd>` 定义列表，并在超过 100 条结果时显式标注 `100+ 处（前 100）`。
- **本地 Markdown 精读体验**：自动展开 `~/` 路径，自动过滤已删除的本地文件，提供一键从磁盘刷新并保住当前阅读锚点位置。

## 架构与安全边界

```mermaid
flowchart LR
  Host["Antigravity 宿主<br/>(aux_pane 与 global 侧栏)"]
  UI["内嵌 pane.html<br/>(@modelcontextprotocol/ext-apps)"]
  MCP["agy-sideread<br/>(零 CGO 单二进制, stdio MCP)"]
  Zotero["Zotero 数据目录<br/>(只读私有 WAL 快照)"]
  Store["${PLUGIN_DATA}/sideread.sqlite<br/>(WAL 进度 / 高亮 / FTS5)"]
  MD["本地 Markdown 文件<br/>(只读 + 一键磁盘刷新)"]

  Host <-->|"MCP App postMessage"| UI
  UI <-->|"app-only tools/call"| MCP
  Host <-->|"模型可见工具 (3)"| MCP
  MCP -->|"原子拷贝，零锁冲突"| Zotero
  MCP <--> Store
  MCP -->|"~ 路径展开与大小上限"| MD
```

### 目录结构

| 模块 | 路径 | 职责 |
| :--- | :--- | :--- |
| CLI 与启动入口 | [`cmd/agy-sideread`](./cmd/agy-sideread) | 参数/环境变量解析、stdio MCP 生命周期、信号优雅退出。 |
| Zotero 读取器 | [`internal/zotero`](./internal/zotero) | 私有 WAL 快照复制、EPUB 附件目录解析、层级集合树。 |
| EPUB 解析管线 | [`internal/epub`](./internal/epub) | LRU 书籍缓存、HTML/XSS 清洗、脚注标记、图片缩放编码。 |
| Markdown 管线 | [`internal/markdown`](./internal/markdown) | Frontmatter 与 GFM 渲染、统一章节与目录模型、`~/` 展开。 |
| 持久化与检索 | [`internal/store`](./internal/store) | 纯 Go `modernc.org/sqlite` WAL 存储，负责进度、偏好、高亮、封面与 FTS5。 |
| MCP 服务层 | [`internal/mcpapp`](./internal/mcpapp) | 官方 Go MCP SDK 服务、内嵌 `pane.html`、3 个公开工具与 12 个 app-only 工具。 |
| 前端界面 | [`ui/`](./ui) | TypeScript + Vite 单文件产物，接入 `@modelcontextprotocol/ext-apps`。 |

### 安全与隐私保证

- **完全本地运行，零遥测**：无任何外网请求、无埋点统计、无云端同步。
- **默认严格 CSP**：无嵌套 `<iframe>`，不监听任何本地 HTTP/WS 端口，不加载远程图片、脚本或字体；EPUB 中的外链图片会在服务端清洗阶段移除，本地配图按上限重编码为 `data:` URI。
- **Zotero 只读隔离**：绝不写入或锁定运行中的 `zotero.sqlite`，所有查询均在 `${PLUGIN_DATA}/zotero-cache/` 内的私有快照中执行。
- **载荷上限与 XSS 防护**：服务端严格清洗脚本、表单、iframe、事件属性与危险协议链接；单条高亮限 16 KiB，单次 MCP 响应严控在 1 MiB 以内并自动分页。

## MCP 工具接口

<details>
<summary>查看全部 3 个模型可见工具 + 12 个 app-only 工具</summary>

### 模型可见工具

| 工具名 | 作用 |
| :--- | :--- |
| `open_sideread` | 在侧栏打开 SideRead 书架，或直接定位到指定 Zotero EPUB、本地 Markdown、章节或搜索词。 |
| `sideread_list_library` | 供助手检索用户的 Zotero EPUB 书库与近期打开的 Markdown 文档。 |
| `sideread_get_reading_context` | 读取当前在读书籍元信息、阅读位置、周边正文摘录及可选高亮。 |

### App 内部工具（`visibility: ["app"]`）

| 工具名 | 作用 |
| :--- | :--- |
| `sideread_app_bootstrap` | 加载阅读偏好、Zotero 集合树与最近阅读记录。 |
| `sideread_app_list_books` | 按关键词、集合、类型分页查询书架并附带缓存封面。 |
| `sideread_app_open_book` | 打开 Zotero EPUB 或本地 Markdown，返回目录树、已存进度与首屏章节。 |
| `sideread_app_get_chapter` | 按 `chapterHref` 或 `spineIndex` 读取清洗后的章节 HTML。 |
| `sideread_app_get_asset` | 按需获取缩放后的章节图片 `data:` URI。 |
| `sideread_app_save_progress` | 实时持久化当前章节、`blockId`、偏移比例与阅读百分比。 |
| `sideread_app_save_prefs` | 持久化主题模式、字体、字号与行高偏好。 |
| `sideread_app_upsert_highlight` | 新增或更新文本引用锚点高亮与边注。 |
| `sideread_app_delete_highlight` | 按 ID 删除高亮。 |
| `sideread_app_list_highlights` | 按字节预算分页拉取整书或单章高亮列表。 |
| `sideread_app_search_book` | 全书或本章检索（FTS5 trigram + 1-2 字 `LIKE` 回退）。 |
| `sideread_app_build_context` | 将选段、脚注或章节摘录整理为带出处的 Markdown 引文上下文。 |

</details>

## 配置项

| 环境变量 | CLI 参数 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `AGY_SIDEREAD_ZOTERO_DIR` | `--zotero-dir` | `~/Zotero` | 包含 `zotero.sqlite` 的 Zotero 数据目录。 |
| `AGY_SIDEREAD_ZOTERO_LINKED_DIR` | 无 | 自动读取 Zotero `prefs.js` | Zotero 链接附件（`attachments:`）根目录。 |
| `AGY_SIDEREAD_DATA_DIR` | `--data-dir` | 系统配置目录 `/agy-sideread` | `sideread.sqlite` 与私有快照 `zotero-cache/` 目录。 |
| `AGY_SIDEREAD_HTML_PATH` | `--html-path` | 内嵌 `pane.html` | 本地前端调试时的可选 HTML 路径覆盖。 |

## 开发与验证

需要 Go `1.24+` 与 Node.js `22+`。

```bash
./scripts/check
```

`scripts/check` 会依次运行 `go vet`、`go test -race ./...`、前端 `tsc --noEmit`、`node --test`、`vite build`（输出内嵌单文件 `pane.html`）、零 CGO `-trimpath` 构建（`./bin/agy-sideread`）以及端到端 MCP stdio 二进制冒烟测试。

如需针对本机真实 Zotero 书库运行只读冒烟测试（会断言 `zotero.sqlite*` 修改时间不变）：

```bash
AGY_SIDEREAD_REAL_ZOTERO_TEST=1 go test -race -count=1 ./internal/zotero ./internal/epub
```

## 致谢

- 服务端章节解析与阅读管线思路受 [cynicalight/NeoRead](https://github.com/cynicalight/NeoRead) 启发。
- 核心依赖：[readium/go-toolkit](https://github.com/readium/go-toolkit)、[yuin/goldmark](https://github.com/yuin/goldmark)、[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite)、[modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk) 与 [@modelcontextprotocol/ext-apps](https://github.com/modelcontextprotocol/ext-apps)。

## 开源协议

[MIT](./LICENSE)
