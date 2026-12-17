package gateway

import (
	"context"
	"math"
	"strconv"
)

// Bind only to a continuous lifetime in the host namespace and conntrack zone.
// A missing ID can support fresh evidence, but cannot extend its lifetime.
type routeBinding struct {
	id, tag, flowID string
	since           float64
	conflict        bool
}

func (m *ConnectionMonitor) hostTracks(ctx context.Context, withID bool) (string, error) {
	if withID {
		raw, err := m.command(ctx, "conntrack", "-L", "-o", "extended,id")
		if err == nil || ctx.Err() != nil {
			return raw, err
		}
	}
	return m.command(ctx, "conntrack", "-L", "-o", "extended")
}

func flowKey(row M) string {
	return socketMetadataKey(str(row["protocol"]), str(row["source"]), str(row["destination"]))
}

func (m *ConnectionMonitor) bindRoutes(rows []M, at, interval float64, version string, o *routeObserver) map[string]string {
	result := map[string]string{}
	next := map[string]routeBinding{}
	continuous := m.lastRouteScan > 0 && at > m.lastRouteScan && at-m.lastRouteScan <= interval+max(2., interval*0.5) && m.lastEngine == version
	for _, row := range rows {
		if row["module"] != "xray" {
			continue
		}
		key, id := flowKey(row), str(row["_ct"])
		prev, seen := m.routesByFlow[key]
		// Keep one detail identity while an expired nft counter is still
		// present. A closed or inactive connection cannot pass on its decision.
		if !yes(row["active"]) {
			if seen {
				row["id"] = prev.flowID
			}
			if len(next) < 16384 {
				next[key] = routeBinding{flowID: str(row["id"])}
			}
			continue
		}
		same := continuous && seen && id != "" && id == prev.id
		b := prev
		if !same {
			// Webhook timestamps have second precision. Never reuse evidence at or
			// before the last observation when the identity changes.
			since := math.Floor(at - min(10., max(2., interval)))
			if m.lastRouteScan > 0 && at >= m.lastRouteScan {
				since = max(since, math.Floor(m.lastRouteScan)+1)
			}
			if !continuous && m.lastRouteScan > 0 {
				since = math.Floor(at)
			}
			b = routeBinding{id: id, since: since, flowID: str(row["id"])}
			if id != "" {
				b.flowID = fingerprint(b.flowID + "|" + id + "|" + strconv.FormatFloat(at, 'f', 6, 64))
			}
		}
		row["id"] = b.flowID
		accept := func(e routeEvent) {
			if e.Inbound != "tun" || float64(e.Timestamp) < b.since || float64(e.Timestamp) > at+2 || (version != "" && e.PolicyVersion != "" && version != e.PolicyVersion) {
				return
			}
			if b.tag != "" && b.tag != e.Outbound {
				b.conflict = true
			}
			b.tag = e.Outbound
		}
		if o != nil {
			o.mu.RLock()
			for _, e := range o.events[key] {
				if float64(e.Timestamp) >= at-600 {
					accept(e)
				}
			}
			o.mu.RUnlock()
		}
		for _, e := range m.routeHints[key] {
			if float64(e.Timestamp) >= at-60 {
				accept(e)
			}
		}
		if b.conflict {
			row["route_reason"] = "conflict"
		} else if b.tag != "" {
			result[key] = b.tag
		} else if id == "" {
			row["route_reason"] = "missing_id"
		} else {
			row["route_reason"] = "missing_evidence"
		}
		if len(next) < 16384 {
			next[key] = b
		}
	}
	m.routesByFlow, m.lastRouteScan, m.lastEngine = next, at, version
	return result
}
