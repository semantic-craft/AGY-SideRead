package zotero

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

type BookItem struct {
	DocID         string   `json:"docId"`
	Kind          string   `json:"kind"`
	AttachmentKey string   `json:"attachmentKey,omitempty"`
	ParentItemKey string   `json:"parentItemKey,omitempty"`
	Title         string   `json:"title"`
	Authors       string   `json:"authors,omitempty"`
	EditionLabel  string   `json:"editionLabel,omitempty"`
	Language      string   `json:"language,omitempty"`
	CollectionIDs []string `json:"collectionKeys,omitempty"`
	FilePath      string   `json:"filePath,omitempty"`
	CoverDataURI  string   `json:"coverDataUri,omitempty"`
	HasProgress   bool     `json:"hasProgress"`
	ProgressPct   float64  `json:"progressPct"`
	LastOpenedAt  int64    `json:"lastOpenedAt,omitempty"`
	SourcePath    string   `json:"-"`
}

func (b BookItem) ItemKey() string {
	if b.ParentItemKey != "" {
		return b.ParentItemKey
	}
	return b.AttachmentKey
}

type CollectionNode struct {
	Key       string           `json:"key"`
	Name      string           `json:"name"`
	EPUBCount int              `json:"epubCount"`
	Children  []CollectionNode `json:"children,omitempty"`
}

type Catalog struct {
	Books       []BookItem
	Collections []CollectionNode
	attachments map[string]int
	parents     map[string]int
}

func (c *Catalog) Lookup(key string) (BookItem, bool) {
	attachment, canonical := strings.CutPrefix(key, "zotero:")
	if index, ok := c.attachments[attachment]; ok {
		return c.Books[index], true
	}
	if !canonical {
		if index, ok := c.parents[key]; ok {
			return c.Books[index], true
		}
	}
	return BookItem{}, false
}

type bookRow struct {
	BookItem
	attachmentID, parentID int64
}

type collectionRow struct {
	CollectionNode
	parentID int64
}

const booksQuery = `
SELECT a.itemID, COALESCE(p.itemID,0), a.key, COALESCE(p.key,''), COALESCE(att.contentType,''), COALESCE(att.path,''),
	COALESCE((SELECT v.value FROM itemData d JOIN fields f USING(fieldID) JOIN itemDataValues v USING(valueID)
		WHERE f.fieldName='title' AND d.itemID IN (p.itemID,a.itemID)
		ORDER BY d.itemID=a.itemID LIMIT 1),''),
	COALESCE((SELECT v.value FROM itemData d JOIN fields f USING(fieldID) JOIN itemDataValues v USING(valueID)
		WHERE f.fieldName='language' AND d.itemID IN (p.itemID,a.itemID)
		ORDER BY d.itemID=a.itemID DESC LIMIT 1),''),
	COALESCE((SELECT group_concat(name, ', ') FROM (
		SELECT trim(COALESCE(c.firstName,'') || ' ' || COALESCE(c.lastName,'')) AS name
		FROM itemCreators ic JOIN creators c USING(creatorID) JOIN creatorTypes ct USING(creatorTypeID)
		WHERE ic.itemID=COALESCE(p.itemID,a.itemID) AND ct.creatorType IN ('author','bookAuthor')
		ORDER BY ic.orderIndex
	) WHERE name<>''),'')
FROM itemAttachments att JOIN items a ON a.itemID=att.itemID
LEFT JOIN items p ON p.itemID=att.parentItemID
WHERE (att.contentType IN ('application/epub+zip','application/pdf')
	OR lower(COALESCE(att.path,'')) LIKE '%.epub'
	OR lower(COALESCE(att.path,'')) LIKE '%.pdf')
	AND NOT EXISTS(SELECT 1 FROM deletedItems d WHERE d.itemID IN (a.itemID,p.itemID))
ORDER BY a.key, a.itemID`

func isPDF(contentType, path string) bool {
	return strings.EqualFold(contentType, "application/pdf") || strings.HasSuffix(strings.ToLower(path), ".pdf")
}

func readBooks(ctx context.Context, db *sql.DB, dir string) ([]bookRow, error) {
	rows, err := db.QueryContext(ctx, booksQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	books := []bookRow{}
	var linkedDir *string
	for rows.Next() {
		var b bookRow
		var contentType, attachedPath string
		if err := rows.Scan(&b.attachmentID, &b.parentID, &b.AttachmentKey, &b.ParentItemKey, &contentType, &attachedPath,
			&b.Title, &b.Language, &b.Authors); err != nil {
			return nil, err
		}
		if linkedDir == nil && strings.HasPrefix(attachedPath, "attachments:") {
			base := linkedBase(dir)
			linkedDir = &base
		}
		kind := "epub"
		if isPDF(contentType, attachedPath) {
			kind = "pdf"
		}
		b.DocID, b.Kind = "zotero:"+b.AttachmentKey, kind
		b.SourcePath = attachmentPath(dir, b.AttachmentKey, attachedPath, linkedDir)
		if attachedPath != "" {
			attachedPath = strings.TrimPrefix(strings.TrimPrefix(attachedPath, "storage:"), "attachments:")
			b.FilePath = filepath.Base(attachedPath)
			if b.SourcePath != "" {
				b.FilePath = filepath.Base(b.SourcePath)
			}
		}
		if strings.TrimSpace(b.Title) == "" {
			b.Title = cleanFilename(b.FilePath)
			if b.Title == "" {
				b.Title = b.AttachmentKey
			}
		}
		books = append(books, b)
	}
	return books, rows.Err()
}

func attachmentPath(dir, key, raw string, linkedDir *string) string {
	if leaf, ok := strings.CutPrefix(raw, "storage:"); ok {
		if filepath.IsLocal(leaf) && filepath.Base(key) == key && filepath.IsLocal(key) {
			return filepath.Join(dir, "storage", key, leaf)
		}
		return ""
	}
	if leaf, ok := strings.CutPrefix(raw, "attachments:"); ok {
		if linkedDir != nil && *linkedDir != "" && filepath.IsLocal(leaf) {
			return filepath.Join(*linkedDir, leaf)
		}
		return ""
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	if u, err := url.Parse(raw); err == nil && u.Scheme == "file" && (u.Host == "" || u.Host == "localhost") && filepath.IsAbs(u.Path) {
		return filepath.Clean(u.Path)
	}
	if filepath.IsLocal(raw) {
		return filepath.Join(dir, raw)
	}
	return ""
}

func linkedBase(dir string) string {
	if base := os.Getenv("AGY_SIDEREAD_ZOTERO_LINKED_DIR"); filepath.IsAbs(base) {
		return base
	}
	if base := readLinkedBase(filepath.Join(dir, "prefs.js")); base != "" {
		return base
	}
	config, _ := os.UserConfigDir()
	home, _ := os.UserHomeDir()
	var base string
	for _, root := range []string{filepath.Join(config, "Zotero", "Zotero"), filepath.Join(home, ".zotero", "zotero")} {
		profiles, _ := filepath.Glob(filepath.Join(root, "Profiles", "*", "prefs.js"))
		legacy, _ := filepath.Glob(filepath.Join(root, "*.default*", "prefs.js"))
		for _, profile := range append(profiles, legacy...) {
			if path := readLinkedBase(profile); path != "" {
				if base != "" && path != base {
					return ""
				}
				base = path
			}
		}
	}
	return base
}

func readLinkedBase(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		value, ok := strings.CutPrefix(strings.TrimSpace(lines.Text()), `user_pref("extensions.zotero.baseAttachmentPath",`)
		if !ok {
			continue
		}
		var base string
		value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), ");"))
		if json.Unmarshal([]byte(value), &base) == nil && filepath.IsAbs(base) {
			return base
		}
	}
	return ""
}

func cleanFilename(name string) string {
	name = strings.TrimSuffix(name, filepath.Ext(name))
	return strings.Join(strings.Fields(strings.ReplaceAll(name, "_", " ")), " ")
}

func languageEdition(hint string) string {
	lower := strings.ToLower(hint)
	switch {
	case strings.Contains(lower, "中文版"), strings.Contains(lower, "中译"), strings.Contains(lower, "chinese"):
		return "中文版"
	case strings.Contains(lower, "英文"), strings.Contains(lower, "english"), strings.Contains(lower, "original"):
		return "英文原版"
	case strings.ContainsFunc(hint, func(r rune) bool { return unicode.Is(unicode.Han, r) }):
		return "中文版"
	default:
		return ""
	}
}

func formatLabel(kind string) string {
	if kind == "pdf" {
		return "PDF"
	}
	return "EPUB"
}

func assignEditionLabels(books []bookRow) {
	groups := map[int64][]int{}
	for i, book := range books {
		if book.parentID != 0 {
			groups[book.parentID] = append(groups[book.parentID], i)
		}
	}
	for _, indexes := range groups {
		if len(indexes) < 2 {
			continue
		}
		kindCounts := map[string]int{}
		for _, i := range indexes {
			kindCounts[books[i].Kind]++
		}
		mixedFormats := len(kindCounts) > 1

		if !mixedFormats {
			counts := map[string]int{}
			for _, i := range indexes {
				b := &books[i]
				hint := cleanFilename(b.FilePath)
				label := languageEdition(hint)
				if label == "" {
					label = hint
				}
				if label == "" {
					label = b.AttachmentKey
				}
				b.EditionLabel = label
				counts[label]++
			}
			names := map[string]int{}
			for _, i := range indexes {
				b := &books[i]
				if counts[b.EditionLabel] > 1 {
					b.EditionLabel = cleanFilename(b.FilePath)
				}
				names[b.EditionLabel]++
			}
			for _, i := range indexes {
				b := &books[i]
				if b.EditionLabel == "" || names[b.EditionLabel] > 1 {
					b.EditionLabel = strings.TrimSpace(b.EditionLabel + " " + b.AttachmentKey)
				}
			}
			continue
		}

		langs := make([]string, len(indexes))
		sameLang := true
		for pos, i := range indexes {
			langs[pos] = languageEdition(cleanFilename(books[i].FilePath))
			if pos > 0 && langs[pos] != langs[0] {
				sameLang = false
			}
		}

		counts := map[string]int{}
		for pos, i := range indexes {
			b := &books[i]
			fmtTag := formatLabel(b.Kind)
			label := fmtTag
			if !sameLang && langs[pos] != "" {
				label = langs[pos] + " " + fmtTag
			} else if kindCounts[b.Kind] > 1 && langs[pos] != "" {
				label = langs[pos] + " " + fmtTag
			}
			b.EditionLabel = label
			counts[label]++
		}
		names := map[string]int{}
		for _, i := range indexes {
			b := &books[i]
			if counts[b.EditionLabel] > 1 {
				hint := cleanFilename(b.FilePath)
				if hint != "" {
					b.EditionLabel = hint + " (" + formatLabel(b.Kind) + ")"
				}
			}
			names[b.EditionLabel]++
		}
		for _, i := range indexes {
			b := &books[i]
			if b.EditionLabel == "" || names[b.EditionLabel] > 1 {
				b.EditionLabel = strings.TrimSpace(b.EditionLabel + " " + b.AttachmentKey)
			}
		}
	}
}

func readCatalog(ctx context.Context, db *sql.DB, dir string) (*Catalog, error) {
	books, err := readBooks(ctx, db, dir)
	if err != nil {
		return nil, err
	}
	assignEditionLabels(books)
	collections, err := readCollections(ctx, db, books)
	if err != nil {
		return nil, err
	}
	catalog := &Catalog{Books: make([]BookItem, 0, len(books)), Collections: collections,
		attachments: make(map[string]int), parents: make(map[string]int)}
	for _, b := range books {
		slices.Sort(b.CollectionIDs)
		index := len(catalog.Books)
		catalog.Books = append(catalog.Books, b.BookItem)
		if _, ok := catalog.attachments[b.AttachmentKey]; !ok {
			catalog.attachments[b.AttachmentKey] = index
		}
		if prev, ok := catalog.parents[b.ParentItemKey]; b.ParentItemKey != "" {
			if !ok || (catalog.Books[prev].Kind != "epub" && b.Kind == "epub") {
				catalog.parents[b.ParentItemKey] = index
			}
		}
	}
	return catalog, nil
}

func readCollections(ctx context.Context, db *sql.DB, books []bookRow) ([]CollectionNode, error) {
	rows, err := db.QueryContext(ctx, `SELECT collectionID,key,collectionName,COALESCE(parentCollectionID,0)
	FROM collections c WHERE NOT EXISTS(SELECT 1 FROM deletedCollections d WHERE d.collectionID=c.collectionID)
	ORDER BY collectionName COLLATE NOCASE, key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nodes := map[int64]*collectionRow{}
	var order []int64
	for rows.Next() {
		var id int64
		var c collectionRow
		if err := rows.Scan(&id, &c.Key, &c.Name, &c.parentID); err != nil {
			return nil, err
		}
		nodes[id] = &c
		order = append(order, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = db.QueryContext(ctx, "SELECT itemID,collectionID FROM collectionItems")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	membership := map[int64][]int64{}
	for rows.Next() {
		var itemID, collectionID int64
		if err := rows.Scan(&itemID, &collectionID); err != nil {
			return nil, err
		}
		membership[itemID] = append(membership[itemID], collectionID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range books {
		b := &books[i]
		seen := map[int64]bool{}
		for _, item := range []int64{b.attachmentID, b.parentID} {
			for _, id := range membership[item] {
				for nodes[id] != nil && !seen[id] {
					node := nodes[id]
					seen[id] = true
					node.EPUBCount++
					b.CollectionIDs = append(b.CollectionIDs, node.Key)
					id = node.parentID
				}
			}
		}
	}

	children := map[int64][]int64{}
	for _, id := range order {
		c := nodes[id]
		if c.EPUBCount == 0 {
			continue
		}
		parent := c.parentID
		if p := nodes[parent]; p == nil || p.EPUBCount == 0 {
			parent = 0
		}
		children[parent] = append(children[parent], id)
	}
	var tree func(int64) []CollectionNode
	tree = func(parent int64) []CollectionNode {
		result := make([]CollectionNode, 0, len(children[parent]))
		for _, id := range children[parent] {
			c := nodes[id].CollectionNode
			c.Children = tree(id)
			result = append(result, c)
		}
		return result
	}
	return tree(0), nil
}
