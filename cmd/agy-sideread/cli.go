package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"agy-sideread/internal/mcpapp"
	"agy-sideread/internal/store"
)

const (
	exitOK              = 0
	exitInvalidInput    = 2
	exitNotFound        = 3
	exitPolicyOrConfirm = 4
	exitInternal        = 5
	maxCLIInputBytes    = 2 << 20
)

var errUsage = errors.New("invalid usage")

type globalFlags struct {
	zoteroDir    string
	dataDir      string
	htmlPath     string
	allowedRoots string
	jsonOutput   bool
}

func registerGlobalFlags(fs *flag.FlagSet, g *globalFlags) {
	fs.StringVar(&g.zoteroDir, "zotero-dir", g.zoteroDir, "Zotero data directory")
	fs.StringVar(&g.dataDir, "data-dir", g.dataDir, "SideRead data directory")
	fs.StringVar(&g.htmlPath, "html-path", g.htmlPath, "MCP App HTML override")
	fs.StringVar(&g.allowedRoots, "allowed-roots", g.allowedRoots, "Allowed root directories for local Markdown/PDF paths (OS path-list separated)")
	fs.BoolVar(&g.jsonOutput, "json", g.jsonOutput, "Emit structured JSON output and JSON errors")
}

type optionalIntFlag struct {
	set bool
	val int
}

func (f *optionalIntFlag) String() string {
	if !f.set {
		return ""
	}
	return strconv.Itoa(f.val)
}

func (f *optionalIntFlag) Set(s string) error {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return err
	}
	f.set = true
	f.val = n
	return nil
}

func (f *optionalIntFlag) Ptr() *int {
	if !f.set {
		return nil
	}
	v := f.val
	return &v
}

type stringListFlag []string

func (f *stringListFlag) String() string {
	return strings.Join(*f, ",")
}

func (f *stringListFlag) Set(s string) error {
	for _, part := range strings.Split(s, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			*f = append(*f, trimmed)
		}
	}
	return nil
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positionals []string
	remaining := args
	for len(remaining) > 0 {
		if remaining[0] == "--" {
			positionals = append(positionals, remaining[1:]...)
			break
		}
		if err := fs.Parse(remaining); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		consumed := len(remaining) - len(rest)
		if endedWithTerminator(fs, remaining[:consumed]) {
			positionals = append(positionals, rest...)
			break
		}
		positionals = append(positionals, rest[0])
		remaining = rest[1:]
	}
	return positionals, nil
}

func endedWithTerminator(fs *flag.FlagSet, parsed []string) bool {
	type boolFlag interface {
		IsBoolFlag() bool
	}
	for i := 0; i < len(parsed); i++ {
		arg := parsed[i]
		if arg == "--" {
			return i == len(parsed)-1
		}
		if len(arg) < 2 || arg[0] != '-' {
			return false
		}
		name := strings.TrimPrefix(arg, "--")
		if name == arg {
			name = strings.TrimPrefix(arg, "-")
		}
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if bf, ok := f.Value.(boolFlag); ok && bf.IsBoolFlag() {
			continue
		}
		i++
	}
	return false
}

func runMain(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var g globalFlags
	root := newFlagSet("agy-sideread")
	registerGlobalFlags(root, &g)
	if err := root.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printRootUsage(stdout)
			return exitOK
		}
		return writeCLIError(stderr, g.jsonOutput || hasJSONFlag(args), fmt.Errorf("%w: %v", errUsage, err))
	}

	rest := root.Args()
	if len(rest) == 0 {
		if g.jsonOutput {
			return writeCLIError(stderr, true, fmt.Errorf("%w: --json requires a subcommand (schema, library, snapshot, query, act)", errUsage))
		}
		if err := runMCPServer(ctx, g); err != nil {
			return writeCLIError(stderr, false, err)
		}
		return exitOK
	}

	subcmd := rest[0]
	subArgs := rest[1:]
	if subcmd == "help" {
		printRootUsage(stdout)
		return exitOK
	}

	var code int
	var err error
	switch subcmd {
	case "schema":
		code, err = runSchemaCmd(subArgs, &g, stdout)
	case "library":
		code, err = runLibraryCmd(ctx, subArgs, &g, stdout)
	case "snapshot":
		code, err = runSnapshotCmd(ctx, subArgs, &g, stdout)
	case "query":
		code, err = runQueryCmd(ctx, subArgs, &g, stdout)
	case "act":
		code, err = runActCmd(ctx, subArgs, &g, stdin, stdout)
	default:
		err = fmt.Errorf("%w: unknown subcommand %q (expected schema, library, snapshot, query, or act)", errUsage, subcmd)
	}
	if errors.Is(err, flag.ErrHelp) {
		printSubcommandUsage(stdout, subcmd)
		return exitOK
	}
	if err != nil {
		return writeCLIError(stderr, g.jsonOutput || hasJSONFlag(subArgs), err)
	}
	return code
}

func hasJSONFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--json" || a == "-json" || a == "--json=true" || a == "-json=true" {
			return true
		}
	}
	return false
}

func runMCPServer(ctx context.Context, g globalFlags) (err error) {
	store.CapSessionProcs()
	app, err := openApp(g, false, false)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Close()) }()
	return app.Run(ctx)
}

func augmentToolPath() {
	existing := filepath.SplitList(os.Getenv("PATH"))
	seen := make(map[string]bool, len(existing)+5)
	parts := make([]string, 0, len(existing)+5)
	for _, dir := range existing {
		if dir == "" {
			continue
		}
		clean := filepath.Clean(dir)
		if !seen[clean] {
			seen[clean] = true
			parts = append(parts, dir)
		}
	}
	var extras []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		extras = append(extras,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, ".nix-profile", "bin"),
		)
	}
	if runtime.GOOS != "windows" {
		extras = append(extras, "/opt/homebrew/bin", "/usr/local/bin")
	}
	added := false
	for _, dir := range extras {
		clean := filepath.Clean(dir)
		if seen[clean] {
			continue
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			seen[clean] = true
			parts = append(parts, clean)
			added = true
		}
	}
	if added {
		_ = os.Setenv("PATH", strings.Join(parts, string(os.PathListSeparator)))
	}
}

func openApp(g globalFlags, readOnly, batch bool) (*mcpapp.App, error) {
	augmentToolPath()
	zoteroDir, dataDir, htmlPath, err := resolveConfig(g.zoteroDir, g.dataDir, g.htmlPath)
	if err != nil {
		return nil, err
	}
	return mcpapp.NewWithOptions(mcpapp.Options{
		Host:           mcpapp.Host(os.Getenv("SIDEREAD_HOST")),
		PassageCommand: passageCommand(),
		ZoteroDir:      zoteroDir,
		DataDir:        dataDir,
		HTMLPath:       htmlPath,
		AllowedRoots:   resolveAllowedRoots(g.allowedRoots),
		ReadOnly:       readOnly,
		Batch:          batch,
	})
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func classifyExitCode(err error) int {
	if err == nil {
		return exitOK
	}
	switch {
	case errors.Is(err, errUsage), errors.Is(err, mcpapp.ErrInvalidInput):
		return exitInvalidInput
	case errors.Is(err, mcpapp.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return exitNotFound
	case errors.Is(err, mcpapp.ErrPolicyDenied), errors.Is(err, mcpapp.ErrConfirmationRequired):
		return exitPolicyOrConfirm
	default:
		return exitInternal
	}
}

func writeCLIError(stderr io.Writer, asJSON bool, err error) int {
	code := classifyExitCode(err)
	if asJSON {
		_ = writeJSON(stderr, map[string]any{
			"error": err.Error(),
			"code":  code,
		})
	} else {
		fmt.Fprintln(stderr, err)
	}
	return code
}

func runSchemaCmd(args []string, g *globalFlags, stdout io.Writer) (int, error) {
	fs := newFlagSet("schema")
	registerGlobalFlags(fs, g)
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK, flag.ErrHelp
		}
		return exitInvalidInput, fmt.Errorf("%w: %v", errUsage, err)
	}
	if len(pos) != 0 {
		return exitInvalidInput, fmt.Errorf("%w: schema accepts no positional arguments", errUsage)
	}
	if err := writeJSON(stdout, buildCLISchema()); err != nil {
		return exitInternal, err
	}
	return exitOK, nil
}

func runLibraryCmd(ctx context.Context, args []string, g *globalFlags, stdout io.Writer) (int, error) {
	fs := newFlagSet("library")
	registerGlobalFlags(fs, g)
	var in mcpapp.ListLibraryInput
	fs.StringVar(&in.Query, "query", "", "Keyword search filter")
	fs.StringVar(&in.CollectionKey, "collection", "", "Zotero collection key filter")
	fs.StringVar(&in.Filter, "filter", "", "Document kind filter: all, recent, epub, pdf, or markdown")
	fs.IntVar(&in.Limit, "limit", 0, "Maximum items to return (default 24, max 100)")

	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK, flag.ErrHelp
		}
		return exitInvalidInput, fmt.Errorf("%w: %v", errUsage, err)
	}
	if len(pos) != 0 {
		return exitInvalidInput, fmt.Errorf("%w: library accepts no positional arguments", errUsage)
	}

	app, err := openApp(*g, true, true)
	if err != nil {
		return exitInternal, err
	}
	defer app.Close()

	out, err := app.ListLibrary(ctx, in)
	if err != nil {
		return classifyExitCode(err), err
	}
	if err := writeJSON(stdout, out); err != nil {
		return exitInternal, err
	}
	return exitOK, nil
}

func runSnapshotCmd(ctx context.Context, args []string, g *globalFlags, stdout io.Writer) (int, error) {
	fs := newFlagSet("snapshot")
	registerGlobalFlags(fs, g)
	var docID, markdownPath, pdfPath string
	fs.StringVar(&docID, "doc", "", "Target document ID")
	fs.StringVar(&markdownPath, "markdown", "", "Local Markdown file path to open and inspect")
	fs.StringVar(&pdfPath, "pdf", "", "Local PDF file path to open and inspect")

	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK, flag.ErrHelp
		}
		return exitInvalidInput, fmt.Errorf("%w: %v", errUsage, err)
	}
	if len(pos) != 0 {
		return exitInvalidInput, fmt.Errorf("%w: snapshot accepts no positional arguments", errUsage)
	}
	targets := 0
	for _, t := range []string{docID, markdownPath, pdfPath} {
		if strings.TrimSpace(t) != "" {
			targets++
		}
	}
	if targets > 1 {
		return exitInvalidInput, fmt.Errorf("%w: specify at most one of --doc, --markdown, or --pdf", errUsage)
	}

	readOnly := markdownPath == "" && pdfPath == ""
	app, err := openApp(*g, readOnly, true)
	if err != nil {
		return exitInternal, err
	}
	defer app.Close()

	if markdownPath != "" || pdfPath != "" {
		opened, err := app.OpenSideRead(ctx, mcpapp.OpenSideReadInput{
			MarkdownPath: markdownPath,
			PDFPath:      pdfPath,
		})
		if err != nil {
			return classifyExitCode(err), err
		}
		docID = opened.TargetDocID
	}

	out, err := app.Query(ctx, mcpapp.AgentQueryInput{
		Action: "snapshot",
		DocID:  docID,
	})
	if err != nil {
		return classifyExitCode(err), err
	}
	if err := writeJSON(stdout, out); err != nil {
		return exitInternal, err
	}
	return exitOK, nil
}

func runQueryCmd(ctx context.Context, args []string, g *globalFlags, stdout io.Writer) (int, error) {
	fs := newFlagSet("query")
	registerGlobalFlags(fs, g)
	var in mcpapp.AgentQueryInput
	var spine optionalIntFlag
	var cardIDs stringListFlag
	var urls []string
	var manuscript, output string
	fs.Func("url", "SideRead URL to export (repeatable)", func(url string) error {
		urls = append(urls, url)
		return nil
	})
	fs.StringVar(&manuscript, "markdown", "", "Markdown manuscript to read for SideRead links")
	fs.StringVar(&output, "output", "", "New reference manifest file")
	fs.StringVar(&in.DocID, "doc", "", "Target document ID")
	fs.StringVar(&in.ChapterHref, "chapter", "", "Chapter or PDF page href")
	fs.Var(&spine, "spine", "Zero-based chapter or PDF page index")
	fs.IntVar(&in.BlockStart, "block-start", 0, "Starting block offset for chapter")
	fs.IntVar(&in.BlockLimit, "block-limit", 0, "Maximum plain-text blocks for chapter")
	fs.StringVar(&in.Query, "query", "", "Full-text search query")
	fs.StringVar(&in.Scope, "scope", "", "Search scope: book or chapter")
	fs.StringVar(&in.Role, "role", "", "Filter cards by role")
	fs.StringVar(&in.Color, "color", "", "Filter cards by color")
	fs.StringVar(&in.GroupID, "group", "", "Filter cards by group ID")
	fs.BoolVar(&in.PinnedOnly, "pinned", false, "Return only pinned cards")
	fs.StringVar(&in.Mode, "mode", "", "Outline mode: selection, chapter, or cards")
	fs.StringVar(&in.BlockID, "block-id", "", "Anchor block ID for outline")
	fs.Var(&cardIDs, "card-ids", "Comma-separated or repeatable card IDs for outline")
	fs.StringVar(&in.Quote, "quote", "", "Selected quote for outline")
	fs.StringVar(&in.Note, "note", "", "Optional note for outline")
	fs.IntVar(&in.Limit, "limit", 0, "Page size for search or cards")
	fs.IntVar(&in.Offset, "offset", 0, "Pagination offset for cards")

	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK, flag.ErrHelp
		}
		return exitInvalidInput, fmt.Errorf("%w: %v", errUsage, err)
	}
	if len(pos) != 1 {
		return exitInvalidInput, fmt.Errorf("%w: query requires exactly one action (toc, chapter, search, cards, outline, or export-references)", errUsage)
	}
	action := pos[0]
	if action == "export-references" {
		return exportReferences(ctx, *g, urls, manuscript, output, stdout)
	}
	if len(urls) != 0 || manuscript != "" || output != "" {
		return exitInvalidInput, fmt.Errorf("%w: reference flags require export-references", errUsage)
	}
	switch action {
	case "toc", "chapter", "search", "cards", "outline":
	default:
		return exitInvalidInput, fmt.Errorf("%w: unsupported query action %q (expected toc, chapter, search, cards, outline, or export-references)", errUsage, action)
	}
	in.Action = action
	in.SpineIndex = spine.Ptr()
	if len(cardIDs) > 0 {
		in.CardIDs = []string(cardIDs)
	}

	readOnly := action != "search"
	app, err := openApp(*g, readOnly, true)
	if err != nil {
		return exitInternal, err
	}
	defer app.Close()

	out, err := app.Query(ctx, in)
	if err != nil {
		return classifyExitCode(err), err
	}
	if err := writeJSON(stdout, out); err != nil {
		return exitInternal, err
	}
	return exitOK, nil
}

func runActCmd(ctx context.Context, args []string, g *globalFlags, stdin io.Reader, stdout io.Writer) (int, error) {
	fs := newFlagSet("act")
	registerGlobalFlags(fs, g)
	var inputArg, docID, cardID, confirmToken string
	fs.StringVar(&inputArg, "input", "", "JSON payload string or '-' to read from stdin")
	fs.StringVar(&docID, "doc", "", "Target document ID")
	fs.StringVar(&cardID, "card-id", "", "Target card ID for delete-card")
	fs.StringVar(&confirmToken, "confirm-token", "", "Confirmation for delete-card or import-references")

	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK, flag.ErrHelp
		}
		return exitInvalidInput, fmt.Errorf("%w: %v", errUsage, err)
	}
	if len(pos) != 1 {
		return exitInvalidInput, fmt.Errorf("%w: act requires exactly one action (upsert-card, delete-card, save-progress, update-state, or import-references)", errUsage)
	}

	if pos[0] == "import-references" {
		if docID != "" || cardID != "" {
			return exitInvalidInput, fmt.Errorf("%w: import-references does not take --doc or --card-id", errUsage)
		}
		raw, err := readCLIInput(inputArg, stdin)
		if err != nil {
			return classifyExitCode(err), err
		}
		return importReferences(ctx, *g, raw, confirmToken, stdout)
	}
	actionMap := map[string]string{
		"upsert-card":   "upsert_card",
		"delete-card":   "delete_card",
		"save-progress": "save_progress",
		"update-state":  "update_reader_state",
	}
	action, ok := actionMap[pos[0]]
	if !ok {
		return exitInvalidInput, fmt.Errorf("%w: unsupported act action %q (expected upsert-card, delete-card, save-progress, update-state, or import-references)", errUsage, pos[0])
	}

	rawInput, err := readCLIInput(inputArg, stdin)
	if err != nil {
		return classifyExitCode(err), err
	}

	in, err := buildActInput(action, rawInput, docID, cardID, confirmToken)
	if err != nil {
		return classifyExitCode(err), err
	}

	app, err := openApp(*g, false, true)
	if err != nil {
		return exitInternal, err
	}
	defer app.Close()

	out, err := app.Act(ctx, in)
	if err != nil {
		return classifyExitCode(err), err
	}
	if err := writeJSON(stdout, out); err != nil {
		return exitInternal, err
	}
	if out.Status == "confirmation_required" {
		return exitPolicyOrConfirm, nil
	}
	return exitOK, nil
}

func readCLIInput(arg string, stdin io.Reader) ([]byte, error) {
	if arg == "" {
		return nil, nil
	}
	if arg == "-" {
		data, err := io.ReadAll(io.LimitReader(stdin, maxCLIInputBytes+1))
		if err != nil {
			return nil, fmt.Errorf("read --input stdin: %w", err)
		}
		if len(data) > maxCLIInputBytes {
			return nil, fmt.Errorf("%w: --input exceeds %d byte limit", errUsage, maxCLIInputBytes)
		}
		return data, nil
	}
	if len(arg) > maxCLIInputBytes {
		return nil, fmt.Errorf("%w: --input exceeds %d byte limit", errUsage, maxCLIInputBytes)
	}
	return []byte(arg), nil
}

func buildActInput(action string, raw []byte, docFlag, cardIDFlag, tokenFlag string) (mcpapp.AgentActInput, error) {
	in := mcpapp.AgentActInput{
		Action:       action,
		DocID:        docFlag,
		CardID:       cardIDFlag,
		ConfirmToken: tokenFlag,
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return in, nil
	}

	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return mcpapp.AgentActInput{}, fmt.Errorf("%w: invalid JSON in --input: %v", errUsage, err)
	}

	mergeDoc := func(envelopeDoc string) error {
		if envelopeDoc == "" {
			return nil
		}
		if in.DocID != "" && in.DocID != envelopeDoc {
			return fmt.Errorf("%w: --doc %q disagrees with payload docId %q", mcpapp.ErrInvalidInput, in.DocID, envelopeDoc)
		}
		in.DocID = envelopeDoc
		return nil
	}

	switch action {
	case "upsert_card":
		if _, hasEnvelope := probe["card"]; hasEnvelope {
			var env mcpapp.AgentActInput
			if err := json.Unmarshal(raw, &env); err != nil {
				return mcpapp.AgentActInput{}, fmt.Errorf("%w: invalid upsert-card payload: %v", errUsage, err)
			}
			if err := mergeDoc(env.DocID); err != nil {
				return mcpapp.AgentActInput{}, err
			}
			in.Card = env.Card
		} else {
			var card mcpapp.UpsertCardInput
			if err := json.Unmarshal(raw, &card); err != nil {
				return mcpapp.AgentActInput{}, fmt.Errorf("%w: invalid card payload: %v", errUsage, err)
			}
			in.Card = &card
		}
	case "save_progress":
		if _, hasEnvelope := probe["progress"]; hasEnvelope {
			var env mcpapp.AgentActInput
			if err := json.Unmarshal(raw, &env); err != nil {
				return mcpapp.AgentActInput{}, fmt.Errorf("%w: invalid save-progress payload: %v", errUsage, err)
			}
			if err := mergeDoc(env.DocID); err != nil {
				return mcpapp.AgentActInput{}, err
			}
			in.Progress = env.Progress
		} else {
			var prog mcpapp.AgentProgressInput
			if err := json.Unmarshal(raw, &prog); err != nil {
				return mcpapp.AgentActInput{}, fmt.Errorf("%w: invalid progress payload: %v", errUsage, err)
			}
			in.Progress = &prog
		}
	case "update_reader_state":
		if _, hasEnvelope := probe["readerState"]; hasEnvelope {
			var env mcpapp.AgentActInput
			if err := json.Unmarshal(raw, &env); err != nil {
				return mcpapp.AgentActInput{}, fmt.Errorf("%w: invalid update-state payload: %v", errUsage, err)
			}
			if err := mergeDoc(env.DocID); err != nil {
				return mcpapp.AgentActInput{}, err
			}
			in.ReaderState = env.ReaderState
		} else {
			var patch mcpapp.ReaderStatePatch
			if err := json.Unmarshal(raw, &patch); err != nil {
				return mcpapp.AgentActInput{}, fmt.Errorf("%w: invalid readerState patch: %v", errUsage, err)
			}
			in.ReaderState = &patch
		}
	case "delete_card":
		var env mcpapp.AgentActInput
		if err := json.Unmarshal(raw, &env); err != nil {
			return mcpapp.AgentActInput{}, fmt.Errorf("%w: invalid delete-card payload: %v", errUsage, err)
		}
		if err := mergeDoc(env.DocID); err != nil {
			return mcpapp.AgentActInput{}, err
		}
		if in.CardID == "" {
			in.CardID = env.CardID
		} else if env.CardID != "" && env.CardID != in.CardID {
			return mcpapp.AgentActInput{}, fmt.Errorf("%w: --card-id %q disagrees with payload cardId %q", mcpapp.ErrInvalidInput, in.CardID, env.CardID)
		}
		if in.ConfirmToken == "" {
			in.ConfirmToken = env.ConfirmToken
		} else if env.ConfirmToken != "" && env.ConfirmToken != in.ConfirmToken {
			return mcpapp.AgentActInput{}, fmt.Errorf("%w: --confirm-token disagrees with payload confirmToken", mcpapp.ErrInvalidInput)
		}
	}
	return in, nil
}

type cliFlagSpec struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Env         string `json:"env,omitempty"`
	Description string `json:"description"`
}

type cliCommandSpec struct {
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Actions     []string      `json:"actions,omitempty"`
	Flags       []cliFlagSpec `json:"flags,omitempty"`
}

type cliExitCodeSpec struct {
	Code        int    `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type cliSchemaOutput struct {
	Name        string                    `json:"name"`
	Version     string                    `json:"version"`
	GlobalFlags []cliFlagSpec             `json:"globalFlags"`
	Commands    []cliCommandSpec          `json:"commands"`
	MCPTools    []mcpapp.ModelToolSummary `json:"mcpTools"`
	ExitCodes   []cliExitCodeSpec         `json:"exitCodes"`
}

func buildCLISchema() cliSchemaOutput {
	return cliSchemaOutput{
		Name:    "agy-sideread",
		Version: mcpapp.Version,
		GlobalFlags: []cliFlagSpec{
			{Name: "--zotero-dir", Type: "string", Env: "AGY_SIDEREAD_ZOTERO_DIR", Description: "Zotero data directory containing zotero.sqlite"},
			{Name: "--data-dir", Type: "string", Env: "AGY_SIDEREAD_DATA_DIR", Description: "SideRead data directory for sideread.sqlite and zotero-cache"},
			{Name: "--html-path", Type: "string", Env: "AGY_SIDEREAD_HTML_PATH", Description: "Optional MCP App pane HTML override"},
			{Name: "--allowed-roots", Type: "string", Env: "AGY_SIDEREAD_ALLOWED_ROOTS", Description: "OS path-list separated directory allowlist for local Markdown/PDF files"},
			{Name: "--json", Type: "bool", Description: "Emit structured JSON output (stdout) and structured JSON errors (stderr)"},
		},
		Commands: []cliCommandSpec{
			{
				Name:        "schema",
				Description: "Print machine-readable CLI commands, flags, model-visible MCP tools, and exit codes without opening SQLite or Zotero",
			},
			{
				Name:        "library",
				Description: "List Zotero EPUBs/PDFs and recently opened local PDF/Markdown documents",
				Flags: []cliFlagSpec{
					{Name: "--query", Type: "string", Description: "Case-insensitive keyword filter"},
					{Name: "--collection", Type: "string", Description: "Zotero collection key filter"},
					{Name: "--filter", Type: "string", Description: "Document kind: all, recent, epub, pdf, or markdown"},
					{Name: "--limit", Type: "int", Description: "Maximum items to return (default 24, max 100)"},
				},
			},
			{
				Name:        "snapshot",
				Description: "Return a compact (<=64 KiB) snapshot of the active or target document, optionally opening a local Markdown/PDF first",
				Flags: []cliFlagSpec{
					{Name: "--doc", Type: "string", Description: "Target document ID (zotero:<key>, md:<hash>, or pdf:<hash>)"},
					{Name: "--markdown", Type: "string", Description: "Local Markdown path to open and snapshot"},
					{Name: "--pdf", Type: "string", Description: "Local PDF path to open and snapshot"},
				},
			},
			{
				Name:        "query",
				Description: "Query document TOC, plain-text chapter blocks, full-text search, filtered cards, fenced Markdown outline, or export selected Codex references",
				Actions:     []string{"toc", "chapter", "search", "cards", "outline", "export-references"},
				Flags: []cliFlagSpec{
					{Name: "--doc", Type: "string", Description: "Target document ID (defaults to active document)"},
					{Name: "--url", Type: "string[]", Description: "Explicit SideRead links for export-references (repeatable)"},
					{Name: "--markdown", Type: "string", Description: "Read SideRead links only from this manuscript instead of --url"},
					{Name: "--output", Type: "string", Description: "New file for the versioned Zotero PDF manifest"},
					{Name: "--chapter", Type: "string", Description: "Chapter or PDF page href"},
					{Name: "--spine", Type: "int", Description: "Zero-based chapter or PDF page index"},
					{Name: "--block-start", Type: "int", Description: "Starting block offset for chapter"},
					{Name: "--block-limit", Type: "int", Description: "Maximum plain-text blocks for chapter (default 40, max 100)"},
					{Name: "--query", Type: "string", Description: "Full-text search query"},
					{Name: "--scope", Type: "string", Description: "Search scope: book (default) or chapter"},
					{Name: "--role", Type: "string", Description: "Card role filter: highlight, excerpt, synthesis, or footnote-pin"},
					{Name: "--color", Type: "string", Description: "Card color filter: amber, sage, sky, or rose"},
					{Name: "--group", Type: "string", Description: "Card group ID filter"},
					{Name: "--pinned", Type: "bool", Description: "Return only pinned cards"},
					{Name: "--mode", Type: "string", Description: "Outline mode: selection, chapter, or cards"},
					{Name: "--block-id", Type: "string", Description: "Anchor block ID for outline"},
					{Name: "--card-ids", Type: "string[]", Description: "Comma-separated or repeatable card IDs for outline"},
					{Name: "--quote", Type: "string", Description: "Selected quote text for outline"},
					{Name: "--note", Type: "string", Description: "Optional note attached to outline"},
					{Name: "--limit", Type: "int", Description: "Page size for search or cards"},
					{Name: "--offset", Type: "int", Description: "Pagination offset for cards"},
				},
			},
			{
				Name:        "act",
				Description: "Mutate SideRead state: upsert-card, two-step confirm-token delete-card, save-progress, targeted update-state, or preview and confirm Codex reference imports",
				Actions:     []string{"upsert-card", "delete-card", "save-progress", "update-state", "import-references"},
				Flags: []cliFlagSpec{
					{Name: "--input", Type: "string", Description: "JSON payload string or '-' to read JSON from stdin"},
					{Name: "--doc", Type: "string", Description: "Target document ID"},
					{Name: "--card-id", Type: "string", Description: "Target card ID for delete-card"},
					{Name: "--confirm-token", Type: "string", Description: "Confirmation from import-references preview, or single-use 120s cfm1 token for delete-card"},
				},
			},
		},
		MCPTools: mcpapp.ModelVisibleTools(),
		ExitCodes: []cliExitCodeSpec{
			{Code: exitOK, Name: "ok", Description: "Success"},
			{Code: exitInvalidInput, Name: "invalid_input", Description: "Invalid usage, unknown subcommand, malformed JSON, or invalid input"},
			{Code: exitNotFound, Name: "not_found", Description: "Document, card, or file not found"},
			{Code: exitPolicyOrConfirm, Name: "policy_or_confirmation", Description: "Policy denied (allowed-roots or read-only annotation) or confirmation required"},
			{Code: exitInternal, Name: "internal_io", Description: "Storage, SQLite, Zotero, or unexpected I/O error"},
		},
	}
}

func printRootUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  agy-sideread [global flags]                           Run MCP stdio server")
	fmt.Fprintln(w, "  agy-sideread schema [--json]                          Print CLI & MCP schema")
	fmt.Fprintln(w, "  agy-sideread library [flags] [--json]                 List library documents")
	fmt.Fprintln(w, "  agy-sideread snapshot [flags] [--json]                Compact document snapshot")
	fmt.Fprintln(w, "  agy-sideread query <action> [flags] [--json]          Query toc|chapter|search|cards|outline|export-references")
	fmt.Fprintln(w, "  agy-sideread act <action> [flags] [--json]            Mutate upsert-card|delete-card|save-progress|update-state|import-references")
}

func printSubcommandUsage(w io.Writer, subcmd string) {
	fmt.Fprintf(w, "Run `agy-sideread schema --json` for full %s flags and exit codes.\n", subcmd)
}
