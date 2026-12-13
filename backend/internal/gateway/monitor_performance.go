package gateway

import (
	"context"
	"sort"
	"sync"
	"time"
)

const historyPointLimit = 12000

type monitorDuration struct {
	mu      sync.Mutex
	samples [128]float64
	count   int
	next    int
}

func (m *monitorDuration) observe(elapsed time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.samples[m.next] = float64(elapsed) / float64(time.Millisecond)
	m.next = (m.next + 1) % len(m.samples)
	m.count = min(m.count+1, len(m.samples))
}

func (m *monitorDuration) snapshot() M {
	m.mu.Lock()
	samples := append([]float64(nil), m.samples[:m.count]...)
	m.mu.Unlock()
	if len(samples) == 0 {
		return M{"samples": 0, "p95_ms": nil}
	}
	sort.Float64s(samples)
	return M{"samples": len(samples), "p95_ms": samples[(len(samples)*95+99)/100-1]}
}

type monitorHistoryEntry struct {
	done    chan struct{}
	result  M
	expires time.Time
}

type monitorHistoryCache struct {
	mu      sync.Mutex
	entries map[string]*monitorHistoryEntry
}

func (c *monitorHistoryCache) read(ctx context.Context, key string, ttl time.Duration, query func(context.Context) M) M {
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]*monitorHistoryEntry{}
	}
	stamp := time.Now()
	for k, item := range c.entries {
		if !item.expires.IsZero() && !stamp.Before(item.expires) {
			delete(c.entries, k)
		}
	}
	entry, exists := c.entries[key]
	if !exists {
		if len(c.entries) >= 48 {
			c.mu.Unlock()
			return query(ctx)
		}
		entry = &monitorHistoryEntry{done: make(chan struct{})}
		c.entries[key] = entry
		go func() {
			child, cancel := context.WithTimeout(context.WithoutCancel(ctx), historyQueryTimeout)
			defer cancel()
			result := query(child)
			c.mu.Lock()
			entry.result = result
			entry.expires = time.Now().Add(ttl)
			items, _ := result["items"].([]M)
			if !yes(result["complete"]) || len(items) > 12000 {
				delete(c.entries, key)
			}
			close(entry.done)
			c.mu.Unlock()
		}()
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return M{"items": []M{}, "complete": false}
	case <-entry.done:
		return entry.result
	}
}
