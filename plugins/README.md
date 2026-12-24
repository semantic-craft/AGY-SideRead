# SideRead 插件

## Overview

每个子目录保存一种宿主的插件源文件。安装器从同一个 [Go 入口](../cmd/agy-sideread/README.md) 编译程序，使用同一份 [阅读核心](../internal/README.md)、[内嵌界面](../ui/README.md)和[图标](../assets/logo.svg)。构建产物写入安装位置。

## Subdirectories & Boundaries

| 宿主 | 源文件 | 安装命令 | 安装后的入口 |
| --- | --- | --- | --- |
| [Antigravity](./agy/README.md) | 插件清单、MCP 配置、文献推荐技能 | `./scripts/install` | `mcp_config.json` 启动 `bin/agy-sideread` |
| [Codex](./codex/README.md) | 插件与市场清单、引文技能、启动器、查询适配器 | `./scripts/install-codex` | 生成的 `.mcp.json` 启动 `launch`，再执行 `reader` |

安装命令在仓库根目录运行。两套插件可单独安装和升级，各自管理版本和阅读数据。改动共享代码后，需要分别重新安装希望更新的插件。安装目录及卸载行为见[安装脚本](../scripts/README.md)。
