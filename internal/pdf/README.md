# pdf

## Overview

把 PDF 的每一页作为一章，提供重排正文、原页文字位置和搜索文本。PDFium 负责物理页面，Darkline 可提供跨页段落。没有可提取文本的页面还可尝试 OCR。

## Interface

- `ResolvePath` 或 `ResolvePathWithRoots` 校验本地 PDF，`DocID` 根据绝对路径生成文档 ID。指定根目录时，`CheckPathWithRoots` 检查解析符号链接后的路径。[pdf.go:ResolvePath] [pdf.go:ResolvePathWithRoots] [pdf.go:DocID] [pdf.go:CheckPathWithRoots]
- 通过 `NewCache` 创建缓存。`Info` 返回页面元数据和目录，`Chapter` 返回正文、版面及文本块，`IndexPage` 只返回可索引的章节数据。[pdf.go:NewCache] [pdf.go:Cache.Info] [pdf.go:Cache.Chapter] [pdf.go:Cache.IndexPage]
- `Cover` 生成封面，`Asset` 渲染整页、裁切图或瓦片。`ActiveEngine` 报告 Darkline 是否可用，单页仍可能使用 PDFium。`ConfigureOCR` 接收 `OCRCacheStore` 和数据目录。[render.go:Cache.Cover] [render.go:Cache.Asset] [darkline.go:ActiveEngine] [ocr.go:Cache.ConfigureOCR]

## Invariants

- 文件必须非空且不超过 128 MiB。章节地址优先于索引，首章为 `page:1`，对应索引 0 和整页资源 `pdf:page:0`。用 `PageHref` 和 `ParsePageHref` 转换。[pdf.go:Cache.get] [pdf.go:resolvePageIndex] [pdf.go:PageHref] [pdf.go:ParsePageHref] [render.go:parseAsset]
- 裁切图和瓦片使用 0 到 1 的坐标，矩形必须有正面积，瓦片分辨率为 144 至 360 DPI。内置 PDFium 与 Darkline 都用 PDF 原页的字符位置对齐选区，按块范围和完整文本核对，匹配失败时保留原有行信息。全文索引不保留选区坐标。[render.go:parseAsset] [selection.go:matchFlowRows]
- 内置重排按阅读顺序组织文字与插图，过滤与文字重叠的候选插图。生成 HTML、版面和索引块时优先为文字留出空间，页面内容预算为 380 KiB。[flow.go:structurePage] [figures.go:validFigure] [layout.go:maxPageHTMLBytes] [output.go:buildPageContent]
- Darkline 的跨页段落只索引一次。仅含上页续文的页面可用物理页文本补足显示，同时返回空的索引块列表，避免全书搜索重复命中。[pdf.go:document.extractPageContent]

## Side Effects

- 缓存持锁读取文件，按需初始化 PDFium WebAssembly 实例，源文件变化时淘汰旧文档。调用 `Close` 释放文件、实例和池。[pdf.go:Cache.get] [pdf.go:Cache.ensureInstance] [pdf.go:Cache.evict] [pdf.go:Cache.Close]
- 夜间渲染复用页面的配色判断，直接改写内存中的 RGBA 图像。[render.go:pageNight] [night.go:nightMode.apply]
- 可调用 `darkline export` 分批导出，每批最多 6 页，超时 15 秒。每份文档最多缓存 4 批，包括失败结果。[darkline.go:document.darklinePage] [darkline.go:exportFlow]
- `ExtractOCRRuns` 先查缓存，`AGY_SIDEREAD_DISABLE_OCR=1` 只禁用新识别。Darkline OCR 失败时，配置了数据目录的 macOS 可编译并运行 Vision 辅助程序，临时 PNG 用后删除。成功识别的空白页也会尝试写入缓存。[ocr.go:Cache.ExtractOCRRuns] [ocr.go:visionHelper] [ocr.go:visionOCR]

## Verification

- 在仓库根目录运行 `go test ./internal/pdf`。
