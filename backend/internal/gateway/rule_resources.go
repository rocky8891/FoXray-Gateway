package gateway

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Only manifests travel in configuration. Immutable selector files are
// content addressed; no caller can supply a file name or routing policy.
func resources(c M) M { return obj(obj(c["geo_library"])["resources"]) }
func (a *App) resourcePath(hash string) string {
	return filepath.Join(a.base, "private", "rule-resources", hash+".txt")
}
func resourceHash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func (a *App) resourceTargets(entry M) ([]string, error) {
	h := str(entry["sha256"])
	if !geoDigest.MatchString(h) {
		return nil, errors.New("共享列表不存在，请检查订阅引用")
	}
	data, e := os.ReadFile(a.resourcePath(h))
	if e != nil || resourceHash(data) != h {
		return nil, errors.New("共享列表缺失或校验失败：" + str(entry["name"]))
	}
	return strings.Split(string(data), "\n"), nil
}
func resourceDiff(before, after []string) M {
	old := make(map[string]bool, len(before))
	for _, s := range before {
		old[s] = true
	}
	added := 0
	sample := []string{}
	for _, s := range after {
		if !old[s] {
			added++
			if len(sample) < 6 {
				sample = append(sample, "+ "+s)
			}
		} else {
			delete(old, s)
		}
	}
	for s := range old {
		if len(sample) >= 12 {
			break
		}
		sample = append(sample, "− "+s)
	}
	return M{"count": len(after), "added": added, "removed": len(old), "sample": sample,
		"abnormal": len(before) > 0 && (len(old)*100 > len(before)*30 || added > len(before))}
}
func (a *App) resourceView(q url.Values) M {
	lib := a.geoLibrary()
	entries := obj(lib["resources"])
	if key := q.Get("id"); key != "" {
		targets, e := a.resourceTargets(obj(entries[key]))
		if e != nil {
			return M{"error": e.Error()}
		}
		search := strings.ToLower(strings.TrimSpace(q.Get("q")))
		count := 0
		items := []string{}
		for _, s := range targets {
			if search != "" && !strings.Contains(strings.ToLower(s), search) {
				continue
			}
			count++
			if len(items) < 100 {
				items = append(items, s)
			}
		}
		return M{"matches": count, "items": items}
	}
	ids := []string{}
	for k := range entries {
		ids = append(ids, k)
	}
	slices.Sort(ids)
	rows := []M{}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, k := range ids {
		entry := obj(entries[k])
		entry["revision"] = fingerprint(entry)
		entry["refs"] = resourceRefs(a.cfg, k)
		rows = append(rows, entry)
	}
	return M{"items": rows}
}
func resourceRefs(cfg M, key string) []string {
	refs := []string{}
	sets := append(slices.Clone(arr(cfg["rule_sets"])), M{"name": "自定义", "rules": cfg["custom_rules"]})
	for _, v := range sets {
		s := obj(v)
		for _, v := range arr(s["rules"]) {
			r := obj(v)
			if r["type"] == "subscription" && slices.Contains(dnsOnlyStrings(r["targets"]), key) {
				refs = append(refs, str(s["name"])+" · "+str(r["name"]))
			}
		}
	}
	return refs
}
func (a *App) updateResource(ctx context.Context, d M, automatic bool, uiAction string) (M, error) {
	op, key := str(d["operation"]), str(d["id"])
	if !ruleNodeID.MatchString(key) {
		return nil, errors.New("无效的订阅标识")
	}
	lib := a.geoLibrary()
	entries := obj(lib["resources"])
	old := obj(entries[key])
	if (len(old) > 0 && str(d["revision"]) != fingerprint(old)) || (len(old) == 0 && str(d["revision"]) != "") {
		return nil, errors.New("订阅已变化，请刷新")
	}
	var data []byte
	var next M
	switch op {
	case "schedule":
		h, e := feedHours(d["hours"])
		if e != nil || d["hours"] == nil || len(old) == 0 {
			return nil, errors.New("请核对订阅和更新间隔")
		}
		next = clone(old)
		next["hours"] = h
	case "rollback":
		next = clone(obj(old["previous"]))
		if len(next) == 0 {
			return nil, errors.New("没有上一版")
		}
		if _, e := a.resourceTargets(next); e != nil {
			return nil, e
		}
		next["hours"] = 0
	case "delete":
		if len(old) == 0 {
			return nil, errors.New("订阅不存在")
		}
	case "preview", "apply":
		kind, name, source := str(d["kind"]), strings.TrimSpace(str(d["name"])), strings.TrimSpace(str(d["source"]))
		hours, e := feedHours(d["hours"])
		if e != nil || len(name) == 0 || len([]rune(name)) > 64 || kind != "domain" && kind != "ip" || len(old) > 0 && old["kind"] != kind {
			return nil, errors.New("请核对名称、类型和更新间隔")
		}
		if len(old) == 0 && len(entries) >= 32 {
			return nil, errors.New("最多 32 个共享列表")
		}
		if _, err := warpFeedURL(source); err != nil {
			return nil, errors.New("请填写公开的 HTTPS 地址")
		}
		for k, v := range entries {
			if k != key && (strings.EqualFold(str(obj(v)["name"]), name) || obj(v)["source"] == source) {
				return nil, errors.New("已存在同名或同地址的共享订阅，请直接引用")
			}
		}
		raw, e := downloadPublicFeedWithTimeout(ctx, source, 8192, 45*time.Second, true)
		if e != nil {
			return nil, e
		}
		rows, e := decodeRuleSource([]byte(raw), M{"source_format": kind + "-list"})
		if e != nil {
			return nil, e
		}
		targets := []string{}
		for _, r := range rows {
			targets = append(targets, dnsOnlyStrings(obj(r)["targets"])...)
		}
		var prev []string
		if len(old) > 0 {
			prev, e = a.resourceTargets(old)
			if e != nil {
				return nil, e
			}
		}
		data = []byte(strings.Join(targets, "\n"))
		next = M{"id": key, "name": name, "kind": kind, "source": source, "hours": hours, "sha256": resourceHash(data), "count": len(targets)}
		if automatic && old["sha256"] == next["sha256"] {
			return M{"ok": true}, nil
		}
		diff := resourceDiff(prev, targets)
		diff["token"] = fingerprint([]any{next, old})
		if op == "preview" {
			return diff, nil
		}
		if !automatic && str(d["token"]) != diff["token"] {
			return nil, errors.New("内容或设置已变化，请重新预览")
		}
		if yes(diff["abnormal"]) && (automatic || !yes(d["confirm"])) {
			return nil, errors.New("订阅变化过大，保留原数据，请手动核对差异")
		}
		next["updated"] = now()
	default:
		return nil, errors.New("无效的订阅操作")
	}

	a.mutate.Lock()
	defer a.mutate.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if fingerprint(a.geoLibrary()) != fingerprint(lib) {
		return nil, errors.New("规则库已更新，请重新加载")
	}
	if op == "delete" {
		a.mu.RLock()
		refs := resourceRefs(a.cfg, key)
		a.mu.RUnlock()
		if len(refs) > 0 {
			return nil, errors.New("仍有规则引用：" + strings.Join(refs, "、"))
		}
		delete(entries, key)
	} else {
		if data != nil {
			if err := atomicFile(a.resourcePath(str(next["sha256"])), data, 0600); err != nil {
				return nil, err
			}
		}
		if len(old) > 0 {
			if old["sha256"] != next["sha256"] || op == "rollback" {
				delete(old, "previous")
				next["previous"] = old
			} else if old["previous"] != nil {
				next["previous"] = old["previous"]
			}
		}
		entries[key] = next
	}
	lib["resources"] = entries
	err := a.saveXraySettingsLocked(M{"geo_library": lib}, uiAction)
	// Only collect unreferenced content in our private store, under mutation lock.
	keep := map[string]bool{}
	for _, v := range obj(a.geoLibrary()["resources"]) {
		r := obj(v)
		keep[str(r["sha256"])] = true
		keep[str(obj(r["previous"])["sha256"])] = true
	}
	dir := filepath.Dir(a.resourcePath("x"))
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if h, ok := strings.CutSuffix(f.Name(), ".txt"); ok && geoDigest.MatchString(h) && !keep[h] && f.Type().IsRegular() {
			_ = os.Remove(a.resourcePath(h))
		}
	}
	return M{"ok": err == nil}, err
}
func (a *App) autoResource(ctx context.Context, key string) error {
	return a.runFeed("@resource:"+key, func() error {
		e := obj(obj(a.geoLibrary()["resources"])[key])
		if num(e["hours"]) < 1 {
			return errors.New("订阅已暂停")
		}
		e["revision"] = fingerprint(e)
		e["operation"] = "apply"
		_, err := a.updateResource(ctx, e, true, "")
		return err
	})
}
