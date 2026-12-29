# SideRead privacy and support

SideRead runs a local stdio MCP server. It has no account, analytics service or hosted backend. It reads local files selected through the host and can read local Zotero metadata and attachments. It stores reading progress, excerpts, notes, caches and search indexes in the configured local data directory. Uninstalling the plugin preserves this directory. To erase those records, close the reader and remove only its data directory.

Unsaved inline notes in EPUBs, Markdown and reflowed PDFs live in the current pane's memory. Closing a book tab keeps them available. Closing or reloading the pane clears them. Saving or pinning a note writes it to local reading data.

The host agent can request document contents, notes and reading context through tools. The host and model provider handle this data under their own settings. Check tool approvals and restrict file access with `AGY_SIDEREAD_ALLOWED_ROOTS`. Treat text copied into a conversation as shared with that conversation. Codex links point to records held on this device.

The optional [reference transfer CLI](plugins/codex/README.md) exports only selected, verified Zotero PDF links, item and attachment identifiers, page and block identifiers, and file and passage digests. Keep the manifest private. You choose how to move it. Import checks local attachments and requires confirmation before adding mappings. SideRead never syncs the manuscript, library or notes through this feature.

Workspace commands can share card titles, group names, identifiers, filters and reading location with the host. Pair only in the intended conversation. The pairing code grants access to the active book through this reader process. Keep it private. Pairing polls while visible and ends on disconnect or book switch. A local in-memory mailbox holds commands and replies for deduplication until disconnect or expiry. It is never written to the reading database. The host may retain its own conversation history.

Undo records and deleted-card recovery copies live only in the open panel's memory, separately per book. Closing or reloading the panel discards them. Saved changes persist. Deleting a card or dissolving a group through the workspace requires confirmation in the reader.

PDF keyword search is local. If you opt into an external passage adapter, submitting a hybrid search passes your question, Zotero identifiers and file digest to the selected program. That program may use a network service. It does not receive the PDF or annotations from this request. Only install a provider you trust. Optional OCR and reflow tools run locally and can read document content. Literature discovery can use your agent's search tools if you allow it.

See [configuration and data locations](https://github.com/semantic-craft/AGY-SideRead#quick-install). For support use [GitHub Issues](https://github.com/semantic-craft/AGY-SideRead/issues). Do not post private documents, notes, credentials or full local paths there.
