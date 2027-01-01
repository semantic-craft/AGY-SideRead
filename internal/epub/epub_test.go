package epub

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"agy-sideread/internal/store"
	"agy-sideread/internal/zotero"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestCleanHTMLNoteMarkers(t *testing.T) {
	cleaned, err := CleanHTML([]byte(`<p>
		<a id="epub-ref" epub:type="other noteref" href="#note">1</a>
		<a id="role-ref" role="link doc-noteref" href="#note">2</a>
		<a id="class-ref" class="marked fnref" href="notes.xhtml#note">3</a>
		<a id="backlink" class="footnote backlink" role="doc-noteref" href="#epub-ref">↩</a>
		<a id="backrole" class="footnote-ref" role="doc-backlink" href="#epub-ref">↩</a>
		<a id="plain" class="noteref-extra" href="#note" data-sr-noteref="1">plain</a>
	</p><aside id="note" epub:type="other footnote"><p>Note text</p></aside>
	<section id="end" role="doc-endnote">End note</section>
	<ol><li id="rear" epub:type="rearnote">Rear note</li></ol>
	<p id="generic" epub:type="note">Generic note</p>
	<div id="div-note" epub:type="endnote">Div note</div>
	<span id="unmarked" role="doc-footnote" data-sr-note="1">Inline</span>`), "text.xhtml", nil)
	if err != nil {
		t.Fatal(err)
	}
	assertNoteMarkers(t, cleaned.HTML, map[string]string{
		"epub-ref": "data-sr-noteref", "role-ref": "data-sr-noteref", "class-ref": "data-sr-noteref",
		"note": "data-sr-note", "end": "data-sr-note", "rear": "data-sr-note", "generic": "data-sr-note", "div-note": "data-sr-note",
		"backlink": "", "backrole": "", "plain": "", "unmarked": "",
	})
	source := element(atom.A)
	source.Attr = []html.Attribute{{Namespace: "epub", Key: "type", Val: "noteref"}, {Key: "href", Val: "#note"}}
	parent := element(atom.Div)
	c := cleaner{chapter: "text.xhtml"}
	c.append(parent, source)
	if attr(parent.FirstChild, "data-sr-noteref") != "1" {
		t.Error("namespaced EPUB reference was not marked")
	}
}

func assertNoteMarkers(t *testing.T, content string, want map[string]string) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for n := range doc.Descendants() {
		id := attr(n, "data-anchor")
		marker, ok := want[id]
		if !ok {
			continue
		}
		found[id] = true
		for _, key := range []string{"data-sr-note", "data-sr-noteref"} {
			if got := attr(n, key); (key == marker && got != "1") || (key != marker && got != "") {
				t.Errorf("anchor %s: %s=%q, expected marker %q", id, key, got, marker)
			}
		}
	}
	for id := range want {
		if !found[id] {
			t.Errorf("missing anchor %s", id)
		}
	}
}

func TestDefinitionListBlocks(t *testing.T) {
	const href = "definitions.xhtml"
	ctx := context.Background()
	cleaned, err := CleanHTML([]byte(`<dl><dd><p>Nested paragraph</p></dd><dt>Definition term</dt><dd>Bare description</dd></dl>`), href, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<dd><p data-block-id="b0">`, `<dt data-block-id="b1">`, `<dd data-block-id="b2">`} {
		if !strings.Contains(cleaned.HTML, want) {
			t.Errorf("missing %s in %s", want, cleaned.HTML)
		}
	}
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Index("zotero:definitions", store.SourceStamp{}).IndexChapter(ctx, store.IndexedChapter{Href: href, Blocks: cleaned.Blocks}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ query, id string }{{"Definition term", "b1"}, {"Bare description", "b2"}} {
		matches, _, err := db.Search(ctx, "zotero:definitions", href, c.query)
		if err != nil || len(matches) != 1 || matches[0].BlockID != c.id {
			t.Errorf("search %q: %v, %v", c.query, matches, err)
		}
	}
}

func TestEPUBChapterTOCAndAssets(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "sample.epub")
	writeEPUB(t, file, true)
	cache := NewCache(4)
	defer cache.Close()
	book, err := cache.Info(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Spine) != 2 || len(book.TOC) != 1 || book.TOC[0].Title != "第一章" ||
		book.TOC[0].Href != "OPS/Text/one.xhtml" || book.TOC[0].Fragment != "reading_001" ||
		len(book.TOC[0].Children) != 1 || book.TOC[0].Children[0].Level != 2 {
		t.Fatalf("navigation: %+v", book)
	}
	chapter, blocks, err := cache.Chapter(ctx, file, "zotero:TEST", book.Spine[0].Href, nil)
	if err != nil {
		t.Fatal(err)
	}
	if chapter.PrevHref != "" || chapter.NextHref != book.Spine[1].Href || chapter.SpineCount != 2 || chapter.Title != "第一章" {
		t.Fatalf("chapter metadata: %+v", chapter)
	}
	for _, required := range []string{`data-anchor="reading_001"`, `id="sr-a-reading_001"`, `data-block-id="b0"`, `class="sr-table-wrap"`,
		`src="data:image/png;base64,`, `data-sr-asset="OPS/Images/large.png"`, `data-sr-fragment="part"`} {
		if !strings.Contains(chapter.HTML, required) {
			t.Errorf("chapter missing %s", required)
		}
	}
	for _, forbidden := range []string{"<svg", "<script", "<style", "<iframe", "<form", "evil", "style=", "onclick=", "https://example", "javascript:"} {
		if strings.Contains(chapter.HTML, forbidden) {
			t.Errorf("chapter contains %s", forbidden)
		}
	}
	if len(blocks) != 5 || blocks[1].Text != "法理学与Pragmatic" || blocks[2].Text != "Cell A Cell B" ||
		blocks[3].Text != "Nested quote" || blocks[4].Text != "next" {
		t.Fatalf("indexed blocks: %+v", blocks)
	}
	uri, mime, err := cache.Asset(ctx, file, "OPS/Images/large.png")
	if err != nil || mime != "image/jpeg" || len(uri) > 1<<20 {
		t.Fatalf("deferred asset: %s, %d bytes, %v", mime, len(uri), err)
	}
	if width := jpegWidth(t, uri); width > 960 {
		t.Fatalf("deferred asset width: %d", width)
	}
	cover, err := cache.Cover(ctx, file)
	if err != nil || jpegWidth(t, cover) > 160 {
		t.Fatalf("cover thumbnail: %d bytes, %v", len(cover), err)
	}
	if _, _, err := cache.Asset(ctx, file, "../outside.png"); err == nil {
		t.Error("archive traversal accepted")
	}
	tocless := filepath.Join(t.TempDir(), "tocless.epub")
	writeEPUB(t, tocless, false)
	fallback, err := cache.Info(ctx, tocless)
	if err != nil || len(fallback.TOC) != 2 || fallback.TOC[1].Href != fallback.Spine[1].Href {
		t.Fatalf("fallback TOC: %+v %v", fallback, err)
	}
}

func TestNestedEPUBNavigationAndCover(t *testing.T) {
	const href = "Book%20A/Text/one%20%2520.xhtml"
	for _, tc := range []struct {
		name, version, nav, props, title string
		width                            int
	}{
		{"EPUB2", "2.0", "", "", "NCX chapter", 17},
		{"EPUB3", "3.0", `<nav epub:type="landmarks toc"><ol><li><span>Part</span><ol>
			<li><a href="../Text/one%20%2520.xhtml#sec%201">Nav <em>chapter</em></a></li>
			<li><span>Empty</span><ol><li><span>Sub</span></li></ol></li></ol></li>
			<li><span>External</span><ol><li><a href="https://example.org/">Site</a></li></ol></li></ol></nav>`, "foo cover-image", "Nav chapter", 23},
		{"NCX fallback", "3.0", `<nav epub:type="landmarks"><ol><li><a href="wrong">Wrong</a></li></ol></nav>`, "", "NCX chapter", 17},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "nested.epub")
			add, finish := newArchive(t, file)
			add("META-INF/container.xml", []byte(`<container><rootfiles><rootfile full-path="Book%20A/Package/book%20data.opf"/></rootfiles></container>`))
			var navItem string
			if tc.nav != "" {
				navItem = `<item id="nav" properties="scripted nav" href="../Nav/nav.xhtml" media-type="application/xhtml+xml"/>`
				add("Book A/Nav/nav.xhtml", []byte(tc.nav))
			}
			add("Book A/Package/book data.opf", []byte(`<package version="`+tc.version+`"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
				<dc:title>Fixture</dc:title><dc:creator>A</dc:creator><dc:creator>B</dc:creator><dc:identifier>id</dc:identifier><dc:language>en</dc:language>
				<meta name="cover" content="art"/></metadata><manifest>`+navItem+`
				<item id="art" href="../old%20cover.png" media-type="image/png"/>
				<item id="new" href="../new.png" media-type="image/png" properties="`+tc.props+`"/>
				<item id="ncx" href="../toc.ncx" media-type="application/x-dtbncx+xml"/>
				<item id="other" href="other.ncx" media-type="application/x-dtbncx+xml"/>
				<item id="one" href="../Text/./one%20%2520.xhtml" media-type="application/xhtml+xml"/>
				<item id="escape" href="../../%2e%2e/hidden.xhtml"/></manifest>
				<spine toc="ncx"><itemref idref="missing"/><itemref idref="escape"/><itemref idref="other" linear="no"/><itemref idref="one"/></spine></package>`))
			add("Book A/toc.ncx", []byte(`<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap><navPoint><navLabel><text> Part </text></navLabel>
				<navPoint><navLabel><text> NCX  chapter </text></navLabel><content src="Text/one%20%2520.xhtml#sec%201"/></navPoint></navPoint></navMap></ncx>`))
			add("Book A/Text/one %20.xhtml", []byte(`<h1>Heading</h1><p>Text</p>`))
			add("Book A/old cover.png", noisyPNG(t, 17, 12))
			add("Book A/new.png", noisyPNG(t, 23, 12))
			finish()
			cache := NewCache(1)
			defer cache.Close()
			info, err := cache.Info(t.Context(), file)
			if err != nil || len(info.Spine) != 1 || info.Spine[0] != (SpineItem{href, tc.title}) ||
				len(info.TOC) != 1 || info.TOC[0].Title != "Part" || info.TOC[0].Href != "" || len(info.TOC[0].Children) != 1 {
				t.Fatalf("navigation: %+v, %v", info, err)
			}
			p := cache.entries.Front().Value.(*publication)
			var doc packageDocument
			if err := p.readXML(t.Context(), "Book%20A/Package/book%20data.opf", &doc); err != nil || doc.Title != "Fixture" ||
				doc.Language != "en" || doc.Identifier != "id" || !reflect.DeepEqual(doc.Creators, []string{"A", "B"}) {
				t.Fatalf("metadata: %+v, %v", doc, err)
			}
			if child := info.TOC[0].Children[0]; child.ID != "toc-1" || child.Level != 2 || child.Fragment != "sec 1" || child.Href != href {
				t.Fatalf("child: %+v", child)
			}
			ch, err := cache.IndexChapter(t.Context(), file, "/"+href+"#sec%201")
			if err != nil || ch.Title != tc.title || len(ch.Blocks) != 2 || ch.Blocks[1].Text != "Text" {
				t.Fatalf("chapter: %+v, %v", ch, err)
			}
			if _, mime, err := cache.Asset(t.Context(), file, "/Book%20A/new.png"); err != nil || mime != "image/png" {
				t.Fatalf("root-relative asset: %s, %v", mime, err)
			}
			if cover, err := cache.Cover(t.Context(), file); err != nil || jpegWidth(t, cover) != tc.width {
				t.Fatalf("wrong declared cover, err=%v", err)
			}
		})
	}
}

func TestEPUBZIPIndexRollback(t *testing.T) {
	const toggle = "SIDEREAD_NO_EPUB_ZIP_INDEX"
	file := filepath.Join(t.TempDir(), "book.epub")
	writeEPUB(t, file, true)
	cache := NewCache(1)
	defer cache.Close()
	t.Setenv(toggle, "1")
	want, err := cache.IndexChapter(t.Context(), file, "OPS/Text/one.xhtml")
	if err != nil || len(want.Blocks) != 5 {
		t.Fatalf("scan: %+v, %v", want, err)
	}
	p := cache.entries.Front().Value.(*publication)
	if p.files != nil {
		t.Fatal("scan built an index")
	}
	t.Setenv(toggle, "")
	got, err := cache.IndexChapter(t.Context(), file, want.Href)
	if err != nil || !reflect.DeepEqual(got, want) || len(p.files) != len(p.book.File) {
		t.Fatalf("indexed: %+v, %v", got, err)
	}
	// A warm lookup must not scan the central directory again.
	files := p.book.File
	p.book.File = nil
	if got, err = cache.IndexChapter(t.Context(), file, want.Href); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("warm index: %+v, %v", got, err)
	}
	p.book.File = files
	t.Setenv(toggle, "1")
	delete(p.files, want.Href)
	if got, err = cache.IndexChapter(t.Context(), file, want.Href); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("rollback: %+v, %v", got, err)
	}
}

func TestInvalidEPUB(t *testing.T) {
	cache := NewCache(1)
	defer cache.Close()
	file := filepath.Join(t.TempDir(), "invalid.epub")
	if err := os.WriteFile(file, []byte("bad zip"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Info(t.Context(), file); !errors.Is(err, zip.ErrFormat) {
		t.Fatalf("malformed ZIP: %v", err)
	}
	for _, root := range []string{"", "../book.opf", "%2e%2e/book.opf", "/book.opf", "%2Fbook.opf", "a%5Cb", "https://example.org/book.opf", "missing.opf", "bad.opf"} {
		add, finish := newArchive(t, file)
		if root != "" {
			add("META-INF/container.xml", []byte(`<container><rootfiles><rootfile full-path="`+root+`"/></rootfiles></container>`))
		}
		add("book.opf", []byte(`<package><manifest><item id="x" href="x"/></manifest><spine><itemref idref="x"/></spine></package>`))
		add("bad.opf", []byte(`<package>`))
		finish()
		if _, err := cache.Info(t.Context(), file); err == nil || cache.entries.Len() != 0 {
			t.Fatalf("accepted or cached invalid root %q", root)
		}
	}
}

func TestPublicationLRUAndFileChange(t *testing.T) {
	ctx := context.Background()
	cache := NewCache(1)
	defer cache.Close()
	first := filepath.Join(t.TempDir(), "first.epub")
	second := filepath.Join(t.TempDir(), "second.epub")
	writeEPUB(t, first, true)
	writeEPUB(t, second, true)
	for _, path := range []string{first, second} {
		if _, err := cache.Info(ctx, path); err != nil {
			t.Fatal(err)
		}
	}
	if cache.entries.Len() != 1 {
		t.Fatalf("cache entries: %d", cache.entries.Len())
	}
	writeEPUB(t, second, false)
	changed, err := cache.Info(ctx, second)
	if err != nil || len(changed.TOC) != 2 {
		t.Fatalf("changed publication: %+v %v", changed, err)
	}
}

func newArchive(t *testing.T, file string) (func(string, []byte), func()) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	add := func(name string, data []byte) {
		t.Helper()
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	return add, func() {
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func writeEPUB(t *testing.T, file string, nav bool) {
	t.Helper()
	add, finish := newArchive(t, file)
	defer finish()
	add("mimetype", []byte("application/epub+zip"))
	add("META-INF/container.xml", []byte(`<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	var navEntry string
	if nav {
		navEntry = `<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`
		add("OPS/nav.xhtml", []byte(`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol>
		<li><a href="Text/one.xhtml#reading_001">&#160;第一章&#160;</a><ol><li><a href="Text/two.xhtml#part">Second</a></li></ol></li></ol></nav></body></html>`))
	}
	add("OPS/book.opf", []byte(`<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
	<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Fixture</dc:title><dc:identifier id="uid">fixture</dc:identifier><dc:language>zh</dc:language></metadata>
	<manifest>`+navEntry+`<item id="one" href="Text/one.xhtml" media-type="application/xhtml+xml"/>
	<item id="two" href="Text/two.xhtml" media-type="application/xhtml+xml"/>
	<item id="cover" href="Images/small%20cover.png" media-type="image/png" properties="cover-image"/>
	<item id="large" href="Images/large.png" media-type="image/png"/></manifest>
	<spine><itemref idref="one"/><itemref idref="two"/></spine></package>`))
	add("OPS/Text/one.xhtml", []byte(`<html><head><title>Fallback</title><style>evil</style></head><body>
	<div id="reading_001"><h1>一</h1><p style="bad" onclick="bad">法理学与<em>Pragmatic</em></p>
	<script>evil</script><iframe>evil</iframe><form>evil</form><table><tr><td>Cell A</td><td>Cell B</td></tr></table>
	<blockquote><p>Nested quote</p></blockquote>
	<svg><image xlink:href="../Images/small%20cover.png" /></svg>
	<img src="../Images/large.png" alt="deferred"><img src="https://example.org/x.png" alt="external">
	<a href="javascript:evil()">discard link</a><p><a href="two.xhtml#part">next</a></p>
	</div></body></html>`))
	add("OPS/Text/two.xhtml", []byte(`<html><body><h2 id="part">Second</h2><p>Second chapter content.</p></body></html>`))
	add("OPS/Images/small cover.png", noisyPNG(t, 200, 170))
	add("OPS/Images/large.png", noisyPNG(t, 1040, 820))
}

func noisyPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	random := rand.New(rand.NewPCG(10, 20))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{uint8(random.Uint32()), uint8(random.Uint32()), uint8(random.Uint32()), 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func jpegWidth(t *testing.T, uri string) int {
	t.Helper()
	payload, ok := strings.CutPrefix(uri, "data:image/jpeg;base64,")
	if !ok {
		t.Fatalf("expected JPEG URI, got %d bytes", len(uri))
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width
}

func TestRealZoteroEPUBCorpus(t *testing.T) {
	if os.Getenv("AGY_SIDEREAD_REAL_ZOTERO_TEST") != "1" {
		t.Skip("set AGY_SIDEREAD_REAL_ZOTERO_TEST=1 to run against a local Zotero library")
	}
	ctx := context.Background()
	dir := os.Getenv("AGY_SIDEREAD_ZOTERO_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skip(err)
		}
		dir = filepath.Join(home, "Zotero")
	}
	if _, err := os.Stat(filepath.Join(dir, "zotero.sqlite")); os.IsNotExist(err) {
		t.Skip("local Zotero database is absent")
	} else if err != nil {
		t.Fatal(err)
	}
	library := zotero.New(dir, t.TempDir())
	defer library.Close()
	catalog, err := library.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cache := NewCache(4)
	defer cache.Close()
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	sampled := 0
	for _, book := range catalog.Books {
		if book.SourcePath == "" {
			continue
		}
		if _, err := os.Stat(book.SourcePath); err != nil {
			continue
		}
		sampled++
		info, err := cache.Info(ctx, book.SourcePath)
		if err != nil {
			t.Fatalf("EPUB %d info: %v", sampled, err)
		}
		if len(info.TOC) == 0 || len(info.Spine) == 0 {
			t.Fatalf("EPUB %d missing navigation", sampled)
		}
		var checkTOC func([]TOCNode)
		checkTOC = func(nodes []TOCNode) {
			for _, node := range nodes {
				if node.Title != strings.TrimSpace(node.Title) {
					t.Errorf("untrimmed TOC label: %q", node.Title)
				}
				checkTOC(node.Children)
			}
		}
		checkTOC(info.TOC)
		var indexed []store.IndexedChapter
		var sampleQuery string
		for _, spec := range info.Spine[:min(3, len(info.Spine))] {
			chapter, blocks, err := cache.Chapter(ctx, book.SourcePath, book.DocID, spec.Href, nil)
			if err != nil {
				t.Fatalf("EPUB %d chapter %s: %v", sampled, spec.Href, err)
			}
			indexed = append(indexed, store.IndexedChapter{Href: chapter.ChapterHref, Title: chapter.Title, Blocks: blocks})
			if sampleQuery == "" {
				for _, b := range blocks {
					for _, field := range strings.Fields(b.Text) {
						if len([]rune(field)) >= 3 {
							sampleQuery = field
							break
						}
					}
					if sampleQuery != "" {
						break
					}
				}
			}
		}
		if sampleQuery != "" {
			stamp, err := store.Stamp(book.SourcePath)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Index(book.DocID, stamp).IndexBook(ctx, indexed); err != nil {
				t.Fatal(err)
			}
			matches, _, err := db.Search(ctx, book.DocID, "", sampleQuery)
			if err != nil || len(matches) == 0 {
				t.Fatalf("EPUB %d FTS query %q: %d hits, %v", sampled, sampleQuery, len(matches), err)
			}
		}
		if sampled >= 3 {
			break
		}
	}
	if sampled == 0 {
		t.Skip("no readable local EPUB attachments found")
	}
	t.Logf("verified %d local Zotero EPUBs", sampled)
}
