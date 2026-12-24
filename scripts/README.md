# SideRead 的构建与安装

## Overview

两套安装器都从 `cmd/agy-sideread` 构建程序，各自打包宿主需要的文件。下列命令在仓库根目录执行。改动前端后先运行 `./scripts/check`，让新界面进入 Go 嵌入资源。

## Interface

| 目标 | 命令 | 打包内容 |
| --- | --- | --- |
| Antigravity（AGY） | `./scripts/install` | [AGY 插件目录](../plugins/agy/README.md)内的清单、MCP 配置、技能，共享图标和 `bin/agy-sideread` [install:PLUGIN_DIR] |
| Codex | `./scripts/install-codex` | [Codex 插件目录](../plugins/codex/README.md)、图标、`reader`，以及在安装目录生成的 `.mcp.json` [install-codex:plugin] |
| 本地校验 | `./scripts/check` | Go 静态检查与竞态测试、前端类型检查与测试、打包、临时安装 AGY 插件、核对内嵌面板及 MCP stdio 冒烟测试 [check:TestStdioBinarySmoke] |

## Invariants

- AGY 通过 `${PLUGIN_ROOT}` 找程序，通过 `${PLUGIN_DATA}` 指定数据目录。修改推荐工作流请看 [AGY 技能](../plugins/agy/skills/sideread-recommend/SKILL.md)。[../plugins/agy/mcp_config.json:--data-dir]
- Codex 使用绝对启动路径，安装器从插件清单读取版本，注册后比对启用状态、启动路径和版本。桌面端的授权和旧标签重载需另行验证。[install-codex:SIDEREAD_PLUGIN_VERSION]
- 两个安装器都直接执行 Go 构建。更新界面的步骤在检查脚本中。[check:build] [install:CGO_ENABLED] [install-codex:CGO_ENABLED]

## Side Effects

- **AGY** 默认写入 `~/.gemini/config/plugins/agy-sideread`，更新时替换其中的 `skills/`。`--link-cli` 可在 `~/.local/bin` 创建或替换同名链接。卸载会删除整个目标插件目录，仅在链接指向该安装时移除链接。自定义 `AGY_PLUGIN_DIR` 时先用 `./scripts/install --dry-run --uninstall` 核对目标。[install:--uninstall] [install:cli_link_matches]
- **Codex** 在 `${XDG_DATA_HOME:-$HOME/.local/share}/sideread-marketplace` 写入市场清单和插件文件，调用 Codex CLI 添加市场与插件。[install-codex:market]
- **检查** 可能安装前端依赖，并更新嵌入页面及本地二进制。检查脚本为 AGY 安装器指定临时插件目录，退出时清理。面板验证走[本地测试宿主](../ui/harness/README.md)，不启动桌面端。[check:npm] [check:AGY_PLUGIN_DIR]

## Verification

在仓库根目录运行 `./scripts/check`。只预览 AGY 安装布局可用 `./scripts/install --dry-run`。核对 Codex 注册用 `codex mcp get sideread --json`。

## 发布

先运行 `./scripts/check`，再用 `./scripts/package dist/release` 写入一个不存在的目录。打包器按清单复制发布文件，生成 macOS 和 Linux 的 arm64、amd64 可执行文件。两个插件各带一个平台选择脚本和同一次构建的阅读器。独立 MCP 可直接启动其中任一份 `scripts/reader`。AGY 使用 `plugins/agy`，Codex 市场使用 `.agents/plugins/marketplace.json` 和 `plugins/sideread`。运行 `agy plugin validate dist/release/plugins/agy --strict` 并在隔离的配置目录安装市场，核对实际启动命令和数据位置。不要打包本地安装目录。
