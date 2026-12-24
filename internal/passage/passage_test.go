package passage

import (
	"fmt"
	"strings"
	"testing"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/pdf"
)

func blocks(text ...string) []epub.PDFTextBlock {
	out := make([]epub.PDFTextBlock, len(text))
	for i, s := range text {
		out[i] = epub.PDFTextBlock{BlockID: fmt.Sprintf("b%d", i), Text: s}
	}
	return out
}

func TestCiteEnclosingArticle(t *testing.T) {
	info := pdf.BookInfo{
		Pages: []pdf.PageMeta{{}, {}, {PageLabel: "xiv"}, {PageLabel: "4"}},
		TOC: []epub.TOCNode{
			{Title: "前言", Href: "page:1"},
			{Title: "试论选择", Href: "page:2", Children: []epub.TOCNode{{Title: "第二节", Href: "page:3"}}},
			{Title: "后记", Href: "page:4"},
		},
	}
	read := func(href string) []epub.PDFTextBlock {
		switch href {
		case "page:2":
			return blocks("试论", "选择", "On Selection", "安·李（Anne Li）", "伊·钟（Yi Zhong）徐明译", "编者按")
		case "page:3":
			return blocks("第二节", "下文所述……", "另·一人（Some One）")
		case "page:4":
			return blocks("后记", "王五 译")
		default:
			t.Fatalf("unexpected opening %q", href)
			return nil
		}
	}
	want := Citation{Page: 3, PrintedPage: "xiv", Author: "安·李、伊·钟", Article: "试论选择"}
	if got := cite(info, 3, read); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// Neither a physical fallback label nor the previous article's byline
	// should leak past the next sibling bookmark.
	if got := cite(info, 4, read); got != (Citation{Page: 4}) {
		t.Errorf("fabricated metadata %+v", got)
	}
	if got := cite(info, 5, read); got != (Citation{}) {
		t.Errorf("out-of-range page %+v", got)
	}
	info.TOC = append(info.TOC, epub.TOCNode{Title: "另一篇", Href: "page:2"})
	if got := cite(info, 3, read); got.Author != "" || got.Article != "" {
		t.Errorf("ambiguous article %+v", got)
	}
}

func TestByline(t *testing.T) {
	for _, tc := range []struct {
		text []string
		want string
	}{
		{[]string{"访谈", "访谈", "Interview", "安·李（Anne Li）伊·钟（Yi Zhong） 徐明译"}, "安·李、伊·钟"},
		{[]string{"访谈", "作者：张三、李四"}, "张三、李四"},
		{[]string{"访谈", "By Anne Li"}, "Anne Li"},
		{[]string{"访谈", "By comparing this with that."}, ""},
		{[]string{"访谈", "安·李（Anne Li）提出了一种看法。"}, ""},
		{[]string{"访谈", "安·李（Anne Li）译"}, ""},
		{[]string{"访谈", "译者：安·李（Anne Li）"}, ""},
		{[]string{"访谈", "编者按", "安·李（Anne Li）"}, ""},
		{[]string{"其他标题", "作者：张三"}, ""},
	} {
		if got := byline("访谈", blocks(tc.text...)); got != tc.want {
			t.Errorf("%v got %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestLocateUsesReaderText(t *testing.T) {
	ch := epub.ChapterContent{PDFPage: &epub.PDFPageLayout{Blocks: blocks("讨论创作与创作。", "他 挑选\n图像作为起点。")}}
	id, quote := Locate(ch, "讨论创作与创作。他挑选图像作为起点。", []string{"挑选", "创作"})
	if id != "b1" || quote != ch.PDFPage.Blocks[1].Text {
		t.Fatalf("unexpected match %q %q", id, quote)
	}
	if id, quote := Locate(ch, "挑选图像", nil); id != "b1" || quote != "挑选\n图像" {
		t.Errorf("split index chunk %q %q", id, quote)
	}
	long := strings.Repeat("未", 500) + "文 字\nSearch"
	ch.PDFPage.Blocks = blocks(long)
	_, quote = Locate(ch, compact(long), []string{"search"})
	if !strings.HasSuffix(quote, "文 字\nSearch") || !strings.Contains(long, quote) || len([]rune(compact(quote))) != 360 {
		t.Errorf("bad clipping %q", quote)
	}
}

func TestLocateRejectsUnverifiedOrAmbiguousQuotes(t *testing.T) {
	for _, tc := range []struct {
		local   []string
		indexed string
	}{
		{nil, "空页"},
		{[]string{"原句"}, " \n"},
		{[]string{"新版文本"}, "旧版文字"},
		{[]string{"标题", "新版文本"}, "标题 旧版文字"},
		{[]string{"甲 乙", "甲乙"}, "甲乙"},
		{[]string{"甲乙甲乙"}, "甲乙"},
		{[]string{strings.Repeat("长", 400), strings.Repeat("长", 400)}, strings.Repeat("长", 400)},
	} {
		ch := epub.ChapterContent{PDFPage: &epub.PDFPageLayout{Blocks: blocks(tc.local...)}}
		if id, quote := Locate(ch, tc.indexed, []string{"旧版"}); id != "" || quote != "" {
			t.Errorf("unexpected match %q %q", id, quote)
		}
	}
}

func TestCheckSavedExcerpts(t *testing.T) {
	ch := epub.ChapterContent{PDFPage: &epub.PDFPageLayout{Blocks: blocks("甲乙 丙", "丁甲")}}
	if !ContainsAll(ch, []string{"乙丙", "丙\n丁"}) {
		t.Fatal("reflow broke selection")
	}
	for _, q := range [][]string{nil, {"甲"}, {"乙丙", "新版"}, {" "}} {
		if ContainsAll(ch, q) {
			t.Fatal("attributed uncertain excerpts", q)
		}
	}
}
