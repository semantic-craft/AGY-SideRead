package pdf

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/store"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/webassembly"
)

const (
	MaxPDFBytes     = 128 << 20
	coverBudget     = 12 * 1024
	pageAssetBudget = 700 * 1024
	cropAssetBudget = 512 * 1024
	maxTOCNodes     = 480
	maxFallbackTOC  = 120
)

var (
	ErrPathDenied   = errors.New("path outside allowed roots")
	ErrInvalidInput = errors.New("invalid input")
)

type PageMeta struct {
	Index     int     `json:"index"`
	Href      string  `json:"href"`
	PageLabel string  `json:"pageLabel"`
	Title     string  `json:"title"`
	WidthPt   float64 `json:"widthPt"`
	HeightPt  float64 `json:"heightPt"`
}

type BookInfo struct {
	PageCount int
	Pages     []PageMeta
	TOC       []epub.TOCNode
}

type document struct {
	path        string
	stamp       store.SourceStamp
	file        *os.File
	ref         references.FPDF_DOCUMENT
	info        BookInfo
	measures    *Measures
	flowWindows []flowWindow // Most recently used first, guarded by Cache.mu.
}

type Cache struct {
	mu       cacheMutex
	capacity int
	entries  list.List
	closed   bool

	idleTimeout time.Duration
	idle        *time.Timer
	pool        pdfium.Pool
	inst        pdfium.Pdfium
	initErr     error
}

// All PDFium calls, including renders, hold this lock for the entire read.
type cacheMutex struct {
	sync.Mutex
	cache *Cache
}

func (m *cacheMutex) Unlock() {
	c := m.cache
	if c == nil {
		m.Mutex.Unlock()
		return
	}
	if c.idle != nil {
		c.idle.Stop()
		c.idle = nil
	}
	if !c.closed && c.pool != nil && os.Getenv("SIDEREAD_NO_PDF_IDLE_CLOSE") != "1" {
		var timer *time.Timer
		timer = time.AfterFunc(c.idleTimeout, func() {
			m.Lock()
			defer m.Mutex.Unlock()
			// Stop cannot cancel a callback already waiting for the lock.
			if c.idle == timer {
				c.idle = nil
				if os.Getenv("SIDEREAD_NO_PDF_IDLE_CLOSE") != "1" {
					c.release()
				}
			}
		})
		c.idle = timer
	}
	m.Mutex.Unlock()
}

func NewCache(capacity int) *Cache {
	c := &Cache{capacity: max(1, capacity), idleTimeout: 5 * time.Minute}
	c.mu.cache = c
	return c
}

func DocID(absPath string) string {
	hash := sha256.Sum256([]byte(absPath))
	return "pdf:" + hex.EncodeToString(hash[:8])
}

func PageHref(pageIdx int) string {
	return fmt.Sprintf("page:%d", pageIdx+1)
}

func ParsePageHref(href string) (int, bool) {
	numStr, ok := strings.CutPrefix(strings.TrimSpace(href), "page:")
	if !ok || numStr == "" {
		return 0, false
	}
	n, err := strconv.Atoi(numStr)
	if err != nil || n < 1 {
		return 0, false
	}
	return n - 1, true
}

func ResolvePath(raw string) (string, error) {
	return ResolvePathWithRoots(raw, nil)
}

func CheckPathWithRoots(raw string, allowedRoots []string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: expected a .pdf file", ErrInvalidInput)
	}
	expanded, err := expandHome(raw)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if len(allowedRoots) > 0 {
		canonicalRoots := resolveCanonicalRoots(allowedRoots)
		if _, err := resolveWithinRoots(abs, canonicalRoots); err != nil {
			return "", err
		}
	}
	return abs, nil
}

func ResolvePathWithRoots(raw string, allowedRoots []string) (string, error) {
	abs, err := CheckPathWithRoots(raw, allowedRoots)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(abs), ".pdf") {
		return "", fmt.Errorf("%w: expected a .pdf file", ErrInvalidInput)
	}
	stamp, err := store.Stamp(abs)
	if err != nil {
		return "", err
	}
	if stamp.Size <= 0 {
		return "", fmt.Errorf("%w: PDF file is empty", ErrInvalidInput)
	}
	if stamp.Size > MaxPDFBytes {
		return "", fmt.Errorf("%w: PDF file exceeds 128 MB reading limit", ErrInvalidInput)
	}
	return abs, nil
}

func expandHome(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, strings.TrimPrefix(p[1:], "/")), nil
	}
	return p, nil
}

func resolveCanonicalRoots(allowedRoots []string) []string {
	roots := make([]string, 0, len(allowedRoots))
	for _, raw := range allowedRoots {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		expanded, err := expandHome(trimmed)
		if err != nil {
			continue
		}
		abs, err := filepath.Abs(expanded)
		if err != nil {
			continue
		}
		realRoot, err := filepath.EvalSymlinks(abs)
		if err != nil {
			continue
		}
		roots = append(roots, filepath.Clean(realRoot))
	}
	return roots
}

func resolveWithinRoots(absPath string, canonicalRoots []string) (string, error) {
	realTarget, err := filepath.EvalSymlinks(absPath)
	if err == nil {
		realTarget = filepath.Clean(realTarget)
		if pathWithinRoots(realTarget, canonicalRoots) {
			return realTarget, nil
		}
		return "", fmt.Errorf("%w: %s", ErrPathDenied, absPath)
	}
	if errors.Is(err, os.ErrNotExist) {
		if candidate, ok := resolveExistingAncestor(absPath); !ok || !pathWithinRoots(candidate, canonicalRoots) {
			return "", fmt.Errorf("%w: %s", ErrPathDenied, absPath)
		}
	}
	return "", err
}

func resolveExistingAncestor(absPath string) (string, bool) {
	curr := filepath.Clean(absPath)
	var tail []string
	for {
		real, err := filepath.EvalSymlinks(curr)
		if err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, real)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Clean(filepath.Join(parts...)), true
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			return "", false
		}
		tail = append(tail, filepath.Base(curr))
		curr = parent
	}
}

func pathWithinRoots(target string, canonicalRoots []string) bool {
	for _, root := range canonicalRoots {
		rel, err := filepath.Rel(root, target)
		if err != nil {
			continue
		}
		if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return true
		}
	}
	return false
}

func (c *Cache) ensureInstance() (pdfium.Pdfium, error) {
	if c.closed {
		return nil, errors.New("PDF cache is closed")
	}
	if c.inst == nil && c.initErr == nil {
		c.pool, c.initErr = webassembly.Init(webassembly.Config{
			MinIdle:  0,
			MaxIdle:  2,
			MaxTotal: 2,
			Stdout:   io.Discard,
			Stderr:   io.Discard,
		})
		if c.initErr == nil {
			c.inst, c.initErr = c.pool.GetInstance(30 * time.Second)
		}
	}
	if c.initErr != nil {
		return nil, fmt.Errorf("initialize PDF engine: %w", c.initErr)
	}
	return c.inst, nil
}

func (c *Cache) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	c.release()
}

func (c *Cache) release() {
	c.initErr = nil
	for c.entries.Len() > 0 {
		c.evict(c.entries.Back())
	}
	if c.inst != nil {
		_ = c.inst.Close()
		c.inst = nil
	}
	if c.pool != nil {
		_ = c.pool.Close()
		c.pool = nil
	}
}

func (c *Cache) evict(entry *list.Element) {
	doc := c.entries.Remove(entry).(*document)
	if c.inst != nil && doc.ref != "" {
		_, _ = c.inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.ref})
	}
	if doc.file != nil {
		_ = doc.file.Close()
	}
}

func (c *Cache) get(ctx context.Context, filename string) (*document, pdfium.Pdfium, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	abs, err := filepath.Abs(filename)
	if err != nil {
		return nil, nil, err
	}
	abs = filepath.Clean(abs)
	stamp, err := store.Stamp(abs)
	if err != nil {
		return nil, nil, err
	}
	if stamp.Size <= 0 || stamp.Size > MaxPDFBytes {
		return nil, nil, errors.New("PDF file is empty or exceeds 128 MB reading limit")
	}
	inst, err := c.ensureInstance()
	if err != nil {
		return nil, nil, err
	}
	for entry := c.entries.Front(); entry != nil; entry = entry.Next() {
		d := entry.Value.(*document)
		if d.path != abs {
			continue
		}
		if d.stamp == stamp {
			c.entries.MoveToFront(entry)
			return d, inst, nil
		}
		c.evict(entry)
		break
	}

	f, err := os.Open(abs)
	if err != nil {
		return nil, nil, fmt.Errorf("open PDF: %w", err)
	}
	opened, err := inst.OpenDocument(&requests.OpenDocument{
		FileReader:     f,
		FileReaderSize: stamp.Size,
	})
	if err != nil {
		_ = f.Close()
		return nil, nil, fmt.Errorf("parse PDF: %w", err)
	}
	info, err := buildBookInfo(inst, opened.Document)
	if err != nil {
		_, _ = inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: opened.Document})
		_ = f.Close()
		return nil, nil, err
	}
	d := &document{
		path:  abs,
		stamp: stamp,
		file:  f,
		ref:   opened.Document,
		info:  info,
	}
	c.entries.PushFront(d)
	if c.entries.Len() > c.capacity {
		c.evict(c.entries.Back())
	}
	return d, inst, nil
}

func buildBookInfo(inst pdfium.Pdfium, ref references.FPDF_DOCUMENT) (BookInfo, error) {
	pc, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: ref})
	if err != nil {
		return BookInfo{}, fmt.Errorf("read PDF page count: %w", err)
	}
	if pc.PageCount <= 0 {
		return BookInfo{}, errors.New("PDF has no pages")
	}

	pageTitles := make(map[int]string)
	var toc []epub.TOCNode
	if bmResp, err := inst.GetBookmarks(&requests.GetBookmarks{Document: ref}); err == nil && bmResp != nil && len(bmResp.Bookmarks) > 0 {
		nextID := 0
		var convert func([]responses.GetBookmarksBookmark, int) []epub.TOCNode
		convert = func(items []responses.GetBookmarksBookmark, level int) []epub.TOCNode {
			if level > 6 || nextID >= maxTOCNodes {
				return nil
			}
			out := make([]epub.TOCNode, 0, len(items))
			for _, bm := range items {
				if nextID >= maxTOCNodes {
					break
				}
				pageIdx := resolveBookmarkPage(inst, ref, bm, pc.PageCount)
				title := strings.TrimSpace(bm.Title)
				if runes := []rune(title); len(runes) > 240 {
					title = string(runes[:240]) + "…"
				}
				if title == "" {
					if pageIdx >= 0 {
						title = fmt.Sprintf("Page %d", pageIdx+1)
					} else {
						continue
					}
				}
				href := ""
				if pageIdx >= 0 {
					href = PageHref(pageIdx)
					if pageTitles[pageIdx] == "" {
						pageTitles[pageIdx] = title
					}
				}
				node := epub.TOCNode{
					ID:    "toc-" + strconv.Itoa(nextID),
					Title: title,
					Href:  href,
					Level: level,
				}
				nextID++
				if len(bm.Children) > 0 {
					node.Children = convert(bm.Children, level+1)
				}
				if node.Href != "" || len(node.Children) > 0 {
					if node.Href == "" && len(node.Children) > 0 {
						node.Href = node.Children[0].Href
					}
					out = append(out, node)
				}
			}
			return out
		}
		toc = convert(bmResp.Bookmarks, 1)
	}

	pages := make([]PageMeta, pc.PageCount)
	for i := 0; i < pc.PageCount; i++ {
		w, h := 612.0, 792.0
		if sz, err := inst.FPDF_GetPageSizeByIndex(&requests.FPDF_GetPageSizeByIndex{Document: ref, Index: i}); err == nil && sz.Width > 0 && sz.Height > 0 {
			w, h = sz.Width, sz.Height
		}
		label := strconv.Itoa(i + 1)
		if lbl, err := inst.FPDF_GetPageLabel(&requests.FPDF_GetPageLabel{Document: ref, Page: i}); err == nil {
			if trimmed := strings.TrimSpace(lbl.Label); trimmed != "" {
				label = trimmed
			}
		}
		title := pageTitles[i]
		if title == "" {
			title = fmt.Sprintf("Page %d", i+1)
		}
		pages[i] = PageMeta{
			Index:     i,
			Href:      PageHref(i),
			PageLabel: label,
			Title:     title,
			WidthPt:   w,
			HeightPt:  h,
		}
	}

	if len(toc) == 0 {
		toc = fallbackPageTOC(pages)
	}
	return BookInfo{PageCount: pc.PageCount, Pages: pages, TOC: toc}, nil
}

func resolveBookmarkPage(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, bm responses.GetBookmarksBookmark, pageCount int) int {
	if bm.DestInfo != nil && bm.DestInfo.PageIndex >= 0 && bm.DestInfo.PageIndex < pageCount {
		return bm.DestInfo.PageIndex
	}
	if bm.ActionInfo != nil && bm.ActionInfo.DestInfo != nil && bm.ActionInfo.DestInfo.PageIndex >= 0 && bm.ActionInfo.DestInfo.PageIndex < pageCount {
		return bm.ActionInfo.DestInfo.PageIndex
	}
	if bm.Reference != "" {
		if act, err := inst.FPDFBookmark_GetAction(&requests.FPDFBookmark_GetAction{Bookmark: bm.Reference}); err == nil && act.Action != nil {
			if dst, err := inst.FPDFAction_GetDest(&requests.FPDFAction_GetDest{Document: doc, Action: *act.Action}); err == nil && dst.Dest != nil {
				if pg, err := inst.FPDFDest_GetDestPageIndex(&requests.FPDFDest_GetDestPageIndex{Document: doc, Dest: *dst.Dest}); err == nil && pg.Index >= 0 && pg.Index < pageCount {
					return pg.Index
				}
			}
		}
	}
	return -1
}

func fallbackPageTOC(pages []PageMeta) []epub.TOCNode {
	n := len(pages)
	if n <= maxFallbackTOC {
		toc := make([]epub.TOCNode, n)
		for i, p := range pages {
			toc[i] = epub.TOCNode{
				ID:    "toc-" + strconv.Itoa(i),
				Title: fmt.Sprintf("Page %d", i+1),
				Href:  p.Href,
				Level: 1,
			}
		}
		return toc
	}
	step := (n + maxFallbackTOC - 1) / maxFallbackTOC
	toc := make([]epub.TOCNode, 0, maxFallbackTOC+1)
	for i := 0; i < n; i += step {
		toc = append(toc, epub.TOCNode{
			ID:    "toc-" + strconv.Itoa(len(toc)),
			Title: fmt.Sprintf("Page %d", i+1),
			Href:  pages[i].Href,
			Level: 1,
		})
	}
	if last := pages[n-1]; len(toc) == 0 || toc[len(toc)-1].Href != last.Href {
		toc = append(toc, epub.TOCNode{
			ID:    "toc-" + strconv.Itoa(len(toc)),
			Title: fmt.Sprintf("Page %d", n),
			Href:  last.Href,
			Level: 1,
		})
	}
	return toc
}

func (c *Cache) Info(ctx context.Context, filename string) (BookInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, _, err := c.get(ctx, filename)
	if err != nil {
		return BookInfo{}, err
	}
	return d.info, nil
}

func resolvePageIndex(pageCount int, href string, index *int) (int, error) {
	pageIdx := 0
	if index != nil {
		pageIdx = *index
	}
	if strings.TrimSpace(href) != "" {
		parsed, ok := ParsePageHref(href)
		if !ok {
			return 0, fmt.Errorf("%w: invalid PDF page href %q", ErrInvalidInput, href)
		}
		pageIdx = parsed
	}
	if pageIdx < 0 || pageIdx >= pageCount {
		return 0, fmt.Errorf("%w: page is outside the PDF document", ErrInvalidInput)
	}
	return pageIdx, nil
}

func (c *Cache) Chapter(ctx context.Context, filename, docID, href string, index *int) (epub.ChapterContent, []epub.BlockText, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, inst, err := c.get(ctx, filename)
	if err != nil {
		return epub.ChapterContent{}, nil, err
	}
	pageIdx, err := resolvePageIndex(d.info.PageCount, href, index)
	if err != nil {
		return epub.ChapterContent{}, nil, err
	}
	meta := d.info.Pages[pageIdx]
	flowHTML, layout, blocks, err := d.extractPageContent(ctx, c, inst, meta, true)
	if err != nil {
		return epub.ChapterContent{}, nil, err
	}
	ch := epub.ChapterContent{
		DocID:       docID,
		ChapterHref: meta.Href,
		SpineIndex:  pageIdx,
		SpineCount:  d.info.PageCount,
		Title:       meta.Title,
		HTML:        flowHTML,
		PDFPage:     layout,
		Highlights:  []store.Highlight{},
	}
	if pageIdx > 0 {
		ch.PrevHref = d.info.Pages[pageIdx-1].Href
	}
	if pageIdx+1 < d.info.PageCount {
		ch.NextHref = d.info.Pages[pageIdx+1].Href
	}
	return ch, blocks, nil
}

func (c *Cache) IndexPage(ctx context.Context, filename string, pageIdx int) (store.IndexedChapter, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, inst, err := c.get(ctx, filename)
	if err != nil {
		return store.IndexedChapter{}, err
	}
	if pageIdx < 0 || pageIdx >= d.info.PageCount {
		return store.IndexedChapter{}, fmt.Errorf("%w: page is outside the PDF document", ErrInvalidInput)
	}
	meta := d.info.Pages[pageIdx]
	_, _, blocks, err := d.extractPageContent(ctx, c, inst, meta, false)
	if err != nil {
		return store.IndexedChapter{}, err
	}
	return store.IndexedChapter{
		Href:   meta.Href,
		Title:  meta.Title,
		Blocks: blocks,
	}, nil
}

// Measures are shared by chapter reads and indexing. Cache.mu serializes
// the first sampling pass and invalidates it with the document's stamp.
type Measures struct {
	bodySize  float64
	furniture map[string]bool
}

func (d *document) page(index int) requests.Page {
	return requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: index}}
}

func (d *document) measure(ctx context.Context, inst pdfium.Pdfium) error {
	if d.measures != nil {
		return nil
	}
	n := min(24, len(d.info.Pages))
	sizes := map[int]int{}
	counts := map[string]int{}
	sampled := 0
	for i := 0; i < n; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		index := i * (len(d.info.Pages) - 1) / max(1, n-1)
		meta := d.info.Pages[index]
		// Rects need only one font query per run for the sampling pass.
		page, err := inst.GetPageTextStructured(&requests.GetPageTextStructured{
			Page: d.page(index), Mode: requests.GetPageTextStructuredModeRects, CollectFontInformation: true,
		})
		if err != nil {
			continue
		}
		seen := map[string]bool{}
		lines := coalesceLines(collectRuns(page))
		if len(lines) > 0 {
			sampled++
		}
		for _, line := range lines {
			key := edgeKey(line, meta)
			if key != "" && !seen[key] {
				seen[key] = true
				counts[key]++
			}
			size := int(math.Round(line.size() * 2))
			if size > 0 && size <= 400 {
				weight := min(120, len([]rune(line.text)))
				if key == "" {
					weight *= 3
				}
				sizes[size] += weight
			}
		}
	}
	m := &Measures{bodySize: 12, furniture: map[string]bool{}}
	best := 0
	for size, weight := range sizes {
		if weight > best || (weight == best && float64(size)/2 < m.bodySize) {
			best = weight
			m.bodySize = float64(size) / 2
		}
	}
	for key, count := range counts {
		if count >= 2 && count*3 >= sampled {
			m.furniture[key] = true
		}
	}
	d.measures = m
	return nil
}

func (d *document) extractPageContent(ctx context.Context, c *Cache, inst pdfium.Pdfium, meta PageMeta, needLayout bool) (string, *epub.PDFPageLayout, []epub.BlockText, error) {
	flowPage := d.darklinePage(ctx, meta.Index)
	if flowPage != nil && !flowPage.fixed && (!needLayout || !flowPage.straddled) {
		flow, layout, blocks := flowPage.content(meta, d.info.PageCount)
		// Flow owns the text and stable IDs. Only the reader needs physical glyphs.
		if needLayout {
			chars, err := inst.GetPageTextStructured(&requests.GetPageTextStructured{
				Page: d.page(meta.Index), Mode: requests.GetPageTextStructuredModeChars, CollectFontInformation: true,
			})
			if err == nil {
				_, rows := pageTextRuns(chars, true)
				attachSelectionGeometry(flow, layout, rows, meta)
			}
		}
		return flow, layout, blocks, nil
	}
	if err := ctx.Err(); err != nil {
		return "", nil, nil, err
	}
	if err := d.measure(ctx, inst); err != nil {
		return "", nil, nil, err
	}
	page := d.page(meta.Index)
	structured, err := inst.GetPageTextStructured(&requests.GetPageTextStructured{
		Page: page, Mode: requests.GetPageTextStructuredModeChars, CollectFontInformation: true,
	})
	if err != nil {
		return "", nil, nil, fmt.Errorf("extract PDF page %d text: %w", meta.Index+1, err)
	}
	runs, rows := pageTextRuns(structured, needLayout)
	lines := coalesceLines(runs)
	var ocrUnavailable bool
	if len(lines) == 0 && c != nil {
		if cnt, cntErr := inst.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: page}); cntErr == nil && cnt != nil && cnt.Count > 0 {
			ocrRuns, ocrErr := c.ExtractOCRRuns(ctx, d.path, d.stamp, meta, func() (image.Image, error) {
				rendered, renderErr := inst.RenderPageInDPI(&requests.RenderPageInDPI{Page: page, DPI: 180})
				if renderErr != nil {
					return nil, renderErr
				}
				defer rendered.Cleanup()
				src := rendered.Result.Image
				b := src.Bounds()
				dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
				draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
				return dst, nil
			})
			if ocrErr == nil && len(ocrRuns) > 0 {
				lines = coalesceLines(ocrRuns)
			}
			ocrUnavailable = len(lines) == 0
		}
	}
	figures := pageFigures(inst, page, meta, lines)
	paras := structurePage(lines, figures, meta, d.measures, d.info.TOC)
	if flowPage != nil && !flowPage.fixed {
		// Preserve Darkline's unified cross-page prose for flow HTML and FTS blocks,
		// while giving Original Page Mode strictly this physical page's text and geometry.
		// When an entire page is a continuation of the previous page (0 owned Darkline blocks),
		// render this page's physical prose in Flow HTML so the reader never lands on a blank page,
		// while keeping returned FTS blocks empty so full-book search does not double-index.
		flow, _, blocks := flowPage.content(meta, d.info.PageCount)
		physFlow, physLayout, _ := buildPageContent(paras, meta)
		if len(blocks) == 0 && len(physLayout.Blocks) > 0 {
			flow = physFlow
		}
		physLayout = fitPhysicalLayout(flow, physLayout)
		attachSelectionGeometry(flow, physLayout, rows, meta)
		return flow, physLayout, blocks, nil
	}
	flow, layout, blocks := buildPageContent(paras, meta)
	layout.OCRUnavailable = ocrUnavailable
	if flowPage != nil {
		flow = flowPage.linkFixedNotes(flow, layout)
	}
	attachSelectionGeometry(flow, layout, rows, meta)
	return flow, layout, blocks, nil
}
