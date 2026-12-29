package gateway

import (
	"net/url"
	"sync"
	"time"
)

// The window is a FIFO by arrival time. Event timestamps may be out of order.
// Appends only touch the next slot. Expiry is compacted in batches, including
// events that have expired behind a newer row.
type observationWindow[T interface{ observationTimestamp() float64 }] struct {
	mu                             sync.Mutex
	rows                           []T
	head, count                    int
	sequence, generation, revision uint64
	disabled                       bool
	policy                         topologyLane
	earliest                       float64
	evicted                        uint64
	dropped                        uint64
	cached                         *observationResult[T]
	cachedViews                    map[string]*observationResult[T]
}
type observationResult[T any] struct {
	revision             uint64
	key                  string
	rows                 []T
	retained             int
	latest               float64
	matchedLatest        float64
	nodes                []*dnsTopologyNode
	edges                []*dnsTopologyEdge
	topologyNodesLimited bool
	topologyEdgesLimited bool
	evicted              uint64
	dropped              uint64
	quality              M
}

func (s *observationWindow[T]) policyLocked() topologyLane {
	if s.policy.capacity == 0 {
		return topologyLane{true, 5, 10, dnsObservationCapacity}
	}
	return s.policy
}
func (s *observationWindow[T]) invalidateLocked() {
	s.revision++
	s.cached = nil
	s.cachedViews = nil
}
func (s *observationWindow[T]) configureLocked(policy topologyLane, generation uint64) {
	if s.policy == policy && s.generation == generation {
		return
	}
	var kept []T
	if policy.enabled && s.count != 0 {
		kept = s.copyLocked(time.Now())
		kept = kept[max(0, len(kept)-policy.capacity):]
	}
	s.policy, s.disabled, s.generation = policy, !policy.enabled, generation
	s.head, s.count, s.rows, s.earliest = 0, 0, nil, 0
	s.invalidateLocked()
	at := time.Now()
	for _, row := range kept {
		s.pushLocked(row, at)
	}
}
func (s *observationWindow[T]) pushLocked(row T, at time.Time) {
	policy := s.policyLocked()
	ts := row.observationTimestamp()
	if s.disabled || ts < float64(at.Add(-policy.ttl()).UnixMilli())/1000 {
		s.dropped++
		return
	}
	if len(s.rows) == 0 {
		// Do not allocate the configured maximum up front. A 100k diagnostic
		// ceiling must not cost that memory during ordinary low-volume runs.
		s.rows = make([]T, min(policy.capacity, 256))
	}
	if s.count == len(s.rows) && s.count < policy.capacity {
		newCap := min(policy.capacity, max(len(s.rows)*2, s.count+1))
		grown := make([]T, newCap)
		for i := 0; i < s.count; i++ {
			grown[i] = s.rows[(s.head+i)%len(s.rows)]
		}
		s.rows, s.head = grown, 0
	}
	s.rows[(s.head+s.count)%len(s.rows)] = row
	if s.count == len(s.rows) {
		s.evicted++
		s.head = (s.head + 1) % len(s.rows)
	} else {
		s.count++
	}
	if s.earliest == 0 || ts < s.earliest {
		s.earliest = ts
	}
	s.invalidateLocked()
}
func (s *observationWindow[T]) pruneLocked(at time.Time) {
	if s.count == 0 {
		return
	}
	cutoff := float64(at.Add(-s.policyLocked().ttl()).UnixMilli()) / 1000
	if s.earliest >= cutoff && s.rows[s.head].observationTimestamp() >= cutoff {
		return
	}
	kept := 0
	s.earliest = 0
	for i := 0; i < s.count; i++ {
		row := s.rows[(s.head+i)%len(s.rows)]
		ts := row.observationTimestamp()
		if ts < cutoff {
			continue
		}
		if kept != i {
			s.rows[(s.head+kept)%len(s.rows)] = row
		}
		if s.earliest == 0 || ts < s.earliest {
			s.earliest = ts
		}
		kept++
	}
	if kept == s.count {
		return
	}
	var zero T
	for i := kept; i < s.count; i++ {
		s.rows[(s.head+i)%len(s.rows)] = zero
	}
	s.count = kept
	s.invalidateLocked()
}
func (s *observationWindow[T]) copyLocked(at time.Time) []T {
	s.pruneLocked(at)
	out := make([]T, s.count)
	if s.count > 0 {
		n := copy(out, s.rows[s.head:])
		copy(out[n:], s.rows[:s.count-n])
	}
	return out
}
func (s *observationWindow[T]) expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())
}

// Keep at most one filtered/sorted snapshot per lane. The response for a page
// borrows read-only data. The cache never outlives the earliest expiring row.
func (s *observationWindow[T]) prepare(q url.Values) (topologyLane, *observationResult[T], []T) {
	query := make(url.Values, len(q))
	for k, v := range q {
		if k != "page" && k != "page_size" {
			query[k] = v
		}
	}
	key := query.Encode()
	s.mu.Lock()
	defer s.mu.Unlock()
	at := time.Now()
	s.pruneLocked(at)
	policy := s.policyLocked()
	if cached := s.cachedViews[key]; cached != nil {
		s.cached = cached
		return policy, cached, nil
	}
	return policy, &observationResult[T]{key: key, retained: s.count, revision: s.revision, evicted: s.evicted, dropped: s.dropped}, s.copyLocked(at)
}
func (s *observationWindow[T]) remember(result *observationResult[T]) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.disabled && result.revision == s.revision && len(result.key) <= 4096 {
		if s.cachedViews == nil {
			s.cachedViews = make(map[string]*observationResult[T])
		}
		if len(s.cachedViews) >= 8 {
			// Keep the cache bounded. The current view is also retained for the
			// common pagination path, while older filter combinations are dropped.
			for key := range s.cachedViews {
				delete(s.cachedViews, key)
				break
			}
		}
		s.cachedViews[result.key] = result
		s.cached = result
	}
}
func (a *App) runTopologyExpiry() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			a.dnsObservations.expire()
			a.proxyObservations.expire()
		}
	}
}
