---
name: sideread-recommend
description: Discover project-relevant literature across the local Zotero library and external academic sources (works out of the box with built-in SideRead tools and host/open academic search, with optional enhancements when local search or Zotero CLI tools are available), pin curated recommendations onto the SideRead shelf, open the top local match, and fetch or import confirmed external items.
---

# SideRead Project Literature Recommendation

Follow these steps whenever asked to discover project-relevant literature for SideRead (including prompts triggered from SideRead's "发现相关文献" / "下载并导入" buttons).

This workflow works out of the box using only SideRead's built-in MCP tools (`sideread_list_library`, `sideread_set_recommendations`, `open_sideread`) plus host web search or open academic endpoints. Every external CLI or MCP tool named below is an **optional enhancement when available in the current environment**—never fail or block if any of them are absent.

## 1. Anchor the Workspace Topic

Read the active project's anchor files first (`PROJECT.md`, `AGENTS.md`, `docs/argument-state.md`, `README.md`, or active draft headings in `drafts/`). Distill:
- A 1-paragraph topic summary capturing the core claim, jurisdiction/domain, and analytical problem.
- 3–5 bilingual search terms (Chinese + English key terms, author surnames, or canonical doctrine names).
- Any Zotero item keys, collection names, or tags already filed in the workspace so you can separate new discoveries from already-cited sources.

## 2. Search the Local Zotero Library

Use SideRead's zero-dependency built-in tool `sideread_list_library` (reads the local Zotero SQLite snapshot and recent local PDF/Markdown files directly) as the baseline in every environment:

- **Built-in baseline (always available):** Run targeted `sideread_list_library` searches across your distilled terms (and relevant collections when known) to find matching Zotero EPUBs/PDFs and recent local documents.
- **Optional enhancement (if `zsemantic` / `zfulltext` are installed):** Prefer whole-library hybrid semantic + lexical retrieval first, then use `sideread_list_library` to supplement items added after the last index sync. Prefix commands with `with-secrets --` if `with-secrets` is available in the environment; otherwise run `zsemantic` / `zfulltext` directly:

```bash
# Optional enhancement — only when `zsemantic` is installed (prefix with `with-secrets --` if available)
zsemantic info
zsemantic query --mode hybrid --rerank -k 12 \
  --lexical-term "<term1>" --lexical-term "<term2>" --lexical-term "<term3>" \
  --json "<1-paragraph topic summary>"

# Optional enhancement — passage-level check only when `zfulltext` is installed (prefix with `with-secrets --` if available)
zfulltext query --mode hybrid --rerank -k 8 --view passages \
  --lexical-term "<term1>" --json "<focused question>"
```

- **Supplement recent additions & disambiguate editions:** Call `sideread_list_library` (or optionally `ZOTERO_LOCAL=true zotero-cli get recent --limit 25` when `zotero-cli` is installed) to catch newly added EPUBs/PDFs.
- Separate **`书库未归类新发现`** (strong local hits not yet filed in the project's bibliography/tags) from already-filed core items (`核心关联`).
- When a Zotero parent item has both EPUB and PDF attachments (or translated + original editions), inspect attachment keys via `sideread_list_library` and pass the **attachment-level `zoteroKey`** so SideRead opens the exact intended edition.

## 3. Discover External Academic Papers

- **Optional enhancement (if `search-router` is mounted, e.g. via `kumiki`):** Prefer calling `search-router__route` (`call_mcp_tool(ServerName="kumiki", ToolName="call_tool", Arguments={"name": "search-router__route", "arguments": {"task": "academic_en", "query": "<concise English query>", "category": "research paper", "limit": 12}})`, and optionally `literature` when Chinese scholarship is relevant).
- **Built-in fallback (when `kumiki` / `search-router` is unavailable):** Fall back naturally to the host's built-in web search or open academic APIs (arXiv, Crossref, OpenAlex). Never treat missing `kumiki` or `search-router` as an error.
- Filter out works already present in the local library, and select 3–5 high-signal external papers or books with verified title, authors, year, and DOI/URL.

## 4. Pin Recommendations in SideRead & Open #1 Local Match

Call `sideread_set_recommendations`:
- `projectLabel`: concise workspace name (e.g. `"Project · Topic"`).
- `summary`: 1-sentence focus summary for the shelf header.
- `items`: mix `"library"` items (ranked first, `badge: "书库新发现"` or `"核心关联"`, `source: "zotero"` or optional `"zsemantic"` / `"zfulltext"`) and `"external"` items (`badge: "站外推荐"` or `"Exa 推荐"`, `source: "arxiv"` / `"openalex"` / `"crossref"` / `"web"` / `"exa"`, `doi`, `url`).
- Give every item a specific, single-sentence `reason` explaining how it bears on this project's argument or evidence gap.

Immediately call `open_sideread`:
- Pass the #1 local match's `docId` (or `zoteroKey`) to open it directly in the SideRead pane.
- If no local item has a readable attachment, call `open_sideread` with `{}` to reveal the pinned recommendation shelf.

## 5. External Fetch & Zotero Import (Confirmation Required)

NEVER download or import external items automatically without explicit user confirmation (either the user clicked **"下载并导入"** in SideRead or confirmed item numbers/titles in chat).

Once confirmed, acquire the file using the source-matched route:
1. **Open-access preprints & direct PDFs (always preferred, zero extra tools):** Download the official PDF directly (for example `https://arxiv.org/pdf/<id>.pdf` or an open-access PDF URL resolved via OpenAlex/Crossref/DOI) into `"${TMPDIR:-/tmp}/sideread-import"` (or a user-specified directory).
2. **Academic working papers & journal articles (SSRN, DOI, publisher pages):** Prefer open-access metadata resolution (OpenAlex/Crossref/DOI PDF). If the optional `browser-scholar` skill/tool is available in the current environment, use it when direct open-access retrieval is unavailable.
3. **Published monographs / books (optional enhancement when `zlib` is installed and open access is unavailable):** Search and download the matched edition (do not send recent preprints to `zlib`, which mainly covers published books):
   ```bash
   # Optional enhancement — only when `zlib` is installed
   zlib search --json "<title> <author>"
   zlib download "<id:hash>" --dir "${TMPDIR:-/tmp}/sideread-import" --json
   ```
4. **Open locally or import into Zotero:**
   - **Optional enhancement (when `zotero-cli` is installed):** Check Zotero duplicates **before** creating an item by searching existing metadata (`ZOTERO_LOCAL=true zotero-cli` metadata search — do NOT rely on `--if-exists skip` for non-DOI books). Reuse an existing parent item if it already exists; otherwise create the parent item, attach the downloaded file (`zotero-cli attach <parent_key> --file <downloaded_path> --json`), verify readback via `zotero-cli` or `sideread_list_library`, and open it with `open_sideread(zoteroKey="<attachmentKey>")`.
   - **Built-in fallback (when `zotero-cli` is unavailable):** For a downloaded PDF, open it directly with `open_sideread(pdfPath="<downloaded_path>")` and show the saved file path so the user can manually drag it into Zotero if desired (for non-PDF downloads such as EPUB, report the saved path for manual drag-in to Zotero).
