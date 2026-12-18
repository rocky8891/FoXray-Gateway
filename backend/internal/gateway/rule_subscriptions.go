package gateway

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// The origin of a selector is independent of the position of its rule. Legacy
// sets keep their effective layer order until edited with the ordered editor.
func setRules(s M) []any {
	rows := arr(s["rules"])
	if !yes(s["explicit_rules"]) {
		return rows
	}
	if !yes(s["manual_order"]) {
		return orderedRoutingRules(rows)
	}
	out := make([]any, 0, len(rows))
	for _, v := range rows {
		if obj(v)["layer"] != "fallback" {
			out = append(out, v)
		}
	}
	for _, v := range rows {
		if obj(v)["layer"] == "fallback" {
			out = append(out, v)
		}
	}
	return out
}

func feedSlot(r M) string {
	if r["layer"] == "direct_exception" {
		return "exceptions"
	}
	if r["layer"] == "public_list" {
		return "main"
	}
	if str(r["feed_url"]) != "" {
		return "row-" + str(r["feed_id"])
	}
	return ""
}
func feedTime(slot string) string {
	if slot == "exceptions" {
		return "direct_exceptions_updated"
	}
	if slot == "main" {
		return "updated"
	}
	return "feed_updated"
}
func feedOwner(set M, slot string) M {
	if slot == "main" || slot == "exceptions" {
		return set
	}
	for _, v := range arr(set["rules"]) {
		if feedSlot(obj(v)) == slot {
			return obj(v)
		}
	}
	return nil
}
func feedRows(set M, slot string) []any {
	if !yes(set["explicit_rules"]) && slot == "main" {
		return arr(set["rules"])
	}
	rows := []any{}
	for _, v := range setRules(set) {
		if feedSlot(obj(v)) == slot {
			rows = append(rows, v)
		}
	}
	return rows
}
func feedHours(v any) (int, error) {
	switch v.(type) {
	case float64, int, int64:
		return integer(v, 0, 168)
	}
	return 0, errors.New("订阅间隔须为 0～168 的整数")
}
func validateFeedSettings(s M) error {
	if s["source_format"] == "ip-list" && str(s["source"]) != "" {
		if _, err := configuredGFWExceptionSource(str(s["source"])); err != nil {
			return errors.New("IP 订阅须为公开的 HTTPS 地址")
		}
	}
	if v, ok := s["exception_hours"]; ok {
		if _, err := feedHours(v); err != nil || s["profile"] != "gfwlist" {
			return errors.New("直连例外更新间隔须为 0～168 小时")
		}
	}
	seen := map[string]bool{}
	for _, v := range arr(s["rules"]) {
		r := obj(v)
		if str(r["feed_url"]) == "" {
			continue
		}
		key := str(r["feed_id"])
		if !ruleNodeID.MatchString(key) || seen[key] || !strings.HasPrefix(feedSlot(r), "row-") || (r["type"] != "domain" && r["type"] != "ip") || r["layer"] == "fallback" || r["layer"] == "direct_exception" {
			return errors.New("独立订阅仅适用于本地域名或 IP 规则，标识不可重复")
		}
		seen[key] = true
		if _, err := configuredGFWExceptionSource(str(r["feed_url"])); err != nil {
			return errors.New("规则订阅须为公开的 HTTPS 地址")
		}
		if _, err := feedHours(first(r["feed_hours"], 0)); err != nil {
			return errors.New("规则订阅间隔须为 0～168 小时")
		}
	}
	return nil
}

func feedPolicy(r M) string {
	return fingerprint([]any{r["type"], r["enabled"], r["action"], str(r["node_id"]), str(r["network"]), str(r["port"]), str(r["protocol"]), str(r["name"])})
}
func feedIdentity(r M) string {
	if key := str(r["id"]); key != "" {
		return "id:" + key
	}
	return "name:" + str(r["name"])
}

// Never adopt routing fields from a refresh. JSON feeds are matched by stable
// key, not by download order. Flat lists can span multiple 500-item rows.
func bindData(old, fresh []any, flat bool) ([]any, error) {
	conflict := errors.New("订阅与本地规则无法一一对应，请核对类型、名称和各分组策略；原规则已保留")
	if len(fresh) == 0 {
		return nil, errors.New("订阅内容为空，原规则已保留")
	}
	if len(old) == 0 {
		return fresh, nil
	}
	result := []any{}
	if !flat {
		if len(old) != len(fresh) {
			return nil, conflict
		}
		byID := map[string]M{}
		for _, v := range fresh {
			r := obj(v)
			key := feedIdentity(r)
			if byID[key] != nil {
				return nil, conflict
			}
			byID[key] = r
		}
		for _, v := range old {
			r := clone(obj(v))
			key := feedIdentity(r)
			src := byID[key]
			if src == nil || src["type"] != r["type"] {
				return nil, conflict
			}
			delete(byID, key)
			r["targets"] = src["targets"]
			result = append(result, r)
		}
		return result, nil
	}
	firstRow := obj(old[0])
	varied := false
	for _, v := range old {
		if feedPolicy(obj(v)) != feedPolicy(firstRow) {
			varied = true
		}
	}
	for i, v := range fresh {
		src := obj(v)
		if src["type"] != firstRow["type"] {
			return nil, conflict
		}
		r := clone(obj(old[min(i, len(old)-1)]))
		if varied && (len(fresh) != len(old) || fingerprint(r["targets"]) != fingerprint(src["targets"])) {
			return nil, conflict
		}
		r["targets"] = src["targets"]
		result = append(result, r)
	}
	return result, nil
}
func mergeFeed(s M, slot string, fresh []any, stamp float64) error {
	owner := feedOwner(s, slot)
	if owner == nil || slot == "" {
		return errors.New("该订阅已移除")
	}
	old := feedRows(s, slot)
	flat := slot != "main" || s["source_format"] == "domain-list" || s["source_format"] == "gfwlist-base64" || s["source_format"] == "ip-list"
	rows, err := bindData(old, fresh, flat)
	if err != nil {
		return err
	}
	if strings.HasPrefix(slot, "row-") {
		if len(rows) != 1 {
			return errors.New("单条规则订阅最多 500 个目标，请使用规则集订阅较大的列表")
		}
		owner["targets"] = obj(rows[0])["targets"]
		owner["feed_updated"] = stamp
		return nil
	}
	for _, v := range rows {
		r := obj(v)
		if slot == "main" {
			r["layer"] = "public_list"
		} else {
			r["layer"] = "direct_exception"
			r["source_kind"] = "gfwlist_exceptions"
		}
	}
	current := setRules(s)
	out := make([]any, 0, len(current)+len(rows))
	n := 0
	for _, v := range current {
		if feedSlot(obj(v)) != slot {
			out = append(out, v)
			continue
		}
		if n < len(rows) {
			out = append(out, rows[n])
		}
		n++
		if n == len(old) && n < len(rows) {
			out = append(out, rows[n:]...)
		}
	}
	if len(old) == 0 {
		pos := len(out)
		for i, v := range out {
			layer := str(obj(v)["layer"])
			if layer == "fallback" || slot == "exceptions" && (layer == "builtin" || layer == "public_list") {
				pos = i
				break
			}
		}
		out = append(out[:pos], append(rows, out[pos:]...)...)
	}
	s["rules"] = out
	owner[feedTime(slot)] = stamp
	return nil
}

// Checkpoints contain selectors only, never a copy of local routing policy.
// Alternate two private slots per feed. The pointer commits with config.json,
// so a failed apply cannot replace the last known good checkpoint.
func (a *App) feedPath(setID, slot string, index int) string {
	return filepath.Join(a.base, "private", "rule-data", fmt.Sprintf("%x-%d.json", sha256.Sum256([]byte(setID+":"+slot)), index))
}
func feedData(rows []any) []any {
	data := make([]any, 0, len(rows))
	for _, v := range rows {
		r := obj(v)
		data = append(data, M{"id": str(r["id"]), "name": str(r["name"]), "type": r["type"], "targets": r["targets"]})
	}
	return data
}
func ruleSetByID(c M, key string) M {
	for _, v := range arr(c["rule_sets"]) {
		if obj(v)["id"] == key {
			return obj(v)
		}
	}
	return nil
}
func listSlots(s M) []string {
	slots := []string{"main"}
	if s["profile"] == "gfwlist" {
		slots = append(slots, "exceptions")
	}
	for _, v := range arr(s["rules"]) {
		if k := feedSlot(obj(v)); strings.HasPrefix(k, "row-") {
			slots = append(slots, k)
		}
	}
	return slots
}
func (a *App) checkpointFeeds(before, after M) error {
	for _, v := range arr(after["rule_sets"]) {
		s := obj(v)
		key := str(s["id"])
		prev := ruleSetByID(before, key)
		delete(s, "feed_previous")
		if prev == nil {
			continue
		}
		slots := M{}
		for _, slot := range listSlots(s) {
			old, cur := feedOwner(prev, slot), feedOwner(s, slot)
			if old == nil || cur == nil {
				continue
			}
			if record := obj(prev["feed_previous"])[slot]; record != nil {
				slots[slot] = record
			}
			field := feedTime(slot)
			if num(cur[field]) < num(old[field]) {
				return errors.New("订阅已更新，请重新加载规则集后再保存")
			}
			if num(old[field]) == num(cur[field]) {
				continue
			}
			rows := feedRows(prev, slot)
			if len(rows) == 0 {
				continue
			}
			oldData := feedData(rows)
			if fingerprint(oldData) == fingerprint(feedData(feedRows(s, slot))) {
				continue
			}
			idx := 1 - int(num(obj(slots[slot])["index"]))
			if err := writeJSON(a.feedPath(key, slot, idx), oldData); err != nil {
				return fmt.Errorf("保存规则订阅回退数据失败: %w", err)
			}
			slots[slot] = M{"index": idx, "digest": fingerprint(oldData)}
		}
		if len(slots) > 0 {
			s["feed_previous"] = slots
		}
	}
	return nil
}
func (a *App) previousFeed(key, slot string) ([]any, error) {
	a.mu.RLock()
	meta := clone(obj(obj(ruleSetByID(a.cfg, key)["feed_previous"])[slot]))
	a.mu.RUnlock()
	var data []any
	if meta["digest"] == nil || readJSON(a.feedPath(key, slot, int(num(meta["index"]))), &data) != nil || fingerprint(data) != meta["digest"] {
		return nil, errors.New("没有可用的上一版订阅数据")
	}
	return data, nil
}

func (a *App) fetchFeed(ctx context.Context, s M, slot string) ([]any, error) {
	switch slot {
	case "exceptions":
		result, err := a.previewGFWListExceptions(ctx, M{"profile": s["profile"], "id": s["id"], "source": s["direct_exceptions_source"]})
		return arr(result["rules"]), err
	case "main":
		if s["source_format"] != "ip-list" && !yes(s["explicit_rules"]) {
			return a.downloadRuleSet(ctx, s)
		}
		result, err := a.previewRuleSetUpdate(ctx, M{"profile": s["profile"], "id": s["id"], "source": s["source"], "source_format": s["source_format"]})
		return arr(result["rules"]), err
	default:
		owner := feedOwner(s, slot)
		raw, e := downloadPublicFeed(ctx, str(owner["feed_url"]), 2048)
		if e != nil {
			return nil, e
		}
		return decodeRuleSource([]byte(raw), M{"source_format": str(owner["type"]) + "-list", "profile": s["profile"]})
	}
}

func (a *App) refreshList(ctx context.Context, s M, slot string, rollback bool) error {
	var data []any
	var err error
	if rollback {
		data, err = a.previousFeed(str(s["id"]), slot)
	} else {
		data, err = a.fetchFeed(ctx, s, slot)
	}
	if err != nil {
		return err
	}
	if !yes(s["explicit_rules"]) {
		if slot != "main" || len(data) == 0 {
			return errors.New("请先保存规则集的分流配置")
		}
		if len(arr(s["rules"])) > 0 {
			data, err = bindData(arr(s["rules"]), data, s["source_format"] != "json" && str(s["source_format"]) != "")
			if err != nil {
				return err
			}
		}
		s["rules"], s["updated"] = data, now()
	} else if err = mergeFeed(s, slot, data, now()); err != nil {
		return err
	}
	return validateRuleSetRules(s)
}
