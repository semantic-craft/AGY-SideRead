# AGY-SideRead

Personal Antigravity MCP App side-pane reader for local Zotero EPUB libraries and Markdown files, built as a single Go binary (`//go:embed` single-file `pane.html`), inspired by NeoRead's server-parsed chapter architecture.

Read [lessons.md](lessons.md) before implementation, review, or acceptance.

## Architecture Invariants (Hard Rules)

| Rule | Why |
| :--- | :--- |
| **Single Go binary + single-file `pane.html`** (`readium/go-toolkit`, `yuin/goldmark`, `modernc.org/sqlite`, official Go MCP SDK, `//go:embed`) | Zero runtime dependencies, fast startup, no multi-process glue. |
| **Zero nested `<iframe>`, zero local HTTP/WS server, default strict CSP** | Antigravity MCP App blocks `frame-src` (`srcdoc`/`blob:`) and `fetch`/WS by default. All data flows via app-only `tools/call` (`visibility: ["app"]`); chapter images use `data:` URIs (allowed by default CSP). |
| **Use `@modelcontextprotocol/ext-apps` SDK on frontend** | Never hand-roll JSON-RPC `postMessage` bridges; use `applyDocumentTheme`, `applyHostStyleVariables`, `app.callServerTool`, `app.updateModelContext`, and `app.sendMessage`. |
| **Strict read-only access to Zotero `zotero.sqlite`** | Never write to or hold locks on a live Zotero desktop database. Resolve Zotero path via env (`AGY_SIDEREAD_ZOTERO_DIR`) -> config -> `os.UserHomeDir() + "/Zotero"` (never hardcode `/Users/...`). |
| **Eager server-side persistence in `${PLUGIN_DATA}/sideread.sqlite` (WAL)** | Antigravity does not send `ui/resource-teardown` and discards `localStorage`/`IndexedDB`. Persist reading position, highlights, and chapter cache immediately via app-only tools. |
| **Unified single-DOM reading surface for EPUB & Markdown** | Both formats parse into clean chapter HTML with stable `blockId` anchors and TOC trees; highlight with native CSS Custom Highlight API (`CSS.highlights`) without mutating text DOM; anchor with `(itemKey, chapterHref, blockId, TextQuote{exact, prefix, suffix})`. |
| **Anti-over-engineering boundary (V1)** | Keep packages flat (`cmd/agy-sideread`, `internal/zotero`, `internal/epub`, `internal/markdown`, `internal/store`, `internal/mcpapp`, `ui/`). No PDF/OCR, no cloud sync, no translation queue, no plugin framework, no speculative interfaces with a single implementation. |

## Verification

- Add `scripts/check` as soon as Go + UI builds exist (running `go test ./...`, `go vet ./...`, frontend typecheck/build, and single-binary embed build).
- Test EPUB parsing against real Zotero EPUBs (both Chinese and English) and verify MCP stdio protocol + Antigravity side-pane live rendering before marking done.
