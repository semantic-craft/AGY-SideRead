package mcpapp

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"agy-sideread/internal/markdown"
	"agy-sideread/internal/pdf"
	"agy-sideread/internal/zotero"
)

func ParseAllowedRoots(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := filepath.SplitList(raw)
	roots := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			roots = append(roots, trimmed)
		}
	}
	if len(roots) == 0 {
		return nil
	}
	return roots
}

func (a *App) SetAllowedRoots(roots []string) {
	cleaned := make([]string, 0, len(roots))
	for _, r := range roots {
		if trimmed := strings.TrimSpace(r); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	if len(cleaned) == 0 {
		a.allowedRoots = nil
		return
	}
	a.allowedRoots = cleaned
}

func (a *App) openMarkdown(path string) (*markdown.Document, error) {
	doc, err := markdown.OpenWithRoots(path, a.allowedRoots)
	if err != nil {
		if errors.Is(err, markdown.ErrPathDenied) {
			return nil, fmt.Errorf("%w: %w", ErrPolicyDenied, err)
		}
		return nil, err
	}
	return doc, nil
}

func (a *App) resolvePDFPath(path string) (string, error) {
	absPath, err := pdf.ResolvePathWithRoots(path, a.allowedRoots)
	if err != nil {
		if errors.Is(err, pdf.ErrPathDenied) {
			return "", fmt.Errorf("%w: %w", ErrPolicyDenied, err)
		}
		return "", err
	}
	return absPath, nil
}

func (a *App) pdfPath(book zotero.BookItem) (string, error) {
	if strings.HasPrefix(book.DocID, "pdf:") && len(a.allowedRoots) > 0 {
		return a.resolvePDFPath(book.SourcePath)
	}
	return book.SourcePath, nil
}
