package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const geoMaxBytes = 64 << 20
const geoDownloadTimeout = 300 * time.Second

var geoTag = regexp.MustCompile(`^[a-z0-9][a-z0-9_!.-]{0,127}$`)
var geoDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var geoSources = map[string]string{"geoip": "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/geoip.dat", "geosite": "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/geosite.dat"}

// Decode the published GeoIPList and GeoSiteList protobuf wire format.
func geoFields(b []byte, visit func(int, []byte, uint64) error) error {
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 || key>>3 == 0 {
			return errors.New("无效的 Geo 数据字段")
		}
		b = b[n:]
		var v []byte
		var u uint64
		switch key & 7 {
		case 0:
			u, n = binary.Uvarint(b)
			if n <= 0 {
				return errors.New("无效的 Geo 数据整数")
			}
			b = b[n:]
		case 2:
			u, n = binary.Uvarint(b)
			if n <= 0 || u > uint64(len(b)-n) {
				return errors.New("无效的 Geo 数据长度")
			}
			b = b[n:]
			v = b[:int(u)]
			b = b[int(u):]
		case 1, 5:
			n = 8
			if key&7 == 5 {
				n = 4
			}
			if len(b) < n {
				return errors.New("Geo 数据截断")
			}
			b = b[n:]
		default:
			return errors.New("不支持的 Geo 数据字段")
		}
		if err := visit(int(key>>3), v, u); err != nil {
			return err
		}
	}
	return nil
}

func parseGeo(kind string, b []byte) (map[string][]string, error) {
	groups := map[string][]string{}
	err := geoFields(b, func(f int, entry []byte, _ uint64) error {
		if f != 1 {
			return nil
		}
		var tag string
		var values []string
		inverse := false
		err := geoFields(entry, func(f int, v []byte, u uint64) error {
			switch f {
			case 1:
				tag = strings.ToLower(string(v))
			case 3:
				inverse = kind == "geoip" && u != 0
			case 2:
				var a, c []byte
				var t, p uint64
				if err := geoFields(v, func(k int, v []byte, u uint64) error {
					if k == 1 {
						a, t = v, u
					}
					if k == 2 {
						c, p = v, u
					}
					return nil
				}); err != nil {
					return err
				}
				if kind == "geoip" {
					ip, ok := netip.AddrFromSlice(a)
					if !ok || p > uint64(ip.BitLen()) {
						return errors.New("无效 GeoIP 网段")
					}
					values = append(values, netip.PrefixFrom(ip, int(p)).Masked().String())
				} else {
					if t > 3 || len(c) == 0 || len(c) > 4096 {
						return errors.New("无效 GeoSite 域名")
					}
					if t == 1 {
						if _, e := regexp.Compile(string(c)); e != nil {
							return errors.New("无效 GeoSite 正则")
						}
					}
					values = append(values, []string{"keyword:", "regexp:", "domain:", "full:"}[t]+string(c))
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		if !inverse && geoTag.MatchString(tag) && len(values) > 0 {
			if _, ok := groups[tag]; ok {
				return errors.New("Geo 数据包含重复标签")
			}
			groups[tag] = values
		}
		return nil
	})
	if err == nil && len(groups) == 0 {
		err = errors.New("Geo 数据未包含可用标签")
	}
	return groups, err
}

type geoCacheEntry struct {
	hash   string
	size   int64
	modAt  int64
	groups map[string][]string
}

func (a *App) geoPath(hash string) string {
	return filepath.Join(a.base, "private", "geo-library", hash+".dat")
}
func (a *App) geoRead(kind string, entry M) (map[string][]string, error) {
	hash := str(entry["sha256"])
	if !geoDigest.MatchString(hash) {
		return nil, errors.New("请先安装共享 " + kind + " 规则库")
	}
	path := a.geoPath(hash)
	info, statErr := os.Stat(path)
	if statErr != nil || info.Size() > 64<<20 {
		return nil, errors.New("共享规则库文件不可用或校验失败")
	}
	a.geoCacheMu.Lock()
	if cached, ok := a.geoCache[kind]; ok && cached.hash == hash && cached.size == info.Size() && cached.modAt == info.ModTime().UnixNano() {
		groups := cached.groups
		a.geoCacheMu.Unlock()
		return groups, nil
	}
	a.geoCacheMu.Unlock()
	b, e := os.ReadFile(path)
	if e != nil || len(b) > 64<<20 || fmt.Sprintf("%x", sha256.Sum256(b)) != hash {
		return nil, errors.New("共享规则库文件不可用或校验失败")
	}
	groups, err := parseGeo(kind, b)
	if err != nil {
		return nil, err
	}
	a.geoCacheMu.Lock()
	if a.geoCache == nil {
		a.geoCache = map[string]geoCacheEntry{}
	}
	a.geoCache[kind] = geoCacheEntry{hash: hash, size: info.Size(), modAt: info.ModTime().UnixNano(), groups: groups}
	a.geoCacheMu.Unlock()
	return groups, nil
}
func geoKind(r M) string {
	k := str(r["type"])
	if k == "geoip" || k == "geosite" {
		return k
	}
	return ""
}
func (a *App) resolveGeoRules(c M, rules []any) ([]any, error) {
	db := map[string]map[string][]string{}
	out := make([]any, 0, len(rules))
	expanded := 0
	cache := map[string][]string{}
	for _, v := range rules {
		r := obj(v)
		kind := geoKind(r)
		if r["type"] == "subscription" {
			row := clone(r)
			selectors := []any{}
			seen := map[string]bool{}
			typ := ""
			for _, key := range arr(r["targets"]) {
				entry := obj(resources(c)[str(key)])
				if entry["kind"] != "domain" && entry["kind"] != "ip" {
					return nil, fmt.Errorf("规则 %s 引用不存在的共享订阅", str(r["name"]))
				}
				if typ != "" && typ != entry["kind"] {
					return nil, errors.New("同一条规则不能混合域名与 IP 订阅")
				}
				typ = str(entry["kind"])
				h := str(entry["sha256"])
				if cache[h] == nil {
					items, err := a.resourceTargets(entry)
					if err != nil {
						return nil, err
					}
					cache[h] = items
				}
				expanded += len(cache[h])
				if expanded > 1000000 {
					return nil, errors.New("规则集引用目标超过 100 万项")
				}
				for _, s := range cache[h] {
					if !seen[s] {
						selectors = append(selectors, s)
						seen[s] = true
					}
				}
			}
			if len(selectors) == 0 {
				return nil, errors.New("订阅引用不能为空")
			}
			row["type"], row["targets"] = typ, selectors
			out = append(out, row)
			continue
		}
		if kind == "" {
			out = append(out, v)
			continue
		}
		if db[kind] == nil {
			var e error
			db[kind], e = a.geoRead(kind, obj(obj(c["geo_library"])[kind]))
			if e != nil {
				return nil, e
			}
		}
		var targets []any
		for _, v := range arr(r["targets"]) {
			tag := str(v)
			values := db[kind][tag]
			if len(values) == 0 {
				return nil, fmt.Errorf("共享规则库缺少标签 %s:%s", kind, tag)
			}
			expanded += len(values)
			if expanded > 1000000 {
				return nil, errors.New("规则集引用的 Geo 条目过多")
			}
			for _, value := range values {
				targets = append(targets, value)
			}
		}
		row := clone(r)
		row["type"] = "domain"
		if kind == "geoip" {
			row["type"] = "ip"
		}
		row["targets"] = targets
		out = append(out, row)
	}
	return out, nil
}
func (a *App) validateGeoReferences(c M) error {
	if _, err := a.resolveGeoRules(c, arr(c["custom_rules"])); err != nil {
		return err
	}
	for _, s := range arr(c["rule_sets"]) {
		if _, err := a.resolveGeoRules(c, arr(obj(s)["rules"])); err != nil {
			return err
		}
	}
	return nil
}
func configuredGeoStrategy(c M) string {
	if strategy := str(c["geo_strategy"]); strategy != "" {
		return strategy
	}
	for _, v := range arr(c["rule_sets"]) {
		r := obj(v)
		if str(r["id"]) != "" && r["id"] == c["active_rule_set"] && str(r["geo_strategy"]) != "" {
			return str(r["geo_strategy"])
		}
	}
	return "AsIs"
}
func activeGeoStrategy(c M) string {
	for _, v := range activeRules(c) {
		if geoKind(obj(v)) == "geoip" && yes(obj(v)["enabled"]) {
			return configuredGeoStrategy(c)
		}
	}
	return "AsIs"
}
func (a *App) geoLibrary() M {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return clone(obj(a.cfg["geo_library"]))
}
func (a *App) geoView(kind, tag string) M {
	q := url.Values{}
	q.Set("kind", kind)
	if tag != "" {
		q.Set("tag", tag)
	}
	return a.geoViewQuery(q)
}
func (a *App) geoViewQuery(q url.Values) M {
	kind := q.Get("kind")
	tag := strings.ToLower(strings.TrimSpace(q.Get("tag")))
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	if pageSize < 1 {
		pageSize = 50
	}
	if pageSize > 500 {
		pageSize = 500
	}
	lib := a.geoLibrary()
	delete(lib, "resources")
	a.mu.RLock()
	strategy, shared := configuredGeoStrategy(a.cfg), str(a.cfg["geo_strategy"]) != ""
	a.mu.RUnlock()
	result := M{"library": lib, "sources": geoSources, "geo_strategy": strategy, "geo_strategy_shared": shared, "installed": false}
	if kind != "geoip" && kind != "geosite" {
		return result
	}
	groups, e := a.geoRead(kind, obj(lib[kind]))
	if e != nil {
		return result
	}
	result["installed"] = true
	tags := make([]string, 0, len(groups))
	for k := range groups {
		tags = append(tags, k)
	}
	sort.Strings(tags)
	result["tags"] = tags
	if tag != "" {
		rows := groups[tag]
		result["tag"] = tag
		result["tag_found"] = len(rows) > 0
		result["total_count"] = len(rows)
		filtered := rows
		if search != "" && len(rows) > 0 {
			filtered = make([]string, 0, min(len(rows), 256))
			for _, item := range rows {
				if strings.Contains(strings.ToLower(item), search) {
					filtered = append(filtered, item)
				}
			}
		}
		total := len(filtered)
		pages := max(1, (total+pageSize-1)/pageSize)
		if page > pages {
			page = pages
		}
		start := min((page-1)*pageSize, total)
		end := min(start+pageSize, total)
		items := []string{}
		if end > start {
			items = append(items, filtered[start:end]...)
		}
		result["count"] = total
		result["page"] = page
		result["page_size"] = pageSize
		result["items"] = items
	}
	return result
}
func (a *App) geoPreview(ctx context.Context, d M) (M, error) {
	kind := str(d["kind"])
	fallback, ok := geoSources[kind]
	if !ok {
		return nil, errors.New("共享规则库类型无效")
	}
	source := strings.TrimSpace(str(d["source"]))
	if source == "" {
		source = fallback
	}
	data, e := downloadPublicFeedWithTimeout(ctx, source, geoMaxBytes>>10, geoDownloadTimeout, true)
	if e != nil {
		return nil, e
	}
	return a.geoStage(kind, source, "", []byte(data), str(d["job_id"]))
}

func (a *App) geoStage(kind, source, filename string, b []byte, jobID string) (M, error) {
	if _, ok := geoSources[kind]; !ok {
		return nil, errors.New("共享规则库类型无效")
	}
	if len(b) == 0 || len(b) > geoMaxBytes {
		return nil, errors.New("规则库文件为空或超过 64 MiB")
	}
	groups, e := parseGeo(kind, b)
	if e != nil {
		return nil, e
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(b))
	token := fmt.Sprintf("%x", sha256.Sum256([]byte(kind+"\n"+hash+"\n"+source)))
	a.mutate.Lock()
	defer a.mutate.Unlock()
	if e = atomicFile(a.geoPath(hash), b, 0600); e != nil {
		return nil, e
	}
	entry := M{"sha256": hash, "source": source, "updated": now(), "tags": len(groups), "bytes": len(b)}
	if filename != "" {
		entry["filename"] = filename
	}
	a.mu.RLock()
	cfg := clone(a.cfg)
	a.mu.RUnlock()
	var affected, missing []string
	sets := append([]any{}, arr(cfg["rule_sets"])...)
	sets = append(sets, M{"name": "自定义规则", "rules": cfg["custom_rules"]})
	for _, v := range sets {
		set := obj(v)
		referenced := false
		for _, v := range arr(set["rules"]) {
			row := obj(v)
			if geoKind(row) != kind {
				continue
			}
			referenced = true
			for _, t := range arr(row["targets"]) {
				if len(groups[str(t)]) == 0 {
					missing = append(missing, kind+":"+str(t))
				}
			}
		}
		if referenced {
			affected = append(affected, str(set["name"]))
		}
	}
	old, _ := a.geoRead(kind, obj(obj(cfg["geo_library"])[kind]))
	added, removed := 0, 0
	for k := range groups {
		if _, ok := old[k]; !ok {
			added++
		}
	}
	for k := range old {
		if _, ok := groups[k]; !ok {
			removed++
		}
	}
	preview := M{"token": token, "entry": entry, "added": added, "removed": removed, "affected": uniq(affected), "missing": uniq(missing)}
	if e = writeJSON(filepath.Join(a.base, "private", "geo-library", kind+"-pending.json"), M{"token": token, "entry": entry, "preview": preview, "job_id": jobID}); e != nil {
		return nil, e
	}
	a.pruneGeoLibrary()
	return preview, nil
}

func (a *App) geoDownload(d M, uiAction string) (M, error) {
	kind := str(d["kind"])
	if _, ok := geoSources[kind]; !ok {
		return nil, errors.New("共享规则库类型无效")
	}
	source := strings.TrimSpace(str(d["source"]))
	if source == "" {
		source = geoSources[kind]
	}
	if _, err := warpFeedURL(source); err != nil {
		return nil, err
	}
	identity, err := a.submitUI(uiAction, "下载共享规则库 "+kind, "rules.geo.download", func(ctx context.Context, j *Job) error {
		ctx, cancel := context.WithTimeout(ctx, geoDownloadTimeout)
		defer cancel()
		for attempt := 1; attempt <= 3; attempt++ {
			a.stage(j, fmt.Sprintf("下载 %s · 第 %d/3 次尝试 · 总时限 300 秒", kind, attempt))
			data, e := downloadPublicFeedWithTimeout(ctx, source, geoMaxBytes>>10, geoDownloadTimeout, true)
			if e == nil {
				a.stage(j, "下载完成，正在校验规则库和引用标签")
				preview, e := a.geoStage(kind, source, "", []byte(data), j.ID)
				if e != nil {
					return e
				}
				a.jobDetail(j, fmt.Sprintf("下载并校验 %d 字节；%v 个标签；待保存并应用", len(data), obj(preview["entry"])["tags"]))
				a.stage(j, "规则库预览已就绪，等待保存并应用")
				return nil
			}
			a.jobDetail(j, fmt.Sprintf("第 %d 次下载失败：%s", attempt, e.Error()))
			if ctx.Err() != nil {
				return errors.New("规则库下载已取消或达到 300 秒总时限")
			}
			if attempt == 3 {
				return fmt.Errorf("规则库下载三次失败：%w；可改用本地上传", e)
			}
			select {
			case <-ctx.Done():
				return errors.New("规则库下载已取消或达到 300 秒总时限")
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		return nil
	})
	return M{"id": identity, "ok": err == nil}, err
}

func (a *App) geoDownloadStatus(kind, jobID string) M {
	a.jobs.mu.RLock()
	status, message := "missing", "下载任务不存在，请重新下载"
	for _, j := range a.jobs.items {
		if j.ID == jobID && j.Group == "rules.geo.download" {
			status, message = j.Status, j.Message
			break
		}
	}
	a.jobs.mu.RUnlock()
	result := M{"status": status, "message": message}
	if status == "success" {
		var pending M
		if _, ok := geoSources[kind]; !ok || readJSON(filepath.Join(a.base, "private", "geo-library", kind+"-pending.json"), &pending) != nil || pending["job_id"] != jobID {
			return M{"status": "error", "message": "此预览已被替换或应用，请重新预览"}
		}
		result["preview"] = pending["preview"]
	}
	return result
}
func (a *App) geoApply(d M, uiAction string) error {
	kind := str(d["kind"])
	if _, ok := geoSources[kind]; !ok {
		return errors.New("共享规则库类型无效")
	}
	a.mutate.Lock()
	defer a.mutate.Unlock()
	lib := a.geoLibrary()
	var entry M
	if yes(d["rollback"]) {
		entry = obj(lib[kind+"_previous"])
	} else {
		var pending M
		if readJSON(filepath.Join(a.base, "private", "geo-library", kind+"-pending.json"), &pending) != nil || str(d["token"]) == "" || d["token"] != pending["token"] {
			return errors.New("请重新预览共享规则库更新")
		}
		entry = obj(pending["entry"])
	}
	if _, err := a.geoRead(kind, entry); err != nil {
		return err
	}
	if obj(lib[kind])["sha256"] != entry["sha256"] {
		lib[kind+"_previous"] = lib[kind]
	}
	if obj(lib[kind])["source"] != entry["source"] || yes(d["rollback"]) {
		delete(lib, kind+"_hours")
	}
	lib[kind] = entry
	if err := a.saveXraySettingsLocked(M{"geo_library": lib}, uiAction); err != nil {
		return err
	}
	if !yes(d["rollback"]) {
		_ = os.Remove(filepath.Join(a.base, "private", "geo-library", kind+"-pending.json"))
	}
	a.pruneGeoLibrary()
	return nil
}

// Called with the configuration mutation lock held. Keep active, previous and staged versions.
func (a *App) pruneGeoLibrary() {
	lib := a.geoLibrary()
	keep := map[string]bool{}
	dir := filepath.Join(a.base, "private", "geo-library")
	for k := range geoSources {
		for _, key := range []string{k, k + "_previous"} {
			keep[str(obj(lib[key])["sha256"])] = true
		}
		var pending M
		if readJSON(filepath.Join(dir, k+"-pending.json"), &pending) == nil {
			keep[str(obj(pending["entry"])["sha256"])] = true
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if hash, ok := strings.CutSuffix(name, ".dat"); ok && geoDigest.MatchString(hash) && !keep[hash] && !e.IsDir() {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}
