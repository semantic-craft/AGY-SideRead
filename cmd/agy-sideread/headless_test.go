package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/zotero"
)

const mdSample = "# First\r\nCafe\u0301 Straße\r## Second ##\n\n~~~\n# ignored\n~~~\n"

func headlessFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "library")
	state := filepath.Join(root, "side")
	t.Setenv("HOME", root)
	t.Setenv("ZOTERO_DATA_DIR", dir)
	t.Setenv("AGY_SIDEREAD_ZOTERO_DIR", filepath.Join(root, "missing"))
	t.Setenv("AGY_SIDEREAD_DATA_DIR", state)
	t.Setenv("AGY_SIDEREAD_ZOTERO_LINKED_DIR", "")
	for path, content := range map[string][]byte{
		"missing.txt":   []byte("PRIVATE"),
		"MD/test.MD":    []byte(mdSample + strings.Repeat("读", 501)),
		"EP/book.epub":  sampleEPUB(t, `<h1>Opening</h1><p id="part">Eureka<a epub:type="noteref" href="notes.xhtml#n">1</a></p><p>End<a role="doc-noteref" href="#missing">2</a></p>`),
		"PDF/book.pdf":  samplePDF(14, "BT /F1 12 Tf 72 720 Td (Printed text) Tj ET"),
		"SCAN/scan.pdf": samplePDF(0, ""),
	} {
		name := filepath.Join(dir, "storage", path)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "zotero.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`
	PRAGMA journal_mode=WAL;
	PRAGMA wal_autocheckpoint=0;
	CREATE TABLE items(itemID INTEGER PRIMARY KEY,key TEXT,itemTypeID INTEGER,libraryID INTEGER,dateModified TEXT);
	CREATE TABLE itemTypes(itemTypeID INTEGER PRIMARY KEY,typeName TEXT);
	CREATE TABLE itemAttachments(itemID INTEGER,parentItemID INTEGER,contentType TEXT,path TEXT);
	CREATE TABLE deletedItems(itemID INTEGER);
	CREATE TABLE fields(fieldID INTEGER, fieldName TEXT);
	CREATE TABLE itemData(itemID INTEGER, fieldID INTEGER, valueID INTEGER);
	CREATE TABLE itemDataValues(valueID INTEGER, value TEXT);
	CREATE TABLE itemCreators(itemID INTEGER, creatorID INTEGER, creatorTypeID INTEGER, orderIndex INTEGER);
	CREATE TABLE creatorTypes(creatorTypeID INTEGER, creatorType TEXT);
	CREATE TABLE creators(creatorID INTEGER, firstName TEXT, lastName TEXT);
	CREATE TABLE collections(collectionID INTEGER, collectionName TEXT, parentCollectionID INTEGER, key TEXT);
	CREATE TABLE collectionItems(collectionID INTEGER, itemID INTEGER);
	CREATE TABLE deletedCollections(collectionID INTEGER);
	CREATE TABLE itemAnnotations(itemID INTEGER,parentItemID INTEGER,type INTEGER,text TEXT,comment TEXT,color TEXT,pageLabel TEXT,sortIndex TEXT,position TEXT);
	CREATE TABLE itemNotes(itemID INTEGER, parentItemID INTEGER, note TEXT);
	INSERT INTO itemTypes VALUES(1,'book'),(2,'attachment'),(3,'annotation');
	INSERT INTO items VALUES(1,'BOOK',1,1,''),(2,'MD',2,1,''),(3,'EP',2,1,''),(4,'PDF',2,1,''),
	(5,'SCAN',2,1,''),(6,'MISSING',2,1,''),(7,'TRASH',2,1,''),(8,'BOOK',1,2,''),(9,'MD',2,2,''),
	(10,'MARK',3,1,'2026-01-01'),(11,'COMMENT',3,1,'2026-01-02'),(12,'REMOVED',3,1,''),(13,'OTHER',3,2,'');
	INSERT INTO itemAttachments VALUES(2,1,'application/octet-stream','storage:test.MD'),
	(3,1,'application/epub+zip','storage:book.epub'),(4,1,'application/pdf','storage:book.pdf'),
	(5,NULL,'application/pdf','storage:scan.pdf'),(6,1,'text/markdown','storage:../missing.txt'),
	(7,1,'text/markdown','storage:trash.md'),(9,8,'text/markdown','storage:private.md');
	INSERT INTO deletedItems VALUES(7),(12);
	INSERT INTO fields VALUES(1,'title'),(2,'date'),(3,'DOI'),(4,'ISBN'),(5,'Extra');
	INSERT INTO itemData VALUES(1,1,1),(1,2,2),(1,3,3),(1,4,4),(1,5,5);
	INSERT INTO itemDataValues VALUES(1,'Example Book'),(2,'1999-00-00 1999'),(3,'10.0/example'),(4,'123'),(5,'PRIVATE');
	INSERT INTO creatorTypes VALUES(1,'author'),(2,'translator'),(3,'editor');
	INSERT INTO creators VALUES(1,'Ada','Lovelace'),(2,'Li','Ming'),(3,'','PRIVATE'),(4,'','Consortium');
	INSERT INTO itemCreators VALUES(1,1,1,1),(1,2,2,2),(1,3,3,3),(1,4,1,0);
	INSERT INTO itemAnnotations VALUES(10,4,1,'Quotation','Review','#ffaa00','1','a','{"pageIndex":14}'),
	(11,3,2,NULL,'Remark',NULL,NULL,'b','{}'),(12,4,1,'PRIVATE',NULL,NULL,NULL,'c',''),
	(13,9,1,'PRIVATE',NULL,NULL,NULL,'d','');
	INSERT INTO itemNotes VALUES(20,1,'PRIVATE');
	`)
	if err != nil {
		t.Fatal(err)
	}
	type stamp struct {
		Time   int64
		Digest [32]byte
	}
	snapshot := func() map[string]stamp {
		files := map[string]stamp{}
		for _, name := range []string{"zotero.sqlite", "zotero.sqlite-wal", "zotero.sqlite-shm"} {
			path := filepath.Join(dir, name)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			files[name] = stamp{info.ModTime().UnixNano(), sha256.Sum256(b)}
		}
		return files
	}
	before := snapshot()
	t.Cleanup(func() {
		if !reflect.DeepEqual(before, snapshot()) {
			t.Error("Zotero database or sidecars changed")
		}
		if _, err := os.Stat(state); !os.IsNotExist(err) {
			t.Errorf("unexpected SideRead state: %v", err)
		}
	})
	return dir
}

func sampleEPUB(t *testing.T, chapter string) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for file, body := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="O/book.opf"/></rootfiles></container>`,
		"O/book.opf":             `<package><manifest><item id="nav" properties="nav" href="nav.xhtml"/><item id="one" href="one.xhtml"/><item id="n" href="notes.xhtml"/></manifest><spine><itemref idref="one"/><itemref idref="n" linear="no"/></spine></package>`,
		"O/nav.xhtml": `<nav epub:type="toc"><ol>
			<li><span>Empty</span><ol><li><span>Sub</span></li></ol></li>
			<li><span>External</span><ol><li><a href="https://example.org/">Site</a></li></ol></li>
			<li><a href="one.xhtml">Opening</a><ol><li><a href="one.xhtml#part">Details</a></li></ol></li></ol></nav>`,
		"O/one.xhtml":   chapter,
		"O/notes.xhtml": `<aside epub:type="footnote" id="n">Explanation</aside><aside epub:type="footnote" id="n2">Second note</aside>`,
	} {
		f, err := w.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func samplePDF(firstPage int, stream string) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	write := func(body string) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", len(offsets)-1, body)
	}
	labels := ""
	count := 1
	if stream != "" {
		labels = "/PageLabels << /Nums [0 << /S /r >> 14 << /S /D /St 1 >>] >>"
		count = 15
	}
	write("<< /Type /Catalog /Pages 2 0 R " + labels + " >>")
	var kids strings.Builder
	for i := range count {
		fmt.Fprintf(&kids, "%d 0 R ", 3+i)
	}
	write(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", count, kids.String()))
	for i := range count {
		contents := ""
		if stream != "" && i >= firstPage {
			contents = "/Contents 18 0 R"
		}
		write("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >> " + contents + " >>")
	}
	if stream != "" {
		write(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	}
	start := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), start)
	return buf.Bytes()
}

const prefix = `{"v":1,"libraryId":"personal",`
const book = prefix + `"itemKey":"BOOK",`

func callHeadless(t *testing.T, input, code string) json.RawMessage {
	t.Helper()
	var out, stderr bytes.Buffer
	exit := runMain(context.Background(), []string{"--headless-json"}, strings.NewReader(input), &out, &stderr)
	if exit != 0 || stderr.Len() != 0 || !utf8.Valid(out.Bytes()) || strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("exit=%d stdout=%s stderr=%s", exit, &out, &stderr)
	}
	for _, bad := range []string{"PRIVATE", "filePath", "sourcePath", "tags", "collections", "Extra", os.Getenv("ZOTERO_DATA_DIR")} {
		if bad != "" && strings.Contains(out.String(), bad) {
			t.Fatalf("unexpected data in %s", &out)
		}
	}
	var env struct {
		V     int
		OK    bool
		Data  json.RawMessage
		Error json.RawMessage
	}
	if err := json.Unmarshal(out.Bytes(), &env); err != nil || env.V != 1 || env.OK != (code == "") || len(env.Data) == 0 || len(env.Error) == 0 {
		t.Fatalf("request %s: %s (%v)", input, &out, err)
	}
	if code != "" {
		var e headlessError
		if json.Unmarshal(env.Error, &e) != nil || e.Code != code || e.Retryable || e.Message == "" || string(env.Data) != "null" {
			t.Fatalf("error envelope: %s", &out)
		}
	} else if string(env.Error) != "null" || string(env.Data) == "null" {
		t.Fatalf("success envelope: %s", &out)
	}
	return env.Data
}

func requestData[T any](t *testing.T, input string) T {
	t.Helper()
	var data T
	raw := callHeadless(t, input, "")
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return data
}

func TestHeadlessResolve(t *testing.T) {
	dir := headlessFixture(t)
	lib := zotero.New(dir, t.TempDir())
	defer lib.Close()
	cat, err := lib.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Books) != 3 {
		t.Fatalf("UI shelf: %+v", cat.Books)
	}
	if _, ok := cat.Lookup("zotero:MD"); ok {
		t.Fatal("Markdown leaked into shelf")
	}
	for _, selector := range []string{`"query":"xAMpl"`, `"query":"loveL"`, `"query":"OoK"`, `"itemKey":"BOOK"`} {
		data := requestData[struct{ Items []zotero.Item }](t, prefix+`"action":"resolve",`+selector+"}")
		if len(data.Items) != 1 {
			t.Fatalf("resolve: %+v", data)
		}
		item := data.Items[0]
		if item.ItemKey != "BOOK" || item.Title != "Example Book" || item.Year != "1999" || item.ItemType != "book" || *item.DOI != "10.0/example" || *item.ISBN != "123" ||
			strings.Join(item.Authors, ",") != "Consortium,Ada Lovelace" || strings.Join(item.Translators, ",") != "Li Ming" || len(item.Attachments) != 4 {
			t.Fatalf("item: %+v", item)
		}
		md, missing := item.Attachments[1], item.Attachments[2]
		want := fmt.Sprintf("%x", sha256.Sum256([]byte(mdSample+strings.Repeat("读", 501))))
		if md.AttachmentKey != "MD" || md.Filename != "test.MD" || md.Format != "md" || md.ByteSHA256 != want || !md.Available || missing.Available || missing.Format != "md" {
			t.Fatalf("files: %+v", item.Attachments)
		}
	}
	raw := callHeadless(t, prefix+`"action":"resolve","query":"unmatched"}`, "")
	if string(raw) != `{"items":[]}` {
		t.Fatal(string(raw))
	}
	code, out, errout := runSubprocessCLI(t, book+`"action":"resolve","attachmentKey":"MD"}`, nil, "--headless-json")
	if code != 0 || errout != "" || !json.Valid([]byte(out)) || !strings.Contains(out, `"format":"md"`) {
		t.Fatalf("binary %d: %s %s", code, out, errout)
	}
}

func TestHeadlessInvalid(t *testing.T) {
	headlessFixture(t)
	for _, bad := range []string{
		"", "null", "[]", book + `"action":"resolve"}{}`, book + `"action":"resolve","path":null}`,
		book + `"action":"resolve","filePath":"x"}`, book + `"action":"resolve","locator":{"sourcePath":""}}`,
		book + `"action":"resolve","unknown":1}`, book + `"action":"resolve","query":"` + "\xff" + `"}`,
		prefix + `"action":"resolve"}`, book + `"action":"annotations","scope":"all"}`, book + `"action":"annotations"}`,
		book + `"action":"toc"}`, book + `"action":"search","attachmentKey":"MD"}`,
		book + `"action":"read","attachmentKey":"MD","locator":{"kind":"line","startLine":0}}`,
		book + `"action":"read","attachmentKey":"MD","maxChars":499,"locator":{"kind":"line","startLine":1}}`,
		book + `"action":"read","attachmentKey":"MD","locator":{"kind":"page","pageIndex":0}}`,
		book + `"action":"read","attachmentKey":"PDF","locator":{"kind":"page"}}`,
		book + `"action":"read","attachmentKey":"MD","locator":{"kind":"line","startLine":1,"charOffset":0}}`,
		book + `"action":"read","attachmentKey":"PDF","locator":{"kind":"page","pageIndex":14,"charOffset":-1}}`,
		book + `"action":"read","attachmentKey":"PDF","locator":{"kind":"page","pageIndex":14,"charOffset":12}}`,
		book + `"action":"read","attachmentKey":"EP","locator":{"kind":"spine","spineHref":"O/one.xhtml","charOffset":-1}}`,
		book + `"action":"read","attachmentKey":"EP","locator":{"kind":"spine","spineHref":"O/one.xhtml","charOffset":8}}`,
	} {
		callHeadless(t, bad, "INVALID_ARGUMENT")
	}
	callHeadless(t, book+`"action":"toc","attachmentKey":"SCAN"}`, "NOT_FOUND")
	callHeadless(t, book+`"action":"toc","attachmentKey":"MISSING"}`, "SOURCE_UNAVAILABLE")
	t.Setenv("ZOTERO_DATA_DIR", filepath.Join(t.TempDir(), "absent"))
	callHeadless(t, book+`"action":"resolve"}`, "SOURCE_UNAVAILABLE")
}

func TestHeadlessAnnotations(t *testing.T) {
	headlessFixture(t)
	type data struct{ Records []zotero.Record }
	r := requestData[data](t, book+`"action":"annotations","attachmentKey":"PDF"}`).Records
	if len(r) != 1 || r[0].Key != "MARK" || r[0].ParentKey != "BOOK" || r[0].AttachmentKey != "PDF" || r[0].Type != "highlight" || *r[0].Quote != "Quotation" || *r[0].Comment != "Review" || *r[0].PageIndex != 14 || *r[0].PageLabel != "1" || *r[0].Color != "#ffaa00" || r[0].Modified != "2026-01-01" {
		t.Fatalf("attachment records: %+v", r)
	}
	r = requestData[data](t, book+`"action":"annotations","scope":"item"}`).Records
	if len(r) != 2 || r[0].Type != "note" || r[0].Quote != nil || r[0].PageIndex != nil || *r[0].Comment != "Remark" {
		t.Fatalf("item records: %+v", r)
	}
	callHeadless(t, book+`"action":"annotations","attachmentKey":"SCAN"}`, "NOT_FOUND")
}

func TestHeadlessMarkdown(t *testing.T) {
	headlessFixture(t)
	const md = book + `"attachmentKey":"MD",`
	toc := requestData[tocResult](t, md+`"action":"toc"}`).TOC
	if len(toc) != 2 || toc[0].ParentID != nil || *toc[1].ParentID != toc[0].ID || toc[1].Title != "Second" || *toc[1].Locator.StartLine != 3 {
		t.Fatalf("toc: %+v", toc)
	}
	for _, term := range []string{`"terms":["CAFÉ"]`, `"query":"STRASSE"`} {
		hits := requestData[searchResult](t, md+`"action":"search",`+term+"}").Hits
		if len(hits) != 1 || hits[0].Rank != 1 || hits[0].SectionTitle != "First" || *hits[0].StartLine != 2 || *hits[0].EndLine != 2 || hits[0].Quote != "Cafe\u0301 Straße" {
			t.Fatalf("hits: %+v", hits)
		}
	}
	read := requestData[readResult](t, md+`"action":"read","locator":{"kind":"line","startLine":1,"endLine":3}}`)
	if read.Text != "# First\nCafe\u0301 Straße\n## Second ##" || *read.TotalLines != 8 || *read.NextLocator.StartLine != 4 || read.PageIndex != nil || read.Footnotes == nil {
		t.Fatalf("read: %+v", read)
	}
	read = requestData[readResult](t, md+`"action":"read","maxChars":500,"locator":{"kind":"line","startLine":8}}`)
	if !read.Truncated || read.Text != strings.Repeat("读", 500) || read.NextLocator != nil {
		t.Fatal(read)
	}
}

func TestHeadlessEPUB(t *testing.T) {
	headlessFixture(t)
	const ep = book + `"attachmentKey":"EP",`
	toc := requestData[tocResult](t, ep+`"action":"toc"}`).TOC
	for _, entry := range toc {
		if entry.Locator.SpineHref == "" {
			t.Errorf("missing spineHref: %+v", entry)
		}
	}
	if len(toc) != 2 || toc[0].ParentID != nil || toc[1].ParentID == nil || *toc[1].ParentID != toc[0].ID || toc[1].Title != "Details" || *toc[1].Locator.BlockStart != 1 || toc[1].Locator.SpineHref != "O/one.xhtml" {
		t.Fatalf("toc: %+v", toc)
	}
	hits := requestData[searchResult](t, ep+`"action":"search","query":"eureka"}`).Hits
	if len(hits) != 1 || hits[0].SectionTitle != "Opening" || *hits[0].Block != 1 || *hits[0].SpineHref != "O/one.xhtml" {
		t.Fatalf("hits: %+v", hits)
	}
	read := requestData[readResult](t, ep+`"action":"read","locator":{"kind":"spine","spineHref":"O/one.xhtml","blockStart":1,"blockLimit":1}}`)
	if read.Text != "Eureka1" || *read.TotalBlocks != 3 || *read.BlockEnd != 1 || *read.NextLocator.BlockStart != 2 || len(read.Footnotes) != 1 || read.Footnotes[0] != (footnote{"1", "Explanation", true}) {
		t.Fatalf("read: %+v", read)
	}
	loc, _ := json.Marshal(read.NextLocator)
	read = requestData[readResult](t, ep+`"action":"read","locator":`+string(loc)+"}")
	if len(read.Footnotes) != 1 || read.Footnotes[0].Resolved || read.NextLocator != nil {
		t.Fatalf("read: %+v", read)
	}
}

func TestHeadlessPDF(t *testing.T) {
	headlessFixture(t)
	const pdf = book + `"attachmentKey":"PDF",`
	const scan = prefix + `"itemKey":"SCAN","attachmentKey":"SCAN",`
	read := requestData[readResult](t, pdf+`"action":"read","locator":{"kind":"page","pageIndex":14}}`)
	if read.NeedsOCR || read.Text != "Printed text" || *read.TotalPages != 15 || *read.PageIndex != 14 || read.PageLabel == nil || *read.PageLabel != "1" || *read.PageTextSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte("Printed text"))) {
		t.Fatalf("page: %+v", read)
	}
	roman := requestData[readResult](t, pdf+`"action":"read","locator":{"kind":"page","pageIndex":1}}`)
	if roman.NeedsOCR || roman.PageLabel == nil || *roman.PageLabel != "ii" {
		t.Fatalf("roman: %+v", roman)
	}
	toc := requestData[tocResult](t, pdf+`"action":"toc"}`).TOC
	if len(toc) != 15 || *toc[14].Locator.PageIndex != 14 {
		t.Fatalf("toc: %+v", toc)
	}
	hits := requestData[searchResult](t, pdf+`"action":"search","query":"PRINTED"}`).Hits
	if len(hits) != 1 || *hits[0].PageLabel != "1" || *hits[0].PageIndex != 14 || *hits[0].Locator.PageIndex != 14 {
		t.Fatalf("hits: %+v", hits)
	}
	empty := requestData[readResult](t, scan+`"action":"read","locator":{"kind":"page","pageIndex":0}}`)
	if !empty.NeedsOCR || empty.Text != "" || empty.PageLabel != nil {
		t.Fatalf("scan: %+v", empty)
	}
	callHeadless(t, scan+`"action":"search","query":"test"}`, "NEEDS_OCR")
}

func TestHeadlessDenseReads(t *testing.T) {
	dir := headlessFixture(t)
	line := strings.Repeat("0123456789", 15)
	page := strings.TrimSuffix(strings.Repeat(line+"\n", 100), "\n")
	stream := "BT /F1 5 Tf 20 770 Td 7 TL " + strings.Repeat("("+line+") Tj T* ", 100) + "ET"
	block := strings.Repeat("甲📖乙", 8100) + "完"
	for name, data := range map[string][]byte{
		"PDF/book.pdf": samplePDF(13, stream),
		"EP/book.epub": sampleEPUB(t, "<p>"+block+"</p>"),
	} {
		if err := os.WriteFile(filepath.Join(dir, "storage", name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name, key, want string
		start           locator
		after           *locator
	}{
		{"nonfinal page", "PDF", page, locator{Kind: "page", PageIndex: new(13)}, &locator{Kind: "page", PageIndex: new(14)}},
		{"last page", "PDF", page, locator{Kind: "page", PageIndex: new(14)}, nil},
		{"last block", "EP", block, locator{Kind: "spine", SpineHref: "O/one.xhtml", BlockStart: new(0), BlockLimit: new(1)}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := book + `"action":"read","maxChars":12000,"attachmentKey":"` + tc.key + `","locator":`
			loc := &tc.start
			var got strings.Builder
			total := utf8.RuneCountInString(tc.want)
			for offset := 0; offset < total; offset += 12000 {
				raw, err := json.Marshal(loc)
				if err != nil {
					t.Fatal(err)
				}
				read := requestData[readResult](t, request+string(raw)+"}")
				got.WriteString(read.Text)
				if tc.key == "PDF" && (read.PageTextSHA256 == nil || *read.PageTextSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(tc.want)))) {
					t.Fatal("expected full-page hash on every chunk")
				}
				loc = read.NextLocator
				want := tc.after
				split := offset+12000 < total
				if split {
					next := tc.start
					next.CharOffset = new(offset + 12000)
					want = &next
				}
				if read.Truncated != split || !reflect.DeepEqual(loc, want) {
					t.Fatalf("at offset %d: truncated=%t next=%+v, want truncated=%t next=%+v", offset, read.Truncated, loc, split, want)
				}
			}
			if got.String() != tc.want {
				t.Fatalf("reassembled text differs: got %d bytes, want %d", got.Len(), len(tc.want))
			}
		})
	}
}

func TestHeadlessEPUBContinuationFootnotes(t *testing.T) {
	dir := headlessFixture(t)
	chunk := strings.Repeat("读", 500)
	body := "<p>" + chunk + chunk + `<a epub:type="noteref" href="notes.xhtml#n">1</a></p><p>End<a epub:type="noteref" href="notes.xhtml#n2">2</a></p>`
	if err := os.WriteFile(filepath.Join(dir, "storage/EP/book.epub"), sampleEPUB(t, body), 0600); err != nil {
		t.Fatal(err)
	}
	const request = book + `"attachmentKey":"EP","action":"read","maxChars":500,"locator":`
	loc := &locator{Kind: "spine", SpineHref: "O/one.xhtml", BlockStart: new(0)}
	for i, want := range []struct {
		offset *int
		text   string
		notes  []footnote
	}{
		{nil, chunk, []footnote{{"1", "Explanation", true}}},
		{new(500), chunk, []footnote{}},
		{new(1000), "1\nEnd2", []footnote{{"2", "Second note", true}}},
	} {
		if loc == nil || loc.BlockStart == nil || *loc.BlockStart != 0 || !reflect.DeepEqual(loc.CharOffset, want.offset) {
			t.Fatalf("chunk %d: unexpected locator %+v", i, loc)
		}
		raw, err := json.Marshal(loc)
		if err != nil {
			t.Fatal(err)
		}
		read := requestData[readResult](t, request+string(raw)+"}")
		if read.Text != want.text {
			t.Errorf("chunk %d: text=%q, want %q", i, read.Text, want.text)
		}
		if !reflect.DeepEqual(read.Footnotes, want.notes) {
			t.Errorf("chunk %d: footnotes=%+v, want %+v", i, read.Footnotes, want.notes)
		}
		loc = read.NextLocator
	}
	if loc != nil {
		t.Fatalf("unexpected locator after end of spine: %+v", loc)
	}
}

func TestHeadlessEPUBBlockBoundary(t *testing.T) {
	dir := headlessFixture(t)
	body := "<p>" + strings.Repeat("读", 1000) + "</p><p>End</p>"
	if err := os.WriteFile(filepath.Join(dir, "storage/EP/book.epub"), sampleEPUB(t, body), 0600); err != nil {
		t.Fatal(err)
	}
	const request = book + `"attachmentKey":"EP","action":"read","maxChars":500,"locator":`
	raw := callHeadless(t, request+`{"kind":"spine","spineHref":"O/one.xhtml","charOffset":500}}`, "")
	var read readResult
	if err := json.Unmarshal(raw, &read); err != nil {
		t.Fatal(err)
	}
	if !read.Truncated || read.Text != strings.Repeat("读", 500) || read.NextLocator == nil || *read.NextLocator.BlockStart != 1 || bytes.Contains(raw, []byte("charOffset")) {
		t.Fatalf("expected next block without offset: %s", raw)
	}
	callHeadless(t, request+`{"kind":"spine","spineHref":"O/one.xhtml","charOffset":1000}}`, "INVALID_ARGUMENT")
}

func TestFlattenTOCSkipsMissingTargets(t *testing.T) {
	leaf := epub.TOCNode{ID: "leaf", Href: "chapter.xhtml"}
	group := epub.TOCNode{ID: "group", Children: []epub.TOCNode{leaf}}
	root := epub.TOCNode{ID: "root", Href: "intro.xhtml", Children: []epub.TOCNode{group}}
	entries := flattenTOC(documentHeader{}, []epub.TOCNode{root}, func(n epub.TOCNode) locator {
		return locator{Kind: "spine", SpineHref: n.Href}
	}).TOC
	if len(entries) != 2 || entries[1].ID != "leaf" || entries[1].ParentID == nil || *entries[1].ParentID != "root" || entries[1].Level != 2 {
		t.Fatalf("reparented TOC: %+v", entries)
	}
}
