package gateway

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type feedTracker struct {
	mu      sync.Mutex
	records M
	running map[string]bool
}

func (a *App) loadFeedTrackerLocked() {
	ft := &a.feeds
	if ft.records != nil {
		return
	}
	ft.records = M{}
	ft.running = map[string]bool{}
	_ = readJSON(filepath.Join(a.base, "private", "rule-feed-status.json"), &ft.records)
	if ft.records == nil {
		ft.records = M{}
	}
}
func (a *App) feedStatus() M {
	ft := &a.feeds
	ft.mu.Lock()
	defer ft.mu.Unlock()
	a.loadFeedTrackerLocked()
	return clone(ft.records)
}
func (a *App) subscriptionStatus() M {
	status := a.feedStatus()
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, v := range arr(a.cfg["rule_sets"]) {
		s := obj(v)
		for _, slot := range listSlots(s) {
			k := str(s["id"]) + ":" + slot
			if status[k] == nil {
				status[k] = M{}
			}
			obj(status[k])["applied"] = num(feedOwner(s, slot)[feedTime(slot)])
		}
	}
	return status
}
func (a *App) runFeed(key string, fn func() error) error {
	ft := &a.feeds
	ft.mu.Lock()
	a.loadFeedTrackerLocked()
	if ft.running[key] {
		ft.mu.Unlock()
		return errors.New("该订阅正在更新")
	}
	ft.running[key] = true
	ft.mu.Unlock()
	err := fn()
	ft.mu.Lock()
	defer ft.mu.Unlock()
	delete(ft.running, key)
	status := "已更新"
	if err != nil {
		status = "更新失败，保留原数据"
	}
	ft.records[key] = M{"at": now(), "status": status}
	if len(ft.records) > 512 {
		oldest := ""
		for k, v := range ft.records {
			if oldest == "" || num(obj(v)["at"]) < num(obj(ft.records[oldest])["at"]) {
				oldest = k
			}
		}
		delete(ft.records, oldest)
	}
	_ = writeJSON(filepath.Join(a.base, "private", "rule-feed-status.json"), ft.records)
	return err
}

// Draft preview does not install data. Only a previously accepted identity may
// be used for rollback; do not take checkpoint paths from the browser.
func (a *App) previewFeed(ctx context.Context, d M) (M, error) {
	s, slot := obj(d["set"]), str(d["slot"])
	if !ruleNodeID.MatchString(str(s["id"])) || !yes(s["explicit_rules"]) || !(slot == "main" || slot == "exceptions" || strings.HasPrefix(slot, "row-")) || feedOwner(s, slot) == nil {
		return nil, errors.New("无效的规则订阅")
	}
	if err := validateFeedSettings(s); err != nil {
		return nil, err
	}
	refs := map[string]bool{}
	for _, v := range arr(s["rules"]) {
		if ref := str(obj(v)["targets_ref"]); ref != "" {
			refs[ref] = true
		}
	}
	a.mu.RLock()
	err := hydrateRuleTargets(M{"rule_sets": []any{s}}, a.cfg)
	a.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	before := feedItems(s, slot)
	if err := a.refreshList(ctx, s, slot, yes(d["rollback"])); err != nil {
		return nil, err
	}
	if yes(d["rollback"]) && strings.HasPrefix(slot, "row-") {
		feedOwner(s, slot)["feed_hours"] = 0
	}
	diff := resourceDiff(before, feedItems(s, slot))
	// Preserve compact references only for content supplied as a reference.
	for i, v := range arr(s["rules"]) {
		if len(refs) > 0 && refs[fingerprint(obj(v)["targets"])] {
			arr(s["rules"])[i] = compactRuleRows([]any{v})[0]
		}
	}
	return M{"diff": diff, "rules": s["rules"], "updated": feedOwner(s, slot)[feedTime(slot)]}, nil
}

func feedItems(s M, slot string) []string {
	var values []string
	for _, r := range feedRows(s, slot) {
		values = append(values, dnsOnlyStrings(obj(r)["targets"])...)
	}
	return uniq(values)
}
func (a *App) updateList(ctx context.Context, j *Job, key, slot string, automatic bool) error {
	a.mu.RLock()
	original := clone(ruleSetByID(a.cfg, key))
	a.mu.RUnlock()
	if original == nil || feedOwner(original, slot) == nil {
		return errors.New("订阅已移除")
	}
	if automatic && listHours(original, slot) == 0 {
		return errors.New("订阅已暂停")
	}
	if slot == "main" && str(original["source"]) == "" {
		return errors.New("规则集没有更新地址")
	}
	return a.runFeed(key+":"+slot, func() error {
		a.stage(j, "正在下载并校验订阅")
		updated := clone(original)
		if e := a.refreshList(ctx, updated, slot, false); e != nil {
			return e
		}
		if automatic {
			before, after := feedItems(original, slot), feedItems(updated, slot)
			if yes(resourceDiff(before, after)["abnormal"]) {
				return errors.New("订阅增删异常，请手动预览")
			}
			if slices.Equal(before, after) && fingerprint(feedData(feedRows(original, slot))) == fingerprint(feedData(feedRows(updated, slot))) {
				return nil
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		a.mutate.Lock()
		defer a.mutate.Unlock()
		a.mu.RLock()
		sets := clone(arr(a.cfg["rule_sets"]))
		a.mu.RUnlock()
		for i, v := range sets {
			if obj(v)["id"] != key {
				continue
			}
			if fingerprint(v) != fingerprint(original) {
				return errors.New("规则集已被编辑，取消过期更新")
			}
			sets[i] = updated
			if err := a.saveXraySettingsLocked(M{"rule_sets": sets}, uiActionFromContext(ctx)); err != nil {
				return err
			}
			a.audit("rules.update", "规则集已更新", true, M{"id": key, "count": len(arr(updated["rules"]))}, uiActionFromContext(ctx))
			return nil
		}
		return errors.New("规则集已删除，取消更新")
	})
}

func listHours(set M, slot string) float64 {
	switch slot {
	case "main":
		if !yes(set["auto_update"]) {
			return 0
		}
		return num(first(set["interval_hours"], 24))
	case "exceptions":
		return num(set["exception_hours"])
	default:
		return num(feedOwner(set, slot)["feed_hours"])
	}
}
func (a *App) setGeoHours(d M, uiAction string) error {
	k := str(d["kind"])
	hours, e := feedHours(d["hours"])
	if _, ok := geoSources[k]; !ok || e != nil || d["hours"] == nil {
		return errors.New("请选择订阅，间隔须为 0～168 小时")
	}
	a.mutate.Lock()
	defer a.mutate.Unlock()
	lib := a.geoLibrary()
	entry := obj(lib[k])
	if str(d["sha256"]) != str(entry["sha256"]) {
		return errors.New("共享规则库已变更，请刷新后重试")
	}
	if hours > 0 {
		if _, err := warpFeedURL(str(entry["source"])); err != nil || str(entry["sha256"]) == "" {
			return errors.New("请先下载并应用在线规则库")
		}
	}
	lib[k+"_hours"] = hours
	return a.saveXraySettingsLocked(M{"geo_library": lib}, uiAction)
}

// Each scheduled download uses a private candidate; do not overwrite the
// pending preview that another administrator may be reviewing.
func (a *App) updateGeoFeed(ctx context.Context, k string) error {
	return a.runFeed("geo:"+k, func() error {
		lib := a.geoLibrary()
		hours := num(lib[k+"_hours"])
		current := obj(lib[k])
		if hours < 1 || hours > 168 {
			return errors.New("自动更新已关闭")
		}
		raw, err := downloadPublicFeedWithTimeout(ctx, str(current["source"]), geoMaxBytes>>10, geoDownloadTimeout, true)
		if err != nil {
			return err
		}
		return a.installGeoFeed(ctx, k, lib, []byte(raw))
	})
}
func (a *App) installGeoFeed(ctx context.Context, k string, base M, b []byte) error {
	if len(b) == 0 || len(b) > geoMaxBytes {
		return errors.New("规则库大小无效")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(b))
	groups, e := parseGeo(k, b)
	if e != nil {
		return e
	}
	if previous := obj(base[k]); num(previous["tags"]) > 0 {
		n := num(previous["tags"])
		if float64(len(groups)) < n*0.7 || float64(len(groups)) > n*2 {
			return errors.New("标签数量异常，请手动预览")
		}
	}
	a.mutate.Lock()
	defer a.mutate.Unlock()
	lib := a.geoLibrary()
	if fingerprint(lib[k]) != fingerprint(base[k]) || num(lib[k+"_hours"]) != num(base[k+"_hours"]) {
		return errors.New("共享规则库或计划已变更，取消过期更新")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if hash == obj(lib[k])["sha256"] {
		return nil
	}
	if err := atomicFile(a.geoPath(hash), b, 0600); err != nil {
		return err
	}
	defer a.pruneGeoLibrary()
	lib[k+"_previous"] = lib[k]
	lib[k] = M{"sha256": hash, "source": obj(base[k])["source"], "updated": now(), "tags": len(groups), "bytes": len(b)}
	return a.saveXraySettingsLocked(M{"geo_library": lib})
}

type feedTask struct {
	key, slot string
	at        float64
}

func (a *App) nextFeed() *feedTask {
	statuses := a.feedStatus()
	a.mu.RLock()
	defer a.mu.RUnlock()
	var pick *feedTask
	consider := func(key, slot string, last, hours float64) {
		if hours < 1 || hours > 168 {
			return
		}
		at := max(last, num(obj(statuses[key+":"+slot])["at"])) + hours*3600
		if at <= now() && (pick == nil || at < pick.at) {
			pick = &feedTask{key, slot, at}
		}
	}
	lib := obj(a.cfg["geo_library"])
	for _, k := range []string{"geoip", "geosite"} {
		consider("geo", k, num(obj(lib[k])["updated"]), num(lib[k+"_hours"]))
	}
	for k, v := range obj(lib["resources"]) {
		consider("@resource", k, num(obj(v)["updated"]), num(obj(v)["hours"]))
	}
	for _, v := range arr(a.cfg["rule_sets"]) {
		s := obj(v)
		for _, slot := range listSlots(s) {
			consider(str(s["id"]), slot, num(feedOwner(s, slot)[feedTime(slot)]), listHours(s, slot))
		}
	}
	return pick
}
func (a *App) ruleSetLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			if captureMaintenanceActive(a.base) || !a.moduleEnabled("xray") && !a.moduleEnabled("warp") {
				continue
			}
			if task := a.nextFeed(); task != nil {
				done := make(chan struct{})
				_, e := a.submitAutomatic("更新规则订阅", "rules.update", func(ctx context.Context, j *Job) error {
					defer close(done)
					if task.key == "@resource" {
						return a.autoResource(ctx, task.slot)
					}
					if task.slot == "geoip" || task.slot == "geosite" {
						return a.updateGeoFeed(ctx, task.slot)
					}
					return a.updateList(ctx, j, task.key, task.slot, true)
				})
				if e == nil {
					select {
					case <-a.ctx.Done():
						return
					case <-done:
					}
				}
			}
		}
	}
}
