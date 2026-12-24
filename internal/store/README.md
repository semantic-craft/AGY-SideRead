# store

## Overview

管理 SideRead 自己的 `sideread.sqlite`。阅读进度、卡片和偏好需要保留，全文索引、封面和 OCR 结果可按源文件状态更新。

## Interface

- `Open` 打开或初始化数据库，`OpenReadOnly` 只打开已存在且 `user_version >= 1` 的库。用完调用 `Close`。[store.go:Open] [store.go:OpenReadOnly] [store.go:Store.Close]
- `TouchDoc` 和 `Recent` 维护最近阅读。`SaveProgress`、`SaveReaderState`、`SavePrefs` 和 `SaveRecommendations` 分别保存进度、文档状态、偏好和书架推荐。[store.go:Store.TouchDoc] [store.go:Store.Recent] [store.go:Store.SaveProgress] [cards.go:Store.SaveReaderState] [store.go:Store.SavePrefs] [recommendations.go:Store.SaveRecommendations]
- 用 `Cards`、`UpsertCard`、`DeleteCard` 读写卡片。`Highlights` 仍提供高亮查询。[cards.go:Store.Cards] [cards.go:Store.UpsertCard] [cards.go:Store.DeleteCard] [highlights.go:Store.Highlights]
- `IndexChapter` 和 `IndexBook` 写入文本块，`BookIndexed` 判断整书索引是否有效。`Search` 可按章节过滤。封面和 OCR 分别通过 `Cover` 和 `GetPDFOCRPage` 读取。[search.go:Store.IndexChapter] [search.go:Store.IndexBook] [search.go:Store.BookIndexed] [search.go:Store.Search] [store.go:Store.Cover] [ocr.go:Store.GetPDFOCRPage]

## Invariants

- 进度与文档状态只接受时间戳不早于现有记录的更新。传 0 时自动填入当前毫秒时间，较旧的写入可能成功返回但不改变记录。[store.go:Store.SaveProgress] [cards.go:Store.SaveReaderState]
- `zotero-ann:` 标识只读批注。同一卡片 ID 不能移到另一文档，`highlight` 和 `excerpt` 至少需要一个锚点。[cards.go:IsReadOnlyCardID] [cards.go:Store.UpsertCard]
- 整书索引要求文件状态匹配且 `indexed_at > 0`。少于 3 个字符的非空搜索词用转义后的 `LIKE`，其余走 FTS5 trigram。最多返回 100 条并报告是否截断。[search.go:Store.BookIndexed] [search.go:Store.Search] [store.go:schema]

## Side Effects

- 写模式启用 WAL，通过 `BEGIN IMMEDIATE` 串行迁移。版本 1 升到 2 时创建 `pdf_ocr_cache`，清空 `chapter_index_meta`、`chapter_blocks` 和 `chapter_fts`，供下次重建。[store.go:ensureSchema] [ocr.go:pdfOCRSchema]
- `UpsertCard` 在同一事务中更新 `cards`、替换 `card_anchors`，并按首个可用的流式高亮或摘录锚点同步 `highlights`。[cards.go:Store.UpsertCard] [cards.go:replaceCardAnchorsTx]
- `PutPDFOCRPage` 在只读模式跳过写入。写入非空识别结果后，尝试将修改时间和文件大小绝对值匹配的整书索引标为不完整。[ocr.go:Store.PutPDFOCRPage]

## Verification

- 在仓库根目录运行 `go test ./internal/store`。
