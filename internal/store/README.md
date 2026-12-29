# store

## Overview

管理 SideRead 自己的 `sideread.sqlite`。阅读进度、卡片和偏好需要保留，全文索引、封面和 OCR 结果可按源文件状态更新。

## Interface

- `Open` 打开或初始化数据库，`OpenReadOnly` 只打开已存在且 `user_version >= 1` 的库。用完调用 `Close`。[store.go:Open] [store.go:OpenReadOnly] [store.go:Store.Close]
- `TouchDoc` 和 `Recent` 维护最近阅读。`SaveProgress`、`SaveReaderState`、`SavePrefs` 和 `SaveRecommendations` 分别保存进度、文档状态、偏好和书架推荐。[store.go:Store.TouchDoc] [store.go:Store.Recent] [store.go:Store.SaveProgress] [cards.go:Store.SaveReaderState] [store.go:Store.SavePrefs] [recommendations.go:Store.SaveRecommendations]
- 用 `Cards`、`UpsertCard`、`DeleteCard` 读写卡片。`Highlights` 仍提供高亮查询。[cards.go:Store.Cards] [cards.go:Store.UpsertCard] [cards.go:Store.DeleteCard] [highlights.go:Store.Highlights]
- `Index` 和 `PDFIndex` 返回绑定到文档和文件版本的 `BookIndex`。`Ready` 检查整书索引，`IndexChapter` 和 `IndexBook` 写入文本块。`Search` 可按章节过滤。封面和 OCR 分别通过 `Cover` 和 `GetPDFOCRPage` 读取。[search.go:Store.Index] [search.go:Store.PDFIndex] [search.go:BookIndex.Ready] [search.go:BookIndex.IndexChapter] [search.go:BookIndex.IndexBook] [search.go:Store.Search] [store.go:Store.Cover] [ocr.go:Store.GetPDFOCRPage]

## Invariants

- 进度与文档状态只接受时间戳不早于现有记录的更新。传 0 时自动填入当前毫秒时间，较旧的写入可能成功返回但不改变记录。[store.go:Store.SaveProgress] [cards.go:Store.SaveReaderState]
- `zotero-ann:` 标识只读批注。同一卡片 ID 不能移到另一文档，`highlight` 和 `excerpt` 至少需要一个锚点。[cards.go:IsReadOnlyCardID] [cards.go:Store.UpsertCard]
- 整书索引要求来源、文件状态和解析引擎匹配且 `indexed_at > 0`。少于 3 个字符的非空搜索词用转义后的 `LIKE`，其余走 FTS5 trigram。最多返回 100 条并报告是否截断。[search.go:BookIndex.Ready] [search.go:Store.Search] [store.go:schema]

## Side Effects

- 写模式启用 WAL，通过 `BEGIN IMMEDIATE` 串行迁移。版本 1 升到 2 时创建 `pdf_ocr_cache`，清空 `chapter_index_meta`、`chapter_blocks` 和 `chapter_fts`，供下次重建。[store.go:ensureSchema] [ocr.go:pdfOCRSchema]
- 版本 3 新增 `pdf_index_sources`，只记录文档 ID 与 OCR 来源键不同的关联。旧库不清空索引。只读打开 v1 或 v2 时只信任直接匹配的文档 ID，不创建表。缺少来源记录的 Zotero PDF 首次按需重建，已有 OCR 文字仍可复用。[search.go:pdfIndexSchema] [search.go:BookIndex.state]
- `UpsertCard` 在同一事务中更新 `cards`、替换 `card_anchors`，并按首个可用的流式高亮或摘录锚点同步 `highlights`。[cards.go:Store.UpsertCard] [cards.go:replaceCardAnchorsTx]
- `PutPDFOCRPage` 在只读模式跳过写入。非空 OCR 和索引失效在同一事务中提交。只标记同一来源且修改时间和大小匹配的索引，包含同一 PDF 的本地与 Zotero 入口。大小的正负区分内置引擎与 Darkline。设置 `SIDEREAD_NO_OCR_INDEX_LOOKUP=1` 可回退到扫描，仍逐条核对来源和版本。[ocr.go:Store.PutPDFOCRPage] [search.go:invalidatePDFIndexes]

## Verification

- 在仓库根目录运行 `go test ./internal/store`。`go test -run '^$' -bench '^BenchmarkOCRIndexInvalidation$' -benchtime=15x -benchmem ./internal/store` 复测 256 份文件状态相同的索引，`invalidated/op` 统计一次写入后需重建的索引数。
