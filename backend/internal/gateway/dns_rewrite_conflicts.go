package gateway

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Match only caller-supplied names. Never return hosts contents, other names,
// DNS addresses or arbitrary file paths to the management API.
type dnsRewriteSources struct {
	exact, suffix     map[string][]string
	wildcardHits      map[string][]string
	requested         map[string]bool
	wildcardRequested map[string]bool
	incomplete        bool
}

func newDNSRewriteSources() *dnsRewriteSources {
	return &dnsRewriteSources{
		exact:        map[string][]string{},
		suffix:       map[string][]string{},
		wildcardHits: map[string][]string{},
	}
}
func (s *dnsRewriteSources) scan(raw []byte, hosts bool) {
	recordWildcard := func(name, label string) {
		if len(s.wildcardRequested) == 0 {
			return
		}
		for _, rest, cut := strings.Cut(name, "."); cut && rest != ""; _, rest, cut = strings.Cut(rest, ".") {
			if s.wildcardRequested[rest] && !slices.Contains(s.wildcardHits[rest], label) {
				s.wildcardHits[rest] = append(s.wildcardHits[rest], label)
			}
		}
	}
	add := func(names map[string][]string, name, label string) {
		name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
		if name == "" {
			return
		}
		recordWildcard(name, label)
		if s.requested != nil && !s.requested[name] {
			return
		}
		if !slices.Contains(names[name], label) {
			names[name] = append(names[name], label)
		}
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		line, _, _ = strings.Cut(line, "#")
		if hosts {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			if _, err := netip.ParseAddr(fields[0]); err != nil {
				continue
			}
			for _, name := range fields[1:] {
				add(s.exact, name, "/etc/hosts")
			}
			continue
		}
		kind, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		kind = strings.TrimSpace(kind)
		label := "dnsmasq " + kind
		switch kind {
		case "local", "server", "address":
			parts := strings.Split(strings.TrimSpace(value), "/")
			if len(parts) < 3 {
				continue
			}
			for _, domain := range parts[1 : len(parts)-1] {
				if strings.HasPrefix(domain, "*") || domain == "" {
					s.incomplete = true
					continue
				}
				add(s.suffix, strings.TrimPrefix(domain, "."), label)
			}
		case "cname", "host-record":
			for _, v := range strings.Split(value, ",") {
				if !asciiDNSName(strings.TrimSuffix(strings.TrimSpace(v), ".")) {
					break
				}
				add(s.exact, v, label)
				if kind == "cname" {
					break
				}
			}
		case "addn-hosts", "hostsdir", "conf-script", "servers-file", "expand-hosts", "no-hosts":
			s.incomplete = true
		}
	}
}
func (s *dnsRewriteSources) lookup(name string) []string {
	if suffix, wild := strings.CutPrefix(name, "*."); wild {
		out := slices.Clone(s.wildcardHits[suffix])
		for cur := suffix; cur != ""; {
			out = append(out, s.suffix[cur]...)
			_, cur, _ = strings.Cut(cur, ".")
		}
		return uniq(out)
	}
	out := slices.Clone(s.exact[name])
	for name != "" {
		out = append(out, s.suffix[name]...)
		_, name, _ = strings.Cut(name, ".")
	}
	return uniq(out)
}
func checkDNSRewriteSources(d M) (M, error) {
	values, ok := d["domains"].([]any)
	if !ok || len(values) == 0 || len(values) > 4096 {
		return nil, errors.New("请提供待检查的 DNS 改写域名")
	}
	sources := newDNSRewriteSources()
	sources.requested = make(map[string]bool, len(values))
	sources.wildcardRequested = make(map[string]bool)
	for _, v := range values {
		name := str(v)
		if !validDNSRewriteDomain(name) {
			return nil, errors.New("改写域名无效")
		}
		lower := strings.ToLower(name)
		if suffix, wild := strings.CutPrefix(lower, "*."); wild {
			sources.wildcardRequested[suffix] = true
			lower = suffix
		}
		for cur := lower; cur != "" && !sources.requested[cur]; {
			sources.requested[cur] = true
			_, cur, _ = strings.Cut(cur, ".")
		}
	}
	raw, e := readDNSConfig("/etc/hosts")
	if e != nil {
		sources.incomplete = true
	} else {
		sources.scan(raw, true)
	}
	files, issues := dnsmasqConfigFiles()
	if len(issues) > 0 {
		sources.incomplete = true
	}
	// Debian may enable the directory on the command line rather than with
	// conf-dir in dnsmasq.conf. Report matches as potential conflicts only.
	entries, err := os.ReadDir("/etc/dnsmasq.d")
	if err != nil && !os.IsNotExist(err) {
		sources.incomplete = true
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".conf") {
			continue
		}
		path := filepath.Join("/etc/dnsmasq.d", entry.Name())
		if len(files) >= 256 {
			sources.incomplete = true
			break
		}
		if !slices.Contains(files, path) {
			files = append(files, path)
		}
	}
	remaining := (32 << 20) - len(raw)
	for _, path := range files {
		if !dnsmasqManagedPath(path) {
			sources.incomplete = true
			continue
		}
		cfg, err := readDNSConfig(path)
		if err != nil {
			sources.incomplete = true
			continue
		}
		remaining -= len(cfg)
		if remaining < 0 {
			sources.incomplete = true
			break
		}
		sources.scan(cfg, false)
	}
	conflicts := M{}
	for _, v := range values {
		name := strings.ToLower(str(v))
		if found := sources.lookup(name); len(found) > 0 {
			conflicts[name] = found
		}
	}
	return M{"conflicts": conflicts, "incomplete": sources.incomplete}, nil
}
