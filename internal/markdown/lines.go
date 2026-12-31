package markdown

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// SourceLines preserves source coordinates including front matter. The
// attachment's format was already determined by Zotero metadata.
func SourceLines(filename string) ([]string, map[int]Heading, error) {
	info, err := os.Stat(filename)
	if err != nil {
		return nil, nil, err
	}
	if info.Size() > maxDocumentBytes {
		return nil, nil, ErrInvalidInput
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, nil, err
	}
	if !utf8.Valid(data) {
		return nil, nil, errors.New("invalid Markdown encoding")
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	data = bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	headings := map[int]Heading{}
	root := goldmark.New().Parser().Parse(text.NewReader(data))
	line, offset := 0, 0
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		h, ok := node.(*ast.Heading)
		if !ok || h.Lines().Len() == 0 {
			continue
		}
		seg := h.Lines().At(0)
		for offset+len(lines[line]) < seg.Start {
			offset += len(lines[line]) + 1
			line++
		}
		if strings.HasPrefix(strings.TrimLeft(lines[line], " "), "#") {
			headings[line] = Heading{h.Level, strings.TrimSpace(string(seg.Value(data)))}
		}
	}
	return lines, headings, nil
}

type Heading struct {
	Level int
	Title string
}
