package mcpapp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"agy-sideread/internal/markdown"
	"agy-sideread/internal/pdf"
	"agy-sideread/internal/store"
	"agy-sideread/internal/zotero"
)

const manifestVersion = 1

// The existing URL binds the document ID and the exact local JSON bytes.
// itemKey is additional portable metadata checked against the local parent.
type portableReference struct {
	URL     string `json:"url"`
	ItemKey string `json:"itemKey"`
	referenceInput
	Digest      string `json:"digest"`
	BlockDigest string `json:"blockDigest"`
}

func (r portableReference) local() reference {
	return reference{r.referenceInput, r.Digest, r.BlockDigest}
}

type referenceResult struct {
	URL    string `json:"url,omitempty"`
	Status string `json:"status"`
}

type ReferenceReport struct {
	Status       string            `json:"status"`
	Results      []referenceResult `json:"results"`
	ConfirmToken string            `json:"confirmToken,omitempty"`
}

var (
	zoteroKey  = regexp.MustCompile(`^[A-Z0-9]{1,8}$`)
	pdfBlock   = regexp.MustCompile(`^b(0|[1-9][0-9]{0,8})$`)
	fileDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Reuse local OCR without initializing the store or building Vision helpers.
func referenceReader(opts Options) *App {
	a := &App{pdfs: pdf.NewCache(2)}
	a.pdfs.ConfigureOCR(store.ReadOnlyOCRCache(opts.DataDir), "")
	a.configureCodex(opts.DataDir)
	return a
}

func (a *App) verifyPDF(ctx context.Context, dir string, r *portableReference, export bool) (string, error) {
	doc, id, ok := parseLink(r.URL)
	raw, _ := json.Marshal(r.local())
	if !ok || token(r.DocID) != doc || token(string(raw)) != id || !fileDigest.MatchString(r.Digest) || !linkID.MatchString(r.BlockDigest) {
		return "invalid", nil
	}
	key, ok := strings.CutPrefix(r.DocID, "zotero:")
	if !ok {
		return "unsupported", nil
	}
	if !zoteroKey.MatchString(key) || (!export && !zoteroKey.MatchString(r.ItemKey)) {
		return "invalid", nil
	}
	b, err := zotero.LookupAttachment(ctx, dir, key)
	switch {
	case errors.Is(err, os.ErrNotExist), errors.Is(err, sql.ErrNoRows):
		return "missing_attachment", nil
	case errors.Is(err, zotero.ErrAmbiguousAttachment):
		return "unsupported", nil
	case err != nil:
		return "", err
	case b.Kind != "pdf":
		return "unsupported", nil
	case b.DocID != r.DocID || !zoteroKey.MatchString(b.ItemKey()):
		return "invalid", nil
	case !export && b.ItemKey() != r.ItemKey:
		return "wrong_edition", nil
	}
	r.ItemKey = b.ItemKey()
	page, ok := pdf.ParsePageHref(r.ChapterHref)
	if !ok || pdf.PageHref(page) != r.ChapterHref || !pdfBlock.MatchString(r.BlockID) {
		return "invalid", nil
	}
	if b.SourcePath == "" {
		return "missing_attachment", nil
	}
	current, err := a.checkPassage(ctx, b, r.referenceInput, r.Digest)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "missing_attachment", nil
	case errors.Is(err, errEditionChanged):
		return "wrong_edition", nil
	case errors.Is(err, errOCRUnavailable):
		return "ocr_unavailable", nil
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrInvalidInput):
		return "passage_changed", nil
	case err != nil:
		return "", err
	case current != r.local():
		return "passage_changed", nil
	}
	if export {
		return "exported", nil
	}
	existing, err := os.ReadFile(filepath.Join(a.links, id))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "importable", nil
	case err != nil:
		return "", err
	case !bytes.Equal(existing, raw):
		return "invalid", nil
	default:
		return "exists", nil
	}
}

func ExportReferences(ctx context.Context, opts Options, urls []string, manuscript string) ([]byte, ReferenceReport, error) {
	report := ReferenceReport{Status: "complete"}
	if manuscript != "" {
		links, err := markdown.LinkDestinations(manuscript, opts.AllowedRoots)
		if err != nil {
			return nil, report, mapErr(err)
		}
		for _, url := range links {
			if strings.HasPrefix(url, linkRoot) {
				urls = append(urls, url)
			}
		}
	}
	a := referenceReader(opts)
	defer a.pdfs.Close()
	seen := map[string]bool{}
	var records []portableReference
	report.Results = make([]referenceResult, len(urls))
	for i, url := range urls {
		result := &report.Results[i]
		result.Status = "invalid"
		if _, _, ok := parseLink(url); !ok {
			continue
		}
		result.URL = url
		if seen[url] {
			result.Status = "duplicate"
			continue
		}
		seen[url] = true
		ref, err := a.readReference(url)
		if err != nil {
			continue
		}
		r := portableReference{URL: url, referenceInput: ref.Target, Digest: ref.Digest, BlockDigest: ref.BlockDigest}
		result.Status, err = a.verifyPDF(ctx, opts.ZoteroDir, &r, true)
		if err != nil {
			return nil, report, err
		}
		if result.Status == "exported" {
			records = append(records, r)
		}
	}
	if len(records) == 0 {
		return nil, report, nil
	}
	data, err := json.Marshal(struct {
		Version    int                 `json:"version"`
		References []portableReference `json:"references"`
	}{manifestVersion, records})
	return data, report, err
}

// ImportReferences computes the preview again even when a confirmation was
// supplied. The token commits to this file, destination and exact preview
// without persisting any state on the receiving machine.
func ImportReferences(ctx context.Context, opts Options, data []byte, confirm string) (ReferenceReport, error) {
	report := ReferenceReport{Status: "complete"}
	var manifest struct {
		Version    int              `json:"version"`
		References []jsontext.Value `json:"references"`
	}
	strict := jsonv2.RejectUnknownMembers(true)
	if jsonv2.Unmarshal(data, &manifest, strict) != nil || manifest.Version != manifestVersion || len(manifest.References) == 0 {
		return report, fmt.Errorf("%w: expected a non-empty SideRead v1 reference manifest", ErrInvalidInput)
	}
	a := referenceReader(opts)
	defer a.pdfs.Close()
	seen := map[portableReference]bool{}
	ready := map[int]reference{}
	report.Results = make([]referenceResult, len(manifest.References))
	for i, raw := range manifest.References {
		var r portableReference
		result := &report.Results[i]
		result.Status = "invalid"
		if err := jsonv2.Unmarshal(raw, &r, strict); err != nil {
			continue
		}
		if _, _, ok := parseLink(r.URL); !ok {
			continue
		}
		result.URL = r.URL
		if seen[r] {
			result.Status = "duplicate"
			continue
		}
		status, err := a.verifyPDF(ctx, opts.ZoteroDir, &r, false)
		if err != nil {
			return report, err
		}
		result.Status = status
		if status == "importable" {
			ready[i] = r.local()
		}
		if status != "invalid" {
			seen[r] = true
		}
	}
	if len(ready) == 0 {
		return report, nil
	}
	preview, _ := json.Marshal(report.Results)
	expected := "refs1." + token(a.links+"\x00"+opts.ZoteroDir+"\x00"+token(string(data))+string(preview))
	if confirm != expected {
		report.Status = "confirmation_required"
		report.ConfirmToken = expected
		return report, nil
	}
	// A successful link is durable even if a later publication fails.
	report.Status = "incomplete"
	for i := range ready {
		report.Results[i].Status = "not_attempted"
	}
	for i, res := range report.Results {
		ref, ok := ready[i]
		if !ok {
			continue
		}
		if err := ctx.Err(); err != nil {
			return report, err
		}
		_, id, _ := parseLink(res.URL)
		if err := installReference(a.links, id, ref); err != nil {
			report.Results[i].Status = "write_failed"
			return report, err
		}
		report.Results[i].Status = "imported"
	}
	report.Status = "complete"
	return report, nil
}

// Publish complete bytes without replacing a concurrently created mapping.
func installReference(dir, id string, ref reference) error {
	raw, err := json.Marshal(ref)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".reference-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Link(f.Name(), filepath.Join(dir, id))
}
