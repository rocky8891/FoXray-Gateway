package gateway

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

type dnsCacheOptions struct {
	Enabled      bool `json:"enabled"`
	Capacity     int  `json:"capacity"`
	MinTTL       int  `json:"min_ttl"`
	MaxTTL       int  `json:"max_ttl"`
	Negative     bool `json:"negative"`
	NegativeTTL  int  `json:"negative_ttl"`
	StaleSeconds int  `json:"stale_seconds"`
	StaleTTL     int  `json:"stale_ttl"`
}
type dnsCacheConfig struct {
	Direct dnsCacheOptions `json:"direct"`
	Proxy  dnsCacheOptions `json:"proxy"`
}

func defaultDNSCache() dnsCacheConfig {
	return dnsCacheConfig{
		Direct: dnsCacheOptions{Enabled: true, Capacity: directCacheLimit, Negative: true, StaleTTL: proxyStaleTTL},
		Proxy:  dnsCacheOptions{Enabled: true, Capacity: proxyCacheLimit, StaleSeconds: int(proxyStaleWindow / time.Second), StaleTTL: proxyStaleTTL},
	}
}

func parseDNSCache(c M) (dnsCacheConfig, error) {
	cfg := defaultDNSCache()
	raw, ok := c["dns_cache"]
	if !ok {
		return cfg, nil
	}
	data, err := json.Marshal(raw)
	if err != nil || bytes.Contains(data, []byte("null")) {
		return cfg, errors.New("DNS 缓存配置无效")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil {
		return cfg, errors.New("DNS 缓存配置字段或类型无效")
	}
	return cfg, cfg.validate()
}
func (c dnsCacheConfig) validate() error {
	for _, lane := range []struct {
		name string
		opt  dnsCacheOptions
	}{{"直连", c.Direct}, {"代理", c.Proxy}} {
		o := lane.opt
		switch {
		case o.Capacity < 1 || o.Capacity > 16384:
			return fmt.Errorf("%s缓存容量应为 1 至 16384 条", lane.name)
		case o.MinTTL < 0 || o.MinTTL > 86400 || o.MaxTTL < 0 || o.MaxTTL > 86400 || o.NegativeTTL < 0 || o.NegativeTTL > 86400:
			return fmt.Errorf("%s缓存 TTL 应为 0 至 86400 秒", lane.name)
		case o.MaxTTL > 0 && o.MinTTL > o.MaxTTL:
			return fmt.Errorf("%s最小 TTL 不能超过最大 TTL", lane.name)
		case o.StaleSeconds < 0 || o.StaleSeconds > 86400 || o.StaleTTL < 1 || o.StaleTTL > 300:
			return fmt.Errorf("%s过期保留时间应为 0 至 86400 秒，返回 TTL 应为 1 至 300 秒", lane.name)
		}
	}
	return nil
}
func (d *LANResolver) cacheConfig(c M) dnsCacheConfig {
	if cfg, ok := c["_dns_cache"].(dnsCacheConfig); ok {
		return cfg
	}
	return defaultDNSCache()
}

var cacheSequence atomic.Uint64

func (o dnsCacheOptions) prepare(q, r []byte, now time.Time) *dnsCachedReply {
	if !o.Enabled {
		return nil
	}
	e := newDNSCachedReply(q, r, now, o.Negative)
	if e == nil {
		return nil
	}
	e.id = fmt.Sprintf("%x-%x", now.UnixNano(), cacheSequence.Add(1))
	e.window = time.Duration(o.StaleSeconds) * time.Second
	e.staleTTL = uint32(o.StaleTTL)
	limit := o.MaxTTL
	if e.negative {
		e.window = 0
		if o.NegativeTTL > 0 && (limit == 0 || o.NegativeTTL < limit) {
			limit = o.NegativeTTL
		}
	}
	var shortest uint32 = 1<<31 - 1
	for _, p := range e.ttls {
		v := binary.BigEndian.Uint32(e.raw[p:])
		if !e.negative && v < uint32(o.MinTTL) {
			v = uint32(o.MinTTL)
			e.raw[3] &^= 0x20
		}
		if limit > 0 {
			v = min(v, uint32(limit))
		}
		binary.BigEndian.PutUint32(e.raw[p:], v)
		shortest = min(shortest, v)
	}
	e.expires = now.Add(time.Duration(shortest) * time.Second)
	return e
}

func (e *dnsCachedReply) canServeStale(now time.Time) bool {
	return e != nil && !e.negative && !now.Before(e.expires) && now.Before(e.expires.Add(e.window))
}
