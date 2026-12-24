# SideRead 阅读面板

## Overview

`main.ts` 在书架和阅读器之间切换。`api.ts` 集中处理 MCP Apps 宿主通信，`state.ts` 定义书籍、章节、锚点和阅读状态的数据结构。每次打开文档都会创建一个阅读器实例。

## Interface

- `connect` 接收工具结果、取消通知、宿主主题和 OpenAI 深链。深链经 `resolve_link` 解析为打开目标。`call` 为 `Tools` 中的操作加上 `sideread_app_` 前缀，优先读取结构化响应，也能解析文本 JSON。[api.ts:connect] [main.ts:followLink] [api.ts:Tools] [api.ts:call] [api.ts:decode]
- `mountShelf` 按分类、格式或关键词列书。本地路径输入接受 `.pdf`、`.md` 和 `.markdown`。打开结果含 `reusePattern` 时，`bookTabs` 更新书籍标签和页面标题，并通知宿主可复用的链接模式。[shelf.ts:mountShelf] [shelf.ts:parseLocalFileInput] [books.ts:bookTabs] [api.ts:advertiseBooks]
- `mountReader` 管理章节跳转、折叠和阅读位置。`openDrawer` 提供目录、搜索与卡片列表。普通搜索调用 `search_book`，仅当 `bootstrap.passages` 为真且当前文档为 PDF 时才提供原文与出处。配置检索程序且有条目和附件标识时显示混合检索。[reader.ts:mountReader] [drawer.ts:openDrawer] [search-panel.ts:mountSearch]
- `mountHighlights` 处理正文选区，`mountPDFPageStage` 叠放页图、放大分片和文本层。原版页按行坐标放置文本，有完整有效的字符位置时按字分配宽度。没有行坐标的段落需切到重排视图选文。[pdf-view.ts:lineMarkup] 截图锚点包含归一化矩形、页索引、裁剪资源地址和重叠文本。[highlights.ts:mountHighlights] [pdf-view.ts:mountPDFPageStage] [pdf-view.ts:buildPDFCropAnchor]
- 脚注预览会清理返回箭头并把预览限制在 1,400 个字符内。图标由 `icon` 输出 SVG，自动化定位标识集中在 `TEST_IDS`。[footnotes.ts:cleanPreviewText] [icons.ts:icon] [selectors.ts:TEST_IDS]
- `mountPinLayer` 管理浮动卡片，`mountWorkbench` 管理分组、排序和提纲。复制或附加提纲前先提交工作台草稿，再按当前筛选结果生成 Markdown 或提交卡片 ID。[pin-layer.ts:mountPinLayer] [workbench.ts:mountWorkbench] [workbench.ts:formatWorkbenchOutlineMarkdown]

## Invariants

- 续读时，等旧阅读器写完进度，再取 `open_book` 的最新页码、段落和偏移。引文或显式指定的位置优先。[main.ts:activate] [reading-progress.ts:openingJump]
- 新的打开请求或章节跳转会取消前一次同类操作。`ToolQueue` 最多并发两个调用，等待中的前台请求优先于 `get_asset`。[main.ts:run] [reader.ts:go] [state.ts:ToolQueue] [api.ts:call]
- 混合检索只在明确提交后发起，问题上限为 512 个 Unicode 码点。续页沿用上次的 `ranking`。若排序标识、模式或候选总数变化，或偏移量未前进，界面拒绝拼接结果。[search-panel.ts:search] [search-panel.ts:render]
- 正文选区跨过未映射块时不创建锚点。原文定位忽略空白，保留 DOM 的 UTF-16 偏移，借助块 ID 仍无法消歧时不标亮。临时命中可展开折叠块，不改动保存的折叠范围。[highlights.ts:showSelection] [passages.ts:passageSpans] [passages.ts:createPassageFocus] [reader.ts:applyFolds]
- 只有本地卡片可删除或移动分组。`zotero-readonly` 卡片的浮窗位置只保留在当前会话中。[drawer.ts:renderCards] [workbench.ts:moveCardInWorkbench] [pin-layer.ts:persistPinGeometry]

## Side Effects

- 偏好、进度和文档状态各自按顺序保存。卡片加载完成后，阅读器按顺序处理卡片变更。翻到新页或新章节后，界面一显示就按顺序保存位置。滚动时仍延迟保存，恢复滚动位置期间跳过滚动写入。视口高度为零或阅读器已取消时跳过写入。`finish` 取消导航，等待进度、文档状态、浮卡、工作台、卡片和上下文操作完成。[api.ts:savePrefs] [reader.ts:mutate] [reader.ts:flushReaderState] [reader.ts:flush] [reading-progress.ts:ReadingProgress] [state.ts:shouldFlushProgress] [reader.ts:finish]
- 面板按宿主能力附加上下文、发送提问或请求打开外链。讨论文本分列原文、出处和个人感想，缺失的出处标为待核。[api.ts:updateContext] [api.ts:sendQuestion] [api.ts:openLink] [passages.ts:discussionText]
- PDF 流式重排、EPUB 和 Markdown 的边注草稿只保留在当前面板，按书、章节和选段区分。关闭单本书的标签会保留草稿，销毁面板时清空。复制、换色和收起不保存正文。原文或卡片失配时保留可复制的未定位草稿。[note-drafts.ts:NoteDrafts] [inline-notes.ts:mountInlineNotes]
- 原文检索只保留最近 12 本 PDF 的会话。用户启用外部检索后，检索命令可接收问题和版本标识，缺少同版索引时可退回当前 PDF 的关键词检索。[passages.ts:passageSession] [internal/mcpapp/passages.go:registerPassages] [internal/mcpapp/passages.go:passages]

## Verification

在仓库根目录运行 `npm --prefix ui run typecheck` 和 `npm --prefix ui test`。涉及页面交互时，可用[开发宿主](../harness/README.md)检查切书、恢复进度和卡片编辑。
