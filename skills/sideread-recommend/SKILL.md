---
name: sideread-recommend
description: Discover project-relevant literature across the full Zotero library and external academic papers, pin curated recommendations onto the SideRead shelf, open the top local match, and import confirmed external items via zlib + zotero-cli.
---

# SideRead Project Literature Recommendation

Follow these steps whenever asked to discover project-relevant literature for SideRead (including prompts triggered from SideRead's "发现相关文献" / "下载并导入" buttons).

## 1. Anchor the Workspace Topic

Read the active project's anchor files first (`PROJECT.md`, `AGENTS.md`, `docs/argument-state.md`, `README.md`, or active draft headings in `drafts/`). Distill:
- A 1-paragraph topic summary capturing the core claim, jurisdiction/domain, and analytical problem.
- 3–5 bilingual `--lexical-term` queries (Chinese + English key terms, author surnames, or canonical doctrine names).
- Any Zotero item keys, collection names, or tags already filed in the workspace so you can separate new discoveries from already-cited sources.

## 2. Search the Full Zotero Library

Run whole-library semantic + lexical retrieval and supplement items added after the last index sync:

```bash
with-secrets -- zsemantic info
with-secrets -- zsemantic query --mode hybrid --rerank -k 12 \
  --lexical-term "<term1>" --lexical-term "<term2>" --lexical-term "<term3>" \
  --json "<1-paragraph topic summary>"
```

Optionally verify passage-level relevance on dense PDFs or monographs with:

```bash
with-secrets -- zfulltext query --mode hybrid --rerank -k 8 --view passages \
  --lexical-term "<term1>" --json "<focused question>"
```

Supplement recent additions that postdate the `zsemantic` index sync timestamp:
- Call `sideread_list_library` (or run `ZOTERO_LOCAL=true zotero-cli get recent --limit 25`) to catch newly added EPUBs/PDFs.
- Separate **`书库未归类新发现`** (strong Zotero hits not yet filed in the project's bibliography/tags) from already-filed core items (`核心关联`).
- When a Zotero parent item has both EPUB and PDF attachments (or translated + original editions), inspect attachment keys via `sideread_list_library` and pass the **attachment-level `zoteroKey`** so SideRead opens the exact intended edition.

## 3. Discover External Academic Papers

Run external discovery via `kumiki` (`search-router__route`) using `academic_en` with Exa research papers (and optionally `literature` when Chinese scholarship is relevant):

- Tool: `call_mcp_tool(ServerName="kumiki", ToolName="call_tool", Arguments={"name": "search-router__route", "arguments": {"task": "academic_en", "query": "<concise English query>", "category": "research paper", "limit": 12}})`
- Filter out works already present in Zotero, and select 3–5 high-signal external papers or books with verified title, authors, year, and DOI/URL.

## 4. Pin Recommendations in SideRead & Open #1 Local Match

Call `sideread_set_recommendations`:
- `projectLabel`: concise workspace name (e.g. `"论文 19 · 软件著作权之死"`).
- `summary`: 1-sentence focus summary for the shelf header.
- `items`: mix `"library"` items (ranked first, `badge: "书库新发现"` or `"核心关联"`, `source: "zsemantic"` / `"zfulltext"` / `"zotero"`) and `"external"` items (`badge: "Exa 推荐"`, `source: "exa"`, `doi`, `url`).
- Give every item a specific, single-sentence `reason` explaining how it bears on this project's argument or evidence gap.

Immediately call `open_sideread`:
- Pass the #1 local match's `docId` (or `zoteroKey`) to open it directly in the SideRead pane.
- If no local item has a readable attachment, call `open_sideread` with `{}` to reveal the pinned recommendation shelf.

## 5. External Download & Zotero Import (Confirmation Required)

NEVER download or import external items automatically without explicit user confirmation (either the user clicked **"下载并导入"** in SideRead or confirmed item numbers/titles in chat).

Once confirmed, acquire the file using the source-matched route (do not blindly send recent preprints to `zlib`, which mainly covers published books):
1. **Open-access preprints (arXiv, direct PDF URL):** Download the official PDF directly (for example `https://arxiv.org/pdf/<id>.pdf`) into `"${TMPDIR:-/tmp}/sideread-import"`.
2. **Academic working papers & journal articles (SSRN, DOI, publisher pages):** Use `browser-scholar` or open-access metadata resolution (OpenAlex/DOI PDF) when available.
3. **Published monographs / books (or when open access is unavailable):** Search Z-Library and download the matched edition:
   ```bash
   zlib search --json "<title> <author>"
   zlib download "<id:hash>" --dir "${TMPDIR:-/tmp}/sideread-import" --json
   ```
4. Check Zotero duplicates **before** creating an item by searching existing metadata (`ZOTERO_LOCAL=true zotero-cli` metadata search — do NOT rely on `--if-exists skip` for non-DOI books). Reuse an existing parent item if it already exists.
5. Otherwise create the parent item in Zotero, attach the downloaded file with `zotero-cli attach <parent_key> --file <downloaded_path> --json`, and verify the item and attachment readback via `zotero-cli` or `sideread_list_library`.
6. Open the newly imported attachment in SideRead with `open_sideread(zoteroKey="<attachmentKey>")`.
