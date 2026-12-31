package pdf

import (
	"context"
	"strings"

	"github.com/klippa-app/go-pdfium/requests"
)

// PhysicalText bypasses reflow, OCR and UI fallback labels. The returned
// text belongs exclusively to this physical page.
func (c *Cache) PhysicalText(ctx context.Context, filename string, index int) (string, *string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, inst, err := c.get(ctx, filename)
	if err != nil {
		return "", nil, err
	}
	if index < 0 || index >= d.info.PageCount {
		return "", nil, ErrInvalidInput
	}
	page, err := inst.GetPageText(&requests.GetPageText{Page: d.page(index)})
	if err != nil {
		return "", nil, err
	}
	var label *string
	if response, err := inst.FPDF_GetPageLabel(&requests.FPDF_GetPageLabel{Document: d.ref, Page: index}); err == nil && response != nil {
		if s := strings.TrimSpace(response.Label); s != "" {
			label = &s
		}
	}
	return page.Text, label, nil
}
