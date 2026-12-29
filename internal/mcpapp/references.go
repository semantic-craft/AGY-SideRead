package mcpapp

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/store"
)

// A reserved name gives the desktop host an HTTPS pattern without sending
// titles, local paths, or selected text to any website.
const linkRoot = "https://sideread.invalid/read/"

var linkID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func token(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))[:32] }

func bookLinkPrefix(docID string) string { return linkRoot + token(docID) + "/" }

func parseLink(url string) (string, string, bool) {
	rest, ok := strings.CutPrefix(url, linkRoot)
	doc, id, split := strings.Cut(rest, "/")
	return doc, id, ok && split && linkID.MatchString(doc) && linkID.MatchString(id)
}

type referenceInput struct {
	DocID       string `json:"docId"`
	ChapterHref string `json:"chapterHref"`
	BlockID     string `json:"blockId"`
}

// The field names and order are part of each issued URL.
type reference struct {
	Target      referenceInput
	Digest      string
	BlockDigest string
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
	return checkPassage(b.SourcePath, in, "", func() (epub.ChapterContent, []epub.BlockText, error) {
		return a.chapter(ctx, b, in.ChapterHref, nil)
	})
}

var errEditionChanged = errors.New("PDF digest changed")
var errOCRUnavailable = errors.New("本机未能识别该页文字，请在 SideRead 中识别该页后重试")

// Keep loading inside the stamp check. Transfers must also verify the file
// digest before reading a page from a local copy of the attachment.
func checkPassage(path string, in referenceInput, expectedDigest string, load func() (epub.ChapterContent, []epub.BlockText, error)) (reference, error) {
	var ref reference
	stamp, err := store.Stamp(path)
	if err != nil {
		return ref, err
	}
	digest := expectedDigest
	if expectedDigest != "" {
		digest, err = fingerprint(path)
		if err != nil {
			return ref, err
		}
		if digest != expectedDigest {
			return ref, errEditionChanged
		}
	}
	chapter, blocks, err := load()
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
				digest, err = fingerprint(path)
				if err != nil {
					return ref, err
				}
			}
			return reference{in, digest, token(block.Text)}, checkStamp(path, stamp)
		}
	}
	return ref, fmt.Errorf("%w: passage not found", ErrNotFound)
}
