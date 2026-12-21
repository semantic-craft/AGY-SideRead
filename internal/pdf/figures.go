package pdf

import (
	"math"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/requests"
)

// A crop is useful only if it contributes visual content outside the text
// layer. Ignore rules, full-page scans and shading beneath paragraphs.
func pageFigures(inst pdfium.Pdfium, page requests.Page, meta PageMeta, text []pdfRun) []pdfRun {
	count, err := inst.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: page})
	if err != nil || count == nil {
		return nil
	}
	var groups []pdfRun
	// Bound WASM calls and clustering work on path-heavy vector pages.
	for i := 0; i < min(count.Count, 4096); i++ {
		obj, err := inst.FPDFPage_GetObject(&requests.FPDFPage_GetObject{Page: page, Index: i})
		if err != nil || obj == nil {
			continue
		}
		typ, err := inst.FPDFPageObj_GetType(&requests.FPDFPageObj_GetType{PageObject: obj.PageObject})
		if err != nil || typ == nil || (typ.Type != enums.FPDF_PAGEOBJ_IMAGE && typ.Type != enums.FPDF_PAGEOBJ_PATH) {
			continue
		}
		bounds, err := inst.FPDFPageObj_GetBounds(&requests.FPDFPageObj_GetBounds{PageObject: obj.PageObject})
		if err != nil || bounds == nil {
			continue
		}
		r := pdfRun{kind: "figure", left: float64(bounds.Left), right: float64(bounds.Right), bottom: float64(bounds.Bottom), top: float64(bounds.Top)}
		if !validFigure(r, meta, text) {
			continue
		}
		for j := 0; j < len(groups); {
			g := groups[j]
			if g.right+6 < r.left || r.right+6 < g.left || g.top+6 < r.bottom || r.top+6 < g.bottom {
				j++
				continue
			}
			r.include(g)
			groups[j] = groups[len(groups)-1]
			groups = groups[:len(groups)-1]
			j = 0
		}
		groups = append(groups, r)
	}
	out := groups[:0]
	for _, g := range groups {
		if g.right-g.left >= 28 && g.height() >= 20 && validFigure(g, meta, text) {
			out = append(out, g)
		}
	}
	return out
}

func validFigure(r pdfRun, meta PageMeta, text []pdfRun) bool {
	w, h := r.right-r.left, r.top-r.bottom
	if math.IsNaN(w+h) || math.IsInf(w+h, 0) || r.left < 0 || r.bottom < 0 || r.right > meta.WidthPt || r.top > meta.HeightPt ||
		w < 3 || h < 3 || w*h > .8*meta.WidthPt*meta.HeightPt {
		return false
	}
	for _, l := range text {
		if l.left < r.right && r.left < l.right && l.bottom < r.top && r.bottom < l.top {
			return false
		}
	}
	return true
}
