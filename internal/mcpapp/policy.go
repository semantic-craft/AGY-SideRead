package mcpapp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/markdown"
	"agy-sideread/internal/pdf"
	"agy-sideread/internal/store"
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

func mapErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, ErrPolicyDenied), errors.Is(err, markdown.ErrPathDenied), errors.Is(err, pdf.ErrPathDenied):
		if !errors.Is(err, ErrPolicyDenied) {
			return fmt.Errorf("%w: %w", ErrPolicyDenied, err)
		}
	case errors.Is(err, ErrInvalidInput), errors.Is(err, store.ErrInvalidInput), errors.Is(err, markdown.ErrInvalidInput), errors.Is(err, pdf.ErrInvalidInput):
		if !errors.Is(err, ErrInvalidInput) {
			return fmt.Errorf("%w: %w", ErrInvalidInput, err)
		}
	case errors.Is(err, ErrNotFound), errors.Is(err, epub.ErrNotFound):
		if !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}
	}
	return err
}

func (a *App) checkBookPolicy(book zotero.BookItem) error {
	if len(a.allowedRoots) == 0 || strings.HasPrefix(book.DocID, "zotero:") {
		return nil
	}
	var err error
	switch {
	case book.Kind == "markdown" || strings.HasPrefix(book.DocID, "md:"):
		_, err = markdown.CheckPathWithRoots(book.SourcePath, a.allowedRoots)
	case book.Kind == "pdf" || strings.HasPrefix(book.DocID, "pdf:"):
		_, err = pdf.CheckPathWithRoots(book.SourcePath, a.allowedRoots)
	default:
		return nil
	}
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return mapErr(err)
}

func (a *App) bookAllowed(book zotero.BookItem) bool {
	return a.checkBookPolicy(book) == nil
}

func (a *App) openMarkdown(path string) (*markdown.Document, error) {
	doc, err := markdown.OpenWithRoots(path, a.allowedRoots)
	if err != nil {
		return nil, mapErr(err)
	}
	return doc, nil
}

func (a *App) resolvePDFPath(path string) (string, error) {
	absPath, err := pdf.ResolvePathWithRoots(path, a.allowedRoots)
	if err != nil {
		return "", mapErr(err)
	}
	return absPath, nil
}

func (a *App) pdfPath(book zotero.BookItem) (string, error) {
	if strings.HasPrefix(book.DocID, "pdf:") && len(a.allowedRoots) > 0 {
		return a.resolvePDFPath(book.SourcePath)
	}
	return book.SourcePath, nil
}
