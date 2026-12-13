package mcpapp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"sync"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/pdf"
	"agy-sideread/internal/store"
	"agy-sideread/internal/zotero"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	PaneURI    = "ui://sideread/pane.html"
	paneMIME   = "text/html;profile=mcp-app"
	maxPayload = (1 << 20) - 1024
)

//go:embed assets/pane.html
var embeddedPane string

type App struct {
	server  *mcp.Server
	store   *store.Store
	library *zotero.Library
	epubs   *epub.Cache
	pdfs    *pdf.Cache
	indexMu sync.Mutex
}

func New(zoteroDir, dataDir, htmlPath string) (*App, error) {
	db, err := store.Open(dataDir)
	if err != nil {
		return nil, err
	}
	a := &App{
		server:  mcp.NewServer(&mcp.Implementation{Name: "agy-sideread", Version: "0.1.0"}, nil),
		store:   db,
		library: zotero.New(zoteroDir, dataDir),
		epubs:   epub.NewCache(4),
		pdfs:    pdf.NewCache(4),
	}
	meta := mcp.Meta{"ui": map[string]any{"prefersBorder": false}}
	a.server.AddResource(&mcp.Resource{URI: PaneURI, Name: "SideRead", MIMEType: paneMIME, Meta: meta},
		func(_ context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			page := embeddedPane
			if htmlPath != "" {
				data, err := os.ReadFile(htmlPath)
				if err != nil {
					return nil, fmt.Errorf("read pane HTML override: %w", err)
				}
				page = string(data)
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: PaneURI, MIMEType: paneMIME, Meta: meta, Text: page}}}, nil
		})
	a.registerTools()
	return a, nil
}

func (a *App) Run(ctx context.Context) error {
	err := a.server.Run(ctx, &mcp.StdioTransport{})
	if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func (a *App) Close() error {
	a.epubs.Close()
	a.pdfs.Close()
	return errors.Join(a.library.Close(), a.store.Close())
}

func addTool[In, Out any](a *App, name, description string, meta mcp.Meta, limit int, handler func(context.Context, In) (Out, error), schema ...*jsonschema.Schema) {
	tool := &mcp.Tool{Name: name, Description: description, Meta: meta}
	if len(schema) != 0 {
		tool.OutputSchema = schema[0]
	}
	mcp.AddTool(a.server, tool,
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			out, err := handler(ctx, in)
			if err != nil {
				return nil, out, err
			}
			raw, err := json.Marshal(out)
			if err != nil {
				return nil, out, err
			}
			result := &mcp.CallToolResult{Content: []mcp.Content{}, StructuredContent: json.RawMessage(raw)}
			ui, _ := meta["ui"].(map[string]any)
			visibility, _ := ui["visibility"].([]string)
			if len(visibility) != 1 || visibility[0] != "app" {
				result.Content = []mcp.Content{&mcp.TextContent{Text: string(raw)}}
			}
			wire, err := json.Marshal(result)
			if err == nil && len(wire) > limit {
				err = errors.New("SideRead result exceeds the MCP response size limit")
			}
			result.StructuredContent = nil
			return result, out, err
		})
}

func addAppTool[In, Out any](a *App, suffix, description string, handler func(context.Context, In) (Out, error), schema ...*jsonschema.Schema) {
	addTool(a, "sideread_app_"+suffix, description, mcp.Meta{"ui": map[string]any{"visibility": []string{"app"}}}, maxPayload, handler, schema...)
}

func (a *App) registerTools() {
	openMeta := mcp.Meta{
		"ui": map[string]any{"resourceUri": PaneURI, "visibility": []string{"model", "app"}},
		"com.google.antigravity/ui": map[string]any{"entrypoints": []map[string]string{
			{"type": "aux_pane", "title": "SideRead"}, {"type": "global", "title": "SideRead"},
		}},
	}
	addTool(a, "open_sideread", "Open the SideRead shelf or resume a Zotero EPUB/PDF or local PDF/Markdown document.", openMeta, (16<<10)-128, a.openSideRead)
	addTool(a, "sideread_list_library", "Find Zotero EPUBs/PDFs and recently opened local PDF or Markdown documents.", nil, maxPayload, a.listLibrary)
	addTool(a, "sideread_get_reading_context", "Read the active book, reading position, chapter excerpt and optional highlights.",
		mcp.Meta{"ui": map[string]any{"visibility": []string{"model"}}}, maxPayload, a.readingContext)
	addTool(a, "sideread_set_recommendations", "Pin project-relevant Zotero and external reading recommendations onto the SideRead shelf, or clear them.",
		nil, maxPayload, a.setRecommendations)

	addAppTool(a, "bootstrap", "Load reader preferences, collections and recent documents.", a.bootstrap, treeOutputSchema[BootstrapOutput, zotero.CollectionNode]("collection"))
	addAppTool(a, "clear_recommendations", "Clear pinned project reading recommendations from the SideRead shelf.", a.clearRecommendations)
	addAppTool(a, "list_books", "List SideRead shelf books by query, collection and page.", a.listBooks)
	addAppTool(a, "open_book", "Open a shelf document or a local PDF/Markdown path.", a.openBook, treeOutputSchema[OpenBookOutput, epub.TOCNode]("tocNode"))
	addAppTool(a, "get_chapter", "Load a chapter or PDF page by href or zero-based spine index.", a.getChapter)
	addAppTool(a, "get_asset", "Load an image, PDF page or cropped excerpt referred to by SideRead.", a.getAsset)
	addAppTool(a, "save_progress", "Persist the current reading position.", a.saveProgress)
	addAppTool(a, "save_prefs", "Persist typography and theme preferences.", a.savePrefs)
	addAppTool(a, "upsert_highlight", "Save a text highlight and optional note.", a.upsertHighlight)
	addAppTool(a, "delete_highlight", "Remove a saved highlight by ID.", a.deleteHighlight)
	addAppTool(a, "list_highlights", "List highlights for a document.", a.listHighlights)
	addAppTool(a, "upsert_card", "Save or update an active-reading card, multi-anchors and pin geometry.", a.upsertCard)
	addAppTool(a, "delete_card", "Remove a local active-reading card by ID.", a.deleteCard)
	addAppTool(a, "list_cards", "List active-reading cards for a document, chapter or board.", a.listCards)
	addAppTool(a, "save_reader_state", "Persist document reader mode, folds, dog-ears and card groups.", a.saveReaderState)
	addAppTool(a, "search_book", "Search a chapter or all chapters of a document.", a.searchBook)
	addAppTool(a, "build_context", "Build a Markdown citation with a selected quote, chapter excerpt or card outline.", a.buildContext)
}

// The SDK's schema inference cannot follow the recursive TOC and collection trees.
func treeOutputSchema[Output, Node any](name string) *jsonschema.Schema {
	opts := &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[[]Node](): {Type: "array", Items: &jsonschema.Schema{Ref: "#/$defs/" + name}},
	}}
	node, err := jsonschema.For[Node](opts)
	if err != nil {
		panic(err)
	}
	root, err := jsonschema.For[Output](opts)
	if err != nil {
		panic(err)
	}
	root.Defs = map[string]*jsonschema.Schema{name: node}
	return root
}
