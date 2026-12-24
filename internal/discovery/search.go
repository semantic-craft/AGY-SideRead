// Package discovery ranks candidates for one immutable publication. Providers
// own indexes and credentials. The reader owns page layout and attribution.
package discovery

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"
)

type Publication struct {
	Item, Attachment, SHA256 string
}
type Candidate struct {
	Page            int
	Text            string
	Channels, Terms []string
}
type Result struct {
	Matches      []Candidate
	IndexedPages int
	Truncated    bool
}
type Provider interface {
	Search(context.Context, Publication, string, string) (Result, error)
}

type Ranking struct {
	Result
	Mode, Reason, ID string
}

// Cache rankings briefly, within this server only. Paging never sends the
// question again and a new edition cannot inherit old candidates.
type Searcher struct {
	Provider Provider
	mu       sync.Mutex
	entries  []entry
}
type entry struct {
	pub      Publication
	question string
	until    time.Time
	ranking  Ranking
}

func (s *Searcher) Find(ctx context.Context, pub Publication, q, cursor string) (Ranking, error) {
	if s.Provider == nil || pub.Item == "" || pub.Attachment == "" || pub.SHA256 == "" {
		return Ranking{}, errors.New("no publication index")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Ranking{}, err
	}
	for _, e := range s.entries {
		if e.pub == pub && e.question == q && (cursor == "" || cursor == e.ranking.ID) && time.Now().Before(e.until) {
			return e.ranking, nil
		}
	}
	if cursor != "" {
		return Ranking{}, errors.New("ranking expired")
	}
	r, err := s.Provider.Search(ctx, pub, q, "hybrid")
	rank := Ranking{Result: r, Mode: "hybrid"}
	if err != nil && ctx.Err() == nil {
		r, err = s.Provider.Search(ctx, pub, q, "keyword")
		rank = Ranking{Result: r, Mode: "keyword", Reason: "语义检索暂不可用，已切换到书内关键词"}
	}
	if err != nil {
		return Ranking{}, err
	}
	if rank.IndexedPages <= 0 {
		return Ranking{}, errors.New("no indexed pages")
	}
	rank.ID = rand.Text()
	s.entries = append([]entry{{pub, q, time.Now().Add(10 * time.Minute), rank}}, s.entries[:min(len(s.entries), 3)]...)
	return rank, nil
}
