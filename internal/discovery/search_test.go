package discovery

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type recordingProvider struct{ calls []string }

func (p *recordingProvider) Search(ctx context.Context, pub Publication, q, mode string) (Result, error) {
	p.calls = append(p.calls, pub.SHA256+"/"+mode)
	if mode == "hybrid" && pub.SHA256 == "offline" {
		return Result{}, errors.New("offline")
	}
	return Result{IndexedPages: 1, Matches: []Candidate{{Page: 1, Text: q}}}, nil
}
func TestPublicationIsolationAndPaging(t *testing.T) {
	provider := &recordingProvider{}
	s := Searcher{Provider: provider}
	for _, sum := range []string{"a", "a", "b", "offline", "offline"} {
		got, err := s.Find(t.Context(), Publication{"item", "file", sum}, "word", "")
		if err != nil || got.IndexedPages != 1 || (got.Mode == "keyword") != (sum == "offline") {
			t.Fatal(got, err)
		}
	}
	if !reflect.DeepEqual(provider.calls, []string{"a/hybrid", "b/hybrid", "offline/hybrid", "offline/keyword"}) {
		t.Fatal(provider.calls)
	}
	if _, err := s.Find(t.Context(), Publication{}, "question", ""); err == nil {
		t.Fatal("unbound publication searched")
	}
}

func TestExpiredCursorNeverResubmits(t *testing.T) {
	p := &recordingProvider{}
	s := Searcher{Provider: p}
	pub := Publication{"item", "file", "a"}
	r, err := s.Find(t.Context(), pub, "question", "")
	if err != nil || r.ID == "" {
		t.Fatal(r, err)
	}
	if _, err = s.Find(t.Context(), pub, "question", r.ID); err != nil {
		t.Fatal(err)
	}
	s.entries = nil
	if _, err = s.Find(t.Context(), pub, "question", r.ID); err == nil || len(p.calls) != 1 {
		t.Fatal(err, p.calls)
	}
}
