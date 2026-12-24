package mcpapp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"agy-sideread/internal/discovery"
	"agy-sideread/internal/epub"
	"agy-sideread/internal/pdf"
	"agy-sideread/internal/store"
	"agy-sideread/internal/zotero"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	Version    = "0.3.2"
	PaneURI    = "ui://sideread/pane.html"
	paneMIME   = "text/html;profile=mcp-app"
	maxPayload = (1 << 20) - 1024
)

//go:embed assets/pane.html
var embeddedPane string

type Options struct {
	Codex          bool
	PassageCommand string
	ZoteroDir      string
	DataDir        string
	HTMLPath       string
	AllowedRoots   []string
	ReadOnly       bool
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
			Description: "Mutate SideRead state: upsert_card, two-step confirmToken delete_card, save_progress, update_reader_state or workspace for explicitly paired panels. Only completed with result.ok confirms a workspace action.",
			ReadOnly:    false,
			Destructive: true,
			Idempotent:  false,
		},
	}
}

type App struct {
	workspace    workspaceBroker
	links        string
	discovery    discovery.Searcher
	server       *mcp.Server
	inputs       map[string]*jsonschema.Schema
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
	version := Version
	if opts.Codex && os.Getenv("SIDEREAD_PLUGIN_VERSION") != "" {
		version = os.Getenv("SIDEREAD_PLUGIN_VERSION")
	}
	a := &App{
		inputs:  make(map[string]*jsonschema.Schema),
		server:  mcp.NewServer(&mcp.Implementation{Name: "agy-sideread", Version: version}, nil),
		store:   db,
		library: zotero.New(opts.ZoteroDir, opts.DataDir),
		epubs:   epub.NewCache(4),
		pdfs:    pdf.NewCache(4),
		confirm: newPersistentConfirmStore(opts.DataDir),
	}
	a.SetAllowedRoots(opts.AllowedRoots)
	a.pdfs.ConfigureOCR(a.store, opts.DataDir)
	meta := mcp.Meta{"ui": map[string]any{"prefersBorder": false}}
	if opts.PassageCommand != "" {
		a.discovery.Provider = discovery.Command(opts.PassageCommand)
	}
	if opts.Codex {
		a.configureCodex(opts.DataDir)
		meta["ui"].(map[string]any)["permissions"] = map[string]any{"clipboardWrite": map[string]any{}}
	}
	// Keep the original URL readable for previously opened desktop tabs.
	uris := []string{PaneURI}
	if opts.Codex {
		uris = append(uris, codexPaneURI)
	}
	for _, uri := range uris {
		a.server.AddResource(&mcp.Resource{URI: uri, Name: "SideRead", MIMEType: paneMIME, Meta: meta},
			func(_ context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
				page := embeddedPane
				if opts.HTMLPath != "" {
					data, err := os.ReadFile(opts.HTMLPath)
					if err != nil {
						return nil, fmt.Errorf("read pane HTML override: %w", err)
					}
					page = string(data)
				}
				return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: paneMIME, Meta: meta, Text: page}}}, nil
			})
	}
	a.registerTools()
	a.server.AddReceivingMiddleware(a.normalizeToolArguments)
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

// Share the exact input schema with the SDK. Registration finishes before
// serving requests, so the middleware only reads this map.
func inputSchema[In any](a *App, name string) *jsonschema.Schema {
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		panic(err)
	}
	a.inputs[name] = schema
	return schema
}

func (a *App) normalizeToolArguments(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); method == "tools/call" && ok {
			if schema := a.inputs[params.Name]; schema != nil {
				if err := coerceArguments(params, schema); err != nil {
					result := &mcp.CallToolResult{}
					result.SetError(err)
					return result, nil
				}
			}
		}
		return next(ctx, method, req)
	}
}

func coerceArguments(params *mcp.CallToolParamsRaw, schema *jsonschema.Schema) error {
	// Keep nested objects and unrelated numbers intact, including large integers.
	var args map[string]json.RawMessage
	if len(params.Arguments) == 0 || json.Unmarshal(params.Arguments, &args) != nil {
		return nil // Leave malformed inputs to the SDK.
	}
	changed := false
	for field, raw := range args {
		property := schema.Properties[field]
		if property == nil {
			continue
		}
		kind := property.Type
		if types := property.Types; len(types) == 2 {
			if types[0] == "null" {
				kind = types[1]
			} else if types[1] == "null" {
				kind = types[0]
			}
		}
		if kind != "boolean" && kind != "integer" && kind != "number" {
			continue
		}
		var value string
		if raw[0] == '"' {
			if err := json.Unmarshal(raw, &value); err != nil {
				return err
			}
			value = strings.TrimSpace(value)
		} else if kind == "boolean" && (raw[0] == '-' || raw[0] >= '0' && raw[0] <= '9') {
			// JSON numbers can also be written as 1.0, 1e0 or -0.
			n, err := strconv.ParseFloat(string(raw), 64)
			if err == nil && (n == 0 || n == 1) {
				value = strconv.FormatBool(n == 1)
			}
		} else {
			continue
		}
		switch kind {
		case "boolean":
			switch strings.ToLower(value) {
			case "true", "yes", "1":
				args[field] = json.RawMessage("true")
			case "false", "no", "0":
				args[field] = json.RawMessage("false")
			default:
				return fmt.Errorf("invalid boolean for %s: send %s: true or %s: false", field, field, field)
			}
		case "integer":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return fmt.Errorf("invalid integer for %s: send %s: 40", field, field)
			}
			args[field] = strconv.AppendInt(nil, n, 10)
		case "number":
			n, err := strconv.ParseFloat(value, 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				return fmt.Errorf("invalid number for %s: send %s: 1.5", field, field)
			}
			args[field] = strconv.AppendFloat(nil, n, 'g', -1, 64)
		}
		changed = true
	}
	if changed {
		raw, err := json.Marshal(args)
		if err != nil {
			return err
		}
		params.Arguments = raw
	}
	return nil
}

func addTool[In, Out any](a *App, name, description string, meta mcp.Meta, annotations *mcp.ToolAnnotations, limit int, handler func(context.Context, In) (Out, error), schema ...*jsonschema.Schema) {
	tool := &mcp.Tool{Name: name, InputSchema: inputSchema[In](a, name), Description: description, Meta: meta, Annotations: annotations}
	if name == "open_sideread" {
		tool.Title = "SideRead"
	}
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
	tool := &mcp.Tool{Name: name, InputSchema: inputSchema[In](a, name), Description: description, Meta: meta, Annotations: annotations}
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

type untrustedOutput interface {
	HasUntrustedContent() bool
}

func (o ReadingContextOutput) HasUntrustedContent() bool {
	return o.ContentTrust == ContentTrustUntrustedDocument
}

func (o BuildContextOutput) HasUntrustedContent() bool {
	return o.ContentTrust == ContentTrustUntrustedDocument
}

func (o ListBooksOutput) HasUntrustedContent() bool {
	return o.ContentTrust == ContentTrustUntrustedDocument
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
		if doc, ok := out.(untrustedOutput); ok && doc.HasUntrustedContent() {
			result.Content = append(result.Content, &mcp.TextContent{Text: UntrustedDocumentBanner})
			result.Meta = mcp.Meta{"untrustedContent": true}
		}
		result.Content = append(result.Content, &mcp.TextContent{Text: string(raw)})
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

	if a.links != "" {
		a.registerCodex()
	} else {
		addTool(a, "open_sideread", "Open the SideRead shelf or resume a Zotero EPUB/PDF or local PDF/Markdown document.", openMeta, writeIdempotent, (16<<10)-128, a.openSideRead)
	}
	a.registerPassages()
	addTool(a, "sideread_list_library", "Find Zotero EPUBs/PDFs and recently opened local PDF or Markdown documents.", nil, readOnly, maxPayload, a.listLibrary)
	addTool(a, "sideread_get_reading_context", "Read the active book, reading position, chapter excerpt and optional highlights.", modelMeta, readOnly, maxPayload, a.readingContext)
	addTool(a, "sideread_set_recommendations", "Pin project-relevant Zotero and external reading recommendations onto the SideRead shelf, or clear them.",
		nil, writeIdempotent, maxPayload, a.setRecommendations)
	addPolymorphicTool(a, "sideread_query", "Query SideRead documents: compact snapshot, TOC, plain-text chapter blocks, full-text search, filtered cards, or fenced Markdown outline.",
		modelMeta, readOnly, maxPayload, a.Query)
	addPolymorphicTool(a, "sideread_act", "Mutate SideRead state: upsert_card, two-step confirmToken delete_card, save_progress, update_reader_state or workspace for explicitly paired panels. Only completed with result.ok confirms a workspace action.",
		modelMeta, toolAnnotations(false, true, false), maxPayload, a.Act)

	addAppTool(a, "workspace_channel", "Pair a reader, receive commands and acknowledge results.", writeAdditive, a.workspaceChannel)
	addAppTool(a, "workspace_batch", "Commit checked card and group changes atomically.", toolAnnotations(false, true, false), a.workspaceBatch)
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
