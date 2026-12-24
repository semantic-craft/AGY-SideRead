# discovery

## Overview

为指定版本的 PDF 获取段落候选和排名。候选只提供定位线索，原文和署名由 `passage` 从本机文件核对。

## Interface

- `Provider.Search` 接收 `Publication`、问题和检索模式，返回包含候选页、文本、渠道和关键词的 `Result`。命令行实现为 `Command.Search`。[search.go:Provider] [search.go:Candidate] [command.go:Command.Search]
- `Searcher.Find` 返回 `Ranking`。首次查询传空游标，翻页时复用排名的 `ID`。[search.go:Searcher.Find]

## Invariants

- 必须提供检索服务、条目键、附件键和 SHA-256，且结果的已索引页数须大于零。首次检索先用 `hybrid`，失败且上下文仍有效时再试 `keyword`。[search.go:Searcher.Find]
- 游标须匹配版本、问题和未过期的排名。失配返回 `ranking expired`，不会重新发送问题。[search.go:Searcher.Find]

## Side Effects

- 查缓存和调用服务期间持有同一把互斥锁。每个 `Searcher` 最多保留 4 份排名，每份有效 10 分钟。[search.go:Searcher.Find]
- 启动配置的命令并传入 `passages`、版本标识、模式和问题。单次调用超时 25 秒，标准输出限 16 MiB，最多接收 1,024 个候选。[command.go:Command.Search] [command.go:boundedBuffer.Write]

## Verification

- 在仓库根目录运行 `go test ./internal/discovery`。
