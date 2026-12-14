package gateway

import (
	"math"
	"sync"
	"time"
)

// Only copy the public, JSON-shaped parts of a snapshot. Preserve JSON number
// conversions for unusual concrete types and never share mutable slices.
func copyValue(v any) any {
	switch x := v.(type) {
	case nil, string, bool, float64:
		return x
	case M:
		if x == nil {
			return M(nil)
		}
		y := make(M, len(x))
		for k, e := range x {
			y[k] = copyValue(e)
		}
		return y
	case []any:
		if x == nil {
			return []any(nil)
		}
		y := make([]any, len(x))
		for k, e := range x {
			y[k] = copyValue(e)
		}
		return y
	default:
		return clone(v)
	}
}
func copyMetricResults(v map[string]M) map[string]M {
	r := make(map[string]M, len(v))
	for k, m := range v {
		r[k] = obj(copyValue(m))
	}
	return r
}
func copyMetricHistory(v map[string][]M) map[string][]M {
	r := make(map[string][]M, len(v))
	for k, rows := range v {
		dest := make([]M, len(rows))
		for i, row := range rows {
			dest[i] = obj(copyValue(row))
		}
		r[k] = dest
	}
	return r
}

type displayEntry struct {
	ready chan struct{}
	until time.Time
	value M
}
type displayCache struct {
	mu      sync.Mutex
	entries map[string]*displayEntry
}

func (c *displayCache) invalidate() { c.mu.Lock(); c.entries = nil; c.mu.Unlock() }

// Status reads share work. Control operations never rely on the display cache.
func (c *displayCache) get(key string, ttl time.Duration, fetch func() M) M {
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]*displayEntry{}
	}
	e := c.entries[key]
	if e != nil && (e.until.IsZero() || time.Now().Before(e.until)) {
		c.mu.Unlock()
		<-e.ready
		return e.value
	}
	e = &displayEntry{ready: make(chan struct{})}
	c.entries[key] = e
	c.mu.Unlock()
	e.value = fetch()
	c.mu.Lock()
	e.until = time.Now().Add(ttl)
	if e.value["error"] != nil {
		e.until = time.Now()
	}
	close(e.ready)
	c.mu.Unlock()
	return e.value
}

type metricsWriter struct {
	mu            sync.Mutex
	pending, done chan struct{}
	closed        bool
}

func (a *App) startMetricsWriter() {
	m := &a.metricsWriter
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending = make(chan struct{}, 1)
	m.done = make(chan struct{})
	go func() {
		defer close(m.done)
		for {
			select {
			case <-a.ctx.Done():
				select {
				case <-m.pending:
					a.writeMetrics()
				default:
				}
				return
			case <-m.pending:
				timer := time.NewTimer(500 * time.Millisecond)
				select {
				case <-a.ctx.Done():
					timer.Stop()
				case <-timer.C:
				}
				select {
				case <-m.pending:
				default:
				}
				a.writeMetrics()
			}
		}
	}()
}
func (a *App) saveMetrics() {
	m := &a.metricsWriter
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	if m.pending == nil {
		a.writeMetrics()
		return
	}
	select {
	case m.pending <- struct{}{}:
	default:
	}
}
func (a *App) stopMetricsWriter() {
	m := &a.metricsWriter
	m.mu.Lock()
	m.closed = true
	done := m.done
	m.mu.Unlock()
	if done != nil {
		<-done
		select {
		case <-m.pending:
			a.writeMetrics()
		default:
		}
	}
}

type historyRevisions struct {
	mu     sync.Mutex
	latest map[string]float64
	epoch  string
}

func (a *App) historyChanged(kind string, stamp float64) {
	r := &a.revisions
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.latest == nil {
		r.latest = map[string]float64{}
	}
	r.latest[kind] = max(stamp, r.latest[kind])
}
func (r *historyRevisions) snapshot() M {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.epoch == "" {
		r.epoch = id()
	}
	result := M{"epoch": r.epoch}
	for k, v := range r.latest {
		result[k] = v
	}
	return result
}
func historyBucketWidth(start, end, minimum float64, series int) float64 {
	buckets := max(1, min(600, historyPointLimit/max(1, series)-2))
	return math.Ceil(max(1., minimum, (end-start)/float64(buckets)))
}
func heavyQuery(path, scope string) bool {
	switch path {
	case "/api/system/history", "/api/traffic/history", "/api/latency-history", "/api/connections/business-history", "/api/connections/history":
		return true
	case "/api/connections":
		return scope == "history" || scope == "business"
	}
	return false
}
