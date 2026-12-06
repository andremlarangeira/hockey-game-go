package shareimage

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRendererETagCanonicalAndChangesWithData(t *testing.T) {
	baseMatch := MatchData{
		HomeName:  "Verdes",
		HomeColor: "#166534",
		HomeScore: 2,
		AwayName:  "Azuis",
		AwayColor: "#2563eb",
		AwayScore: 1,
		DateLabel: "06/12/2026 09:00",
		Scorers:   []string{"João", "Pedro"},
	}

	etag1 := MatchETag(baseMatch)
	if etag1 != MatchETag(baseMatch) {
		t.Fatalf("MatchETag not deterministic: %q", etag1)
	}

	// Boundary collision check: ["ab", "c"] vs ["a", "bc"] must differ.
	splitA := baseMatch
	splitA.Scorers = []string{"ab", "c"}
	splitB := baseMatch
	splitB.Scorers = []string{"a", "bc"}
	if MatchETag(splitA) == MatchETag(splitB) {
		t.Fatal("expected length-prefixed MatchETag to avoid slice boundary collision")
	}

	scoreChanged := baseMatch
	scoreChanged.HomeScore = 3
	if MatchETag(scoreChanged) == etag1 {
		t.Fatal("expected HomeScore change to produce a new MatchETag")
	}

	ppg := 1.5
	last := "06/12/2026 09:00"
	basePlayer := PlayerData{
		Name:           "André",
		JerseyNumber:   10,
		Level:          4.5,
		Archived:       false,
		Games:          4,
		Goals:          3,
		Assists:        3,
		Points:         6,
		PointsPerGame:  &ppg,
		Frequency:      80.0,
		LastMatchAt:    &last,
		PrimaryColor:   "#166534",
		SecondaryColor: "#f59e0b",
	}
	pETag := PlayerETag(basePlayer)
	if pETag != PlayerETag(basePlayer) {
		t.Fatalf("PlayerETag not deterministic: %q", pETag)
	}

	renamed := basePlayer
	renamed.Name = "André Silva"
	if PlayerETag(renamed) == pETag {
		t.Fatal("expected PlayerData.Name change to produce a new PlayerETag")
	}

	archived := basePlayer
	archived.Archived = true
	if PlayerETag(archived) == pETag {
		t.Fatal("expected PlayerData.Archived change to produce a new PlayerETag")
	}
}

func TestRendererSemaphoreLimitsConcurrencyAndHandlesCancel(t *testing.T) {
	r := NewRenderer(RendererConfig{
		Concurrency:     2,
		WaitTimeout:     80 * time.Millisecond,
		MaxCacheBytes:   1 << 20,
		MaxCacheEntries: 16,
	})
	if r.Concurrency() != 2 {
		t.Fatalf("Concurrency() = %d, want 2", r.Concurrency())
	}

	var inFlight atomic.Int32
	var maxSeen atomic.Int32
	entered := make(chan struct{}, 10)
	release := make(chan struct{})

	r.SetBeforeRenderHook(func(context.Context) {
		cur := inFlight.Add(1)
		for {
			prev := maxSeen.Load()
			if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
				break
			}
		}
		entered <- struct{}{}
		<-release
		inFlight.Add(-1)
	})

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _, errs[idx] = r.RenderMatch(context.Background(), MatchData{
				HomeName:  "Casa",
				AwayName:  "Fora",
				HomeScore: idx,
			})
		}(i)
	}

	for range 2 {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatal("timed out waiting for semaphore slots to fill")
		}
	}

	// 3rd concurrent render with distinct DTO must time out with ErrRenderBusy.
	if _, _, err := r.RenderMatch(context.Background(), MatchData{
		HomeName:  "Casa",
		AwayName:  "Fora",
		HomeScore: 99,
	}); !errors.Is(err, ErrRenderBusy) {
		close(release)
		t.Fatalf("expected ErrRenderBusy when semaphore saturated, got %v", err)
	}

	// Context cancellation while waiting on saturated semaphore returns promptly without deadlock.
	cancelCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := r.RenderMatch(cancelCtx, MatchData{
		HomeName:  "Casa",
		AwayName:  "Fora",
		HomeScore: 100,
	}); !errors.Is(err, context.DeadlineExceeded) {
		close(release)
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}

	close(release)
	wg.Wait()
	r.SetBeforeRenderHook(nil)

	for i, err := range errs {
		if err != nil {
			t.Fatalf("held render[%d] failed: %v", i, err)
		}
	}
	if maxSeen.Load() > 2 {
		t.Fatalf("semaphore breached max concurrency: maxSeen=%d > 2", maxSeen.Load())
	}

	// Once released, rendering the previously rejected DTO succeeds.
	raw, etag, err := r.RenderMatch(context.Background(), MatchData{
		HomeName:  "Casa",
		AwayName:  "Fora",
		HomeScore: 99,
	})
	if err != nil || len(raw) == 0 || etag == "" {
		t.Fatalf("post-release render failed: len=%d etag=%q err=%v", len(raw), etag, err)
	}
}

func TestRendererLRUCacheHitAndBudget(t *testing.T) {
	d1 := MatchData{HomeName: "Time 1", AwayName: "Time A", HomeScore: 1}
	d2 := MatchData{HomeName: "Time 2", AwayName: "Time B", HomeScore: 2}
	d3 := MatchData{HomeName: "Time 3", AwayName: "Time C", HomeScore: 3}

	samplePNG, err := RenderMatch(d1)
	if err != nil {
		t.Fatalf("RenderMatch(sample): %v", err)
	}
	// Budget fits 2 entries (~2.5x single PNG) so adding the 3rd must evict LRU.
	budgetBytes := len(samplePNG)*2 + len(samplePNG)/2

	r := NewRenderer(RendererConfig{
		Concurrency:     2,
		WaitTimeout:     250 * time.Millisecond,
		MaxCacheBytes:   budgetBytes,
		MaxCacheEntries: 10,
	})

	png1, etag1, err := r.RenderMatch(context.Background(), d1)
	if err != nil {
		t.Fatalf("RenderMatch(d1): %v", err)
	}
	if r.RenderCount() != 1 {
		t.Fatalf("RenderCount after 1st miss = %d, want 1", r.RenderCount())
	}

	// Cache hit must return identical bytes and ETag without incrementing RenderCount.
	png1Hit, etag1Hit, err := r.RenderMatch(context.Background(), d1)
	if err != nil {
		t.Fatalf("RenderMatch(d1 hit): %v", err)
	}
	if !bytes.Equal(png1, png1Hit) || etag1 != etag1Hit {
		t.Fatal("cache hit returned different bytes or ETag")
	}
	if r.RenderCount() != 1 {
		t.Fatalf("RenderCount incremented on cache hit: %d", r.RenderCount())
	}

	if _, _, err := r.RenderMatch(context.Background(), d2); err != nil {
		t.Fatalf("RenderMatch(d2): %v", err)
	}
	// Touch d1 so d2 becomes the least-recently-used entry.
	if _, _, err := r.RenderMatch(context.Background(), d1); err != nil {
		t.Fatalf("RenderMatch(d1 refresh): %v", err)
	}
	if _, _, err := r.RenderMatch(context.Background(), d3); err != nil {
		t.Fatalf("RenderMatch(d3): %v", err)
	}

	entries, totalBytes := r.CacheStats()
	if totalBytes > budgetBytes {
		t.Fatalf("LRU cache exceeded byte budget: %d > %d", totalBytes, budgetBytes)
	}
	if entries > 2 {
		t.Fatalf("expected LRU eviction to keep <= 2 entries within %d bytes, got %d", budgetBytes, entries)
	}

	// d1 was refreshed so it stays cached (RenderCount unchanged); d2 was evicted so it re-renders.
	beforeCount := r.RenderCount()
	if _, _, err := r.RenderMatch(context.Background(), d1); err != nil {
		t.Fatalf("RenderMatch(d1 still cached): %v", err)
	}
	if r.RenderCount() != beforeCount {
		t.Fatalf("expected d1 to stay in LRU cache after refresh, RenderCount changed %d -> %d", beforeCount, r.RenderCount())
	}
	if _, _, err := r.RenderMatch(context.Background(), d2); err != nil {
		t.Fatalf("RenderMatch(d2 evicted): %v", err)
	}
	if r.RenderCount() != beforeCount+1 {
		t.Fatalf("expected evicted d2 to trigger re-render, RenderCount=%d want %d", r.RenderCount(), beforeCount+1)
	}
}
