package mcpapp

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"agy-sideread/internal/discovery"
	"agy-sideread/internal/passage"
	"agy-sideread/internal/pdf"
	"agy-sideread/internal/store"
)

func (a *App) registerPassages() {
	addAppTool(a, "citation", "Check quotations and read attribution from the current PDF.", toolAnnotations(true, false, true), a.citation)
	hints := toolAnnotations(true, false, true)
	external := a.discovery.Provider != nil
	hints.OpenWorldHint = boolPtr(external)
	description := "Search this PDF locally by keyword."
	if external {
		description = "Search this PDF. The configured provider can receive the question and edition identifiers."
	}
	addAppTool(a, "passages", description, hints, a.passages)
}

type passageInput struct {
	Ranking string `json:"ranking,omitempty"`
	DocID   string `json:"docId"`
	Query   string `json:"query"`
	Offset  int    `json:"offset,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

type passageOutput struct {
	Ranking      string          `json:"ranking"`
	Matches      []passage.Match `json:"matches"`
	Mode         string          `json:"mode"`
	Reason       string          `json:"reason,omitempty"`
	IndexedPages int             `json:"indexedPages"`
	TotalPages   int             `json:"totalPages"`
	Truncated    bool            `json:"truncated"`
	Total        int             `json:"total"`
	NextOffset   int             `json:"nextOffset"`
}

func fingerprint(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

type citationInput struct {
	DocID       string   `json:"docId"`
	ChapterHref string   `json:"chapterHref"`
	Quotes      []string `json:"quotes"`
}

func (a *App) citation(ctx context.Context, in citationInput) (passage.Citation, error) {
	var empty passage.Citation
	b, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return empty, err
	}
	i, ok := pdf.ParsePageHref(in.ChapterHref)
	if b.Kind != "pdf" || !ok {
		return empty, ErrInvalidInput
	}
	path, err := a.pdfPath(b)
	if err != nil {
		return empty, err
	}
	info, err := a.pdfs.Info(ctx, path)
	if err != nil {
		return empty, err
	}
	if i < 0 || i >= info.PageCount {
		return empty, ErrInvalidInput
	}
	stamp, err := store.Stamp(path)
	if err != nil {
		return empty, err
	}
	ch, _, err := a.chapter(ctx, b, in.ChapterHref, nil)
	if err != nil {
		return empty, err
	}
	if !passage.ContainsAll(ch, in.Quotes) {
		return empty, fmt.Errorf("%w: 选文与当前页面不符", ErrInvalidInput)
	}
	c := passage.Cite(ctx, a.pdfs, path, i+1)
	return c, checkStamp(path, stamp)
}

func (a *App) passages(ctx context.Context, in passageInput) (passageOutput, error) {
	out := passageOutput{Matches: []passage.Match{}}
	q := strings.TrimSpace(in.Query)
	if q == "" || utf8.RuneCountInString(q) > 512 || in.Offset < 0 {
		return out, ErrInvalidInput
	}
	limit := in.Limit
	if limit <= 0 || limit > 24 {
		limit = 12
	}
	b, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return out, err
	}
	if b.Kind != "pdf" {
		return out, ErrInvalidInput
	}
	path, err := a.pdfPath(b)
	if err != nil {
		return out, err
	}
	stamp, err := store.Stamp(path)
	if err != nil {
		return out, err
	}
	info, err := a.pdfs.Info(ctx, path)
	if err != nil {
		return out, err
	}
	out.TotalPages = info.PageCount
	sum, err := fingerprint(path)
	if err != nil {
		return out, err
	}
	localID := "local-" + token(sum+"\x00"+b.DocID+"\x00"+q)
	var rank discovery.Ranking
	if in.Offset > 0 && in.Ranking == "" {
		return out, ErrInvalidInput
	}
	if in.Ranking != localID {
		rank, err = a.discovery.Find(ctx, discovery.Publication{Item: b.ParentItemKey, Attachment: b.AttachmentKey, SHA256: sum}, q, in.Ranking)
		if err != nil && in.Offset > 0 {
			return out, fmt.Errorf("%w: 结果已过期或书籍版本改变，请重新查原文", ErrInvalidInput)
		}
	}
	if err != nil || in.Ranking == localID {
		out.Ranking = localID
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		// The ordinary local search remains available without a provider or a
		// matching edition. Never map hits from a different PDF onto this one.
		local, localErr := a.searchBook(ctx, SearchInput{DocID: b.DocID, Query: q, Scope: "book"})
		if localErr != nil {
			return out, localErr
		}
		out.Mode = "keyword"
		if a.discovery.Provider != nil && b.AttachmentKey != "" && b.ParentItemKey != "" {
			out.Reason = "没有可用的同版本索引，已改为在当前 PDF 中逐字搜索"
		}
		out.Total = len(local.Matches)
		out.Truncated = local.Truncated
		out.NextOffset = min(in.Offset, out.Total)
		for out.NextOffset < out.Total && len(out.Matches) < limit {
			m := local.Matches[out.NextOffset]
			out.NextOffset++
			if page, ok := pdf.ParsePageHref(m.ChapterHref); ok {
				out.Matches = append(out.Matches, passage.Match{Citation: passage.Cite(ctx, a.pdfs, path, page+1), ChapterHref: m.ChapterHref, BlockID: m.BlockID, Snippet: m.Snippet, Channels: []string{"keyword"}})
			}
		}
		return out, checkStamp(path, stamp)
	}
	out.Ranking = rank.ID
	out.Mode, out.Reason = rank.Mode, rank.Reason
	out.Total, out.IndexedPages, out.Truncated = len(rank.Matches), rank.IndexedPages, rank.Truncated
	out.NextOffset = min(in.Offset, out.Total)
	// Materialize only the visible page of results. The cursor counts inspected
	// candidates, including unverified ones; missing text cannot shift pagination.
	end := min(out.NextOffset+limit, out.Total)
	missed := 0
	for out.NextOffset < end {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		hit := rank.Matches[out.NextOffset]
		out.NextOffset++
		if hit.Page < 1 || hit.Page > info.PageCount || hit.Text == "" {
			missed++
			continue
		}
		href := pdf.PageHref(hit.Page - 1)
		chapter, _, err := a.chapter(ctx, b, href, nil)
		if err != nil {
			return out, err
		}
		id, snippet := passage.Locate(chapter, hit.Text, hit.Terms)
		if id == "" || snippet == "" {
			missed++
			continue
		}
		out.Matches = append(out.Matches, passage.Match{Citation: passage.Cite(ctx, a.pdfs, path, hit.Page), ChapterHref: href, BlockID: id, Snippet: snippet, Channels: append([]string{}, hit.Channels...)})
	}
	if missed > 0 {
		out.Reason = strings.TrimSpace(out.Reason + fmt.Sprintf(" 本批有 %d 条无法核对，已略过", missed))
	}
	return out, checkStamp(path, stamp)
}
