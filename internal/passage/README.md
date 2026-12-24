# passage

## Overview

用当前 PDF 的文本块和书签核对候选段落。检索服务给出线索，实际引文取自阅读器正在显示的版本。

## Interface

- `Locate` 根据候选文本和关键词返回本地块 ID 与摘录，无法确定时二者均为空。`ContainsAll` 检查已保存的选文是否仍能在本页唯一定位。[locate.go:Locate] [locate.go:ContainsAll]
- `Cite` 返回含物理页码、可选印刷页码、篇名和作者的 `Citation`。`Match` 另附章节路径、块 ID、摘录与检索渠道。[citation.go:Cite] [citation.go:Citation] [citation.go:Match]

## Invariants

- 匹配时忽略空白，返回时保留本地原文的空白。摘录最多含 360 个非空白字符。核对多条选文时，列表和每条选文都须非空，且每条在整页拼接文本中只出现一次。[locate.go:Locate] [locate.go:excerpt] [locate.go:ContainsAll]
- 物理页码从 1 开始，页标签与物理页码相同时省略印刷页码。从最近的书签逐级向上查找，只有篇首页同时匹配标题和署名才填写篇名及作者。[citation.go:cite] [citation.go:containing] [citation.go:byline]

## Side Effects

- `Cite` 通过 PDF 缓存读取目录和候选篇首页。元数据读取失败时返回空引用，无法确认署名时保留已核实的页码。[citation.go:Cite] [citation.go:cite]

## Verification

- 在仓库根目录运行 `go test ./internal/passage`。
