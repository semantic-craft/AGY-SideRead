# mcpapp

## Overview

组织 SideRead 的 MCP 服务。模型和侧栏共享书库、文档缓存与本地状态，各自使用不同的工具入口。修改工具时先看注册位置和可见范围，再追到对应处理函数。

## Interface

- `New` 或 `NewWithOptions` 创建 `App`。`Run` 使用 stdio，`Connect` 接受指定的 MCP 传输，结束时调用 `Close`。[server.go:New] [server.go:NewWithOptions] [server.go:App.Run] [server.go:App.Connect] [server.go:App.Close]
- `Options.Host` 决定 `open_sideread` 的入口、面板资源和打开行为。AGY 注册侧栏和全局入口，通用 MCP 使用标准 MCP Apps 元数据，两者空参续读。Codex 空参打开书架，另提供会话、深链接、按书复用标签、`sideread_reference` 和面板专用的 `resolve_link`。三种模式共用 `citation` 和 `passages`。面板工具统一带 `sideread_app_` 前缀。[host.go:Host.register] [codex.go:App.registerCodex] [passages.go:App.registerPassages] [server.go:addAppTool]
- `OpenSideRead`、`ListLibrary` 和 `ReadingContext` 可直接调用。`sideread_query` 由 `Query` 分派快照、目录、章节、搜索、卡片与提纲查询。`sideread_act` 由 `Act` 分派卡片写入和删除、进度保存与阅读状态更新。[books.go:App.OpenSideRead] [books.go:App.ListLibrary] [reading.go:App.ReadingContext] [agent.go:App.Query] [agent.go:App.Act]

## Invariants

- 普通续读的 `open_sideread` 结果标记 `resume: true`，随附上次记录的位置供旧客户端显示。面板在前一次写入结束后通过 `open_book` 读取最新进度。显式跳转只传指定的页、章节或正文块。[books.go:App.openSideRead] [books.go:App.openBook]
- 允许目录限制本地 Markdown 和 PDF，`zotero:` 文档走书库路径。向模型返回标记为不可信的文档内容时添加提示和 `untrustedContent` 元数据，侧栏专用结果跳过文本副本。[policy.go:App.checkBookPolicy] [policy.go:App.pdfPath] [server.go:buildToolResult]
- Zotero PDF 批注可与本地卡片合并展示，但不能修改或删除。模型调用 `delete_card` 时，首次返回 `confirmation_required`，再次调用须带 120 秒内有效、绑定操作、文档及卡片的一次性令牌。侧栏的 `sideread_app_delete_card` 直接删除本地卡片。[cards.go:App.collectCards] [cards.go:App.upsertCard] [cards.go:App.deleteCard] [agent.go:App.actDeleteCard] [confirm.go:confirmTTL] [confirm.go:confirmStore.Issue] [confirm.go:confirmStore.Consume]
- PDF 段落翻页时沿用 `ranking`，将上次的 `nextOffset` 作为本次的 `offset`，因为偏移量包含已核查但无法定位的候选。首次缺少同版本排名时改用本地搜索。侧栏请求 `citation` 时须确认每段选文在当前页唯一出现。[passages.go:App.passages] [passages.go:App.citation]
- 引文 URL 绑定文档 ID 和本机记录的原始 JSON 字节。解析时重读原文件和目标块，文档或段落摘要有变化即拒绝跳转。`ReferenceOptions` 只包含目录配置。清单迁移复用同一套校验，预览只读本机 OCR 缓存，确认后才写入缺少的映射。[references.go:checkPassage] [reference_store.go:encodeReference] [transfer.go:ImportReferences]

## Side Effects

- 初始化会打开 SideRead 数据库。即使指定 `ReadOnly`，数据库缺失或未初始化时也会回退到可写打开。打开书籍会索引首个显示的章节并更新最近阅读。全书搜索按需建索引，PDF 索引使用与 OCR 一致的来源键。直接通过 Zotero 检索无需先将书加入最近阅读。[server.go:NewWithOptions] [books.go:App.openBook] [reading.go:App.searchBook] [reading.go:App.bookIndex]
- `sideread_set_recommendations` 会替换书架推荐。传入 `clear: true` 或空的 `items` 都会清空推荐，调用前应先核对候选列表。[recommendations.go:App.setRecommendations]
- 持久化确认令牌时使用进程内互斥锁和文件锁。`referenceStore` 在首次保存或导入时才创建数据目录下的 `references`。引文目录是否存在不影响工具注册。配置段落命令后，语义检索可能将问题发送给嵌入服务。[confirm.go:confirmStore.withLock] [reference_store.go:referenceStore.save] [reference_store.go:referenceStore.install]

## Verification

- 在仓库根目录运行 `go test ./internal/mcpapp`。`./scripts/check` 还会用同一可执行文件和数据目录验证三种宿主模式与旧版入口。[host_test.go:testStdioHostModes]
