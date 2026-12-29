# discovery

## Overview

为指定版本的 PDF 获取段落候选和排名。候选只提供定位线索，原文和署名由 `passage` 从本机文件核对。

## Interface

- `Provider.Search` 接收 `Publication`、问题和检索模式，返回包含候选页、文本、渠道和关键词的 `Result`。命令行实现为 `Command.Search`。[search.go:Provider] [search.go:Candidate] [command.go:Command.Search]
- `Searcher.Find` 返回 `Ranking`。首次查询传空游标，翻页时复用排名的 `ID`。[search.go:Searcher.Find]

## Invariants

- 必须提供检索服务、条目键、附件键和 SHA-256，且结果的已索引页数须大于零。首次检索先用 `hybrid`，失败且上下文仍有效时再试 `keyword`。[search.go:Searcher.Find] [search.go:Searcher.fetch]
- 游标须匹配版本、问题和未过期的排名。失配返回 `ranking expired`，不会重新发送问题。[search.go:Searcher.Find]

## Side Effects

- 同一条目、附件、文件摘要和问题的并发请求共享一次检索。单个请求取消后，其他请求仍可继续。最后一个请求取消时停止检索，迟到的结果不会覆盖重试。[search.go:Searcher.Find] [search.go:Searcher.run]
- 锁只保护缓存和正在执行的查询记录。每个 `Searcher` 最多保留 4 份排名，每份有效 10 分钟。外部程序默认可并行执行，设置 `SIDEREAD_NO_PARALLEL_SEARCH=1` 可让外部调用逐个执行，已缓存的翻页仍能直接返回。[search.go:Searcher.fetch]
- 启动配置的命令并传入 `passages`、版本标识、模式和问题。单次调用超时 25 秒，标准输出限 16 MiB，最多接收 1,024 个候选。[command.go:Command.Search] [command.go:boundedBuffer.Write]

## Verification

- 运行 `go test -race ./internal/discovery` 验证并发、取消、翻页和回退。用 `go test -run '^$' -bench BenchmarkPagingDuringSearch ./internal/discovery` 复测。`paging-ns/op` 单独计量另一本书读取已有排名的耗时，`ns/op` 包含模拟检索的 200 毫秒等待。

## Connecting your own search provider

SideRead searches locally unless you explicitly configure an executable. This is optional for all hosts. To enable it for one process, set `SIDEREAD_PASSAGES` to the absolute path of a trusted program. Set it to an empty string to disable external search for that process. For desktop hosts that do not inherit a shell environment, install your adapter at `${XDG_CONFIG_HOME:-$HOME/.config}/sideread/passages` with owner-only execute permission. Restart the host's MCP server. Remove that file to return to the local default. Keep provider credentials and indexes outside the plugin.

Different searches may invoke the provider concurrently. Set `SIDEREAD_NO_PARALLEL_SEARCH=1` for a provider that requires serial execution. Cached pages remain available during a search.

自定义程序只在用户提交有条目和附件标识的 Zotero PDF 混合检索时收到查询。命令行参数可能出现在本机进程列表中。不要把密钥作为参数传递。请将适配器放在自己的配置目录中，并确保只有自己可以修改。接口示例如下。

```sh
passages passages --item ITEM --attachment ATTACHMENT --sha256 HEX --mode hybrid --json -- "search terms"
```

The first word is your executable. The second is a literal subcommand. Verify the edition digest, search only the matching index and emit one JSON object on stdout. Use one-based physical PDF pages and verbatim text. Log only to stderr. Never put keys in the response.

```json
{"ok":true,"data":{"indexedPages":1,"truncated":false,"matches":[{"page":1,"text":"Exact passage from the PDF","channels":["keyword","vector"],"terms":["passage"]}]}}
```

Return nonzero if the index is unavailable. The reader retries with `--mode keyword`, then searches locally if needed. It verifies each candidate against the open PDF. The provider never needs the reader database, user annotations or a particular model vendor.
