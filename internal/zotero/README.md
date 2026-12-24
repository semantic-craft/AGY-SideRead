# zotero

## Overview

从 Zotero 本地数据库的私有副本读取书目、分类和批注。书目保留原附件路径，正文由对应格式的阅读器打开。

## Interface

- `New(dir, dataDir)` 分别接收 Zotero 目录和 SideRead 数据目录。`Library.Load` 返回包含 `BookItem` 和 `CollectionNode` 的 `Catalog`，用完调用 `Close`。[snapshot.go:New] [snapshot.go:Library.Load] [catalog.go:Catalog] [snapshot.go:Library.Close]
- `Catalog.Lookup` 按键查书。`BookItem.ItemKey` 优先返回父条目键，独立附件返回附件键。读取批注时须向 `Library.Annotations` 传入附件键。[catalog.go:Catalog.Lookup] [catalog.go:BookItem.ItemKey] [snapshot.go:Library.Annotations]
- `AnnotationItem` 包含原色、映射色、页索引和矩形。`MapAnnotationColor` 将未知色归为 `amber`。缺少批注表时返回空列表。[annotations.go:AnnotationItem] [annotations.go:MapAnnotationColor] [annotations.go:readAnnotations]

## Invariants

- `zotero:<key>` 只查附件。裸键先查附件再查父条目，按父条目选书时优先 EPUB。指定 PDF 版本时应使用它自己的附件键。[catalog.go:Catalog.Lookup] [catalog.go:readCatalog]
- 复用目录前检查主库和 WAL 的存在性、修改时间与大小。复制期间状态变化会重试，总共最多尝试 4 次。SQLite 只以只读模式打开副本。[snapshot.go:Library.sourceState] [snapshot.go:Library.loadLocked] [snapshot.go:Library.refresh] [snapshot.go:openSnapshotDB]

## Side Effects

- 在 `dataDir/zotero-cache` 下复制主库及可用的 WAL、SHM，成功刷新后移除旧快照。`Close` 清理当前实例的快照目录。刷新时还会清理进程已退出且超过 10 分钟的其他阅读器快照目录。[snapshot.go:Library.refresh] [snapshot.go:Library.loadLocked] [snapshot.go:Library.Close] [snapshot.go:sweepStaleReaders]
- 解析 `attachments:` 路径时优先读绝对路径配置 `AGY_SIDEREAD_ZOTERO_LINKED_DIR`，再查 Zotero 的 `prefs.js`。无法确定基目录时，链接附件的源路径留空。[catalog.go:linkedBase] [catalog.go:attachmentPath]

## Verification

- 在仓库根目录运行 `go test ./internal/zotero`。
