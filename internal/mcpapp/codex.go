package mcpapp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"agy-sideread/internal/store"
	"agy-sideread/internal/zotero"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A reserved name gives the desktop host an HTTPS pattern without sending
// titles, local paths, or selected text to any website.
const linkRoot = "https://sideread.invalid/read/"

// Codex can keep the pane independently of the stdio process. A new UI must
// not reuse a cached renderer with an older PDF geometry contract.
var codexPaneURI = "ui://sideread/pane-" + token(embeddedPane) + ".html"

var linkID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type codexOpenInput struct {
	OpenSideReadInput
	URL string `json:"url,omitempty"`
}
type referenceInput struct {
	DocID       string `json:"docId"`
	ChapterHref string `json:"chapterHref"`
	BlockID     string `json:"blockId"`
}
type reference struct {
	Target      referenceInput
	Digest      string
	BlockDigest string
}
type referenceOutput struct {
	URL string `json:"url"`
}

func token(s string) string        { return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))[:32] }
func bookPattern(id string) string { return linkRoot + token(id) + "/*" }

func (a *App) registerCodex() {
	meta := mcp.Meta{"ui": map[string]any{"resourceUri": codexPaneURI, "visibility": []string{"model", "app"}},
		"openai/ui": map[string]any{"entrypoints": []map[string]any{{"type": "thread"}, {"type": "deepLink", "patterns": []string{linkRoot + "*"}}}}}
	addTool(a, "open_sideread", "Open the SideRead library or an existing book and passage.", meta, toolAnnotations(false, false, true), (16<<10)-128, a.openCodex)
	addTool(a, "sideread_reference", "Create a local SideRead link to an exact block from sideread_query. Use the returned URL in the citation.", nil, toolAnnotations(false, false, true), 4096, a.makeReference)
	addAppTool(a, "resolve_link", "Resolve a locally issued book reference.", toolAnnotations(true, false, true), a.resolveLink)
}

func (a *App) openCodex(ctx context.Context, in codexOpenInput) (OpenSideReadOutput, error) {
	if in.URL != "" {
		return a.resolveLink(ctx, linkInput{in.URL})
	}
	if in.OpenSideReadInput == (OpenSideReadInput{}) {
		return OpenSideReadOutput{InitialView: "shelf"}, nil
	}
	return a.openSideRead(ctx, in.OpenSideReadInput)
}

func (a *App) checkedReference(ctx context.Context, in referenceInput) (reference, error) {
	var ref reference
	if in.ChapterHref == "" || in.BlockID == "" {
		return ref, ErrInvalidInput
	}
	b, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return ref, err
	}
	return a.checkPassage(ctx, b, in, "")
}

var errEditionChanged = errors.New("PDF digest changed")
var errOCRUnavailable = errors.New("本机未能识别该页文字，请在 SideRead 中识别该页后重试")

func (a *App) checkPassage(ctx context.Context, b zotero.BookItem, in referenceInput, expectedDigest string) (reference, error) {
	var ref reference
	stamp, err := store.Stamp(b.SourcePath)
	if err != nil {
		return ref, err
	}
	digest := expectedDigest
	if expectedDigest != "" {
		digest, err = fingerprint(b.SourcePath)
		if err != nil {
			return ref, err
		}
		if digest != expectedDigest {
			return ref, errEditionChanged
		}
	}
	chapter, blocks, err := a.chapter(ctx, b, in.ChapterHref, nil)
	if err != nil {
		return ref, err
	}
	if chapter.ChapterHref != in.ChapterHref {
		return ref, ErrInvalidInput
	}
	if chapter.PDFPage != nil && chapter.PDFPage.OCRUnavailable {
		return ref, errOCRUnavailable
	}
	for _, block := range blocks {
		if block.BlockID == in.BlockID && strings.TrimSpace(block.Text) != "" {
			if digest == "" {
				digest, err = fingerprint(b.SourcePath)
				if err != nil {
					return ref, err
				}
			}
			return reference{in, digest, token(block.Text)}, checkStamp(b.SourcePath, stamp)
		}
	}
	return ref, fmt.Errorf("%w: passage not found", ErrNotFound)
}

func (a *App) makeReference(ctx context.Context, in referenceInput) (referenceOutput, error) {
	var out referenceOutput
	ref, err := a.checkedReference(ctx, in)
	if err != nil {
		return out, err
	}
	// Store only document identifiers and hashes. A URL can never supply a path.
	raw, err := json.Marshal(ref)
	if err != nil {
		return out, err
	}
	if err = os.MkdirAll(a.links, 0700); err != nil {
		return out, err
	}
	id := token(string(raw))
	if err = os.WriteFile(filepath.Join(a.links, id), raw, 0600); err != nil {
		return out, err
	}
	out.URL = linkRoot + token(in.DocID) + "/" + id
	return out, nil
}

type linkInput struct {
	URL string `json:"url"`
}

func parseLink(url string) (string, string, bool) {
	rest, ok := strings.CutPrefix(url, linkRoot)
	doc, id, split := strings.Cut(rest, "/")
	return doc, id, ok && split && linkID.MatchString(doc) && linkID.MatchString(id)
}

func (a *App) readReference(url string) (reference, error) {
	doc, id, ok := parseLink(url)
	if !ok {
		return reference{}, ErrInvalidInput
	}
	raw, err := os.ReadFile(filepath.Join(a.links, id))
	var ref reference
	if err != nil || token(string(raw)) != id || json.Unmarshal(raw, &ref) != nil || token(ref.Target.DocID) != doc {
		return reference{}, fmt.Errorf("%w: 本机没有此引文，请在书内搜索原文", ErrNotFound)
	}
	return ref, nil
}

func (a *App) resolveLink(ctx context.Context, in linkInput) (OpenSideReadOutput, error) {
	var out OpenSideReadOutput
	ref, err := a.readReference(in.URL)
	if err != nil {
		return out, err
	}
	current, err := a.checkedReference(ctx, ref.Target)
	if errors.Is(err, errOCRUnavailable) {
		return out, err
	}
	if err != nil || current != ref {
		return out, errors.New("原文件或段落已变化，请重新核对原文")
	}
	return OpenSideReadOutput{InitialView: "reader", TargetDocID: ref.Target.DocID, TargetChapterHref: ref.Target.ChapterHref, TargetBlockID: ref.Target.BlockID, Reference: true}, nil
}

func (a *App) configureCodex(dataDir string) {
	a.links = filepath.Join(dataDir, "references")
}
