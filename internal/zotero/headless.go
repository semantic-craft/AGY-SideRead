package zotero

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// Headless is a private, single-request snapshot. Only the copy ever reaches SQLite.
type Headless struct {
	dir, stage string
	db         *sql.DB
	libraryID  int64
}

func OpenHeadless(ctx context.Context, dir string) (*Headless, error) {
	l := Library{dir: dir}
	for range 4 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		state, err := l.sourceState()
		if err != nil {
			return nil, err
		}
		stage, err := os.MkdirTemp("", "sideread-")
		if err != nil {
			return nil, err
		}
		if err = l.copySnapshot(stage, state); err == nil {
			var db *sql.DB
			db, err = openSnapshotDB(stage)
			if err == nil {
				h := &Headless{dir: dir, stage: stage, db: db}
				h.libraryID, err = personalLibraryID(ctx, db)
				if err != nil {
					h.Close()
					return nil, err
				}
				return h, nil
			}
		}
		os.RemoveAll(stage)
		if !errors.Is(err, errSourceChanged) {
			return nil, err
		}
	}
	return nil, errSourceChanged
}

func (h *Headless) Close() error {
	return errors.Join(h.db.Close(), os.RemoveAll(h.stage))
}

type Item struct {
	ItemKey     string       `json:"itemKey"`
	Title       string       `json:"title"`
	Authors     []string     `json:"authors"`
	Translators []string     `json:"translators"`
	Year        string       `json:"year"`
	DOI         *string      `json:"doi"`
	ISBN        *string      `json:"isbn"`
	ItemType    string       `json:"itemType"`
	Attachments []Attachment `json:"attachments"`
}

type Attachment struct {
	AttachmentKey string `json:"attachmentKey"`
	Format        string `json:"format"`
	ContentType   string `json:"contentType"`
	Filename      string `json:"filename"`
	ByteSHA256    string `json:"byteSha256"`
	Available     bool   `json:"available"`
}

func personalLibraryID(ctx context.Context, db *sql.DB) (int64, error) {
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='libraries' COLLATE NOCASE)").Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 1, nil // Minimal fixtures omit the libraries table.
	}
	var id int64
	err := db.QueryRowContext(ctx, "SELECT libraryID FROM libraries WHERE type='user'").Scan(&id)
	return id, err
}

// A standalone attachment serves as its own bibliographic item.
// Keys are only unique within a library.
const attachmentFrom = `
 FROM itemAttachments att JOIN items a ON a.itemID=att.itemID
 JOIN items p ON p.itemID=coalesce(att.parentItemID,a.itemID)
 WHERE a.libraryID=?3 AND p.libraryID=?3
 AND NOT EXISTS(SELECT 1 FROM deletedItems d WHERE d.itemID IN (a.itemID,p.itemID))
 AND (?1='' OR p.key=?1) AND (?2='' OR a.key=?2)`

const readableAttachments = attachmentFrom + `
 AND (lower(att.contentType) IN ('application/pdf','application/epub+zip','text/markdown')
 OR att.path LIKE '%.pdf' OR att.path LIKE '%.epub' OR att.path LIKE '%.md')`

const headlessFiles = `
 SELECT a.key, coalesce(att.contentType,''), coalesce(att.path,'')` + readableAttachments + `
 ORDER BY a.key`

const headlessItems = `
 WITH candidates AS (SELECT DISTINCT p.itemID` + readableAttachments + `)
 SELECT i.key, t.typeName,
 (SELECT json_group_object(lower(f.fieldName),v.value) FROM itemData d
 JOIN fields f USING(fieldID) JOIN itemDataValues v USING(valueID)
 WHERE d.itemID=i.itemID AND lower(f.fieldName) IN ('title','date','doi','isbn')),
 (SELECT json_group_array(json_array(ct.creatorType,trim(coalesce(c.firstName,'')||' '||coalesce(c.lastName,''))) ORDER BY ic.orderIndex)
 FROM itemCreators ic JOIN creators c USING(creatorID) JOIN creatorTypes ct USING(creatorTypeID)
 WHERE ic.itemID=i.itemID AND ct.creatorType IN ('author','bookAuthor','translator'))
 FROM candidates JOIN items i USING(itemID) JOIN itemTypes t USING(itemTypeID)
 ORDER BY i.key`

var publicationYear = regexp.MustCompile(`\b[1-9][0-9]{3}\b`)

func optional(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

// Fold is the common NFC case fold for bibliographic and document searches.
func Fold(s string) string {
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(s)))
}

func (h *Headless) Resolve(ctx context.Context, key, attachment, query string, limit int) ([]Item, error) {
	rows, err := h.db.QueryContext(ctx, headlessItems, key, attachment, h.libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Item{}
	query = Fold(query)
	for rows.Next() {
		item := Item{Authors: []string{}, Translators: []string{}}
		var data, names []byte
		if err := rows.Scan(&item.ItemKey, &item.ItemType, &data, &names); err != nil {
			return nil, err
		}
		var fields map[string]string
		var creators [][2]string
		if err := json.Unmarshal(data, &fields); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(names, &creators); err != nil {
			return nil, err
		}
		item.Title = fields["title"]
		item.Year = publicationYear.FindString(fields["date"])
		item.DOI, item.ISBN = optional(fields["doi"]), optional(fields["isbn"])
		for _, c := range creators {
			if c[1] == "" {
				continue
			}
			if c[0] == "translator" {
				item.Translators = append(item.Translators, c[1])
			} else {
				item.Authors = append(item.Authors, c[1])
			}
		}
		if query != "" && !strings.Contains(Fold(item.Title), query) &&
			!strings.Contains(Fold(strings.Join(item.Authors, ", ")), query) &&
			!strings.Contains(Fold(item.ItemKey), query) {
			continue
		}
		item.Attachments, err = h.files(ctx, item.ItemKey, attachment, false)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		if len(items) == limit {
			break
		}
	}
	return items, rows.Err()
}

// Document pins the exact bytes hashed for this response. Readers never reopen
// a mutable library path, and the private filename is absent from wire types.
func (h *Headless) Document(ctx context.Context, key, attachment string) (Attachment, string, error) {
	files, err := h.files(ctx, key, attachment, true)
	if err != nil {
		return Attachment{}, "", err
	}
	if len(files) != 1 {
		return Attachment{}, "", sql.ErrNoRows
	}
	if !files[0].Available {
		return Attachment{}, "", os.ErrNotExist
	}
	return files[0], filepath.Join(h.stage, "document"), nil
}

func (h *Headless) files(ctx context.Context, key, attachment string, pin bool) ([]Attachment, error) {
	rows, err := h.db.QueryContext(ctx, headlessFiles, key, attachment, h.libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []Attachment
	for rows.Next() {
		var a Attachment
		var raw string
		if err := rows.Scan(&a.AttachmentKey, &a.ContentType, &raw); err != nil {
			return nil, err
		}
		a.Filename = cleanAttachmentName(raw)
		switch {
		case isPDF(a.ContentType, raw):
			a.Format = "pdf"
		case strings.EqualFold(a.ContentType, "application/epub+zip") || strings.EqualFold(filepath.Ext(raw), ".epub"):
			a.Format = "epub"
		default:
			a.Format = "md"
		}
		a.ByteSHA256 = h.digest(a.AttachmentKey, raw, pin)
		a.Available = a.ByteSHA256 != ""
		files = append(files, a)
	}
	return files, rows.Err()
}

// OpenRoot alone allows links to other keys within the library. Check each
// directory before opening it and verify its identity on the opened handle.
func openStoredDir(parent *os.Root, name string) *os.Root {
	before, err := parent.Lstat(name)
	if err != nil || before.Mode()&os.ModeSymlink != 0 || !before.IsDir() {
		return nil
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return nil
	}
	opened, err := dir.Stat(".")
	if err != nil || !os.SameFile(before, opened) {
		dir.Close()
		return nil
	}
	return dir
}

func (h *Headless) digest(key, raw string, pin bool) string {
	base := h.dir
	if strings.HasPrefix(raw, "attachments:") {
		base = os.Getenv("AGY_SIDEREAD_ZOTERO_LINKED_DIR")
		if !filepath.IsAbs(base) {
			base = readLinkedBase(filepath.Join(h.dir, "prefs.js"))
		}
	}
	path := attachmentPath(h.dir, key, raw, &base)
	if path == "" {
		return ""
	}
	// Stored and base-relative paths must stay inside their roots, including
	// after symlink resolution. Absolute linked files come only from SQLite.
	if filepath.IsAbs(raw) || strings.HasPrefix(raw, "file:") {
		base = filepath.Dir(path)
	}
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return ""
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return ""
	}
	defer root.Close()
	var info os.FileInfo
	if leaf, stored := strings.CutPrefix(raw, "storage:"); stored {
		// Reject dot segments before walking the cleaned relative path.
		if !fs.ValidPath(filepath.ToSlash(leaf)) {
			return ""
		}
		for {
			dir, rest, ok := strings.Cut(rel, string(filepath.Separator))
			if !ok {
				break
			}
			root = openStoredDir(root, dir)
			if root == nil {
				return ""
			}
			defer root.Close()
			rel = rest
		}
		info, err = root.Lstat(rel)
	} else {
		info, err = root.Stat(rel)
	}
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return ""
	}
	f, err := root.Open(rel)
	if err != nil {
		return ""
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return ""
	}
	hash := sha256.New()
	var dst io.Writer = hash
	var out *os.File
	if pin {
		out, err = os.OpenFile(filepath.Join(h.stage, "document"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return ""
		}
		dst = io.MultiWriter(hash, out)
	}
	n, err := io.Copy(dst, f)
	if out != nil {
		err = errors.Join(err, out.Close())
	}
	if err != nil || n != info.Size() {
		return ""
	}
	return hex.EncodeToString(hash.Sum(nil))
}

type Record struct {
	Key           string  `json:"key"`
	ParentKey     string  `json:"parentKey"`
	AttachmentKey string  `json:"attachmentKey"`
	Type          string  `json:"type"`
	Quote         *string `json:"quote"`
	Comment       *string `json:"comment"`
	PageIndex     *int    `json:"pageIndex"`
	PageLabel     *string `json:"pageLabel"`
	Color         *string `json:"color"`
	Modified      string  `json:"modified"`
}

// An empty attachment selects all attachments belonging to the same item.
func (h *Headless) Annotations(ctx context.Context, key, attachment string, limit int) ([]Record, error) {
	if key == "" {
		return nil, sql.ErrNoRows
	}
	var exists int
	if err := h.db.QueryRowContext(ctx, "SELECT 1"+attachmentFrom+" LIMIT 1", key, attachment, h.libraryID).Scan(&exists); err != nil {
		return nil, err
	}
	records := []Record{}
	if err := h.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='itemAnnotations'").Scan(&exists); err != nil || exists == 0 {
		return records, err
	}
	rows, err := h.db.QueryContext(ctx, `
 WITH selected AS (SELECT a.itemID,a.key`+attachmentFrom+`)
 SELECT i.key,s.key,ann.type,nullif(ann.text,''),nullif(ann.comment,''),nullif(ann.pageLabel,''),
 nullif(ann.color,''),coalesce(i.dateModified,''),coalesce(ann.position,'')
 FROM selected s JOIN itemAnnotations ann ON ann.parentItemID=s.itemID
 JOIN items i ON i.itemID=ann.itemID
 WHERE i.libraryID=?3 AND ann.type IN (1,2,3,4,5)
 AND NOT EXISTS(SELECT 1 FROM deletedItems WHERE itemID=i.itemID)
 ORDER BY s.key,ann.sortIndex,i.key LIMIT ?4`, key, attachment, h.libraryID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	types := [...]string{"", "highlight", "note", "image", "ink", "underline"}
	for rows.Next() {
		r := Record{ParentKey: key}
		var kind int
		var raw string
		if err := rows.Scan(&r.Key, &r.AttachmentKey, &kind, &r.Quote, &r.Comment, &r.PageLabel, &r.Color, &r.Modified, &raw); err != nil {
			return nil, err
		}
		r.Type = types[kind]
		var pos struct {
			PageIndex *int `json:"pageIndex"`
		}
		if json.Unmarshal([]byte(raw), &pos) == nil && pos.PageIndex != nil && *pos.PageIndex >= 0 {
			r.PageIndex = pos.PageIndex
		}
		records = append(records, r)
	}
	return records, rows.Err()
}
