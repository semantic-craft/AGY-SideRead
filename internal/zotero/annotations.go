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
	PageIndex int          `json:"pageIndex"`
	Rects     [][]float64  `json:"rects"`
	Paths     [][][]float64 `json:"paths"`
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
		minX, minY := math.Inf(1), math.Inf(1)
		maxX, maxY := math.Inf(-1), math.Inf(-1)
		hasPoint := false
		for _, stroke := range pos.Paths {
			for i := 0; i+1 < len(stroke); i += 2 {
				for _, pt := range stroke {
					if len(pt) >= 2 && !math.IsNaN(pt[0]) && !math.IsNaN(pt[1]) && !math.IsInf(pt[0], 0) && !math.IsInf(pt[1], 0) {
						minX, maxX = min(minX, pt[0]), max(maxX, pt[0])
						minY, maxY = min(minY, pt[1]), max(maxY, pt[1])
						hasPoint = true
					}
				}
				break
			}
		}
		if hasPoint && maxX >= minX && maxY >= minY {
			rects = append(rects, [4]float64{minX, minY, maxX, maxY})
		}
	}
	return pageIndex, rects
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
