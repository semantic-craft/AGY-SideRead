# SideRead for Codex

Open SideRead from the panel menu or ask Codex to open a local PDF or Markdown file. No Zotero library or API key is required. [Privacy](https://github.com/semantic-craft/AGY-SideRead/blob/main/PRIVACY.md)

## Overview

在写作对话中点引文，右侧打开原书并短暂高亮。你也可以从书架选书、查原文，选中一段写下感想，再把摘录卡复制到对话框。两端共用阅读代码，插件的启动配置、技能和默认笔记目录各自独立。需要 Antigravity 时请看 [AGY 指南](https://github.com/semantic-craft/AGY-SideRead/blob/main/plugins/agy/README.md)。

## 用键盘和助手操作阅读区

在目录、搜索和标注之间按左右键移动焦点，按 Enter 激活。按 Esc 逐层退出。选文后按 Alt+F10 进入工具栏。聚焦分隔条后用方向键调整编排台大小。

在编排台点「配对」，按面板提示把配对信息交给当前对话。可以试试“只看摘录”或“把这三张卡移到新组，然后撤销”。宿主需支持直接调用面板工具，或让对话和面板连接同一 SideRead 服务进程。切书需要重新配对。没有回执时，请先核对面板，避免重复写入。

移动、编辑、钉住和分组等助手修改按书保留撤销记录。删除卡片和解散分组需要在面板内确认。切回同一本书仍可撤销，重载或关闭面板会清空记录。已保存的修改保留。Zotero 原始标注只读。

## 边注草稿

在 PDF 流式重排、EPUB 或 Markdown 中选文，点「笔记」写下感想。点 × 收起，点段旁的「草稿」继续写。切换或关闭单本书的标签会保留草稿，关闭或重载整个面板会清空。要长期保留，请先保存或钉住。可用「放弃草稿」清除当前修改。原文已变化时，展开「未定位草稿」仍可复制原文和感想。

## 安装与卸载

在仓库根目录执行。安装需要 Go、Python 3 与 Codex CLI，运行完整检查还需要 Node.js 和 npm。

```sh
./scripts/check
./scripts/install-codex
```

安装器根据[市场清单](https://github.com/semantic-craft/AGY-SideRead/blob/main/plugins/codex/marketplace.json)在本机创建 `sideread-local` 市场，注册 `sideread@sideread-local`。卸载用 `codex plugin remove sideread@sideread-local`。笔记目录独立于插件安装目录。

## 已有对话中启用或升级

桌面端可能保留当前对话的旧服务连接或旧面板。若点击引文打开普通网页、出现 “Couldn’t display SideRead” 或仍显示旧界面，请先保存笔记，关闭旧的 SideRead 标签和失败的引文网页。在 Settings → Plugins 中关闭再启用 SideRead，等插件列表刷新后回到原对话，重新点击原来的引文。无需复制对话或重建索引。若主机仍未加载插件，可按 [OpenAI 本地插件说明](https://developers.openai.com/plugins/build/plugins) 重启桌面端。

可通过原版页按钮的提示“按 PDF 字符坐标选文”确认当前页已加载字符坐标。安装器只能检查 CLI 注册，无法替运行中的桌面端重载插件或授权链接。

第一次点击引文时，若 Codex 询问是否允许 `agy-sideread` 打开 `sideread.invalid`，可选 **Always allow** 记住选择，或选 **Allow once** 仅允许本次。这个保留域名由桌面端交给本地阅读器处理。授权与本机能否核对这条引文是两件事。

## 查原文

1. 在对话的面板菜单选择 SideRead，或让 Codex “打开 SideRead 书架”。在书架搜索书名，选择对应 PDF。没有 Zotero 时仍可用本地 PDF 或 Markdown。
2. 选择放大镜，输入原文关键词，按“查原文”。配置检索程序后，在有版本标识的 Zotero PDF 中也可输入问题。混合检索只在提交时请求语义服务。手动切到“全书查词”或“本页”可离线逐字搜索。混合检索只返回原文候选，相关性和署名需要对照原书判断。
3. 点原文跳转，短暂高亮不会创建笔记。原版页可以直接选文，点击“笔记”保存摘录和感想，点“复制”即可粘回对话。缺少可信行坐标的段落会停用原版划选，此时可切到流式重排选文。点击书架返回按钮可另开一本书，点击书名标签切回。侧栏在当前实例记住近期搜索，卡片与阅读进度保存在本机。
4. 在对话中通过 `sideread_reference` 为已核对的段落生成本机链接。已授权的桌面端可经 [OpenAI 深度链接及标签复用协议](https://github.com/openai/mcp-extensions/blob/main/docs/spec.md#deep-link-entrypoint) 将同书的后续链接交给已有标签。若未接管链接，可将链接粘贴进书架搜索框。链接使用保留域名，不提供公网网页。换设备可按下文交接同一版 Zotero PDF 的引文。换版需重新核对。“复制”只把摘录、出处和感想写入剪贴板。支持消息功能的宿主还会提供单独的“提问”操作。

## 在另一台 Mac 继续用论文里的原链接

两台 Mac 都需要有同一 Zotero 附件的完整 PDF，文件名和路径可以不同。先让 Zotero 完成自己的同步，再退出 Zotero。交接命令只读已落盘的条目，遇到非空 WAL 或事务日志会停止。不要手动删除日志。

扫描件请先在两端的 Codex SideRead 中打开引文所在页，核对识别出的文字。交接命令会读取各自数据目录里与本地 PDF 路径、修改时间、大小和页码匹配的 OCR 缓存。设置 `AGY_SIDEREAD_DISABLE_OCR=1` 仍可读取已有结果。缓存未命中时，CLI 可用本机 Darkline 识别，不会编译 Vision 辅助程序或写入识别缓存。清单不携带识别文字。

以下命令在各自的仓库根目录执行。可以用包含交接功能的 Codex 插件目录中的 `reader` 替代 `./bin/agy-sideread`。直接调用二进制即可。

```sh
go build -o ./bin/agy-sideread ./cmd/agy-sideread
```

**在原机上**，选择一篇稿件，或用可重复的 `--url` 逐条指定。下面两种方式选一种，输出文件必须尚不存在。

```sh
./bin/agy-sideread query export-references --markdown paper.md --output paper.refs.json --json

# URL 是稿件里的完整链接
./bin/agy-sideread query export-references --url "$URL" --output paper.refs.json --json
```

命令只检查选中的本机引文。Markdown 支持行内链接、引用式链接和自动链接，忽略图片、代码和其他网站。逐条查看终端的 JSON 报告。清单只保留核验成功的唯一记录。没有可导出的记录时退出码为 `3`，不生成文件。清单上限为 2 MiB。

**在目标机上**，按自己的方式带过去 `paper.refs.json`。稿件保持原样，数据库、笔记和 PDF 都不随清单传输。先预检。

```sh
./bin/agy-sideread act import-references --input - --json < paper.refs.json
```

有可导入记录时，预检返回 `confirmation_required` 和 `confirmToken`，退出码为 `4`。核对 `results` 后，把这次返回的完整确认值填入 `TOKEN`。

```sh
TOKEN='替换为本次的完整确认值'
./bin/agy-sideread act import-references --input - --json \
  --confirm-token "$TOKEN" < paper.refs.json
```

| 每条记录的状态 | 含义与处理 |
| --- | --- |
| `exported` / `importable` / `imported` | 已导出、可导入、已写入本机。导入后在 Codex 的 SideRead 面板中打开原稿，点击引文。 |
| `exists` / `duplicate` | 本机已核对过且映射相同，或本次选择重复。无需再写。 |
| `missing_attachment` | 缺少对应附件或文件。先在本机取得原附件。 |
| `wrong_edition` | 父条目键或文件摘要不一致。核对原版 PDF，不按标题替代。 |
| `ocr_unavailable` | 扫描页没有可供核验的文字。请在本机 SideRead 中完成该页识别后重试。 |
| `passage_changed` | 文件摘要相同，但页、段落位置或文字摘要不符。核对两端的排版和识别结果。 |
| `write_failed` / `not_attempted` | 此条写入失败，或因前面中断而尚未尝试写入。 |
| `invalid` / `unsupported` | 记录无效、已有映射冲突，或并非可唯一核验的 Zotero PDF。不会覆盖或导入。 |

预检不写盘。确认时重新核验，只写入仍获确认的记录。清单、目录或预检结果改变时，如仍有可导入项，需要重新确认。无可导入项时退出码为 `0`，仍须看逐条结果。可安全重复执行。解析链接时 SideRead 还会再次核验原文件和段落。

**点击原稿引文**。在 Codex 的 SideRead 书架打开本地 Markdown 稿件，点击正文里的原链接。面板会在本机核验并打开引文，原稿保留在另一个标签页。若核验失败，面板会显示原因。Codex 自带的 Markdown 预览可能把链接交给浏览器，`sideread.invalid` 没有网页。此时请从 SideRead 打开同一份稿件，无需改写链接。

写入中断时，命令以非零状态退出。标准输出仍有 `incomplete` 回执，标准错误给出原因。已标为 `imported` 的映射会保留。解决故障后，用同一份清单重新预检，已写入的项会显示 `exists`。使用新的确认值补写剩余项。

两个命令均按 `AGY_SIDEREAD_DATA_DIR`、`--data-dir`、`${XDG_DATA_HOME:-$HOME/.local/share}/codex-sideread` 的顺序找引文。Zotero 路径按 `AGY_SIDEREAD_ZOTERO_DIR`、`--zotero-dir`、`~/Zotero` 的顺序选择。若使用自定义目录，务必与本机 Codex 启动配置一致。

v1 清单仅含原链接、Zotero 条目键和附件文档 ID、PDF 页与块 ID、文件和段落摘要。链接中的两个标识分别核对文档 ID 和原始映射。摘要用于检查一致性，无法证明发送者身份，只接收可信来源的清单。

## Interface

- [插件清单](https://github.com/semantic-craft/AGY-SideRead/blob/main/plugins/codex/.codex-plugin/plugin.json) 指向 [Codex 阅读技能](https://github.com/semantic-craft/AGY-SideRead/blob/main/plugins/codex/skills/sideread/SKILL.md) 和安装时生成的 `.mcp.json`。[.codex-plugin/plugin.json:mcpServers] [../../scripts/install-codex:SIDEREAD_PLUGIN_VERSION]
- `launch` 选择 Codex 模式并执行同目录的 `reader`。自定义检索程序通过 `SIDEREAD_PASSAGES` 指定，默认只在本地查词。检索程序通过 JSON 返回候选页、文本、命中渠道与关键词，接口不依赖桌面宿主。[../../internal/discovery/search.go:Candidate] [launch:SIDEREAD_HOST] [../../cmd/agy-sideread/main.go:passageCommand]
- 由 [MCP 服务](https://github.com/semantic-craft/AGY-SideRead/blob/main/internal/mcpapp/README.md) 注册 `sideread_reference` 和侧栏专用的 `sideread_app_resolve_link`、`sideread_app_passages`、`sideread_app_citation`。[../../internal/mcpapp/codex.go:registerCodex]

## Invariants

- [引文定位](https://github.com/semantic-craft/AGY-SideRead/blob/main/internal/passage/README.md) 以本机原书为准。链接须在本机有对应记录，文件或段落摘要不符时需重新核对。复制 PDF 摘录时，每段选文都要在该页唯一匹配才能使用该页的出处信息。[../../internal/mcpapp/codex.go:resolveLink] [../../internal/mcpapp/passages.go:citation] [../../internal/passage/locate.go:ContainsAll]
- [检索适配](https://github.com/semantic-craft/AGY-SideRead/blob/main/internal/discovery/README.md) 按条目、附件和 PDF 摘要匹配版本。混合检索失败时可回退到关键词，缺少可用索引时首批查询可回退到当前 PDF 的本地查词。每个服务实例最多保留 4 份排名，单份有效期为 10 分钟。翻页复用原排序，缓存过期或被淘汰后需重新提交。[../../internal/discovery/search.go:Searcher.Find] [../../internal/mcpapp/passages.go:passages]

## Side Effects

- 默认数据目录是 `${XDG_DATA_HOME:-$HOME/.local/share}/codex-sideread`。显式设置 `AGY_SIDEREAD_DATA_DIR` 会覆盖默认值。引文记录写在该目录下的 `references/`，链接中不包含书名、原文或本地文件路径。[launch:AGY_SIDEREAD_DATA_DIR] [../../internal/mcpapp/codex.go:makeReference]
- 向量索引、凭据和服务商由使用者管理。混合检索只向[可选程序](https://github.com/semantic-craft/AGY-SideRead/blob/main/internal/discovery/README.md)传入问题和版本标识。旧安装如果使用自定义脚本，请在升级前将其移到用户配置目录。

## Verification

在仓库根目录执行 `./scripts/check`，安装后执行 `codex mcp get sideread --json`。桌面验收时，先点引文核对原段，再点同书另一处确认复用标签。接着检索、跨行选文、写感想并复制到空白输入框，核对原文、篇名、作者、书页及 PDF 页码。缺少可靠署名或印刷页码时应保留待核状态。
