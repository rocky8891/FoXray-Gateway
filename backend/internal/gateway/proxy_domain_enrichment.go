package gateway

import "time"

// scheduleProxyDomainEnrichment performs DNS backfill outside the routing
// webhook lock. It is display evidence only: it never changes the rule,
// outbound, exit or result selected by Xray.
func (a *App) scheduleProxyDomainEnrichment() {
	s := &a.proxyObservations
	s.domainMu.Lock()
	if s.domainEnriching {
		s.domainMu.Unlock()
		return
	}
	s.domainEnriching = true
	s.domainMu.Unlock()
	go func() {
		defer func() {
			s.domainMu.Lock()
			s.domainEnriching = false
			s.domainMu.Unlock()
		}()
		// Let a burst of Webhook events coalesce into one bounded DNS IPC call.
		time.Sleep(50 * time.Millisecond)
		s.mu.Lock()
		if s.disabled {
			s.mu.Unlock()
			return
		}
		rows := s.copyLocked(time.Now())
		s.mu.Unlock()
		a.mu.RLock()
		enabled := yes(a.cfg["domain_identification"])
		a.mu.RUnlock()
		if !enabled || len(rows) == 0 {
			return
		}
		queries := make([]M, 0, min(len(rows), 1024))
		for _, row := range rows {
			if row.Domain != "" || row.Destination == "" || row.Source == "" {
				continue
			}
			queries = append(queries, M{"id": row.ID, "module": "xray", "source": row.Source, "destination": row.Destination, "last_packet": row.Time})
			if len(queries) >= 1024 {
				break
			}
		}
		if len(queries) == 0 {
			return
		}
		names := a.lookupDNSDomains(queries, true, now())
		if len(names) == 0 {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		changed := false
		for i := 0; i < s.count; i++ {
			row := &s.rows[(s.head+i)%len(s.rows)]
			if row.Domain != "" {
				continue
			}
			if name := names[row.ID]; name != "" {
				row.Domain = name
				row.DomainBasis = "DNS 推断"
				row.DomainNote = "同一客户端、目标 IP 与连接时间窗口内的唯一 DNS 映射；仅用于展示，不改写分流决策"
				normalizeProxyObservationStatuses(row)
				changed = true
			}
		}
		if changed {
			s.invalidateLocked()
		}
	}()
}
