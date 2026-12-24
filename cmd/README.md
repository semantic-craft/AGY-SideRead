# cmd

## Overview

这里是 SideRead 的可执行程序入口，负责把宿主配置和命令行参数交给 `internal/mcpapp`。

## Subdirectories & Boundaries

- [agy-sideread](./agy-sideread/README.md) 默认启动 MCP stdio 服务，也提供查询和修改阅读状态的 CLI。排查 AGY 与 Codex 的数据目录、只读模式或退出码时，从这里开始。
