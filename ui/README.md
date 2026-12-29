# SideRead UI

## Overview

Antigravity 和 Codex 共用一份 TypeScript 阅读面板。Vite 将面板打包成单个 HTML 文件，Go 服务将它嵌入二进制并作为 MCP App 资源提供给宿主。

## Interface

- [阅读面板](./src/README.md) 从 `pane.html` 中的 `/src/main.ts` 启动。页面用 `.view` 承载书架和阅读器，用 `.error-banner` 显示错误。[pane.html:app] [src/main.ts:view] [src/api.ts:reportError]
- [开发宿主](./harness/README.md) 在浏览器中加载面板，通过本机 HTTP 服务把工具调用转给 MCP 子进程。[harness/host-server.mjs:main] [harness/host.html:__sidereadHarness]
- Antigravity 的 `open_sideread` 提供 `aux_pane` 和 `global` 入口。Codex 提供 `thread` 和 `deepLink` 入口与 `resolve_link` 面板工具。通用 MCP 使用标准 MCP Apps 元数据。三种模式共享 `citation` 和 `passages`。[../internal/mcpapp/host.go:Host.register] [../internal/mcpapp/codex.go:registerCodex] [../internal/mcpapp/passages.go:registerPassages]

## Invariants

- 面板依赖父窗口提供宿主连接。直接打开 HTML 只显示宿主提示。两种宿主都可读取 `ui://sideread/pane.html`，Codex 入口使用带嵌入内容摘要的资源 URI，以区分缓存版本。[src/main.ts:window.parent] [internal/mcpapp/server.go:NewWithOptions] [internal/mcpapp/codex.go:codexPaneURI]
- 类型检查覆盖 `src` 和 `vite.config.ts`。构建入口固定为 `pane.html`，禁用 JS 和 CSS 拆分及模块预加载，以便宿主用一个资源加载面板。[tsconfig.json:include] [vite.config.ts:rollupOptions] [vite.config.ts:viteSingleFile]

## Side Effects

- `npm run build` 从本目录写入 `../internal/mcpapp/assets/pane.html`，保留输出目录中的其他文件。要让二进制包含新面板，先构建 UI 再编译 Go 程序。[package.json:scripts] [vite.config.ts:outDir] [vite.config.ts:emptyOutDir] [internal/mcpapp/server.go:embeddedPane]

## Verification

在 `ui/` 目录运行 `npm ci` 安装锁定的依赖，再运行 `npm run typecheck`、`npm test` 和 `npm run build`。在仓库根目录运行 `./scripts/check` 可同时检查 Go 服务与 stdio 通信。

SideRead 的交互组件使用 [UI SDK](https://github.com/vercel-labs/ui)（`@ui-sdk/core` 与 `@ui-sdk/web`），随包附带 [Apache 2.0 许可证](../UI-SDK-LICENSE)。
