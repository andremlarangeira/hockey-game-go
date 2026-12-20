package shareimage

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

const (
	LayoutVersion          = "v2"
	DefaultRenderWait      = 250 * time.Millisecond
	DefaultCacheMaxBytes   = 6 << 20
	DefaultCacheMaxEntries = 128
)

// ErrRenderBusy is returned when the render semaphore remains saturated beyond WaitTimeout.
var ErrRenderBusy = errors.New("shareimage: render concurrency limit reached")

// DefaultRenderConcurrency returns max(2, GOMAXPROCS/4) for bounding simultaneous PNG renders.
func DefaultRenderConcurrency() int {
	return max(2, runtime.GOMAXPROCS(0)/4)
}

func writeStringField(h hash.Hash, s string) {
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(s)))
	_, _ = h.Write(lenBuf[:])
	_, _ = h.Write([]byte(s))
}

func writeIntField(h hash.Hash, v int) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(int64(v)))
	_, _ = h.Write(buf[:])
}

func writeFloatField(h hash.Hash, v float64) {
	if v == 0 {
		v = 0
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], math.Float64bits(v))
	_, _ = h.Write(buf[:])
}

func writeBoolField(h hash.Hash, v bool) {
	if v {
		_, _ = h.Write([]byte{1})
		return
	}
	_, _ = h.Write([]byte{0})
}

func formatETagFromHash(sumHex string) string {
	return `W/"` + sumHex + `"`
}

// MatchHash returns a canonical 32-hex-char SHA-256 prefix over LayoutVersion and all MatchData fields.
func MatchHash(data MatchData) string {
	h := sha256.New()
	writeStringField(h, "match:"+LayoutVersion)
	writeStringField(h, data.HomeName)
	writeStringField(h, data.HomeColor)
	writeIntField(h, data.HomeScore)
	writeStringField(h, data.AwayName)
	writeStringField(h, data.AwayColor)
	writeIntField(h, data.AwayScore)
	writeStringField(h, data.DateLabel)
	writeIntField(h, len(data.Scorers))
	for _, s := range data.Scorers {
		writeStringField(h, s)
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

// MatchETag returns the weak HTTP ETag derived from MatchHash without rendering the PNG.
func MatchETag(data MatchData) string {
	return formatETagFromHash(MatchHash(data))
}

// PlayerHash returns a canonical 32-hex-char SHA-256 prefix over LayoutVersion and all PlayerData fields.
func PlayerHash(data PlayerData) string {
	h := sha256.New()
	writeStringField(h, "player:"+LayoutVersion)
	writeStringField(h, data.Name)
	writeIntField(h, data.JerseyNumber)
	writeFloatField(h, data.Level)
	writeBoolField(h, data.Archived)
	writeIntField(h, data.Games)
	writeIntField(h, data.Goals)
	writeIntField(h, data.Assists)
	writeIntField(h, data.Points)
	if data.PointsPerGame != nil {
		writeBoolField(h, true)
		writeFloatField(h, *data.PointsPerGame)
	} else {
		writeBoolField(h, false)
	}
	writeFloatField(h, data.Frequency)
	if data.LastMatchAt != nil {
		writeBoolField(h, true)
		writeStringField(h, *data.LastMatchAt)
	} else {
		writeBoolField(h, false)
	}
	writeStringField(h, data.PrimaryColor)
	writeStringField(h, data.SecondaryColor)
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

// PlayerETag returns the weak HTTP ETag derived from PlayerHash without rendering the PNG.
func PlayerETag(data PlayerData) string {
	return formatETagFromHash(PlayerHash(data))
}

// ChampionshipHash returns a canonical 32-hex-char SHA-256 prefix over LayoutVersion and all ChampionshipData fields.
func ChampionshipHash(data ChampionshipData) string {
	h := sha256.New()
	writeStringField(h, "championship:"+LayoutVersion)
	writeStringField(h, data.Name)
	writeStringField(h, data.City)
	writeStringField(h, data.Venue)
	writeStringField(h, data.StatusLabel)
	writeStringField(h, data.PrimaryColor)
	writeStringField(h, data.SecondaryColor)
	writeIntField(h, data.TeamsCount)
	writeIntField(h, data.TotalGames)
	writeIntField(h, data.FinishedGames)
	writeIntField(h, data.TotalGoals)
	writeStringField(h, data.ChampionName)
	writeBoolField(h, data.HasLiveGame)
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

// ChampionshipETag returns the weak HTTP ETag derived from ChampionshipHash without rendering the PNG.
func ChampionshipETag(data ChampionshipData) string {
	return formatETagFromHash(ChampionshipHash(data))
}

// ChampionshipGameHash returns a canonical 32-hex-char SHA-256 prefix over LayoutVersion and all ChampionshipGameData fields.
func ChampionshipGameHash(data ChampionshipGameData) string {
	h := sha256.New()
	writeStringField(h, "championship_game:"+LayoutVersion)
	writeStringField(h, data.ChampionshipName)
	writeStringField(h, data.PhaseLabel)
	writeStringField(h, data.GroupCode)
	writeStringField(h, data.StatusLabel)
	writeStringField(h, data.HomeName)
	writeStringField(h, data.HomeColor)
	writeIntField(h, data.HomeScore)
	writeStringField(h, data.AwayName)
	writeStringField(h, data.AwayColor)
	writeIntField(h, data.AwayScore)
	writeBoolField(h, data.IsBye)
	writeBoolField(h, data.WentToOvertime)
	writeBoolField(h, data.WentToShootout)
	writeIntField(h, data.HomeShootoutScore)
	writeIntField(h, data.AwayShootoutScore)
	writeStringField(h, data.DateLabel)
	writeIntField(h, len(data.Scorers))
	for _, s := range data.Scorers {
		writeStringField(h, s)
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

// ChampionshipGameETag returns the weak HTTP ETag derived from ChampionshipGameHash without rendering the PNG.
func ChampionshipGameETag(data ChampionshipGameData) string {
	return formatETagFromHash(ChampionshipGameHash(data))
}

type lruEntry struct {
	key string
	val []byte
}

type pngLRU struct {
	mu         sync.Mutex
	maxBytes   int
	maxEntries int
	totalBytes int
	order      *list.List
	items      map[string]*list.Element
}

func newPNGLRU(maxBytes, maxEntries int) *pngLRU {
	return &pngLRU{
		maxBytes:   maxBytes,
		maxEntries: maxEntries,
		order:      list.New(),
		items:      make(map[string]*list.Element),
	}
}

func (c *pngLRU) Get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(elem)
	return elem.Value.(*lruEntry).val, true
}

func (c *pngLRU) Put(key string, val []byte) {
	if len(val) == 0 || c.maxBytes <= 0 || c.maxEntries <= 0 || len(val) > c.maxBytes {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.items[key]; ok {
		entry := elem.Value.(*lruEntry)
		c.totalBytes += len(val) - len(entry.val)
		entry.val = val
		c.order.MoveToFront(elem)
	} else {
		elem := c.order.PushFront(&lruEntry{key: key, val: val})
		c.items[key] = elem
		c.totalBytes += len(val)
	}

	for c.order.Len() > c.maxEntries || c.totalBytes > c.maxBytes {
		back := c.order.Back()
		if back == nil {
			break
		}
		entry := back.Value.(*lruEntry)
		c.order.Remove(back)
		delete(c.items, entry.key)
		c.totalBytes -= len(entry.val)
	}
}

func (c *pngLRU) Stats() (entries, totalBytes int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len(), c.totalBytes
}

// RendererConfig configures concurrency bounding and in-memory PNG caching for Renderer.
type RendererConfig struct {
	Concurrency     int
	WaitTimeout     time.Duration
	MaxCacheBytes   int
	MaxCacheEntries int
}

// Renderer coordinates bounded-concurrency PNG rendering and an in-memory byte-budgeted LRU cache.
type Renderer struct {
	sem         chan struct{}
	waitTimeout time.Duration
	cache       *pngLRU
	renders     atomic.Int64

	hookMu       sync.RWMutex
	beforeRender func(context.Context)
}

// NewRenderer builds a Renderer with defaults for any zero config fields.
func NewRenderer(cfg RendererConfig) *Renderer {
	concurrency := cfg.Concurrency
	if concurrency <= 0 {
		concurrency = DefaultRenderConcurrency()
	}
	waitTimeout := cfg.WaitTimeout
	if waitTimeout == 0 {
		waitTimeout = DefaultRenderWait
	}
	maxBytes := cfg.MaxCacheBytes
	if maxBytes <= 0 {
		maxBytes = DefaultCacheMaxBytes
	}
	maxEntries := cfg.MaxCacheEntries
	if maxEntries <= 0 {
		maxEntries = DefaultCacheMaxEntries
	}

	return &Renderer{
		sem:         make(chan struct{}, concurrency),
		waitTimeout: waitTimeout,
		cache:       newPNGLRU(maxBytes, maxEntries),
	}
}

// Concurrency returns the maximum number of simultaneous PNG renders permitted.
func (r *Renderer) Concurrency() int {
	return cap(r.sem)
}

// RenderCount returns the total number of actual PNG renders performed (excluding cache hits).
func (r *Renderer) RenderCount() int64 {
	return r.renders.Load()
}

// CacheStats returns the current entry count and byte footprint of the LRU cache.
func (r *Renderer) CacheStats() (entries int, totalBytes int) {
	return r.cache.Stats()
}

// SetBeforeRenderHook registers an optional test hook invoked after acquiring the semaphore.
func (r *Renderer) SetBeforeRenderHook(fn func(context.Context)) {
	r.hookMu.Lock()
	r.beforeRender = fn
	r.hookMu.Unlock()
}

func (r *Renderer) invokeBeforeRender(ctx context.Context) {
	r.hookMu.RLock()
	fn := r.beforeRender
	r.hookMu.RUnlock()
	if fn != nil {
		fn(ctx)
	}
}

// RenderMatch serves a cached PNG when present or acquires the semaphore to render and cache MatchData.
func (r *Renderer) RenderMatch(ctx context.Context, data MatchData) ([]byte, string, error) {
	key := MatchHash(data)
	return r.renderCached(ctx, key, func() ([]byte, error) {
		return RenderMatch(data)
	})
}

// RenderPlayer serves a cached PNG when present or acquires the semaphore to render and cache PlayerData.
func (r *Renderer) RenderPlayer(ctx context.Context, data PlayerData) ([]byte, string, error) {
	key := PlayerHash(data)
	return r.renderCached(ctx, key, func() ([]byte, error) {
		return RenderPlayer(data)
	})
}

// RenderChampionship serves a cached PNG when present or acquires the semaphore to render and cache ChampionshipData.
func (r *Renderer) RenderChampionship(ctx context.Context, data ChampionshipData) ([]byte, string, error) {
	key := ChampionshipHash(data)
	return r.renderCached(ctx, key, func() ([]byte, error) {
		return RenderChampionship(data)
	})
}

// RenderChampionshipGame serves a cached PNG when present or acquires the semaphore to render and cache ChampionshipGameData.
func (r *Renderer) RenderChampionshipGame(ctx context.Context, data ChampionshipGameData) ([]byte, string, error) {
	key := ChampionshipGameHash(data)
	return r.renderCached(ctx, key, func() ([]byte, error) {
		return RenderChampionshipGame(data)
	})
}

func (r *Renderer) renderCached(ctx context.Context, key string, fn func() ([]byte, error)) ([]byte, string, error) {
	etag := formatETagFromHash(key)
	if cached, ok := r.cache.Get(key); ok {
		return cached, etag, nil
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}

	if r.waitTimeout <= 0 {
		select {
		case r.sem <- struct{}{}:
		default:
			return nil, "", ErrRenderBusy
		}
	} else {
		timer := time.NewTimer(r.waitTimeout)
		select {
		case r.sem <- struct{}{}:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return nil, "", ctx.Err()
		case <-timer.C:
			return nil, "", ErrRenderBusy
		}
	}
	defer func() { <-r.sem }()

	// Double-check cache after acquiring the slot to coalesce concurrent stampedes.
	if cached, ok := r.cache.Get(key); ok {
		return cached, etag, nil
	}

	r.invokeBeforeRender(ctx)
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}

	r.renders.Add(1)
	pngBytes, err := fn()
	if err != nil {
		return nil, "", err
	}
	r.cache.Put(key, pngBytes)
	return pngBytes, etag, nil
}
