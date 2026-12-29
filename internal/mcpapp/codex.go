package mcpapp

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Codex can keep the pane independently of the stdio process. A new UI must
// not reuse a cached renderer with an older PDF geometry contract.
var codexPaneURI = "ui://sideread/pane-" + token(embeddedPane) + ".html"

type codexOpenInput struct {
	OpenSideReadInput
	URL string `json:"url,omitempty"`
}

type referenceOutput struct {
	URL string `json:"url"`
}

type linkInput struct {
	URL string `json:"url"`
}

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

func (a *App) makeReference(ctx context.Context, in referenceInput) (referenceOutput, error) {
	ref, err := a.checkedReference(ctx, in)
	if err != nil {
		return referenceOutput{}, err
	}
	url, err := a.refs.save(ref)
	return referenceOutput{URL: url}, err
}

func (a *App) resolveLink(ctx context.Context, in linkInput) (OpenSideReadOutput, error) {
	var out OpenSideReadOutput
	ref, err := a.refs.read(in.URL)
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
