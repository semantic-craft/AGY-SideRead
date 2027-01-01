# agy-sideread

## Overview

同一程序既能作为 MCP 服务常驻，也能执行一次 CLI 命令。入口负责解析参数、选择宿主配置和返回退出码，文档与卡片操作交给 `internal/mcpapp`。

## Interface

- 单独运行 `agy-sideread --headless-json`，从标准输入读取一个 v1 JSON 请求，只读访问 `ZOTERO_DATA_DIR`（默认 `~/Zotero`）下的个人库快照。`libraryId` 填 `personal`，`action` 可选 `resolve`、`toc`、`search`、`read` 或 `annotations`。标准输出返回一行 JSON，业务错误也以 `0` 退出，调用方须检查 `ok` 和 `error`。[main.go:runMain] [headless.go:runHeadless] [headless.go:headlessResponse]
- `read` 的 `maxChars` 范围为 500 到 12000，默认 4000。将非空的 `nextLocator` 原样传回 `locator` 继续读取。`charOffset` 从零开始，按 PDF 页内或 EPUB 块内的 Unicode 码点计数，Markdown 行定位不接受该字段。[headless.go:prepare] [headless_readers.go:readWindow]
- 不带子命令时启动 MCP stdio 服务。用 `agy-sideread help` 查看用法，或用 `agy-sideread schema --json` 获取参数、模型可见工具和退出码。读取 schema 无须打开数据库。[cli.go:runMain] [cli.go:runSchemaCmd] [cli.go:buildCLISchema]
- `library` 列出文献，`snapshot` 读取当前或指定文档的快照。`query` 接受一个动作，取值为 `toc`、`chapter`、`search`、`cards`、`outline` 或 `export-references`。[cli.go:runLibraryCmd] [cli.go:runSnapshotCmd] [cli.go:runQueryCmd]
- `act` 支持 `upsert-card`、`delete-card`、`save-progress`、`update-state` 和 `import-references`。通过 `--input` 传入 JSON，或用 `--input -` 从标准输入读取。[cli.go:runActCmd] [cli.go:readCLIInput]

## Invariants

- 非空的 `AGY_SIDEREAD_*` 路径变量优先于对应参数。直接启动且未配置时，Zotero 目录取 `~/Zotero`，数据目录取用户配置目录下的 `agy-sideread`。[main.go:envOrFlag] [main.go:resolveConfig] [main.go:resolveAllowedRoots]
- `SIDEREAD_HOST` 选择入口。AGY 设置 `agy` 并传入 `--data-dir=${PLUGIN_DATA}`，Codex 设置 `codex` 并默认使用 `${XDG_DATA_HOME:-$HOME/.local/share}/codex-sideread`。发布包的 `scripts/reader` 单独启动时默认使用 `mcp`，裸二进制未指定宿主时保留 AGY 入口。三种模式都可用 `SIDEREAD_PASSAGES` 指定[段落检索程序](../../internal/discovery/README.md)。[../../plugins/agy/mcp_config.json:SIDEREAD_HOST] [../../plugins/codex/launch:SIDEREAD_HOST] [../../scripts/reader:SIDEREAD_HOST] [cli.go:openApp]
- `snapshot` 的 `--doc`、`--markdown` 和 `--pdf` 最多指定一个。`act` 输入上限为 2 MiB。参数与 JSON 外层同时给出的文档 ID、删除目标卡片 ID 或确认令牌必须一致。[cli.go:runSnapshotCmd] [cli.go:readCLIInput] [cli.go:buildActInput]
- 常规 CLI 退出码为成功 `0`、输入错误 `2`、未找到 `3`、策略拒绝或待确认 `4`、内部错误 `5`。删除或导入引文返回 `confirmation_required` 时，确认信息在标准输出，退出码为 `4`。普通错误写入标准错误，`--json` 可将其结构化。[cli.go:classifyExitCode] [cli.go:runActCmd] [cli.go:writeCLIError]

## Side Effects

- 打开应用时会检查常用工具目录，必要时追加到当前进程的 `PATH`。[cli.go:augmentToolPath] [cli.go:openApp]
- [Codex 引文交接](../../plugins/codex/README.md#在另一台-mac-继续用论文里的原链接)仅在 CLI 提供。两个动作直接使用 Codex 数据目录，不初始化 SideRead 数据库。`query export-references` 从 `--markdown` 或可重复的 `--url` 读取链接，用 `--output` 新建清单。`act import-references` 默认只读，携带与预检一致的 `--confirm-token` 后才添加映射。[references.go:referenceOptions] [references.go:exportReferences] [references.go:importReferences]
- 除上述两个动作外，MCP 服务、`act`、`query search` 和指定本地路径的 `snapshot` 以可写模式打开应用。路径快照先打开文件再查询，`act` 可修改卡片、进度或阅读器状态。其余查询、无路径快照和 `library` 请求只读模式。[cli.go:runMCPServer] [cli.go:runActCmd] [cli.go:runQueryCmd] [cli.go:runSnapshotCmd] [cli.go:runLibraryCmd]

## Verification

在仓库根目录运行 `go test ./cmd/agy-sideread` 检查入口，运行 `go test ./...` 测试所有 Go 包。全仓检查用 `./scripts/check`。
