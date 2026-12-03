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

type ChapterContent struct {
	DocID               string            `json:"docId"`
	ChapterHref         string            `json:"chapterHref"`
	SpineIndex          int               `json:"spineIndex"`
	SpineCount          int               `json:"spineCount"`
	Title               string            `json:"title"`
	HTML                string            `json:"html"`
	PrevHref            string            `json:"prevHref,omitempty"`
	NextHref            string            `json:"nextHref,omitempty"`
	Highlights          []store.Highlight `json:"highlights"`
	HighlightsTruncated bool              `json:"highlightsTruncated,omitempty"`
}

type BlockText = store.BlockText
