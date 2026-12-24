# epub

## Overview

通过 Readium 读取本地 EPUB。Markdown 复用这里的 HTML 清理和图片处理，PDF 也使用这里定义的章节和目录结构。

## Interface

- 用 `NewCache` 建立缓存。用 `Info` 取阅读顺序和目录，`Chapter` 返回 `ChapterContent` 与文本块，`IndexChapter` 跳过图片并返回可索引的章节。[epub.go:NewCache] [epub.go:Cache.Info] [epub.go:Cache.Chapter] [epub.go:Cache.IndexChapter] [content.go:ChapterContent]
- `CleanHTML` 返回清理后的 HTML、标题、各级标题和文本块。`ImageHref` 解析相对图片路径，`ReadImageFile`、`ImageMIME` 和 `AssetData` 负责读取、识别和编码图片。[html.go:CleanHTML] [html.go:ImageHref] [images.go:ReadImageFile] [images.go:ImageMIME] [images.go:AssetData]
- `Asset` 按书内路径加载图片。`Cover` 优先用出版物声明的封面，再尝试首章图片，找不到可用封面时可返回空字符串。[epub.go:Cache.Asset] [epub.go:Cache.Cover]

## Invariants

- 非空 `href` 优先于从 0 开始的索引，两者都缺省时选首章。章节必须在阅读顺序内，读取上限为 8 MiB。[epub.go:Cache.chapter] [epub.go:maxChapterBytes]
- 清理时移除脚本等元素。HTML 的 `data-block-id` 和文本块的 `BlockID` 从 `b0` 同步编号，搜索结果靠它定位。每章内嵌图片共用 256 KiB，超出剩余额度的图片保留 `data-sr-asset` 供延后读取。[html.go:cleaner.append] [html.go:CleanHTML] [html.go:cleaner.appendImage]

## Side Effects

- 持锁读取 ZIP，按绝对路径和文件状态复用出版物。文件变化或超过容量时关闭被淘汰的出版物，调用方应在退出时调用 `Close` 释放剩余资源。[epub.go:Cache.get] [epub.go:Cache.evict] [epub.go:Cache.Close]

## Verification

- 在仓库根目录运行 `go test ./internal/epub`。
