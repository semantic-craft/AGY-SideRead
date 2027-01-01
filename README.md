<div align="center">
  <img src="./assets/logo.svg" width="96" height="96" alt="SideRead logo" />
  <h1>SideRead</h1>
  <p><strong>Read, annotate and cite sources beside a Codex or Antigravity conversation.</strong></p>
  <p>Collect passages from papers, books and design documents on one card. Fold intervening text to compare sources and arrange cards into an outline.</p>

  <p>
    <strong>English</strong> | <a href="./README.zh-CN.md">简体中文</a>
  </p>

  <p>
    <a href="./LICENSE"><img src="https://img.shields.io/badge/license-No--Claude--1.0-dc2626.svg" alt="License: No-Claude 1.0" /></a>
    <img src="https://img.shields.io/badge/Codex%20%2B%20Antigravity-MCP%20App-575047.svg" alt="Codex and Antigravity MCP App" />
    <img src="https://img.shields.io/badge/Go-1.27.4%2B-00ADD8.svg" alt="Go 1.27.4+" />
    <img src="https://img.shields.io/badge/runtime-single%20binary%20%C2%B7%20local--first-2f6f4e.svg" alt="Single binary, local-first" />
  </p>
</div>

## System Overview

SideRead opens Zotero EPUBs and PDFs, local PDFs and Markdown beside a conversation. The two plugins build the same Go reader and embed the same UI. Choose the installer for your host from the repository root.

| Host | Install | Start here | Default reading data |
| --- | --- | --- | --- |
| [Codex desktop](./plugins/codex/README.md) | `./scripts/install-codex` | Click a verified citation or open the shelf from the panel menu | `$XDG_DATA_HOME/codex-sideread` |
| [Antigravity (AGY)](./plugins/agy/README.md) | `./scripts/install` | Refresh MCP servers and open **Plugins → SideRead** | `${PLUGIN_DATA}` |

Both plugins can read the same books. Each keeps its own progress and cards by default. Codex uses `~/.local/share` if `XDG_DATA_HOME` is unset. See [build and install](./scripts/README.md) for the files each installer writes.

> [!NOTE]
> AGY-SideRead is an independent community project. It has no affiliation with Google, OpenAI, Antigravity or Zotero.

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

## Quick install

### Prebuilt packages

[Download a package](https://github.com/semantic-craft/AGY-SideRead/releases/latest) for macOS or Linux on arm64 or x86_64. Unpack the AGY ZIP and run `agy plugin install /path/to/agy`. For Codex, unpack its marketplace ZIP and run `codex plugin marketplace add /path/to/unpacked-marketplace` followed by `codex plugin add sideread@sideread-local`. Choose this or the source install below.

Ask your agent to open a local PDF or Markdown file. Search, notes and progress work without Zotero, an API key or the other plugin. You can [connect your own passage provider](./internal/discovery/README.md) outside the package. Other stdio clients can use the absolute path to the unpacked plugin's `scripts/reader` as their MCP command. The pane needs MCP Apps support. Run `scripts/reader schema --json` for the standalone CLI. See [privacy and support](./PRIVACY.md).

### Build from source

Build from the repository root with Go 1.27.4 or later. The repository includes the embedded UI. Rebuilding it or running the full check also requires Node.js and npm.

```sh
git clone https://github.com/semantic-craft/AGY-SideRead.git
cd AGY-SideRead
```

### Codex

With Python 3 and the Codex CLI available, run `./scripts/install-codex`. The installer registers `sideread@sideread-local`. If the desktop app is already running, save your notes, close old SideRead tabs and toggle SideRead in **Settings → Plugins**.

Ask Codex for a passage with a SideRead citation. Open the link to check the highlighted text. For a known local installation, **Always allow** lets Codex handle future `sideread.invalid` links. The [Codex guide](./plugins/codex/README.md) covers hybrid search, copying notes, upgrades and removal.

### Antigravity

Run `./scripts/install`. Restart Antigravity or refresh MCP servers, then open **Plugins → SideRead** or ask for the shelf in the side pane.

<details>
<summary>Install through Antigravity chat</summary>

```text
Install the AGY-SideRead plugin from https://github.com/semantic-craft/AGY-SideRead by cloning it and running ./scripts/install, then verify the installed plugin manifest and tell me when to refresh MCP servers.
```

</details>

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
  - `skills/sideread-recommend/SKILL.md`
  - `bin/agy-sideread`

</details>

## Reading and annotation

Both plugins use the same embedded reader. See the [UI modules](./ui/src/README.md) for text selection, folds and cards.

- SideRead reads **EPUB** packages with Go’s `archive/zip` and `encoding/xml` and parses **Markdown** with Goldmark. They share HTML cleanup and block numbering. The shelf and reader use one embedded page.
- **Zotero** highlights, comments and area selections appear as read-only cards. Clone a card to edit your own copy.
- **PDF** supports original pages and reflow. The original page uses line and character positions for selection. Switch to reflow if line positions are missing. Built-in PDFium renders pages. Optional `darkline` adds cross-page reflow and offline OCR, with Vision available on macOS. See the [PDF module](./internal/pdf/README.md).
- **Inline note drafts** are saved locally by passage for reflowed PDFs, EPUBs and Markdown. You can leave several drafts on one page. Return to reopen the most recent one, or click a draft marker beside another passage. If an excerpt no longer matches, copy or discard the unlocated draft.

<details>
<summary>Selections, floating cards, bookmarks and the workbench</summary>

- **Annotation.** Native `CSS.highlights` paints amber, sage, sky, and rose text highlights without mutating prose DOM, backed by fine-grained `.pdf-text-line` geometry on original PDF pages and quote-context relocation across reflow upgrades. Readers can drag across multiple blocks in reflowed prose, switch PDFs between original page view (with Oklab semantic PDF dark mode that protects color charts and photos, plus `130%`/`160%` high-DPI viewport tiles) and reflowed view, draw `Alt`-drag area crops around PDF figures or equations, and attach multiple anchors across pages, chapters, or separate books onto a single card.
- **Extraction.** Any text selection, PDF figure crop, or synthesis note can be pinned to the floating Quick-Look Pin Layer above the document. Floating cards support pointer drag and resize, minimization into a top-right dock pill via `Alt+Space`, and cross-book global pinning so an active synthesis card stays open while you switch sources.
- **Navigation.** Three dog-ear bookmark slots on the bottom rail save and restore both the exact block offset and the active set of manual paragraph folds in one click. Switching a PDF between original page view and reflowed prose relocates the active paragraph and marks the landing block for 2 seconds (`data-sr-landed="1"`). The reader also includes `Cmd/Ctrl+F` in-page search across prose and PDF line layers, a 20-origin jump-back stack, and inline footnote or cross-chapter previews that can be pinned straight to the floating layer.
- **Organization.** Reflowed chapters support 1D manual block collapsing, automatic intermediate-block folding to view multi-anchor passages side by side, and Highlight Squeeze with configurable 0, 1, or 2 surrounding context blocks. The Card Workbench uses CSS `@container` queries to open as a resizable side-by-side split pane in containers `860px` and wider, or toggle as a non-modal bottom split tray in narrow side panes, supporting optional-title card groups, drag-and-drop or keyboard reordering, and one-click outline attachment to chat.

</details>

## Subdirectories & System Boundaries

```mermaid
flowchart LR
  AGY["Antigravity · aux_pane / global"] -->|plugins/agy/mcp_config.json| MCP["Go MCP server · stdio"]
  Codex["Codex · thread / deepLink"] -->|plugins/codex/launch| MCP
  UI["Embedded pane.html"] <-->|app tools| MCP
  MCP --> Books["Zotero snapshot · EPUB / PDF · local PDF / Markdown"]
  MCP <--> DB["Per-host SQLite · progress / cards / search"]
  MCP -->|PDF| Query["SIDEREAD_PASSAGES · optional provider"]
  Query -->|hybrid question| Embed["Embedding provider"]
```

[Both plugins](./plugins/README.md) start their own processes and share the Go source, UI and logo.

| Change | Where to work | Boundary |
| --- | --- | --- |
| Antigravity packaging | [Manifest](./plugins/agy/plugin.json) · [MCP launch](./plugins/agy/mcp_config.json) · [Recommendation skill](./plugins/agy/skills/sideread-recommend/SKILL.md) | The [AGY package](./plugins/agy/README.md) owns its entry points and recommendation skill. |
| Codex packaging | [Host adapter](./plugins/codex/README.md) · [Citation skill](./plugins/codex/skills/sideread/SKILL.md) | The launcher sets the host and data location. |
| Installation and upgrades | [Scripts](./scripts/README.md) | Separate destinations, manifests and registration checks. |
| Process entry | [Commands](./cmd/README.md) | Host selection, configuration, CLI and stdio lifecycle. |
| Reading and storage | [Go packages](./internal/README.md) | Document parsers, Zotero, SQLite and [MCP tools](./internal/mcpapp/README.md). |
| PDF search | [Candidate retrieval](./internal/discovery/README.md) · [Passage verification](./internal/passage/README.md) | The provider ranks candidates. The reader verifies text against the open edition. |
| Side pane | [UI build](./ui/README.md) · [Reader](./ui/src/README.md) · [Development harness](./ui/harness/README.md) | Edit the TypeScript source. Vite produces the embedded HTML. |

## Global Invariants

- The host selects its entry points when the server starts. The AGY manifest and the Codex manifest own their respective versions. [cmd/agy-sideread/cli.go:openApp] [internal/mcpapp/server.go:NewWithOptions]
- Zotero annotations are read-only. Clone one into a local card to edit it. Local Markdown and PDF files respect configured allowed roots. [internal/mcpapp/cards.go:upsertCard] [internal/mcpapp/policy.go:checkBookPolicy]
- A Codex link identifies a local record. Opening it rechecks the document and block digests. Changing editions requires a fresh citation. [internal/mcpapp/codex.go:resolveLink]

## Global Side Effects

- Each installation writes progress, cards and search data to its selected `sideread.sqlite` and reads Zotero through a private snapshot. A non-empty `AGY_SIDEREAD_DATA_DIR` overrides even an explicit data flag. [internal/store/store.go:Open] [internal/zotero/snapshot.go:refresh] [cmd/agy-sideread/main.go:envOrFlag]
- The reader can launch local reflow and OCR tools. The installed pane calls MCP tools. The separate development harness listens on loopback. [internal/pdf/darkline.go:exportFlow] [internal/pdf/ocr.go:ExtractOCRRuns] [ui/harness/host-server.mjs:main]
- PDF search is local by default. Submitting a hybrid question sends it and edition identifiers to your [optional adapter](./internal/discovery/README.md). External literature search uses your agent with your permission. See the [privacy notice](./PRIVACY.md).

### Content and size limits

- The reader sanitizes chapter HTML and serves size-limited images, PDF pages and crops as data URIs. Vite inlines the pane’s styles and scripts. [internal/epub/html.go:CleanHTML] [internal/pdf/render.go:Asset] [ui/vite.config.ts:viteSingleFile]
- App writes allow up to 32 KiB per card and 64 KiB for reader state. The server rejects serialized responses that exceed the tool’s byte budget. [internal/mcpapp/cards.go:upsertCard] [internal/mcpapp/cards.go:saveReaderState] [internal/mcpapp/server.go:buildToolResult]

## MCP tools

The plugins share 6 model tools and 20 pane tools. Only Codex adds local link creation and resolution.

| Feature | Caller | Purpose |
| --- | --- | --- |
| Codex · `sideread_reference` | Model | Issue a local link for a verified block. |
| Codex · `sideread_app_resolve_link` | Pane | Validate the local record and locate the block. |
| `sideread_app_passages` | Pane | Search the selected PDF edition and page through ranked results. |
| `sideread_app_citation` | Pane | Check quotes against the current page before attaching attribution. |

Results flagged as untrusted carry `UntrustedDocumentBanner` and `_meta.untrustedContent` for model callers. The input middleware accepts stringified numeric and boolean scalars. Calling `sideread_act(action="delete_card")` without a token returns `confirmation_required`, an impact summary and a single-use `cfm1.*` token valid for 120 seconds. A second call with that token can delete the specified local card. [internal/mcpapp/server.go:buildToolResult] [internal/mcpapp/server.go:coerceArguments] [internal/mcpapp/agent.go:actDeleteCard]

<details>
<summary>Common tools for both hosts</summary>

### Model-visible tools

| Tool | Purpose |
| :--- | :--- |
| `open_sideread` | Open the SideRead shelf or jump directly to a Zotero EPUB/PDF, local PDF/Markdown path, chapter or page, or search query. |
| `sideread_list_library` | Search Zotero EPUB and PDF items alongside recently opened local PDF and Markdown documents. |
| `sideread_get_reading_context` | Read the active document metadata, reading position, surrounding block excerpt, and optional annotations. |
| `sideread_set_recommendations` | Pin project-relevant Zotero and external reading recommendations onto the SideRead shelf, or clear them. |
| `sideread_query` | Deep-domain read tool supporting `snapshot` (<= 64 KiB summary including `pdfEngine` `"darkline"` or `"builtin"` on PDFs), `toc`, plain-text `chapter` block paging, `search`, filtered `cards`, and fenced Markdown `outline`. |
| `sideread_act` | Paired panel commands via `workspace`, plus `upsert_card`, two-step `confirmToken`-gated `delete_card`, `save_progress`, and targeted `update_reader_state` patches. |

### App-only tools with `visibility: ["app"]`

| Tool | Purpose |
| :--- | :--- |
| `sideread_app_workspace_channel` | Pair the current panel, poll commands and acknowledge results in memory. |
| `sideread_app_workspace_batch` | Check card versions and commit cards, anchors, highlights and group changes atomically. |
| `sideread_app_bootstrap` | Load saved typography and theme preferences, Zotero collections, recommendations, and recent documents. |
| `sideread_app_clear_recommendations` | Clear pinned project reading recommendations from the SideRead shelf. |
| `sideread_app_list_books` | Query shelf items by search text, collection, and format filter across `epub`, `pdf`, and `markdown` with cached covers. |
| `sideread_app_open_book` | Open a shelf document or local PDF/Markdown path, returning TOC, saved progress, reader state, card count, and first chapter. |
| `sideread_app_get_chapter` | Load sanitized chapter HTML, optional `PDFPageLayout` text blocks with line-level `lines` geometry, and byte-budgeted inline annotations and cards. |
| `sideread_app_get_asset` | Fetch a resized EPUB image, full PDF page (`pdf:page:`), zoomed viewport tile (`pdf:tile:<page>:<dpi>:<x0>,<y0>,<x1>,<y1>`), or normalized PDF crop (`pdf:crop:`) as a `data:` URI (with `?theme=dark` Oklab night rendering). |
| `sideread_app_save_progress` | Persist current chapter or page href, `blockId`, offset ratio, and overall completion percentage. |
| `sideread_app_save_prefs` | Persist theme mode, font family, font size, and line height preferences. |
| `sideread_app_list_highlights` | List document or chapter highlights with byte-budgeted pagination. |
| `sideread_app_note_drafts` | List, save or delete local inline note drafts for a document. |
| `sideread_app_upsert_card` | Create or update a local active-reading card with role, color, multi-anchors, group assignment, sort order, and pin geometry. |
| `sideread_app_delete_card` | Delete a local card by ID while rejecting mutations to `zotero-readonly` annotations. |
| `sideread_app_list_cards` | List cards for a document, chapter, or global pin layer, merging read-only Zotero PDF annotations automatically. |
| `sideread_app_save_reader_state` | Persist per-document PDF mode, squeeze context window, highlight squeeze toggle, manual folds, dog-ears, and card groups. |
| `sideread_app_search_book` | Search a single chapter/page or the entire document using SQLite FTS5 trigram indexing and short-query `LIKE` fallback. |
| `sideread_app_build_context` | Format a selected passage, chapter excerpt, or group-ordered card outline as Markdown citation context for chat. |

</details>

## Structured CLI (`--json`)

Running `agy-sideread` without a subcommand starts the MCP stdio server with the original AGY entry points. For standard MCP Apps metadata, run `SIDEREAD_HOST=mcp agy-sideread` or use the packaged `scripts/reader` directly. The AGY and Codex launchers select their own host modes.

`./scripts/install --link-cli` links the AGY binary into `~/.local/bin`. The standalone CLI defaults to `agy-sideread` under the OS configuration directory. To access a plugin’s notes, point `--data-dir` at that plugin’s data directory and check for an overriding `AGY_SIDEREAD_DATA_DIR`. See the [CLI contract](./cmd/agy-sideread/README.md).

```bash
agy-sideread schema --json
agy-sideread library --filter markdown --limit 10 --json
agy-sideread snapshot --markdown ./notes.md --allowed-roots . --json
agy-sideread query chapter --doc 'md:<hash>' --block-start 0 --block-limit 20 --json
agy-sideread act upsert-card --doc 'md:<hash>' --input '{"role":"synthesis","color":"amber","title":"Thesis","bodyMarkdown":"..."}' --json

# Two-step cross-process delete gate:
# Step 1 prints confirmation_required JSON (with confirmToken) to stdout and exits 4
agy-sideread act delete-card --card-id '<id>' --json
# Step 2 consumes the single-use 120s token and exits 0
agy-sideread act delete-card --card-id '<id>' --confirm-token 'cfm1.<hex>' --json
```

| Subcommand | Purpose |
| :--- | :--- |
| `schema` | Emit machine-readable CLI commands, flags, model-visible MCP tools, and exit codes without touching SQLite or Zotero. |
| `library` | Filter Zotero and recent local documents (`--query`, `--collection`, `--filter`, `--limit`). |
| `snapshot` | Return a compact `<= 64 KiB` document snapshot (`--doc`, `--markdown`, or `--pdf`). |
| `query <action>` | Run `toc`, `chapter`, `search`, `cards`, or `outline` queries (`--doc`, `--chapter`, `--spine`, `--block-start`, `--block-limit`, `--query`, `--scope`, `--role`, `--color`, `--group`, `--pinned`, `--mode`, `--card-ids`, `--quote`, `--note`, `--limit`, `--offset`). |
| `act <action>` | Run `upsert-card`, `delete-card`, `save-progress`, or `update-state` (`--input -\|<json>`, `--doc`, `--card-id`, `--confirm-token`). |
| `query export-references` | Export Codex citation links from `--markdown` or repeated `--url` arguments to a new manifest at `--output`. |
| `act import-references` | Preview the manifest with `--input -`. Repeat with the preview token in `--confirm-token` to add local mappings. |

### Deterministic exit codes

| Exit code | Meaning |
| :--- | :--- |
| `0` | Success. |
| `2` | Invalid usage, unknown subcommand, malformed JSON, or invalid input. |
| `3` | Document, card, or file not found. |
| `4` | Policy denied (`--allowed-roots` or `zotero-readonly` card) or confirmation required for `delete-card` or `import-references` (`confirmation_required` printed to stdout). |
| `5` | Storage, SQLite, Zotero, or unexpected I/O error. |

With `--json`, errors are emitted as `{"error":"...","code":N}` on `stderr` so `stdout` remains clean for JSON parsers (confirmation previews write JSON to `stdout` and exit with code `4`).

## Read-only Zotero CLI (`--headless-json`)

`agy-sideread --headless-json` reads one v1 JSON request from stdin and writes one JSON response to stdout. Check `ok` and `error` even when the process exits with code `0`. Set `ZOTERO_DATA_DIR` to the directory containing `zotero.sqlite` (default `~/Zotero`).

```bash
echo '{"v":1,"libraryId":"personal","action":"resolve","query":"Darwin"}' | agy-sideread --headless-json
```

Use the returned keys for `toc`, `search`, `read` or `annotations`. For the next read, pass `nextLocator` unchanged as `locator`, including any `charOffset` within a PDF page or EPUB block.

## Configuration

| Environment variable | CLI flag | Default | Purpose |
| :--- | :--- | :--- | :--- |
| `AGY_SIDEREAD_ZOTERO_DIR` | `--zotero-dir` | `~/Zotero` | Zotero data directory containing `zotero.sqlite`. |
| `AGY_SIDEREAD_ZOTERO_LINKED_DIR` | none | auto-detected from Zotero `prefs.js` | Base directory for Zotero `attachments:` linked-file attachments. |
| `AGY_SIDEREAD_DATA_DIR` | `--data-dir` | OS config dir `/agy-sideread` | Directory for `sideread.sqlite` and private `zotero-cache/` snapshots. |
| `AGY_SIDEREAD_HTML_PATH` | `--html-path` | embedded `pane.html` | Optional HTML file override for local UI development. |
| `AGY_SIDEREAD_ALLOWED_ROOTS` | `--allowed-roots` | unrestricted | Optional OS path-list separated (`:` on Unix) directory allowlist restricting local Markdown and PDF path opens for both MCP and CLI. |
| `AGY_SIDEREAD_DARKLINE_BIN` | none | `darkline` via augmented `PATH` | Optional binary name or absolute path for the `darkline` CLI (`reader.flow/1` reflow and `ocr --force`). |
| `AGY_SIDEREAD_DISABLE_DARKLINE` | none | unset (`0`) | Set to `1` to disable `darkline` CLI integration and force the built-in WASM PDFium engine (`builtin`). |
| `AGY_SIDEREAD_DISABLE_OCR` | none | unset (`0`) | Set to `1` to disable live offline OCR on scanned PDF pages (already-cached `pdf_ocr_cache` rows remain readable). |

## System Verification

Run `go test ./...` for Go packages or `npm --prefix ui test` for UI tests. After changing the shared pane, verify opening a book, selecting text and saving a card in each host.

Requires Go `1.27.4+` and Node.js `22+`.

```bash
./scripts/check
```

`scripts/check` runs `go vet`, `go test -race ./...`, TypeScript `tsc --noEmit`, frontend architecture and unit tests via `node --test`, `vite build` to regenerate the embedded single-file `pane.html`, a zero-CGO `-trimpath` binary build at `./bin/agy-sideread`, and an end-to-end MCP stdio binary smoke test.

To run opt-in read-only smoke tests against a live local Zotero library while asserting `zotero.sqlite` modification times remain unchanged:

```bash
AGY_SIDEREAD_REAL_ZOTERO_TEST=1 go test -race -count=1 ./internal/zotero ./internal/epub
```

## Acknowledgments

- Server-parsed chapter pipeline inspired by [cynicalight/NeoRead](https://github.com/cynicalight/NeoRead). Dual-engine `reader.flow/1` structured PDF reflow, Oklab semantic PDF night rendering, zoomed viewport tiles, and offline OCR draw on [anomalyco/darkline](https://github.com/anomalyco/darkline). Active-reading multi-anchor cards, Quick-Look Pin Layer, dog-ear bookmarks, and Highlight Squeeze draw on active-reading systems research including LiquidText.
- Built with [klippa-app/go-pdfium](https://github.com/klippa-app/go-pdfium), [yuin/goldmark](https://github.com/yuin/goldmark), [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite), [modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk), and [@modelcontextprotocol/ext-apps](https://github.com/modelcontextprotocol/ext-apps).

## License

[Semantic Craft No-Claude License 1.0 (Claude / Anthropic Prohibited)](./LICENSE)
