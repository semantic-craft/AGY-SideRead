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

type Options struct {
	ZoteroDir    string
	DataDir      string
	HTMLPath     string
	AllowedRoots []string
	ReadOnly     bool
}

type ModelToolSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ReadOnly    bool   `json:"readOnly"`
	Destructive bool   `json:"destructive"`
	Idempotent  bool   `json:"idempotent"`
}

func ModelVisibleTools() []ModelToolSummary {
	return []ModelToolSummary{
		{
			Name:        "open_sideread",
			Description: "Open the SideRead shelf or resume a Zotero EPUB/PDF or local PDF/Markdown document.",
			ReadOnly:    false,
			Destructive: false,
			Idempotent:  true,
		},
		{
			Name:        "sideread_list_library",
			Description: "Find Zotero EPUBs/PDFs and recently opened local PDF or Markdown documents.",
			ReadOnly:    true,
			Destructive: false,
			Idempotent:  true,
		},
		{
			Name:        "sideread_get_reading_context",
			Description: "Read the active book, reading position, chapter excerpt and optional highlights.",
			ReadOnly:    true,
			Destructive: false,
			Idempotent:  true,
		},
		{
			Name:        "sideread_set_recommendations",
			Description: "Pin project-relevant Zotero and external reading recommendations onto the SideRead shelf, or clear them.",
			ReadOnly:    false,
			Destructive: false,
			Idempotent:  true,
		},
		{
			Name:        "sideread_query",
			Description: "Query SideRead documents: compact snapshot, TOC, plain-text chapter blocks, full-text search, filtered cards, or fenced Markdown outline.",
			ReadOnly:    true,
			Destructive: false,
			Idempotent:  true,
		},
		{
			Name:        "sideread_act",
			Description: "Mutate SideRead state: upsert_card, two-step confirmToken delete_card, save_progress, or targeted update_reader_state patch.",
			ReadOnly:    false,
			Destructive: true,
			Idempotent:  false,
		},
	}
}

type App struct {
	server       *mcp.Server
	store        *store.Store
	library      *zotero.Library
	epubs        *epub.Cache
	pdfs         *pdf.Cache
	confirm      *confirmStore
	allowedRoots []string
	indexMu      sync.Mutex
	stateMu      sync.Mutex
}

func New(zoteroDir, dataDir, htmlPath string) (*App, error) {
	return NewWithOptions(Options{
		ZoteroDir: zoteroDir,
		DataDir:   dataDir,
		HTMLPath:  htmlPath,
	})
}

func NewWithOptions(opts Options) (*App, error) {
	var db *store.Store
	var err error
	if opts.ReadOnly {
		db, err = store.OpenReadOnly(opts.DataDir)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, store.ErrNotInitialized) {
			db, err = store.Open(opts.DataDir)
		}
	} else {
		db, err = store.Open(opts.DataDir)
	}
	if err != nil {
		return nil, err
	}
	a := &App{
		server:  mcp.NewServer(&mcp.Implementation{Name: "agy-sideread", Version: "0.1.0"}, nil),
		store:   db,
		library: zotero.New(opts.ZoteroDir, opts.DataDir),
		epubs:   epub.NewCache(4),
		pdfs:    pdf.NewCache(4),
		confirm: newPersistentConfirmStore(opts.DataDir),
	}
	a.SetAllowedRoots(opts.AllowedRoots)
	meta := mcp.Meta{"ui": map[string]any{"prefersBorder": false}}
	a.server.AddResource(&mcp.Resource{URI: PaneURI, Name: "SideRead", MIMEType: paneMIME, Meta: meta},
		func(_ context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			page := embeddedPane
			if opts.HTMLPath != "" {
				data, err := os.ReadFile(opts.HTMLPath)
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

func (a *App) Connect(ctx context.Context, transport mcp.Transport) (*mcp.ServerSession, error) {
	return a.server.Connect(ctx, transport, nil)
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

func boolPtr(v bool) *bool { return &v }

func toolAnnotations(readOnly, destructive, idempotent bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    readOnly,
		DestructiveHint: boolPtr(destructive),
		IdempotentHint:  idempotent,
		OpenWorldHint:   boolPtr(false),
	}
}

func addTool[In, Out any](a *App, name, description string, meta mcp.Meta, annotations *mcp.ToolAnnotations, limit int, handler func(context.Context, In) (Out, error), schema ...*jsonschema.Schema) {
	tool := &mcp.Tool{Name: name, Description: description, Meta: meta, Annotations: annotations}
	if len(schema) != 0 {
		tool.OutputSchema = schema[0]
	}
	mcp.AddTool(a.server, tool,
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			out, err := handler(ctx, in)
			if err != nil {
				return nil, out, err
			}
			result, err := buildToolResult(meta, limit, out)
			return result, out, err
		})
}

func addPolymorphicTool[In, Out any](a *App, name, description string, meta mcp.Meta, annotations *mcp.ToolAnnotations, limit int, handler func(context.Context, In) (Out, error)) {
	tool := &mcp.Tool{Name: name, Description: description, Meta: meta, Annotations: annotations}
	mcp.AddTool(a.server, tool,
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			out, err := handler(ctx, in)
			if err != nil {
				return nil, nil, err
			}
			result, err := buildToolResult(meta, limit, out)
			return result, out, err
		})
}

func buildToolResult(meta mcp.Meta, limit int, out any) (*mcp.CallToolResult, error) {
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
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
	return result, err
}

func addAppTool[In, Out any](a *App, suffix, description string, annotations *mcp.ToolAnnotations, handler func(context.Context, In) (Out, error), schema ...*jsonschema.Schema) {
	addTool(a, "sideread_app_"+suffix, description, mcp.Meta{"ui": map[string]any{"visibility": []string{"app"}}}, annotations, maxPayload, handler, schema...)
}

func (a *App) registerTools() {
	openMeta := mcp.Meta{
		"ui": map[string]any{"resourceUri": PaneURI, "visibility": []string{"model", "app"}},
		"com.google.antigravity/ui": map[string]any{"entrypoints": []map[string]string{
			{"type": "aux_pane", "title": "SideRead"}, {"type": "global", "title": "SideRead"},
		}},
	}
	modelMeta := mcp.Meta{"ui": map[string]any{"visibility": []string{"model"}}}
	readOnly := toolAnnotations(true, false, true)
	writeIdempotent := toolAnnotations(false, false, true)
	writeAdditive := toolAnnotations(false, false, false)
	deleteIdempotent := toolAnnotations(false, true, true)

	addTool(a, "open_sideread", "Open the SideRead shelf or resume a Zotero EPUB/PDF or local PDF/Markdown document.", openMeta, writeIdempotent, (16<<10)-128, a.openSideRead)
	addTool(a, "sideread_list_library", "Find Zotero EPUBs/PDFs and recently opened local PDF or Markdown documents.", nil, readOnly, maxPayload, a.listLibrary)
	addTool(a, "sideread_get_reading_context", "Read the active book, reading position, chapter excerpt and optional highlights.", modelMeta, readOnly, maxPayload, a.readingContext)
	addTool(a, "sideread_set_recommendations", "Pin project-relevant Zotero and external reading recommendations onto the SideRead shelf, or clear them.",
		nil, writeIdempotent, maxPayload, a.setRecommendations)
	addPolymorphicTool(a, "sideread_query", "Query SideRead documents: compact snapshot, TOC, plain-text chapter blocks, full-text search, filtered cards, or fenced Markdown outline.",
		modelMeta, readOnly, maxPayload, a.Query)
	addPolymorphicTool(a, "sideread_act", "Mutate SideRead state: upsert_card, two-step confirmToken delete_card, save_progress, or targeted update_reader_state patch.",
		modelMeta, toolAnnotations(false, true, false), maxPayload, a.Act)

	addAppTool(a, "bootstrap", "Load reader preferences, collections and recent documents.", readOnly, a.bootstrap, treeOutputSchema[BootstrapOutput, zotero.CollectionNode]("collection"))
	addAppTool(a, "clear_recommendations", "Clear pinned project reading recommendations from the SideRead shelf.", deleteIdempotent, a.clearRecommendations)
	addAppTool(a, "list_books", "List SideRead shelf books by query, collection and page.", readOnly, a.listBooks)
	addAppTool(a, "open_book", "Open a shelf document or a local PDF/Markdown path.", writeIdempotent, a.openBook, treeOutputSchema[OpenBookOutput, epub.TOCNode]("tocNode"))
	addAppTool(a, "get_chapter", "Load a chapter or PDF page by href or zero-based spine index.", readOnly, a.getChapter)
	addAppTool(a, "get_asset", "Load an image, PDF page or cropped excerpt referred to by SideRead.", readOnly, a.getAsset)
	addAppTool(a, "save_progress", "Persist the current reading position.", writeIdempotent, a.saveProgress)
	addAppTool(a, "save_prefs", "Persist typography and theme preferences.", writeIdempotent, a.savePrefs)
	addAppTool(a, "list_highlights", "List highlights for a document.", readOnly, a.listHighlights)
	addAppTool(a, "upsert_card", "Save or update an active-reading card, multi-anchors and pin geometry.", writeAdditive, a.upsertCard)
	addAppTool(a, "delete_card", "Remove a local active-reading card by ID.", deleteIdempotent, a.deleteCard)
	addAppTool(a, "list_cards", "List active-reading cards for a document, chapter or board.", readOnly, a.listCards)
	addAppTool(a, "save_reader_state", "Persist document reader mode, folds, dog-ears and card groups.", writeIdempotent, a.saveReaderState)
	addAppTool(a, "search_book", "Search a chapter or all chapters of a document.", readOnly, a.searchBook)
	addAppTool(a, "build_context", "Build a Markdown citation with a selected quote, chapter excerpt or card outline.", readOnly, a.buildContext)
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
