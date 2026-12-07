package gateway

func hostLinkState(state, carrier string) string {
	switch state {
	case "down", "lowerlayerdown", "dormant", "notpresent", "testing":
		return "down"
	}
	if carrier == "0" {
		return "down"
	}
	if state == "up" || carrier == "1" {
		return "up"
	}
	return "unknown"
}

// Live snapshots keep all interfaces. Only the history copy is filtered.
func (h *HostMonitor) filterNetworkHistory(sample M, observed bool) {
	extras := map[string]bool{}
	for _, raw := range arr(h.policy["history_extra_interfaces"]) {
		extras[str(raw)] = true
	}
	if h.linkStates == nil {
		h.linkStates = map[string]string{}
	}
	rows := []any{}
	seen := map[string]bool{}
	record := func(name, state string, physical bool) {
		previous := h.linkStates[name]
		if state == "unknown" {
			return
		}
		h.linkStates[name] = state
		if previous != "" && previous != state {
			h.pendingLinks = append(h.pendingLinks, M{"name": name, "time": sample["time"], "physical": physical, "state": state})
			if len(h.pendingLinks) > 4096 {
				h.droppedSamples.Add(1)
				h.pendingLinks = append([]M(nil), h.pendingLinks[1:]...)
			}
		}
	}
	if observed {
		for _, v := range arr(sample["interfaces"]) {
			row := obj(v)
			name := str(row["name"])
			physical := yes(row["physical"])
			if !physical && !extras[name] {
				delete(h.linkStates, name)
				continue
			}
			seen[name] = true
			state := str(row["link_state"])
			if state == "" {
				state = "unknown"
			}
			record(name, state, physical)
			if state == "up" && (row["upload_bps"] != nil || row["download_bps"] != nil) {
				rows = append(rows, row)
			}
		}
		for name := range h.linkStates {
			if !seen[name] {
				delete(h.linkStates, name)
			}
		}
	}
	sample["interfaces"] = rows
}
