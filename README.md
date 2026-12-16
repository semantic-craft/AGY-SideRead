<div align="center">
  <img src="./assets/logo.svg" width="96" height="96" alt="AGY-SideRead logo" />
  <h1>AGY-SideRead</h1>
  <p><strong>Local-first Antigravity MCP App active-reading side pane for Zotero EPUBs, Zotero and local PDFs, and local Markdown files.</strong></p>
  <p>Read papers, monographs, and design specs beside your chat, link multi-anchor excerpts onto floating Quick-Look cards, fold prose to compare passages, and attach structured card outlines to the conversation.</p>

  <p>
    <strong>English</strong> | <a href="./README.zh-CN.md">简体中文</a>
  </p>

  <p>
    <a href="./LICENSE"><img src="https://img.shields.io/badge/license-MIT-b45309.svg" alt="License: MIT" /></a>
    <img src="https://img.shields.io/badge/Antigravity-MCP%20App-575047.svg" alt="Antigravity MCP App" />
    <img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8.svg" alt="Go 1.24+" />
    <img src="https://img.shields.io/badge/runtime-single%20binary%20%C2%B7%20local--first-2f6f4e.svg" alt="Single binary, local-first" />
  </p>
</div>

> [!NOTE]
> AGY-SideRead is an independent open-source community plugin. It is not affiliated with or endorsed by Google, Antigravity, or Zotero.

## Preview

<table>
  <tr>
    <td align="center" width="33%">
      <img src="./docs/assets/preview-shelf.png" alt="SideRead Zotero shelf with collections and format filters" />
      <br />
      <sub><strong>Unified library shelf</strong><br />Read-only Zotero WAL snapshot, EPUB and PDF filters, resume card, and edition tags.</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/preview-footnote.png" alt="SideRead reading view with CSS Custom Highlights and inline footnote preview" />
      <br />
      <sub><strong>Close reading and footnotes</strong><br />Native <code>CSS.highlights</code>, docked footnote previews with pin action, and chat citations.</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/preview-dark-drawer.png" alt="SideRead dark mode highlights drawer and Markdown outline export" />
      <br />
      <sub><strong>Dark mode and card outlines</strong><br />Host theme sync, grouped card ordering, and structured Markdown outline export.</sub>
    </td>
  </tr>
</table>

<sub>All preview screenshots use synthetic sample books and metadata.</sub>

## Why SideRead

Reading academic papers, legal treatises, or engineering specs while working with an AI assistant often forces window switching and manual copy-pasting. AGY-SideRead compiles into a single zero-CGO Go binary that mounts directly inside the Antigravity `aux_pane` side pane and `global` sidebar.

- **Zero Zotero lock contention.** SideRead copies `zotero.sqlite` into an atomic private WAL snapshot keyed by file modification time and byte size, so a running Zotero desktop app is never locked or modified. Existing Zotero PDF highlights, comments, and image selections in `itemAnnotations` appear automatically as read-only cards that you can clone into editable local cards in one click.
- **Unified pure-Go document engine.** `readium/go-toolkit` parses EPUBs, `yuin/goldmark` renders GFM Markdown, and `klippa-app/go-pdfium` runs PDFium inside an in-process WebAssembly runtime to extract reading-order text blocks, render crisp original PDF pages, and crop figure regions with zero CGO or external binaries.
- **Built for strict CSP.** Vite bundles the frontend into one inline `pane.html` embedded via `//go:embed` with no nested `<iframe>`, no local HTTP or WebSocket listener, and bounded `data:` URI image loading over app-only MCP tool calls.

## Active reading pillars

SideRead implements four concrete mechanisms for active document synthesis:

- **Annotation.** Native `CSS.highlights` paints amber, sage, sky, and rose text highlights without mutating prose DOM. Readers can drag across multiple blocks in reflowed prose, switch PDFs between original page view and reflowed view, draw `Alt`-drag area crops around PDF figures or equations, and attach multiple anchors across pages, chapters, or separate books onto a single card.
- **Extraction.** Any text selection, PDF figure crop, or synthesis note can be pinned to the floating Quick-Look Pin Layer above the document. Floating cards support pointer drag and resize, minimization into a top-right dock pill via `Alt+Space`, and cross-book global pinning so an active synthesis card stays open while you switch sources.
- **Navigation.** Three dog-ear bookmark slots on the bottom rail save and restore both the exact block offset and the active set of manual paragraph folds in one click. The reader also includes `Cmd/Ctrl+F` in-page search across prose and PDF text layers, a 20-origin jump-back stack, and inline footnote or cross-chapter previews that can be pinned straight to the floating layer.
- **Organization.** Reflowed chapters support 1D manual block collapsing, automatic intermediate-block folding to view multi-anchor passages side by side, and Highlight Squeeze with configurable 0, 1, or 2 surrounding context blocks. The Card Workbench uses CSS `@container` queries to open as a resizable side-by-side split pane in containers `860px` and wider, or toggle as a non-modal bottom split tray in narrow side panes, supporting optional-title card groups, drag-and-drop or keyboard reordering, and one-click outline attachment to chat.

## Quick install

Go `1.24+` is required to build the binary from source. Node.js is only needed when editing files under `ui/`.

### Option 1: Ask Antigravity to install it

Paste this prompt into an Antigravity chat:

```text
Install the AGY-SideRead plugin from https://github.com/semantic-craft/AGY-SideRead by cloning it and running ./scripts/install, then verify the installed plugin manifest and tell me when to refresh MCP servers.
```

### Option 2: Terminal install

```bash
git clone https://github.com/semantic-craft/AGY-SideRead.git
cd AGY-SideRead
./scripts/install
```

Restart Antigravity or refresh MCP servers, then open **Plugins / SideRead** or ask Antigravity to open your SideRead shelf in the side pane.

<details>
<summary>Install preview, uninstall, and plugin directory layout</summary>

- Preview what `./scripts/install` writes without touching disk:
  ```bash
  ./scripts/install --dry-run
  ```
- Install into a custom plugin directory:
  ```bash
  AGY_PLUGIN_DIR=/path/to/plugins/agy-sideread ./scripts/install
  ```
- Opt in to linking the CLI binary into `~/.local/bin/agy-sideread` (or `$AGY_CLI_BIN_DIR`):
  ```bash
  ./scripts/install --link-cli
  ```
- Uninstall the plugin while keeping saved progress, folds, and cards in `~/.gemini/antigravity/plugin_data/agy-sideread` (also removes the CLI symlink if it points to the installed plugin binary):
  ```bash
  ./scripts/install --uninstall
  ```
- Installed files inside `~/.gemini/config/plugins/agy-sideread`:
  - `plugin.json`
  - `mcp_config.json`, which starts the binary through `/usr/bin/env` so Antigravity expands `${PLUGIN_ROOT}` and `${PLUGIN_DATA}` in `args`
  - `assets/logo.svg`
  - `bin/agy-sideread`

</details>

## Architecture and security

```mermaid
flowchart LR
  Host["Antigravity Host (aux_pane and global)"]
  UI["Embedded pane.html (@modelcontextprotocol/ext-apps)"]
  MCP["agy-sideread (Zero-CGO Go binary, stdio MCP)"]
  Zotero["Zotero Data Dir (Private WAL snapshot and itemAnnotations)"]
  Engines["Pure-Go WASM PDFium / Readium EPUB / Goldmark MD"]
  Store["${PLUGIN_DATA}/sideread.sqlite (Progress, Cards, ReaderState, FTS5)"]

  Host <-->|"MCP App bridge"| UI
  UI <-->|"app-only tools (15)"| MCP
  Host <-->|"model tools (6)"| MCP
  MCP -->|"atomic copy, read-only SQL"| Zotero
  MCP -->|"layout extraction and crops"| Engines
  MCP <--> Store
```

### Repository layout

| Package | Path | Responsibility |
| :--- | :--- | :--- |
| CLI and boot | [`cmd/agy-sideread`](./cmd/agy-sideread) | Flag and environment resolution, structured `--json` CLI subcommands, stdio MCP lifecycle, signal shutdown. |
| Zotero reader | [`internal/zotero`](./internal/zotero) | Atomic private WAL snapshot copy, EPUB and PDF attachment catalog, collections tree, read-only `itemAnnotations`. |
| EPUB pipeline | [`internal/epub`](./internal/epub) | LRU publication cache, HTML and XSS sanitizer, deterministic `data-block-id` anchors, footnote tagging, image resizing. |
| PDF pipeline | [`internal/pdf`](./internal/pdf) | Pure-Go WASM PDFium pool, reading-order paragraph coalescing, dual-mode normalized coordinates, page and crop rendering. |
| Markdown pipeline | [`internal/markdown`](./internal/markdown) | Frontmatter and GFM rendering into the shared chapter and TOC model, `~/` path resolution. |
| Persistence and FTS | [`internal/store`](./internal/store) | Pure-Go `modernc.org/sqlite` WAL store for progress, multi-anchor cards, folds, dog-ears, groups, covers, and FTS5. |
| MCP server | [`internal/mcpapp`](./internal/mcpapp) | Go MCP SDK server, embedded `pane.html`, 6 model-visible tools, 15 app-only tools, `--allowed-roots` path policy, and two-step `confirmToken` gate. |
| Frontend UI | [`ui/`](./ui) | TypeScript and Vite single-file bundle with reader, PDF dual-mode stage, Quick-Look Pin Layer, and responsive Workbench. |

### Security and privacy guarantees

- **Local execution with zero telemetry.** The binary makes no outbound network requests and sends no analytics. Frontend AST architecture tests forbid `fetch`, `WebSocket`, `XMLHttpRequest`, and ephemeral browser storage APIs.
- **Strict default CSP.** `pane.html` uses no nested `<iframe>`, no `<link>` tags, and no external URLs. Embedded EPUB images and PDF page or crop renders are re-encoded server-side into bounded JPEG `data:` URIs.
- **Read-only Zotero isolation.** Go AST architecture tests enforce that only `internal/zotero/snapshot.go` opens SQLite and that its DSN sets both `mode=ro` and `query_only(ON)` against `${PLUGIN_DATA}/zotero-cache/`.
- **Bounded payloads and HTML sanitization.** The server strips scripts, forms, iframes, inline event attributes, and unsafe URL schemes. Individual cards are capped at 32 KiB, reader state at 64 KiB, and MCP tool responses at 1 MiB with automatic pagination.

## MCP tools

AGY-SideRead exposes **6 model-visible tools** (keeping the model tool budget compact) alongside **15 app-only tools** for the embedded side-pane UI. Destructive card deletion via `sideread_act(action="delete_card")` enforces a two-step confirmation gate: calling it without `confirmToken` returns `status: "confirmation_required"` with a single-use 120-second `cfm1.*` token and `impactSummary` without modifying SQLite; re-calling with that `confirmToken` permanently deletes the card. Read-only Zotero annotations (`zotero-ann:*`) cannot be modified or deleted.

<details>
<summary>All 21 MCP tools: 6 model-visible tools and 15 app-only tools</summary>

### Model-visible tools

| Tool | Purpose |
| :--- | :--- |
| `open_sideread` | Open the SideRead shelf or jump directly to a Zotero EPUB/PDF, local PDF/Markdown path, chapter or page, or search query. |
| `sideread_list_library` | Search Zotero EPUB and PDF items alongside recently opened local PDF and Markdown documents. |
| `sideread_get_reading_context` | Read the active document metadata, reading position, surrounding block excerpt, and optional annotations. |
| `sideread_set_recommendations` | Pin project-relevant Zotero and external reading recommendations onto the SideRead shelf, or clear them. |
| `sideread_query` | Deep-domain read tool supporting `snapshot` (<= 64 KiB summary), `toc`, plain-text `chapter` block paging, `search`, filtered `cards`, and fenced Markdown `outline`. |
| `sideread_act` | Deep-domain write tool supporting `upsert_card`, two-step `confirmToken`-gated `delete_card`, `save_progress`, and targeted `update_reader_state` patches. |

### App-only tools with `visibility: ["app"]`

| Tool | Purpose |
| :--- | :--- |
| `sideread_app_bootstrap` | Load saved typography and theme preferences, Zotero collections, recommendations, and recent documents. |
| `sideread_app_clear_recommendations` | Clear pinned project reading recommendations from the SideRead shelf. |
| `sideread_app_list_books` | Query shelf items by search text, collection, and format filter across `epub`, `pdf`, and `markdown` with cached covers. |
| `sideread_app_open_book` | Open a shelf document or local PDF/Markdown path, returning TOC, saved progress, reader state, card count, and first chapter. |
| `sideread_app_get_chapter` | Load sanitized chapter HTML, optional `PDFPageLayout` text blocks, and byte-budgeted inline annotations. |
| `sideread_app_get_asset` | Fetch a resized EPUB image, full PDF page via `pdf:page:`, or normalized PDF area crop via `pdf:crop:` as a `data:` URI. |
| `sideread_app_save_progress` | Persist current chapter or page href, `blockId`, offset ratio, and overall completion percentage. |
| `sideread_app_save_prefs` | Persist theme mode, font family, font size, and line height preferences. |
| `sideread_app_list_highlights` | List document or chapter highlights with byte-budgeted pagination. |
| `sideread_app_upsert_card` | Create or update a local active-reading card with role, color, multi-anchors, group assignment, sort order, and pin geometry. |
| `sideread_app_delete_card` | Delete a local card by ID while rejecting mutations to `zotero-readonly` annotations. |
| `sideread_app_list_cards` | List cards for a document, chapter, or global pin layer, merging read-only Zotero PDF annotations automatically. |
| `sideread_app_save_reader_state` | Persist per-document PDF mode, squeeze context window, highlight squeeze toggle, manual folds, dog-ears, and card groups. |
| `sideread_app_search_book` | Search a single chapter/page or the entire document using SQLite FTS5 trigram indexing and short-query `LIKE` fallback. |
| `sideread_app_build_context` | Format a selected passage, chapter excerpt, or group-ordered card outline as Markdown citation context for chat. |

</details>

## Structured CLI (`--json`)

Running `agy-sideread` with no subcommand starts the MCP stdio server. Installing with `./scripts/install --link-cli` optionally symlinks `agy-sideread` into `~/.local/bin` (configurable via `AGY_CLI_BIN_DIR`) for direct terminal and agent scripting against the same WAL SQLite store:

```bash
agy-sideread schema --json
agy-sideread library --filter markdown --limit 10 --json
agy-sideread snapshot --markdown ./notes.md --allowed-roots . --json
agy-sideread query chapter --doc md:<hash> --block-start 0 --block-limit 20 --json
agy-sideread act upsert-card --doc md:<hash> --input '{"role":"synthesis","color":"amber","title":"Thesis","bodyMarkdown":"..."}' --json

# Two-step cross-process delete gate:
# Step 1 prints confirmation_required JSON (with confirmToken) to stdout and exits 4
agy-sideread act delete-card --card-id <id> --json
# Step 2 consumes the single-use 120s token and exits 0
agy-sideread act delete-card --card-id <id> --confirm-token cfm1.<hex> --json
```

| Subcommand | Purpose |
| :--- | :--- |
| `schema` | Emit machine-readable CLI commands, flags, model-visible MCP tools, and exit codes without touching SQLite or Zotero. |
| `library` | Filter Zotero and recent local documents (`--query`, `--collection`, `--filter`, `--limit`). |
| `snapshot` | Return a compact `<= 64 KiB` document snapshot (`--doc`, `--markdown`, or `--pdf`). |
| `query <action>` | Run `toc`, `chapter`, `search`, `cards`, or `outline` queries (`--doc`, `--chapter`, `--spine`, `--block-start`, `--block-limit`, `--query`, `--scope`, `--role`, `--color`, `--group`, `--pinned`, `--mode`, `--card-ids`, `--quote`, `--note`, `--limit`, `--offset`). |
| `act <action>` | Run `upsert-card`, `delete-card`, `save-progress`, or `update-state` (`--input -\|<json>`, `--doc`, `--card-id`, `--confirm-token`). |

### Deterministic exit codes

| Exit code | Meaning |
| :--- | :--- |
| `0` | Success. |
| `2` | Invalid usage, unknown subcommand, malformed JSON, or invalid input. |
| `3` | Document, card, or file not found. |
| `4` | Policy denied (`--allowed-roots` or `zotero-readonly` card) or `delete-card` confirmation required (`confirmation_required` printed to stdout). |
| `5` | Storage, SQLite, Zotero, or unexpected I/O error. |

With `--json`, errors are emitted as `{"error":"...","code":N}` on `stderr` so `stdout` remains clean for JSON parsers (except `delete-card` step 1, which writes its structured confirmation payload to `stdout` with exit code `4`).

## Configuration

| Environment variable | CLI flag | Default | Purpose |
| :--- | :--- | :--- | :--- |
| `AGY_SIDEREAD_ZOTERO_DIR` | `--zotero-dir` | `~/Zotero` | Zotero data directory containing `zotero.sqlite`. |
| `AGY_SIDEREAD_ZOTERO_LINKED_DIR` | none | auto-detected from Zotero `prefs.js` | Base directory for Zotero `attachments:` linked-file attachments. |
| `AGY_SIDEREAD_DATA_DIR` | `--data-dir` | OS config dir `/agy-sideread` | Directory for `sideread.sqlite` and private `zotero-cache/` snapshots. |
| `AGY_SIDEREAD_HTML_PATH` | `--html-path` | embedded `pane.html` | Optional HTML file override for local UI development. |
| `AGY_SIDEREAD_ALLOWED_ROOTS` | `--allowed-roots` | unrestricted | Optional OS path-list separated (`:` on Unix) directory allowlist restricting local Markdown and PDF path opens for both MCP and CLI. |

## Development and verification

Requires Go `1.24+` and Node.js `22+`.

```bash
./scripts/check
```

`scripts/check` runs `go vet`, `go test -race ./...`, TypeScript `tsc --noEmit`, frontend architecture and unit tests via `node --test`, `vite build` to regenerate the embedded single-file `pane.html`, a zero-CGO `-trimpath` binary build at `./bin/agy-sideread`, and an end-to-end MCP stdio binary smoke test.

To run opt-in read-only smoke tests against a live local Zotero library while asserting `zotero.sqlite` modification times remain unchanged:

```bash
AGY_SIDEREAD_REAL_ZOTERO_TEST=1 go test -race -count=1 ./internal/zotero ./internal/epub
```

## Acknowledgments

- Server-parsed chapter pipeline inspired by [cynicalight/NeoRead](https://github.com/cynicalight/NeoRead). Active-reading multi-anchor cards, Quick-Look Pin Layer, dog-ear bookmarks, and Highlight Squeeze draw on active-reading systems research including LiquidText.
- Built with [klippa-app/go-pdfium](https://github.com/klippa-app/go-pdfium), [readium/go-toolkit](https://github.com/readium/go-toolkit), [yuin/goldmark](https://github.com/yuin/goldmark), [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite), [modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk), and [@modelcontextprotocol/ext-apps](https://github.com/modelcontextprotocol/ext-apps).

## License

[MIT](./LICENSE)
