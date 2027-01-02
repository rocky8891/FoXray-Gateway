package gateway

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
)

type dnsCacheRequest struct {
	Action, Scope, Search, ID string
	Page                      int
}

func (s *dnsDirectGuard) staleAnswer(ctx context.Context, key directCacheKey, raw []byte) []byte {
	e := s.entries[key]
	now := time.Now()
	if !e.canServeStale(now) {
		return nil
	}
	s.stale++
	if row := dnsQueryObservationFrom(ctx); row != nil {
		row.DirectCacheHit = true
		row.FinalAction = "direct"
		row.Upstream = "直连 DNS 过期兜底"
	}
	return e.answer(raw, now, true)
}

func (a *App) cacheOperation(ctx context.Context, req dnsCacheRequest) (M, error) {
	if req.Scope != "direct" && req.Scope != "proxy" && !(req.Action == "list" && req.Scope == "") {
		return nil, errors.New("请选择直连或代理缓存")
	}
	if len(req.Search) > 255 || len(req.ID) > 64 || (req.Action == "delete" && req.ID == "") || (req.Action == "clear" && req.ID != "") {
		return nil, errors.New("缓存请求参数无效")
	}
	if req.Action != "list" && req.Action != "delete" && req.Action != "clear" {
		return nil, errors.New("缓存操作无效")
	}
	var data M
	if a.dnsControl != nil {
		r, err := dnsCall(ctx, a.base, false, dnsMessage{Action: "cache", Cache: req}, 3*time.Second)
		if err != nil {
			return nil, err
		}
		data = r.Cache
	} else if a.lanDNS != nil {
		data = a.lanDNS.manageCache(req)
	}
	if data == nil {
		return nil, errors.New("DNS 缓存状态不可用")
	}
	if req.Action == "delete" && num(data["removed"]) == 0 {
		return nil, errors.New("该记录已更新或移除，请刷新后重试")
	}
	return data, nil
}

// The caller holds the listener lock. Entries are immutable once published.
func mutateCache[K comparable](items map[K]*dnsCachedReply, req dnsCacheRequest) int {
	if req.Action == "clear" {
		n := len(items)
		clear(items)
		return n
	}
	if req.Action == "delete" {
		for k, e := range items {
			if e.id == req.ID {
				delete(items, k)
				return 1
			}
		}
	}
	return 0
}

func cacheNumbers(entries, capacity int, hits, lookups, stale uint64, enabled bool) M {
	return M{"entries": entries, "capacity": capacity, "hits": hits, "lookups": lookups, "stale_hits": stale, "enabled": enabled}
}

func (d *LANResolver) manageCache(req dnsCacheRequest) M {
	ctx, ok := d.initQueryContext(context.Background())
	if !ok {
		return nil
	}
	cfg := d.cacheConfig(d.requestPolicy(ctx))
	d.mu.Lock()
	if !d.policyCurrentLocked(ctx, d.policyGeneration) {
		d.mu.Unlock()
		return nil
	}
	direct, proxy := &d.direct, &d.proxyCache
	if req.Action != "list" {
		defer d.mu.Unlock()
		var n int
		switch req.Scope {
		case "direct":
			n = mutateCache(direct.entries, req)
		case "proxy":
			n = mutateCache(proxy.entries, req)
		default:
			return nil
		}
		if n > 0 || req.Action == "clear" {
			d.cacheEpoch++
		}
		return M{"removed": n}
	}
	out := M{"direct": cacheNumbers(len(direct.entries), cfg.Direct.Capacity, direct.cacheHits, direct.lookups, direct.stale, cfg.Direct.Enabled),
		"proxy": cacheNumbers(len(proxy.entries), cfg.Proxy.Capacity, proxy.hits, proxy.lookups, proxy.stale, cfg.Proxy.Enabled),
		"ready": d.udp != nil && d.tcp != nil}
	var rows []*dnsCachedReply
	switch req.Scope {
	case "direct":
		rows = make([]*dnsCachedReply, 0, len(direct.entries))
		for _, e := range direct.entries {
			rows = append(rows, e)
		}
	case "proxy":
		rows = make([]*dnsCachedReply, 0, len(proxy.entries))
		for _, e := range proxy.entries {
			rows = append(rows, e)
		}
	}
	d.mu.Unlock()
	if req.Scope == "" {
		return out
	}
	search := strings.ToLower(strings.TrimSpace(req.Search))
	if search != "" {
		filtered := rows[:0]
		for _, e := range rows {
			if strings.Contains(e.domain, search) {
				filtered = append(filtered, e)
			}
		}
		rows = filtered
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].id > rows[j].id })
	const size = 20
	page := max(1, min(req.Page, (len(rows)+size-1)/size))
	start := (page - 1) * size
	items := []M{}
	now := time.Now()
	for _, e := range rows[start:min(start+size, len(rows))] {
		q, _ := parseDNSQuestion(e.raw)
		state := "有效"
		if !now.Before(e.expires) {
			state = "已过期"
			if e.canServeStale(now) {
				state = "可兜底"
			}
		}
		answer := strings.Join(dnsObservationAnswers(e.raw), ", ")
		if e.negative {
			answer = "NODATA"
			if e.raw[3]&15 == 3 {
				answer = "NXDOMAIN"
			}
		}
		items = append(items, M{"id": e.id, "domain": q.name, "type": dnsTypeName(q.kind), "answer": answer, "state": state, "ttl": max(0, int(e.expires.Sub(now).Seconds()))})
	}
	out["items"], out["page"], out["total"] = items, page, len(rows)
	return out
}
