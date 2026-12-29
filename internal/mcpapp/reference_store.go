package mcpapp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Both the URL and the on-disk filename depend on these exact JSON bytes.
// The data directory stays untouched until a reference is saved or imported.
type referenceStore struct{ dir string }

func newReferenceStore(dataDir string) referenceStore {
	return referenceStore{dir: filepath.Join(dataDir, "references")}
}

type referenceRecord struct {
	id  string
	url string
	raw []byte
}

func encodeReference(ref reference) (referenceRecord, error) {
	raw, err := json.Marshal(ref)
	if err != nil {
		return referenceRecord{}, err
	}
	id := token(string(raw))
	return referenceRecord{id: id, url: bookLinkPrefix(ref.Target.DocID) + id, raw: raw}, nil
}

func (s referenceStore) save(ref reference) (string, error) {
	record, err := encodeReference(ref)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(s.dir, 0700); err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(s.dir, record.id), record.raw, 0600); err != nil {
		return "", err
	}
	return record.url, nil
}

func (s referenceStore) read(url string) (reference, error) {
	doc, id, ok := parseLink(url)
	if !ok {
		return reference{}, ErrInvalidInput
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, id))
	var ref reference
	if err != nil || token(string(raw)) != id || json.Unmarshal(raw, &ref) != nil || token(ref.Target.DocID) != doc {
		return reference{}, fmt.Errorf("%w: 本机没有此引文，请在书内搜索原文", ErrNotFound)
	}
	return ref, nil
}

func (s referenceStore) importStatus(record referenceRecord) (string, error) {
	existing, err := os.ReadFile(filepath.Join(s.dir, record.id))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "importable", nil
	case err != nil:
		return "", err
	case !bytes.Equal(existing, record.raw):
		return "invalid", nil
	default:
		return "exists", nil
	}
}

func (s referenceStore) importToken(zoteroDir string, data, preview []byte) string {
	return "refs1." + token(s.dir+"\x00"+zoteroDir+"\x00"+token(string(data))+string(preview))
}

// Publish complete bytes without replacing a concurrently created mapping.
func (s referenceStore) install(ref reference) error {
	record, err := encodeReference(ref)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(s.dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".reference-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(record.raw)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Link(f.Name(), filepath.Join(s.dir, record.id))
}
