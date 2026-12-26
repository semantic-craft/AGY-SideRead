package epub

import "agy-sideread/internal/store"

type TOCNode struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Href     string    `json:"href"`
	Fragment string    `json:"fragment,omitempty"`
	Level    int       `json:"level"`
	Children []TOCNode `json:"children,omitempty"`
}

type PDFTextLine struct {
	// Ends gives each Unicode scalar's right edge in ten-thousandths of the line width.
	Ends []uint16   `json:"ends,omitempty"`
	Text string     `json:"text"`
	Rect [4]float64 `json:"rect"`
}

type PDFTextBlock struct {
	// Lines include any joiners, so their concatenation has the same offsets as Text.
	Lines   []PDFTextLine `json:"lines,omitempty"`
	BlockID string        `json:"blockId"`
	Text    string        `json:"text"`
	Rect    [4]float64    `json:"rect"`
}

type PDFPageLayout struct {
	PageIndex int            `json:"pageIndex"`
	PageLabel string         `json:"pageLabel"`
	WidthPt   float64        `json:"widthPt"`
	HeightPt  float64        `json:"heightPt"`
	AssetHref string         `json:"assetHref"`
	Blocks    []PDFTextBlock `json:"blocks"`

	OCRUnavailable bool `json:"-"` // No usable text on an OCR candidate page.
}

type ChapterContent struct {
	DocID               string              `json:"docId"`
	ChapterHref         string              `json:"chapterHref"`
	SpineIndex          int                 `json:"spineIndex"`
	SpineCount          int                 `json:"spineCount"`
	Title               string              `json:"title"`
	HTML                string              `json:"html"`
	PrevHref            string              `json:"prevHref,omitempty"`
	NextHref            string              `json:"nextHref,omitempty"`
	PDFPage             *PDFPageLayout      `json:"pdfPage,omitempty"`
	Highlights          []store.Highlight   `json:"highlights"`
	HighlightsTruncated bool                `json:"highlightsTruncated,omitempty"`
	Cards               []store.ReadingCard `json:"cards,omitempty"`
	CardsTruncated      bool                `json:"cardsTruncated,omitempty"`
}

type BlockText = store.BlockText
