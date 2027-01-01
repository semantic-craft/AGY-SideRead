<div align="center">
  <img src="./assets/logo.svg" width="96" height="96" alt="SideRead 图标" />
  <h1>SideRead · 侧读</h1>
  <p><strong>在 Codex 和 Antigravity 的对话旁读原书、做标注、整理引文。</strong></p>
  <p>把论文、专著和设计文档中的多处选文放在一张卡片上，折叠段落对照阅读，再将卡片整理成提纲。</p>

  <p>
    <a href="./README.md">English</a> | <strong>简体中文</strong>
  </p>

  <p>
    <a href="./LICENSE"><img src="https://img.shields.io/badge/license-No--Claude--1.0-dc2626.svg" alt="License: No-Claude 1.0" /></a>
    <img src="https://img.shields.io/badge/Codex%20%2B%20Antigravity-MCP%20App-575047.svg" alt="Codex and Antigravity MCP App" />
    <img src="https://img.shields.io/badge/Go-1.27.4%2B-00ADD8.svg" alt="Go 1.27.4+" />
    <img src="https://img.shields.io/badge/runtime-%E5%8D%95%E4%BA%8C%E8%BF%9B%E5%88%B6%20%C2%B7%20%E6%9C%AC%E5%9C%B0%E4%BC%98%E5%85%88-2f6f4e.svg" alt="单二进制 · 本地优先" />
  </p>
</div>

## 选择插件

SideRead 在对话旁打开 Zotero 中的 EPUB 和 PDF，也能阅读本地 PDF 和 Markdown。两套插件共用 Go 阅读核心与侧栏界面。进入仓库根目录，按使用的桌面端选择安装命令。

| 桌面端 | 安装命令 | 从哪里开始 | 默认阅读数据目录 |
| --- | --- | --- | --- |
| [Codex](./plugins/codex/README.md) | `./scripts/install-codex` | 点击已核对的引文，或从面板菜单打开书架 | `$XDG_DATA_HOME/codex-sideread` |
| [Antigravity（AGY）](./plugins/agy/README.md) | `./scripts/install` | 刷新 MCP 服务，打开 **Plugins → SideRead** | `${PLUGIN_DATA}` |

两端可以读同一本书，阅读进度和摘录卡默认分开保存。没有设置 `XDG_DATA_HOME` 时，Codex 使用 `~/.local/share` 作为基目录。[构建与安装说明](./scripts/README.md)列出了各自会写入的文件。

> [!NOTE]
> AGY-SideRead 是独立维护的社区项目，与 Google、OpenAI、Antigravity 和 Zotero 均无隶属关系。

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

## 快速安装

### 即装即用

[下载插件包](https://github.com/semantic-craft/AGY-SideRead/releases/latest)，支持 macOS 和 Linux 的 arm64、x86_64。AGY 解压后运行 `agy plugin install /path/to/agy`。Codex 解压对应市场包后，运行 `codex plugin marketplace add /path/to/unpacked-marketplace` 和 `codex plugin add sideread@sideread-local`。选择一种安装方式即可。

不需要 Zotero、API 密钥或另一套插件。先让助手打开一份本地 PDF 或 Markdown。原文检索、卡片和进度都在本机。可选[检索程序](./internal/discovery/README.md)由用户配置，更新插件不会改动用户配置目录。其他支持 stdio 的助手可直接将解压后的 `scripts/reader` 作为 MCP 命令，支持 MCP Apps 的宿主还能显示侧栏。独立命令行使用 `scripts/reader schema --json`。详见[隐私说明](./PRIVACY.md)。

### 从源码安装

在仓库根目录使用 Go 1.27.4 或更新版本编译。仓库已包含打包好的界面。重新构建前端或执行完整检查还需要 Node.js 和 npm。

```sh
git clone https://github.com/semantic-craft/AGY-SideRead.git
cd AGY-SideRead
```

### Codex

安装 Python 3 和 Codex CLI 后运行 `./scripts/install-codex`，安装器会注册 `sideread@sideread-local`。桌面端已在运行时，先保存笔记，关闭旧的 SideRead 标签，再到 **Settings → Plugins** 里关闭并重新启用 SideRead。

请 Codex 给出带 SideRead 引文的原文，点击链接检查高亮。确认是本机安装的插件后，可选 **Always allow** 让 Codex 记住对 `sideread.invalid` 的授权。混合检索、复制感想、升级和卸载见 [Codex 指南](./plugins/codex/README.md)。

### Antigravity

运行 `./scripts/install`，重启 Antigravity 或刷新 MCP 服务，再打开 **Plugins → SideRead**，也可直接请助手在侧栏打开书架。

<details>
<summary>请 Antigravity 代为安装</summary>

```text
请帮我安装 Antigravity 插件 https://github.com/semantic-craft/AGY-SideRead ，克隆仓库后运行 ./scripts/install，校验插件清单后告诉我何时刷新 MCP 服务。
```

</details>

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

## 阅读与标注

两套插件使用同一个内嵌阅读器。要查找 PDF 选文、折叠或摘录卡的实现，请看[界面模块](./ui/src/README.md)。

- **EPUB** 用 Go 标准库 `archive/zip` 和 `encoding/xml` 读取压缩包和元数据，**Markdown** 用 Goldmark 解析。两者共用正文清理和段落编号，书架和阅读器共用一个内嵌页面。
- **Zotero** 的高亮、笔记和框选区域会以只读卡片显示。需要补充感想时，先克隆成本地卡片。
- **PDF** 支持原版页和流式重排。原版页按行和字符位置还原选区，缺少行坐标时请切到重排选文。内置 PDFium 负责页面渲染，可选的 `darkline` 提供跨页重排和离线 OCR。macOS 也可使用 Vision。详见 [PDF 模块](./internal/pdf/README.md)。
- **边注草稿**按选段保存在本机，适用于 PDF 流式重排、EPUB 和 Markdown。回到原页时会展开最近编辑的一条，点段旁的「草稿」可继续写其他感想。原文发生变化时，可复制或放弃未定位的草稿。

<details>
<summary>标注、悬浮卡、书签和编排台的使用方法</summary>

- **标注。** 正文基于原生 `CSS.highlights` 渲染琥珀、浅绿、天蓝、玫瑰四色划线，不破坏正文 DOM，并在 PDF 原版页配合逐行精细文本层（`.pdf-text-line`）以及重排升级后的引文上下文自动重定位。阅读器支持跨段落选区锚定，支持在 PDF 原版页视图（含保护彩色图表与照片不反相的 Oklab 语义级深色模式，以及 `130%`/`160%` 缩放按需加载的高分视口瓦片）与流式重排视图间一键切换，支持按住 `Alt` 或开启框选模式截取图表与公式区域，并将同一论点下的多处文本段、PDF 框选区域乃至跨书段落关联到同一张卡片上。
- **提取。** 选中文本、框选 PDF 图表或新建写作卡时，可将内容钉到阅读区顶层的悬浮卡片层。每张悬浮卡均支持拖拽移动、缩放尺寸、通过 `Alt+Space` 快捷键最小化到右上角停靠栏以及开启跨书钉住，切换文献后仍可在顶层对照撰写综合笔记。
- **导航。** 底栏提供 3 个折角书签槽位，单击记录当前页码或章节、段落偏移比例以及当时的正文折叠状态，再次单击即可跳回并恢复当时的折叠现场。在 PDF 原版页与流式重排视图间切换时会自动重定位当前阅读段落并亮起 2 秒左侧着陆标记（`data-sr-landed="1"`）。阅读器同时内置 `Cmd/Ctrl+F` 页内高亮查找、20 步显式跳转返回栈以及支持一键钉住为顶层卡片的章内与跨章脚注预览卡。
- **编排。** 流式正文支持一维手动段落折叠、多锚点「并排原处」中间段自动折叠，以及保留 0、1 或 2 段上下文的「仅看标注」压缩视图。卡片编排台通过 `@container` 容器查询自适应布局，在宽度不少于 `860px` 的宽屏下默认展开为左右可拖拽分栏，在窄侧栏下切换为底部非模态抽屉托盘，支持创建可选标题的卡片组、拖拽或键盘上下移动排序，并可将分组提纲复制或直接附入 AI 对话上下文。

</details>

## 目录与系统边界

```mermaid
flowchart LR
  AGY["Antigravity · aux_pane / global"] -->|plugins/agy/mcp_config.json| MCP["Go MCP 服务 · stdio"]
  Codex["Codex · thread / deepLink"] -->|plugins/codex/launch| MCP
  UI["内嵌 pane.html"] <-->|侧栏工具| MCP
  MCP --> Books["Zotero 快照 · EPUB / PDF · 本地 PDF / Markdown"]
  MCP <--> DB["各自的 SQLite · 进度 / 卡片 / 检索"]
  MCP -->|PDF| Query["SIDEREAD_PASSAGES · optional provider"]
  Query -->|混合检索的问题| Embed["嵌入服务"]
```

[两个插件](./plugins/README.md)分别启动自己的进程，共用一套 Go 服务源码、前端和图标。

| 要改的功能 | 从这里开始 | 职责 |
| --- | --- | --- |
| Antigravity 插件 | [清单](./plugins/agy/plugin.json) · [MCP 启动配置](./plugins/agy/mcp_config.json) · [文献推荐技能](./plugins/agy/skills/sideread-recommend/SKILL.md) | [AGY 插件](./plugins/agy/README.md)维护侧栏入口和推荐技能。 |
| Codex 插件 | [宿主适配](./plugins/codex/README.md) · [引文技能](./plugins/codex/skills/sideread/SKILL.md) | 启动器选择宿主模式、数据目录。 |
| 安装与升级 | [安装脚本](./scripts/README.md) | 分别维护安装位置、清单和注册检查。 |
| 进程入口 | [命令行](./cmd/README.md) | 解析配置，按参数启动 CLI 或 stdio 服务。 |
| 阅读与持久化 | [Go 模块](./internal/README.md) | 管理文档解析、Zotero、SQLite 和 [MCP 工具](./internal/mcpapp/README.md)。 |
| PDF 原文检索 | [候选检索](./internal/discovery/README.md) · [原文核对](./internal/passage/README.md) | 检索程序排序，阅读器用当前版本核对原文和出处。 |
| 侧栏界面 | [前端构建](./ui/README.md) · [阅读器](./ui/src/README.md) · [模拟宿主](./ui/harness/README.md) | 修改 TypeScript 源码，由 Vite 生成内嵌页面。 |

## 共同约束

- 服务在启动时选择宿主入口。AGY 和 Codex 分别维护插件清单及版本。[cmd/agy-sideread/cli.go:openApp] [internal/mcpapp/server.go:NewWithOptions]
- Zotero 原生标注只读，克隆为本地卡片后可以编辑。配置了允许目录时，本地 Markdown 和 PDF 受其约束。[internal/mcpapp/cards.go:upsertCard] [internal/mcpapp/policy.go:checkBookPolicy]
- Codex 引文指向本机记录，打开时复核文件及段落摘要。换版后需重新核对并生成引文。[internal/mcpapp/codex.go:resolveLink]

## 数据写入与外部调用

- 两端各自在选定目录的 `sideread.sqlite` 保存进度、卡片和搜索数据，通过私有快照读取 Zotero。非空的 `AGY_SIDEREAD_DATA_DIR` 优先于命令行指定的数据目录。[internal/store/store.go:Open] [internal/zotero/snapshot.go:refresh] [cmd/agy-sideread/main.go:envOrFlag]
- 阅读器可调用本机的重排和 OCR 工具。安装版界面通过 MCP 请求服务，开发用模拟宿主另行监听本机回环地址。[internal/pdf/darkline.go:exportFlow] [internal/pdf/ocr.go:ExtractOCRRuns] [ui/harness/host-server.mjs:main]
- PDF 查词默认在本地完成。只有自行配置[检索程序](./internal/discovery/README.md)后，提交混合检索才会把问题和版本标识交给它。宿主的联网搜索需单独授权。详见[隐私说明](./PRIVACY.md)。

### 内容与大小限制

- **正文与图片**。阅读器清理章节 HTML，按需加载有大小限制的图片、PDF 页图和裁剪区域，前端构建时内联样式和脚本。[internal/epub/html.go:CleanHTML] [internal/pdf/render.go:Asset] [ui/vite.config.ts:viteSingleFile]
- 侧栏写入单张卡片的上限为 32 KiB，阅读器状态为 64 KiB。MCP 结果受各工具的字节预算约束，序列化后超限会返回错误。[internal/mcpapp/cards.go:upsertCard] [internal/mcpapp/cards.go:saveReaderState] [internal/mcpapp/server.go:buildToolResult]

## MCP 工具接口

两端共用 6 个模型工具和 20 个侧栏工具。Codex 另有引文链接的生成和解析。

| 功能 | 调用方 | 用途 |
| --- | --- | --- |
| Codex · `sideread_reference` | 模型 | 为已核对的原文块生成本机引文链接。 |
| Codex · `sideread_app_resolve_link` | 侧栏 | 复核本机记录，定位原文块。 |
| `sideread_app_passages` | 侧栏 | 检索当前 PDF 版本，按同一排序分页取回候选。 |
| `sideread_app_citation` | 侧栏 | 将选文和当前页面核对，再提供出处。 |

带不可信内容的模型结果附有 `UntrustedDocumentBanner` 和 `_meta.untrustedContent`。参数预处理可转换字符串形式的数字和布尔值。首次调用 `sideread_act(action="delete_card")` 时，服务返回 `confirmation_required`、影响摘要和 120 秒内有效的一次性 `cfm1.*` 令牌。第二次携带该令牌才能删除指定的本地卡片。[internal/mcpapp/server.go:buildToolResult] [internal/mcpapp/server.go:coerceArguments] [internal/mcpapp/agent.go:actDeleteCard]

<details>
<summary>查看两端共用的工具</summary>

### 模型可见工具

| 工具名 | 作用 |
| :--- | :--- |
| `open_sideread` | 在侧栏打开 SideRead 书架，或定位到指定 Zotero EPUB/PDF、本地 PDF/Markdown、章节页码或搜索词。 |
| `sideread_list_library` | 检索 Zotero EPUB 与 PDF 馆藏以及最近打开的本地 PDF 或 Markdown 文档。 |
| `sideread_get_reading_context` | 读取当前在读书目的元数据、阅读进度、周边正文摘录以及可选标注内容。 |
| `sideread_set_recommendations` | 在 SideRead 书架顶置项目相关的 Zotero 与外部阅读推荐，或清空推荐。 |
| `sideread_query` | 深度领域只读查询：支持 `snapshot`（<= 64 KiB 摘要，PDF 额外返回 `pdfEngine` `"darkline"` 或 `"builtin"`）、`toc`、`chapter` 纯文本块分页、`search`、按条件过滤 `cards` 以及转义围栏的 Markdown `outline`。 |
| `sideread_act` | 使用 `workspace` 控制已配对面板，也支持 `upsert_card`、两步 `confirmToken` 门禁 `delete_card`、`save_progress` 与定向局部合并 `update_reader_state`。 |

### App 内部工具 `visibility: ["app"]`

| 工具名 | 作用 |
| :--- | :--- |
| `sideread_app_workspace_channel` | 配对当前面板，在内存中收取指令和确认回执。 |
| `sideread_app_workspace_batch` | 校验卡片版本，在同一事务中保存卡片、锚点、高亮和分组。 |
| `sideread_app_bootstrap` | 加载排版与主题偏好、Zotero 集合树、推荐清单与最近阅读记录。 |
| `sideread_app_clear_recommendations` | 清空书架上顶置的项目阅读推荐。 |
| `sideread_app_list_books` | 按关键词、集合以及 EPUB、PDF、Markdown 文档类型分页查询书架并附带缓存封面。 |
| `sideread_app_open_book` | 打开馆藏条目或本地 PDF/Markdown 路径，返回目录树、进度、阅读器状态、卡片计数与首章内容。 |
| `sideread_app_get_chapter` | 按 `chapterHref` 或 `spineIndex` 读取章节 HTML、带行级 `lines` 几何的 `PDFPageLayout` 版面块以及按字节预算分页的内联标注与卡片。 |
| `sideread_app_get_asset` | 按需获取章节配图、`pdf:page:` 整页位图、`pdf:tile:<page>:<dpi>:<x0>,<y0>,<x1>,<y1>` 缩放高分视口瓦片或 `pdf:crop:` 归一化裁剪图像 `data:` URI（支持 `?theme=dark` Oklab 深色渲染）。 |
| `sideread_app_save_progress` | 持久化当前章节或页码、`blockId`、段内偏移比例与全书百分比。 |
| `sideread_app_save_prefs` | 持久化主题模式、字体族、字号与行高设置。 |
| `sideread_app_list_highlights` | 按字节预算分页拉取整书或单章划线列表。 |
| `sideread_app_note_drafts` | 按文档列出、保存或删除本地边注草稿。 |
| `sideread_app_upsert_card` | 新增或更新主动阅读卡片，保存角色、颜色、多处文本或 PDF 框选锚点、分组排序与悬浮几何状态。 |
| `sideread_app_delete_card` | 按 ID 删除本地主动阅读卡片，拒绝修改只读 Zotero 原生标注。 |
| `sideread_app_list_cards` | 分页拉取整书、单章或跨书全局钉住的卡片列表，自动合并 Zotero PDF 只读标注投影。 |
| `sideread_app_save_reader_state` | 持久化单书 PDF 视图模式、上下文保留窗口、仅看标注开关、段落折叠区间、折角书签与卡片分组。 |
| `sideread_app_search_book` | 执行全书或单章单页检索，3 字及以上走 FTS5 trigram，1 至 2 字回退转义 `LIKE`。 |
| `sideread_app_build_context` | 将选区引文、当前章节或按组排序的卡片提纲格式化为带出处的 Markdown 对话上下文。 |

</details>

## 结构化 CLI（`--json`）

直接运行 `agy-sideread` 启动 MCP stdio 服务，保留原有的 AGY 入口。通用客户端可用 `SIDEREAD_HOST=mcp agy-sideread`，也可直接使用插件包内的 `scripts/reader`，只声明标准 MCP Apps 入口。AGY 和 Codex 插件各自指定宿主模式。

`./scripts/install --link-cli` 可以把 AGY 程序链接到 `~/.local/bin`。独立 CLI 默认使用系统配置目录下的 `agy-sideread`。要访问某个插件的笔记，请用 `--data-dir` 指向该插件的数据目录，并检查是否设置了优先级更高的 `AGY_SIDEREAD_DATA_DIR`。详见[命令行约定](./cmd/agy-sideread/README.md)。

```bash
agy-sideread schema --json
agy-sideread library --filter markdown --limit 10 --json
agy-sideread snapshot --markdown ./notes.md --allowed-roots . --json
agy-sideread query chapter --doc 'md:<hash>' --block-start 0 --block-limit 20 --json
agy-sideread act upsert-card --doc 'md:<hash>' --input '{"role":"synthesis","color":"amber","title":"核心论点","bodyMarkdown":"..."}' --json

# 跨进程两步删除门禁：
# 第一步向 stdout 输出带 confirmToken 的 confirmation_required JSON，退出码为 4
agy-sideread act delete-card --card-id '<id>' --json
# 第二步消耗 120 秒一次性令牌完成删除，退出码为 0
agy-sideread act delete-card --card-id '<id>' --confirm-token 'cfm1.<hex>' --json
```

| 子命令 | 说明 |
| :--- | :--- |
| `schema` | 输出机器可读的 CLI 命令、参数、模型可见 MCP 工具与退出码表，不触碰 SQLite 或 Zotero。 |
| `library` | 检索 Zotero 与最近本地文档（`--query`、`--collection`、`--filter`、`--limit`）。 |
| `snapshot` | 获取 `<= 64 KiB` 紧凑文档快照（`--doc`、`--markdown` 或 `--pdf`）。 |
| `query <action>` | 执行 `toc`、`chapter`、`search`、`cards` 或 `outline` 查询（`--doc`、`--chapter`、`--spine`、`--block-start`、`--block-limit`、`--query`、`--scope`、`--role`、`--color`、`--group`、`--pinned`、`--mode`、`--card-ids`、`--quote`、`--note`、`--limit`、`--offset`）。 |
| `act <action>` | 执行 `upsert-card`、`delete-card`、`save-progress` 或 `update-state`（`--input -\|<json>`、`--doc`、`--card-id`、`--confirm-token`）。 |
| `query export-references` | 从 `--markdown` 指定的文件或多个 `--url` 参数提取 Codex 引文链接，在 `--output` 指定的位置新建清单。 |
| `act import-references` | 用 `--input -` 读取清单并预检，再次执行时用 `--confirm-token` 传入预检返回的令牌，添加本地映射。 |

### 确定性退出码

| 退出码 | 含义 |
| :--- | :--- |
| `0` | 执行成功。 |
| `2` | 用法错误、未知子命令、非法 JSON 或输入参数不合法。 |
| `3` | 目标文档、卡片或文件不存在。 |
| `4` | 策略拒绝（`--allowed-roots` 越界或 `zotero-readonly` 只读标注）或 `delete-card`、`import-references` 需要确认（确认 JSON 输出到 `stdout`）。 |
| `5` | 存储、SQLite、Zotero 或其他意外 I/O 错误。 |

启用 `--json` 时，普通错误会以 `{"error":"...","code":N}` 写入 `stderr` 以保持 `stdout` 干净（需要确认时，预检结果输出到 `stdout`，退出码为 `4`）。

## 只读 Zotero CLI（`--headless-json`）

`agy-sideread --headless-json` 从标准输入读取一个 v1 JSON 请求，向标准输出写入一个 JSON 响应。即使退出码为 `0`，也要检查 `ok` 和 `error`。用 `ZOTERO_DATA_DIR` 指定包含 `zotero.sqlite` 的目录，默认是 `~/Zotero`。

```bash
echo '{"v":1,"libraryId":"personal","action":"resolve","query":"Darwin"}' | agy-sideread --headless-json
```

用返回的条目键和附件键调用 `toc`、`search`、`read` 或 `annotations`。续读时把 `nextLocator` 原样传给下一次请求的 `locator`，保留 PDF 页内或 EPUB 块内的 `charOffset`。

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

## 系统验证

后端可单独运行 `go test ./...`，前端可运行 `npm --prefix ui test`。修改两端共用的界面后，应分别在 Codex 与 Antigravity 验证开书、选文和保存卡片。

本地开发需要 Go `1.27.4+` 与 Node.js `22+`。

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
- 核心依赖包括 [klippa-app/go-pdfium](https://github.com/klippa-app/go-pdfium)、[yuin/goldmark](https://github.com/yuin/goldmark)、[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite)、[modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk) 与 [@modelcontextprotocol/ext-apps](https://github.com/modelcontextprotocol/ext-apps)。

## 许可协议

[Semantic Craft No-Claude License 1.0 (Claude / Anthropic Prohibited)](./LICENSE)
