package discovery

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

type providerFunc func(context.Context, Publication, string, string) (Result, error)

func (f providerFunc) Search(ctx context.Context, p Publication, q, mode string) (Result, error) {
	return f(ctx, p, q, mode)
}

type outcome struct {
	rank Ranking
	err  error
}

func findAsync(ctx context.Context, s *Searcher, pub Publication, q, cursor string) <-chan outcome {
	done := make(chan outcome, 1)
	go func() {
		r, err := s.Find(ctx, pub, q, cursor)
		done <- outcome{r, err}
	}()
	return done
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("blocked waiting for search")
		var zero T
		return zero
	}
}

func TestIndependentBooks(t *testing.T) {
	t.Setenv("SIDEREAD_NO_PARALLEL_SEARCH", "")
	a := Publication{"one", "attachment-a", "first"}
	b := Publication{"two", "attachment-b", "second"}
	ctx := t.Context()
	started, release := make(chan struct{}), make(chan struct{})
	s := &Searcher{Provider: providerFunc(func(ctx context.Context, pub Publication, q, mode string) (Result, error) {
		if pub == a {
			close(started)
			<-release
		}
		return Result{IndexedPages: 1}, nil
	})}
	cached, err := s.Find(ctx, b, "question", "")
	if err != nil {
		t.Fatal(err)
	}
	slow := findAsync(ctx, s, a, "question", "")
	defer func() {
		close(release)
		if got := receive(t, slow); got.err != nil {
			t.Error(got.err)
		}
	}()
	receive(t, started)
	// Both cached pages and new queries must finish while A is paused.
	page := receive(t, findAsync(ctx, s, b, "question", cached.ID))
	if page.err != nil || page.rank.ID != cached.ID {
		t.Fatal(page)
	}
	otherEdition := a
	otherEdition.SHA256 = "revised"
	other := receive(t, findAsync(ctx, s, otherEdition, "question", ""))
	if other.err != nil || other.rank.ID == "" || other.rank.ID == cached.ID {
		t.Fatal(other)
	}
	stale := receive(t, findAsync(ctx, s, a, "question", cached.ID))
	if stale.err == nil {
		t.Fatal("cursor matched a different publication")
	}
	fresh := receive(t, findAsync(ctx, s, b, "another", ""))
	if fresh.err != nil || fresh.rank.ID == "" || fresh.rank.ID == cached.ID {
		t.Fatal(fresh)
	}
}

func TestSharedSearchCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pub := Publication{"book", "file", "edition"}
		release := make(chan struct{})
		calls := 0
		s := &Searcher{Provider: providerFunc(func(ctx context.Context, _ Publication, _, _ string) (Result, error) {
			calls++
			select {
			case <-release:
				return Result{IndexedPages: 1}, nil
			case <-ctx.Done():
				return Result{}, ctx.Err()
			}
		})}
		ctx, cancel := context.WithCancel(t.Context())
		first := findAsync(ctx, s, pub, "same", "")
		synctest.Wait()
		second := findAsync(t.Context(), s, pub, "same", "")
		synctest.Wait()
		cancel()
		if got := receive(t, first); !errors.Is(got.err, context.Canceled) {
			t.Fatal(got)
		}
		close(release)
		got := receive(t, second)
		cached, err := s.Find(t.Context(), pub, "same", got.rank.ID)
		if got.err != nil || err != nil || cached.ID == "" || got.rank.ID != cached.ID || calls != 1 {
			t.Fatal(got, cached, err, calls)
		}
	})
}

func TestCanceledSearchCannotOverwriteRetry(t *testing.T) {
	t.Setenv("SIDEREAD_NO_PARALLEL_SEARCH", "")
	synctest.Test(t, func(t *testing.T) {
		pub := Publication{"book", "file", "edition"}
		ctx, cancel := context.WithCancel(t.Context())
		late := make(chan struct{})
		canceled := make(chan struct{})
		calls := 0
		s := &Searcher{Provider: providerFunc(func(ctx context.Context, _ Publication, _, _ string) (Result, error) {
			calls++
			if calls == 1 {
				<-ctx.Done()
				close(canceled)
				<-late
			}
			return Result{IndexedPages: 1}, nil
		})}
		first := findAsync(ctx, s, pub, "same", "")
		synctest.Wait()
		cancel()
		if got := receive(t, first); !errors.Is(got.err, context.Canceled) {
			t.Fatal(got)
		}
		receive(t, canceled)
		retry := receive(t, findAsync(t.Context(), s, pub, "same", ""))
		close(late)
		synctest.Wait()
		cached, err := s.Find(t.Context(), pub, "same", "")
		if retry.err != nil || err != nil || cached.ID != retry.rank.ID || calls != 2 {
			t.Fatal(retry, cached, err, calls)
		}
	})
}

func TestSerialProviderFallback(t *testing.T) {
	t.Setenv("SIDEREAD_NO_PARALLEL_SEARCH", "1")
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		a := Publication{"a", "a", "1"}
		b := Publication{"b", "b", "2"}
		release := make(chan struct{})
		s := &Searcher{Provider: providerFunc(func(_ context.Context, pub Publication, q, mode string) (Result, error) {
			if pub == a {
				<-release
			}
			if mode == "hybrid" {
				return Result{}, errors.New("offline")
			}
			return Result{IndexedPages: 1}, nil
		})}
		cached, err := s.Find(ctx, b, "initial", "")
		if err != nil {
			t.Fatal(err)
		}
		slow := findAsync(ctx, s, a, "slow", "")
		synctest.Wait()
		queued := findAsync(ctx, s, b, "queued", "")
		synctest.Wait()
		select {
		case <-queued:
			t.Fatal("opted-out provider ran concurrently")
		default:
		}
		page := receive(t, findAsync(ctx, s, b, "initial", cached.ID))
		if page.err != nil || page.rank.ID != cached.ID {
			t.Fatal(page)
		}
		t.Setenv("SIDEREAD_NO_PARALLEL_SEARCH", "")
		concurrent := receive(t, findAsync(ctx, s, b, "concurrent", ""))
		close(release)
		for _, got := range []outcome{receive(t, slow), receive(t, queued), concurrent} {
			if got.err != nil || got.rank.Mode != "keyword" || got.rank.Reason != cached.Reason || got.rank.IndexedPages != 1 {
				t.Fatal(got)
			}
		}
	})
}

func BenchmarkPagingDuringSearch(b *testing.B) {
	// Time the whole fixture for benchmark calibration. Report the cached
	// lookup separately so a fast hit never schedules hours of slow calls.
	a := Publication{"one", "a", "1"}
	book := Publication{"two", "b", "2"}
	var elapsed time.Duration
	for b.Loop() {
		started, release := make(chan struct{}), make(chan struct{})
		s := &Searcher{Provider: providerFunc(func(_ context.Context, p Publication, _, _ string) (Result, error) {
			if p == a {
				close(started)
				<-release
			}
			return Result{IndexedPages: 2}, nil
		})}
		prev, err := s.Find(b.Context(), book, "sentence", "")
		if err != nil {
			b.Fatal(err)
		}
		done := findAsync(b.Context(), s, a, "other", "")
		<-started
		time.AfterFunc(200*time.Millisecond, func() { close(release) })
		start := time.Now()
		next, err := s.Find(b.Context(), book, "sentence", prev.ID)
		elapsed += time.Since(start)
		if slow := <-done; slow.err != nil || err != nil || next.ID != prev.ID {
			b.Fatal(slow, next, err)
		}
	}
	b.ReportMetric(float64(elapsed.Nanoseconds())/float64(b.N), "paging-ns/op")
}
