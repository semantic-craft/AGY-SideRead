<div align="center">
  <img src="./assets/logo.svg" width="96" height="96" alt="AGY-SideRead logo" />
  <h1>AGY-SideRead</h1>
  <p><strong>Local-first Antigravity MCP App side-pane reader for Zotero EPUB libraries and Markdown files.</strong></p>
  <p>Read monographs and specs right next to your conversation, inspect footnotes inline, highlight without mutating DOM, and attach cited passages straight to chat.</p>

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
      <img src="./docs/assets/preview-shelf.png" alt="SideRead Zotero EPUB shelf with collections and edition labels" />
      <br />
      <sub><strong>Shelf &amp; Multi-Edition Library</strong><br />Read-only Zotero WAL snapshot, collections, resume card, and edition isolation.</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/preview-footnote.png" alt="SideRead reading view with CSS Custom Highlights and inline footnote preview" />
      <br />
      <sub><strong>Close Reading &amp; Inline Footnotes</strong><br />Native <code>CSS.highlights</code>, docked footnote previews, and attached chat citations.</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/assets/preview-dark-drawer.png" alt="SideRead dark mode highlights drawer with whole-book Markdown export" />
      <br />
      <sub><strong>Dark Mode &amp; Highlights Export</strong><br />Host theme sync, cross-chapter margin notes, and one-click whole-book export.</sub>
    </td>
  </tr>
</table>

<sub>All preview screenshots use synthetic sample books and metadata.</sub>

## Why SideRead

Reading long-form academic books, legal treatises, or design specs alongside an AI assistant usually forces constant window switching and brittle copy-pasting. AGY-SideRead keeps the primary text docked inside Antigravity (`aux_pane` and `global` sidebar) as a single zero-CGO Go binary:

- **Zero Zotero lock contention**: Reads `zotero.sqlite` through an atomic private WAL snapshot cached by `(mtime, size)`, so your running Zotero desktop app is never locked or modified.
- **Built for Antigravity's strict CSP**: Embeds a single-file `pane.html` via `//go:embed` with zero nested `<iframe>`, zero local HTTP/WebSocket server, and `data:` URI image hydration. All data flows over app-only MCP `tools/call`.
- **Tight read-annotate-discuss loop**: Highlight passages with native `CSS.highlights`, inspect same-chapter or cross-chapter footnotes in place, and send a quote, footnote, chapter excerpt, or full-book Markdown notes bundle straight into your active Antigravity conversation.

## Quick Install

Prerequisites: Go `1.24+` (only needed to compile the binary from source; Node.js is only needed if you modify `ui/`).

### Option 1: Ask Antigravity to install it

Paste this into an Antigravity conversation:

```text
Install the AGY-SideRead plugin from https://github.com/semantic-craft/AGY-SideRead by cloning it and running ./scripts/install, then verify the installed plugin manifest and tell me when to refresh MCP servers.
```

### Option 2: One-command terminal install

```bash
git clone https://github.com/semantic-craft/AGY-SideRead.git
cd AGY-SideRead
./scripts/install
```

Restart Antigravity or refresh MCP servers, then open **Plugins -> SideRead** (or ask Antigravity: *"Open my SideRead shelf in the side pane"*).

<details>
<summary>Install options, uninstall, and manual plugin layout</summary>

- Preview what `./scripts/install` will write without modifying disk:
  ```bash
  ./scripts/install --dry-run
  ```
- Install into a custom plugin directory:
  ```bash
  AGY_PLUGIN_DIR=/path/to/plugins/agy-sideread ./scripts/install
  ```
- Uninstall the plugin while preserving your saved progress and highlights in `~/.gemini/antigravity/plugin_data/agy-sideread`:
  ```bash
  ./scripts/install --uninstall
  ```
- The installed plugin directory (`~/.gemini/config/plugins/agy-sideread`) contains:
  - `plugin.json`
  - `mcp_config.json` (uses `/usr/bin/env` so Antigravity expands `${PLUGIN_ROOT}` and `${PLUGIN_DATA}` in `args`)
  - `assets/logo.svg`
  - `bin/agy-sideread`

</details>

## Features

- **Read-only Zotero EPUB shelf**: Indexes EPUB attachments (`storage:` and linked `attachments:`) from `zotero.sqlite` via private WAL snapshots, supports hierarchical collections, multi-edition parent labels (isolating progress and highlights per attachment key), cover thumbnail caching, and instant resume.
- **Unified EPUB & Markdown surface**: Parses EPUBs with `github.com/readium/go-toolkit` and GFM Markdown with `github.com/yuin/goldmark` into one sanitized HTML model with deterministic `data-block-id` anchors, recursive TOC trees, responsive tables, and resized `data:` URI images.
- **Inline footnote & cross-chapter preview**: Clicking a same-chapter footnote or cross-chapter link opens a docked preview card in place, resolving `<aside>`, endnotes, and `<dt> + <dd>` glossary/bibliography entries with jump-to-target, copy, and direct attach-to-chat actions.
- **Jump-back history stack**: Tracks up to 20 explicit jump origins (TOC, full-book search, highlight jump, footnote jump, chapter turn) and surfaces a bottom-rail return button only after you jump away.
- **Highlights, margin notes & whole-book export**: Renders highlights via the native CSS Custom Highlight API (`CSS.highlights`) without mutating prose DOM, persists eagerly to `${PLUGIN_DATA}/sideread.sqlite` (WAL), paginates large highlight collections automatically, and exports or attaches whole-book chapter-grouped Markdown notes in one click.
- **Full-book & chapter search**: Uses SQLite FTS5 trigram indexing for 3+ character queries and escaped `LIKE` fallback for 1-2 character CJK/Latin queries, covering definition lists (`<dt>`/`<dd>`) and marking truncated result sets (`100+`).
- **Local Markdown ergonomics**: Expands leading `~/` paths, filters deleted local files out of the shelf automatically, and includes a one-click disk reload button that keeps your current reading block anchored.

## Architecture & Security

```mermaid
flowchart LR
  Host["Antigravity Host<br/>(aux_pane + global sidebar)"]
  UI["Embedded pane.html<br/>(@modelcontextprotocol/ext-apps)"]
  MCP["agy-sideread<br/>(Single Go Binary, stdio MCP)"]
  Zotero["Zotero Data Dir<br/>(Read-Only Private WAL Snapshot)"]
  Store["${PLUGIN_DATA}/sideread.sqlite<br/>(WAL Progress, Highlights, FTS5)"]
  MD["Local Markdown Files<br/>(Read-Only + On-Demand Reload)"]

  Host <-->|"MCP App postMessage"| UI
  UI <-->|"app-only tools/call"| MCP
  Host <-->|"model tools (3)"| MCP
  MCP -->|"atomic copy, zero locks"| Zotero
  MCP <--> Store
  MCP -->|"~ expansion, cap check"| MD
```

### Repository Layout

| Package | Path | Responsibility |
| :--- | :--- | :--- |
| CLI & boot | [`cmd/agy-sideread`](./cmd/agy-sideread) | Flag/env resolution, stdio MCP lifecycle, graceful signal shutdown. |
| Zotero reader | [`internal/zotero`](./internal/zotero) | Atomic private WAL snapshot copy, EPUB attachment catalog, collections tree. |
| EPUB pipeline | [`internal/epub`](./internal/epub) | LRU publication cache, HTML/XSS sanitizer, footnote tagging, image resizing. |
| Markdown pipeline | [`internal/markdown`](./internal/markdown) | Frontmatter + GFM rendering into the shared chapter/TOC model, `~/` resolution. |
| Persistence & FTS | [`internal/store`](./internal/store) | Pure-Go `modernc.org/sqlite` WAL database for progress, prefs, highlights, covers, FTS5. |
| MCP server | [`internal/mcpapp`](./internal/mcpapp) | Official Go MCP SDK server, embedded `pane.html`, 3 public + 12 app-only tools. |
| Frontend UI | [`ui/`](./ui) | TypeScript + Vite single-file bundle using `@modelcontextprotocol/ext-apps`. |

### Security & Privacy Guarantees

- **100% local, zero telemetry**: No outbound network requests, no analytics, no cloud sync.
- **Strict default CSP**: No nested `<iframe>`, no local HTTP/WS listener, no remote image/script/font loading. External `http(s):` images in EPUBs are stripped during sanitization; local images are re-encoded to bounded `data:` URIs.
- **Zotero safety**: Never writes to or acquires locks on your live `zotero.sqlite`. All queries run against an isolated private copy in `${PLUGIN_DATA}/zotero-cache/`.
- **Bounded payloads & XSS defense**: Server-side HTML sanitizer strips scripts, forms, iframes, event handlers, and unsafe URL schemes; single highlights are capped at 16 KiB; MCP responses stay within 1 MiB with automatic highlight pagination.

## MCP Tool Surface

<details>
<summary>3 model-visible tools + 12 app-only tools</summary>

### Model-Visible Tools

| Tool | Purpose |
| :--- | :--- |
| `open_sideread` | Open the SideRead shelf or jump straight to a Zotero EPUB, local Markdown file, chapter, or search query in the side pane. |
| `sideread_list_library` | Search and list Zotero EPUBs and recently opened Markdown files for the assistant. |
| `sideread_get_reading_context` | Read the active book metadata, current position, surrounding chapter excerpt, and optional highlights. |

### App-Only Tools (`visibility: ["app"]`)

| Tool | Purpose |
| :--- | :--- |
| `sideread_app_bootstrap` | Load saved reader preferences, Zotero collections, and recent documents. |
| `sideread_app_list_books` | Paginated shelf query with collection, kind, and text filters plus cached covers. |
| `sideread_app_open_book` | Open a Zotero EPUB or local Markdown path, returning TOC, saved progress, and initial chapter. |
| `sideread_app_get_chapter` | Load a sanitized chapter by `chapterHref` or zero-based `spineIndex`. |
| `sideread_app_get_asset` | Fetch a resized chapter image as a `data:` URI. |
| `sideread_app_save_progress` | Eagerly persist current chapter, `blockId`, offset ratio, and percent. |
| `sideread_app_save_prefs` | Persist theme mode, font family, font size, and line height. |
| `sideread_app_upsert_highlight` | Create or update a text-quote highlight and optional margin note. |
| `sideread_app_delete_highlight` | Delete a highlight by ID. |
| `sideread_app_list_highlights` | Byte-budgeted paginated listing of book or chapter highlights. |
| `sideread_app_search_book` | Full-book or single-chapter search (FTS5 trigram + short-query `LIKE` fallback). |
| `sideread_app_build_context` | Format a selected quote, footnote, or chapter excerpt as Markdown citation context. |

</details>

## Configuration

| Environment Variable | CLI Flag | Default | Purpose |
| :--- | :--- | :--- | :--- |
| `AGY_SIDEREAD_ZOTERO_DIR` | `--zotero-dir` | `~/Zotero` | Zotero data directory containing `zotero.sqlite`. |
| `AGY_SIDEREAD_ZOTERO_LINKED_DIR` | none | auto-detected from Zotero `prefs.js` | Base directory for Zotero linked-file attachments (`attachments:`). |
| `AGY_SIDEREAD_DATA_DIR` | `--data-dir` | OS config dir `/agy-sideread` | Directory for `sideread.sqlite` and private `zotero-cache/` snapshots. |
| `AGY_SIDEREAD_HTML_PATH` | `--html-path` | embedded `pane.html` | Optional file override for local UI development. |

## Development & Verification

Requires Go `1.24+` and Node.js `22+`.

```bash
./scripts/check
```

`scripts/check` runs `go vet`, `go test -race ./...`, TypeScript `tsc --noEmit`, frontend unit tests (`node --test`), `vite build` (emitting the embedded single-file `pane.html`), a zero-CGO `-trimpath` binary build (`./bin/agy-sideread`), and an end-to-end MCP stdio binary smoke test.

To run opt-in read-only smoke tests against your own local Zotero EPUB library (verifies `zotero.sqlite*` mtimes stay untouched):

```bash
AGY_SIDEREAD_REAL_ZOTERO_TEST=1 go test -race -count=1 ./internal/zotero ./internal/epub
```

## Acknowledgments

- Architecture inspired by [cynicalight/NeoRead](https://github.com/cynicalight/NeoRead)'s server-parsed Readium Go chapter pipeline.
- Built with [readium/go-toolkit](https://github.com/readium/go-toolkit), [yuin/goldmark](https://github.com/yuin/goldmark), [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite), [modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk), and [@modelcontextprotocol/ext-apps](https://github.com/modelcontextprotocol/ext-apps).

## License

[MIT](./LICENSE)
