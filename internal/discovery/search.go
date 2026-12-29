// Package discovery ranks candidates for one immutable publication. Providers
// own indexes and credentials. The reader owns page layout and attribution.
package discovery

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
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

// Provider implementations may receive different queries concurrently.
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
	pending  map[query]*pendingSearch
	serial   chan struct{}
}

type query struct {
	pub      Publication
	question string
}

type entry struct {
	query
	until   time.Time
	ranking Ranking
}

type pendingSearch struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int // guarded by Searcher.mu

	// The worker publishes both fields by closing done.
	ranking Ranking
	err     error
}

func (s *Searcher) Find(ctx context.Context, pub Publication, q, cursor string) (Ranking, error) {
	if s.Provider == nil || pub.Item == "" || pub.Attachment == "" || pub.SHA256 == "" {
		return Ranking{}, errors.New("no publication index")
	}
	if err := ctx.Err(); err != nil {
		return Ranking{}, err
	}
	key := query{pub, q}
	s.mu.Lock()
	for _, e := range s.entries {
		if e.query == key && (cursor == "" || cursor == e.ranking.ID) && time.Now().Before(e.until) {
			s.mu.Unlock()
			return e.ranking, nil
		}
	}
	if cursor != "" {
		s.mu.Unlock()
		return Ranking{}, errors.New("ranking expired")
	}

	call := s.pending[key]
	if call == nil {
		if s.pending == nil {
			s.pending = make(map[query]*pendingSearch)
			s.serial = make(chan struct{}, 1)
		}
		// A shared search lasts until its final waiter leaves.
		shared, cancel := context.WithCancel(context.WithoutCancel(ctx))
		call = &pendingSearch{done: make(chan struct{}), cancel: cancel}
		s.pending[key] = call
		go s.run(shared, key, call)
	}
	call.waiters++
	s.mu.Unlock()

	select {
	case <-call.done:
		if err := ctx.Err(); err != nil {
			return Ranking{}, err
		}
		return call.ranking, call.err
	case <-ctx.Done():
		s.mu.Lock()
		call.waiters--
		last := call.waiters == 0 && s.pending[key] == call
		if last {
			delete(s.pending, key)
		}
		s.mu.Unlock()
		if last {
			call.cancel()
		}
		return Ranking{}, ctx.Err()
	}
}

func (s *Searcher) run(ctx context.Context, key query, call *pendingSearch) {
	defer call.cancel()
	defer close(call.done)
	call.ranking, call.err = s.fetch(ctx, key.pub, key.question)

	s.mu.Lock()
	defer s.mu.Unlock()
	// A cancelled search may finish after another caller has retried.
	if s.pending[key] != call {
		return
	}
	delete(s.pending, key)
	if call.err == nil {
		e := entry{key, time.Now().Add(10 * time.Minute), call.ranking}
		s.entries = append([]entry{e}, s.entries[:min(len(s.entries), 3)]...)
	}
}

func (s *Searcher) fetch(ctx context.Context, pub Publication, q string) (Ranking, error) {
	// Older providers can opt out of concurrent calls without blocking cached pages.
	if os.Getenv("SIDEREAD_NO_PARALLEL_SEARCH") == "1" {
		select {
		case s.serial <- struct{}{}:
			defer func() { <-s.serial }()
		case <-ctx.Done():
			return Ranking{}, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return Ranking{}, err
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
	return rank, nil
}
