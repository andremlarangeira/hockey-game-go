package shareimage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"reflect"
	"strconv"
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

func TestETagChangesForEveryFieldAndLayoutVersion(t *testing.T) {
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
	baseMatchHash := MatchHash(baseMatch)
	baseMatchETag := MatchETag(baseMatch)

	matchType := reflect.TypeOf(MatchData{})
	for i := range matchType.NumField() {
		field := matchType.Field(i)
		t.Run("MatchData."+field.Name, func(t *testing.T) {
			mut := baseMatch
			mut.Scorers = append([]string(nil), baseMatch.Scorers...)

			fv := reflect.ValueOf(&mut).Elem().Field(i)
			switch fv.Kind() {
			case reflect.String:
				fv.SetString(fv.String() + "_mut")
			case reflect.Int:
				fv.SetInt(fv.Int() + 1)
			case reflect.Slice:
				if fv.Type().Elem().Kind() != reflect.String {
					t.Fatalf("unhandled slice element type %s on MatchData.%s", fv.Type(), field.Name)
				}
				fv.Set(reflect.Append(fv, reflect.ValueOf("Extra")))
			default:
				t.Fatalf("unhandled field kind %s on MatchData.%s", fv.Kind(), field.Name)
			}

			if MatchHash(mut) == baseMatchHash {
				t.Fatalf("mutating MatchData.%s did not change MatchHash", field.Name)
			}
			if MatchETag(mut) == baseMatchETag {
				t.Fatalf("mutating MatchData.%s did not change MatchETag", field.Name)
			}
		})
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
	basePlayerHash := PlayerHash(basePlayer)
	basePlayerETag := PlayerETag(basePlayer)

	playerType := reflect.TypeOf(PlayerData{})
	for i := range playerType.NumField() {
		field := playerType.Field(i)
		t.Run("PlayerData."+field.Name, func(t *testing.T) {
			mut := basePlayer
			ppgCopy := ppg
			lastCopy := last
			mut.PointsPerGame = &ppgCopy
			mut.LastMatchAt = &lastCopy

			fv := reflect.ValueOf(&mut).Elem().Field(i)
			switch fv.Kind() {
			case reflect.String:
				fv.SetString(fv.String() + "_mut")
			case reflect.Int:
				fv.SetInt(fv.Int() + 1)
			case reflect.Float64:
				fv.SetFloat(fv.Float() + 0.5)
			case reflect.Bool:
				fv.SetBool(!fv.Bool())
			case reflect.Pointer:
				switch fv.Type().Elem().Kind() {
				case reflect.Float64:
					v := fv.Elem().Float() + 1.25
					fv.Set(reflect.ValueOf(&v))
					if PlayerHash(mut) == basePlayerHash {
						t.Fatalf("mutating *float64 PlayerData.%s value did not change PlayerHash", field.Name)
					}
					fv.Set(reflect.Zero(fv.Type()))
				case reflect.String:
					s := fv.Elem().String() + "_mut"
					fv.Set(reflect.ValueOf(&s))
					if PlayerHash(mut) == basePlayerHash {
						t.Fatalf("mutating *string PlayerData.%s value did not change PlayerHash", field.Name)
					}
					fv.Set(reflect.Zero(fv.Type()))
				default:
					t.Fatalf("unhandled pointer field type %s on PlayerData.%s", fv.Type(), field.Name)
				}
			default:
				t.Fatalf("unhandled field kind %s on PlayerData.%s", fv.Kind(), field.Name)
			}

			if PlayerHash(mut) == basePlayerHash {
				t.Fatalf("mutating PlayerData.%s did not change PlayerHash", field.Name)
			}
			if PlayerETag(mut) == basePlayerETag {
				t.Fatalf("mutating PlayerData.%s did not change PlayerETag", field.Name)
			}
		})
	}

	// Verify LayoutVersion is included in both MatchHash and PlayerHash.
	expectedMatchWithVersion := func(version string) string {
		h := sha256.New()
		writeStr := func(s string) {
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], uint32(len(s)))
			_, _ = h.Write(b[:])
			_, _ = h.Write([]byte(s))
		}
		writeI := func(v int) {
			var b [8]byte
			binary.BigEndian.PutUint64(b[:], uint64(int64(v)))
			_, _ = h.Write(b[:])
		}
		writeStr("match:" + version)
		writeStr("")
		writeStr("")
		writeI(0)
		writeStr("")
		writeStr("")
		writeI(0)
		writeStr("")
		writeI(0)
		return hex.EncodeToString(h.Sum(nil)[:16])
	}
	expectedPlayerWithVersion := func(version string) string {
		h := sha256.New()
		writeStr := func(s string) {
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], uint32(len(s)))
			_, _ = h.Write(b[:])
			_, _ = h.Write([]byte(s))
		}
		writeI := func(v int) {
			var b [8]byte
			binary.BigEndian.PutUint64(b[:], uint64(int64(v)))
			_, _ = h.Write(b[:])
		}
		writeF := func(v float64) {
			var b [8]byte
			binary.BigEndian.PutUint64(b[:], math.Float64bits(v))
			_, _ = h.Write(b[:])
		}
		writeStr("player:" + version)
		writeStr("")
		writeI(0)
		writeF(0)
		_, _ = h.Write([]byte{0})
		writeI(0)
		writeI(0)
		writeI(0)
		writeI(0)
		_, _ = h.Write([]byte{0})
		writeF(0)
		_, _ = h.Write([]byte{0})
		writeStr("")
		writeStr("")
		return hex.EncodeToString(h.Sum(nil)[:16])
	}

	if got := MatchHash(MatchData{}); got != expectedMatchWithVersion(LayoutVersion) {
		t.Fatalf("MatchHash(zero) = %q, want %q", got, expectedMatchWithVersion(LayoutVersion))
	}
	if MatchHash(MatchData{}) == expectedMatchWithVersion("") || MatchHash(MatchData{}) == expectedMatchWithVersion("v1") {
		t.Fatal("MatchHash did not incorporate LayoutVersion")
	}
	if got := PlayerHash(PlayerData{}); got != expectedPlayerWithVersion(LayoutVersion) {
		t.Fatalf("PlayerHash(zero) = %q, want %q", got, expectedPlayerWithVersion(LayoutVersion))
	}
	if PlayerHash(PlayerData{}) == expectedPlayerWithVersion("") || PlayerHash(PlayerData{}) == expectedPlayerWithVersion("v1") {
		t.Fatal("PlayerHash did not incorporate LayoutVersion")
	}
}

func TestPNGLRUEnforces128EntryLimit(t *testing.T) {
	if DefaultCacheMaxEntries != 128 {
		t.Fatalf("DefaultCacheMaxEntries = %d, want 128", DefaultCacheMaxEntries)
	}

	// Generous byte budget (10 MiB) so only the 128-entry cap triggers eviction.
	r := NewRenderer(RendererConfig{
		MaxCacheBytes: 10 << 20,
	})
	payload := []byte("0123456789abcdef")

	for i := range 128 {
		r.cache.Put("k"+strconv.Itoa(i), payload)
	}
	entries, _ := r.CacheStats()
	if entries != 128 {
		t.Fatalf("entries after 128 puts = %d, want 128", entries)
	}
	if _, ok := r.cache.Get("k0"); !ok {
		t.Fatal("expected k0 to still be cached at 128 entries")
	}
	// Touching k0 moved it to front, so k1 is now the LRU entry.
	r.cache.Put("k128", payload)
	entries, _ = r.CacheStats()
	if entries != 128 {
		t.Fatalf("entries after 129th put = %d, want 128", entries)
	}
	if _, ok := r.cache.Get("k1"); ok {
		t.Fatal("expected LRU entry k1 to be evicted when exceeding 128 entries")
	}
	if _, ok := r.cache.Get("k0"); !ok {
		t.Fatal("expected recently touched k0 to remain cached")
	}
	if _, ok := r.cache.Get("k128"); !ok {
		t.Fatal("expected newly inserted k128 to be cached")
	}

	// Also verify end-to-end Renderer eviction by entry count (with huge byte budget).
	rSmall := NewRenderer(RendererConfig{
		Concurrency:     2,
		WaitTimeout:     250 * time.Millisecond,
		MaxCacheBytes:   10 << 20,
		MaxCacheEntries: 2,
	})
	d1 := MatchData{HomeName: "A", AwayName: "B", HomeScore: 1}
	d2 := MatchData{HomeName: "C", AwayName: "D", HomeScore: 2}
	d3 := MatchData{HomeName: "E", AwayName: "F", HomeScore: 3}

	if _, _, err := rSmall.RenderMatch(context.Background(), d1); err != nil {
		t.Fatalf("RenderMatch(d1): %v", err)
	}
	if _, _, err := rSmall.RenderMatch(context.Background(), d2); err != nil {
		t.Fatalf("RenderMatch(d2): %v", err)
	}
	if _, _, err := rSmall.RenderMatch(context.Background(), d3); err != nil {
		t.Fatalf("RenderMatch(d3): %v", err)
	}
	entriesSmall, _ := rSmall.CacheStats()
	if entriesSmall != 2 {
		t.Fatalf("Renderer CacheStats entries = %d, want 2", entriesSmall)
	}
	before := rSmall.RenderCount()
	if _, _, err := rSmall.RenderMatch(context.Background(), d1); err != nil {
		t.Fatalf("RenderMatch(d1 re-render): %v", err)
	}
	if rSmall.RenderCount() != before+1 {
		t.Fatalf("expected evicted d1 to re-render, RenderCount=%d want %d", rSmall.RenderCount(), before+1)
	}
}

func TestChampionshipETagChangesForEveryFieldAndRendererCache(t *testing.T) {
	baseChamp := ChampionshipData{
		Name:           "Copa Sul",
		City:           "Curitiba",
		Venue:          "Arena",
		StatusLabel:    "Em andamento",
		PrimaryColor:   "#166534",
		SecondaryColor: "#f59e0b",
		TeamsCount:     4,
		TotalGames:     6,
		FinishedGames:  3,
		TotalGoals:     12,
		ChampionName:   "Lobos",
		HasLiveGame:    true,
	}
	baseChampHash := ChampionshipHash(baseChamp)
	if ChampionshipETag(baseChamp) != formatETagFromHash(baseChampHash) {
		t.Fatal("ChampionshipETag mismatch")
	}

	champVal := reflect.ValueOf(baseChamp)
	champType := champVal.Type()
	for i := range champType.NumField() {
		f := champType.Field(i)
		mut := reflect.New(champType).Elem()
		mut.Set(champVal)
		field := mut.Field(i)
		switch field.Kind() {
		case reflect.String:
			field.SetString(field.String() + "_changed")
		case reflect.Int:
			field.SetInt(field.Int() + 1)
		case reflect.Bool:
			field.SetBool(!field.Bool())
		default:
			t.Fatalf("unhandled ChampionshipData field %s kind %s", f.Name, field.Kind())
		}
		if ChampionshipHash(mut.Interface().(ChampionshipData)) == baseChampHash {
			t.Fatalf("ChampionshipHash did not change when field %s was mutated", f.Name)
		}
	}

	baseGame := ChampionshipGameData{
		ChampionshipName:  "Copa Sul",
		PhaseLabel:        "Final",
		GroupCode:         "A",
		StatusLabel:       "Ao vivo",
		HomeName:          "Lobos",
		HomeColor:         "#166534",
		HomeScore:         2,
		AwayName:          "Tigres",
		AwayColor:         "#2563eb",
		AwayScore:         1,
		IsBye:             false,
		WentToOvertime:    true,
		WentToShootout:    true,
		HomeShootoutScore: 3,
		AwayShootoutScore: 2,
		DateLabel:         "18/12/2026 20:00",
		Scorers:           []string{"Ana", "Bia"},
	}
	baseGameHash := ChampionshipGameHash(baseGame)
	if ChampionshipGameETag(baseGame) != formatETagFromHash(baseGameHash) {
		t.Fatal("ChampionshipGameETag mismatch")
	}

	// Slice boundary collision test on Scorers.
	splitA := baseGame
	splitA.Scorers = []string{"ab", "c"}
	splitB := baseGame
	splitB.Scorers = []string{"a", "bc"}
	if ChampionshipGameHash(splitA) == ChampionshipGameHash(splitB) {
		t.Fatal("expected length-prefixed ChampionshipGameHash to avoid scorer slice collision")
	}

	gameVal := reflect.ValueOf(baseGame)
	gameType := gameVal.Type()
	for i := range gameType.NumField() {
		f := gameType.Field(i)
		mut := reflect.New(gameType).Elem()
		mut.Set(gameVal)
		field := mut.Field(i)
		switch field.Kind() {
		case reflect.String:
			field.SetString(field.String() + "_changed")
		case reflect.Int:
			field.SetInt(field.Int() + 1)
		case reflect.Bool:
			field.SetBool(!field.Bool())
		case reflect.Slice:
			field.Set(reflect.ValueOf([]string{"Outro"}))
		default:
			t.Fatalf("unhandled ChampionshipGameData field %s kind %s", f.Name, field.Kind())
		}
		if ChampionshipGameHash(mut.Interface().(ChampionshipGameData)) == baseGameHash {
			t.Fatalf("ChampionshipGameHash did not change when field %s was mutated", f.Name)
		}
	}

	// Verify Renderer LRU caching for both championship and championship game.
	r := NewRenderer(RendererConfig{Concurrency: 2, WaitTimeout: 100 * time.Millisecond})
	png1, etag1, err := r.RenderChampionship(context.Background(), baseChamp)
	if err != nil || len(png1) == 0 || etag1 != ChampionshipETag(baseChamp) {
		t.Fatalf("RenderChampionship 1st call: err=%v len=%d etag=%q", err, len(png1), etag1)
	}
	if r.RenderCount() != 1 {
		t.Fatalf("RenderCount after 1st championship render = %d, want 1", r.RenderCount())
	}
	png2, _, err := r.RenderChampionship(context.Background(), baseChamp)
	if err != nil || !bytes.Equal(png1, png2) || r.RenderCount() != 1 {
		t.Fatalf("expected LRU hit on 2nd RenderChampionship: err=%v count=%d", err, r.RenderCount())
	}

	gPng1, gEtag1, err := r.RenderChampionshipGame(context.Background(), baseGame)
	if err != nil || len(gPng1) == 0 || gEtag1 != ChampionshipGameETag(baseGame) {
		t.Fatalf("RenderChampionshipGame 1st call: err=%v len=%d etag=%q", err, len(gPng1), gEtag1)
	}
	if r.RenderCount() != 2 {
		t.Fatalf("RenderCount after 1st game render = %d, want 2", r.RenderCount())
	}
	gPng2, _, err := r.RenderChampionshipGame(context.Background(), baseGame)
	if err != nil || !bytes.Equal(gPng1, gPng2) || r.RenderCount() != 2 {
		t.Fatalf("expected LRU hit on 2nd RenderChampionshipGame: err=%v count=%d", err, r.RenderCount())
	}
}
