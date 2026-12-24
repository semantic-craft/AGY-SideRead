# markdown

## Overview

将本地 Markdown 渲染为单章文档。Goldmark 生成的 HTML 经 `epub.CleanHTML` 清理后，正文、目录和索引共用同一组锚点与文本块。

## Interface

- `Open` 不限定根目录。需要限制访问范围时用 `OpenWithRoots`，或先用 `CheckPathWithRoots` 检查路径。返回的 `Document` 包含路径、文件状态、章节、目录和文本块。[markdown.go:Open] [markdown.go:OpenWithRoots] [markdown.go:CheckPathWithRoots] [markdown.go:Document]
- `Document.Asset` 按文内图片路径返回数据 URI 和 MIME 类型。[markdown.go:Document.Asset]

## Invariants

- 仅接收不超过 8 MiB 的 `.md` 和 `.markdown` 文件。文档 ID 取自绝对路径的摘要，章节固定为 `document.md`。[markdown.go:OpenWithRoots] [markdown.go:ChapterHref]
- 标题依次取首个非空一级标题、YAML 元数据的 `title`、不含扩展名的文件名。目录只收录有锚点和标题的前四级标题。[markdown.go:OpenWithRoots] [markdown.go:frontmatter] [markdown.go:headingsTOC]
- 指定根目录时按解析符号链接后的路径判断范围。图片必须使用相对路径，只有解析文档时成功登记的图片才能再取，取图时重新检查范围。[markdown.go:resolveWithinRoots] [markdown.go:Document.readImage] [markdown.go:Document.Asset]

## Side Effects

- 打开文档时读取正文和引用的本地图片，将可用图片路径记入文档的内存映射。`Asset` 会重新读盘。[markdown.go:OpenWithRoots] [markdown.go:Document.readImage] [markdown.go:Document.Asset]

## Verification

- 在仓库根目录运行 `go test ./internal/markdown`。
