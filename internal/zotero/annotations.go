package zotero

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
)

type AnnotationItem struct {
	ItemID        int64        `json:"itemId"`
	Key           string       `json:"key"`
	AttachmentKey string       `json:"attachmentKey"`
	Type          int          `json:"type"`
	Text          string       `json:"text,omitempty"`
	Comment       string       `json:"comment,omitempty"`
	RawColor      string       `json:"rawColor,omitempty"`
	Color         string       `json:"color"`
	PageLabel     string       `json:"pageLabel,omitempty"`
	SortIndex     string       `json:"sortIndex,omitempty"`
	PageIndex     int          `json:"pageIndex"`
	Rects         [][4]float64 `json:"rects,omitempty"`
}

func MapAnnotationColor(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "#ffd400", "#f19837":
		return "amber"
	case "#5fb236":
		return "sage"
	case "#2ea8e5":
		return "sky"
	case "#ff6666", "#e56eee", "#a28ae5":
		return "rose"
	default:
		return "amber"
	}
}

type zoteroPosition struct {
	PageIndex int             `json:"pageIndex"`
	Rects     [][]float64     `json:"rects"`
	Paths     json.RawMessage `json:"paths"`
}

func parsePosition(raw string) (int, [][4]float64) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	var pos zoteroPosition
	if err := json.Unmarshal([]byte(raw), &pos); err != nil {
		return 0, nil
	}
	pageIndex := max(0, pos.PageIndex)
	var rects [][4]float64
	for _, r := range pos.Rects {
		if len(r) < 4 {
			continue
		}
		valid := true
		for _, v := range r[:4] {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				valid = false
				break
			}
		}
		if valid {
			rects = append(rects, [4]float64{r[0], r[1], r[2], r[3]})
		}
	}
	if len(rects) == 0 && len(pos.Paths) > 0 {
		if bounds, ok := parsePathsBounds(pos.Paths); ok {
			rects = append(rects, bounds)
		}
	}
	return pageIndex, rects
}

func parsePathsBounds(raw json.RawMessage) ([4]float64, bool) {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	hasPoint := false
	addPoint := func(x, y float64) {
		if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
			return
		}
		minX, maxX = min(minX, x), max(maxX, x)
		minY, maxY = min(minY, y), max(maxY, y)
		hasPoint = true
	}

	var paths2D [][]float64
	if err := json.Unmarshal(raw, &paths2D); err == nil {
		for _, stroke := range paths2D {
			for j := 0; j+1 < len(stroke); j += 2 {
				addPoint(stroke[j], stroke[j+1])
			}
		}
	} else {
		var paths3D [][][]float64
		if err := json.Unmarshal(raw, &paths3D); err == nil {
			for _, stroke := range paths3D {
				for _, pt := range stroke {
					if len(pt) >= 2 {
						addPoint(pt[0], pt[1])
					}
				}
			}
		}
	}
	if !hasPoint || maxX < minX || maxY < minY {
		return [4]float64{}, false
	}
	return [4]float64{minX, minY, maxX, maxY}, true
}

const annotationsQuery = `
SELECT ann.itemID, ia.key, COALESCE(ann.type,0), COALESCE(ann.text,''), COALESCE(ann.comment,''),
	COALESCE(ann.color,''), COALESCE(ann.pageLabel,''), COALESCE(ann.sortIndex,''), COALESCE(ann.position,'')
FROM itemAnnotations ann
JOIN items ia ON ia.itemID=ann.itemID
JOIN items att ON att.itemID=ann.parentItemID
WHERE att.key=?
	AND NOT EXISTS(SELECT 1 FROM deletedItems d WHERE d.itemID IN (ann.itemID,att.itemID))
ORDER BY COALESCE(ann.sortIndex,''), ia.key, ann.itemID`

func readAnnotations(ctx context.Context, db *sql.DB, attachmentKey string) ([]AnnotationItem, error) {
	var hasTable bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='itemAnnotations')`).Scan(&hasTable); err != nil {
		return nil, err
	}
	if !hasTable {
		return []AnnotationItem{}, nil
	}
	rows, err := db.QueryContext(ctx, annotationsQuery, attachmentKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []AnnotationItem{}
	for rows.Next() {
		var a AnnotationItem
		var posRaw string
		if err := rows.Scan(&a.ItemID, &a.Key, &a.Type, &a.Text, &a.Comment, &a.RawColor, &a.PageLabel, &a.SortIndex, &posRaw); err != nil {
			return nil, err
		}
		a.AttachmentKey = attachmentKey
		a.Color = MapAnnotationColor(a.RawColor)
		a.PageIndex, a.Rects = parsePosition(posRaw)
		items = append(items, a)
	}
	return items, rows.Err()
}
