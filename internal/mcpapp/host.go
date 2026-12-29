package mcpapp

import (
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Host selects an opening policy. All hosts use the same stdio transport and
// may point at the same data directory, including an existing reference store.
type Host string

const (
	HostAGY   Host = "agy"
	HostCodex Host = "codex"
	HostMCP   Host = "mcp"
)

func (h Host) version() string {
	if h == HostCodex {
		if v := os.Getenv("SIDEREAD_PLUGIN_VERSION"); v != "" {
			return v
		}
	}
	return Version
}

func (h Host) deepLinks() bool { return h == HostCodex }

func (h Host) reusePattern(docID string) string {
	if !h.deepLinks() {
		return ""
	}
	return bookLinkPrefix(docID) + "*"
}

func (h Host) register(a *App, htmlPath string) {
	ui := map[string]any{"prefersBorder": false}
	meta := mcp.Meta{"ui": ui}
	if h == HostCodex {
		ui["permissions"] = map[string]any{"clipboardWrite": map[string]any{}}
		a.addPane(codexPaneURI, htmlPath, meta)
		a.registerCodex()
	} else {
		open := mcp.Meta{"ui": map[string]any{"resourceUri": PaneURI, "visibility": []string{"model", "app"}}}
		// Preserve the original AGY fallback for untagged and legacy launches.
		if h != HostMCP {
			open["com.google.antigravity/ui"] = map[string]any{"entrypoints": []map[string]string{
				{"type": "aux_pane", "title": "SideRead"}, {"type": "global", "title": "SideRead"},
			}}
		}
		addTool(a, "open_sideread", "Open the SideRead shelf or resume a Zotero EPUB/PDF or local PDF/Markdown document.", open, toolAnnotations(false, false, true), (16<<10)-128, a.openSideRead)
	}
	// Existing Codex tabs still request the original, unversioned URI.
	a.addPane(PaneURI, htmlPath, meta)
}
