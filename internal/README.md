# internal

## Overview

从 [mcpapp](./mcpapp/README.md) 可以追踪一次开书请求。它先按附件键或本地路径确定文档，再由对应格式的阅读器生成章节和文本块。阅读进度、卡片和搜索索引存入 SideRead 自己的数据库。需要核对 PDF 引文时，检索和原文定位分两步完成。

## Subdirectories & Boundaries

- [mcpapp](./mcpapp/README.md) 注册 Antigravity 和 Codex 工具，区分模型与侧栏权限，协调开书、查询、写入和引文跳转。
- [zotero](./zotero/README.md) 从私有快照读取书目、分类和批注，解析附件所在路径。
- [epub](./epub/README.md) 读取 EPUB 目录、章节与图片，定义各格式共用的章节和文本块结构。
- [markdown](./markdown/README.md) 将本地 Markdown 转成单章文档，检查正文和相对图片的访问范围。
- [pdf](./pdf/README.md) 提取重排文本和原页坐标，渲染页面与瓦片，按需调用 OCR。
- [store](./store/README.md) 管理 SideRead 的 SQLite 数据库、全文索引和 OCR 缓存。
- [discovery](./discovery/README.md) 按文件版本检索候选段落，缓存排名供翻页使用。
- [passage](./passage/README.md) 对照当前 PDF 的文本块和书签定位引文，核实页码、篇名和作者。
