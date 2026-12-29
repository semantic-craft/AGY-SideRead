# SideRead for Antigravity

Read local PDFs and Markdown, search passages, and save notes without an account. In Antigravity, open Plugins → SideRead. [Optional search provider](https://github.com/semantic-craft/AGY-SideRead/blob/main/internal/discovery/README.md) · [Privacy](https://github.com/semantic-craft/AGY-SideRead/blob/main/PRIVACY.md)

## Overview

在 Antigravity 侧栏浏览 Zotero 书库、本地 PDF 和 Markdown，标注原文、整理摘录卡。需要在 Codex 写作对话中点击引文时，请看 [Codex 插件](https://github.com/semantic-craft/AGY-SideRead/blob/main/plugins/codex/README.md)。

## 用键盘和助手操作阅读区

在目录、搜索和标注之间按左右键移动焦点，按 Enter 激活。按 Esc 逐层退出。选文后按 Alt+F10 进入工具栏。聚焦分隔条后用方向键调整编排台大小。

在编排台点「配对」，按面板提示把配对信息交给当前对话。可以试试“只看摘录”或“把这三张卡移到新组，然后撤销”。宿主需支持直接调用面板工具，或让对话和面板连接同一 SideRead 服务进程。切书需要重新配对。没有回执时，请先核对面板，避免重复写入。

移动、编辑、钉住和分组等助手修改按书保留撤销记录。删除卡片和解散分组需要在面板内确认。切回同一本书仍可撤销，重载或关闭面板会清空记录。已保存的修改保留。Zotero 原始标注只读。

## 边注草稿

在 PDF 流式重排、EPUB 或 Markdown 中选文，点「笔记」写下感想。点 × 收起，点段旁的「草稿」继续写。切换或关闭单本书的标签会保留草稿，关闭或重载整个面板会清空。要长期保留，请先保存或钉住。可用「放弃草稿」清除当前修改。原文已变化时，展开「未定位草稿」仍可复制原文和感想。

## 安装与卸载

在仓库根目录运行 `./scripts/install`。重启 Antigravity 或刷新 MCP 服务，选择 **Plugins → SideRead**，也可以请助手打开书架。更新前端后先运行 `./scripts/check` 再安装。

| 操作 | 命令 |
| --- | --- |
| 预览目标目录 | `./scripts/install --dry-run` |
| 安装并创建命令行链接 | `./scripts/install --link-cli` |
| 卸载插件，保留默认阅读数据 | `./scripts/install --uninstall` |

## Interface

- [插件清单](https://github.com/semantic-craft/AGY-SideRead/blob/main/plugins/agy/plugin.json) 定义插件名、版本、图标和建议提示词。[plugin.json:name]
- [MCP 配置](https://github.com/semantic-craft/AGY-SideRead/blob/main/plugins/agy/mcp_config.json) 以 `sideread` 注册服务。阅读器提供 `aux_pane` 和 `global` 两个入口。[mcp_config.json:mcpServers] [../../internal/mcpapp/host.go:Host.register]
- [文献推荐技能](https://github.com/semantic-craft/AGY-SideRead/blob/main/plugins/agy/skills/sideread-recommend/SKILL.md) 根据项目主题查找文献，并把选出的条目放到书架。[skills/sideread-recommend/SKILL.md:sideread_set_recommendations]

## Invariants

- `command` 使用 `/usr/bin/env`，宿主在参数中展开 `${PLUGIN_ROOT}` 和 `${PLUGIN_DATA}`。图标和二进制由安装器补齐。[mcp_config.json:--data-dir] [../../scripts/install:PLUGIN_SRC]
- `mcp_config.json` 通过 `/usr/bin/env` 设置 `SIDEREAD_HOST=agy`。发布包的 `scripts/reader` 单独启动时默认提供通用 MCP 入口。[mcp_config.json:SIDEREAD_HOST] [../../scripts/reader:SIDEREAD_HOST]

## Side Effects

- 安装器默认写入 `~/.gemini/config/plugins/agy-sideread`，升级会替换该目录的技能。阅读进度、卡片和索引存放在独立的数据目录中。自定义路径见[安装说明](https://github.com/semantic-craft/AGY-SideRead/blob/main/scripts/README.md)。[../../scripts/install:PLUGIN_DIR] [mcp_config.json:--data-dir]
- 书库读取使用 Zotero 私有快照。文献推荐技能还可使用宿主的外部检索，和书内本地查词分开运行。[../../internal/zotero/snapshot.go:refresh] [skills/sideread-recommend/SKILL.md:sideread_list_library]

## Verification

在仓库根目录执行 `./scripts/check`。安装后刷新宿主，在书架打开一篇文档、选文保存一张卡片，再次打开文档核对进度与卡片。
