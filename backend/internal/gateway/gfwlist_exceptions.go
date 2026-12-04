package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
)

const gfwExceptionSource = "https://raw.githubusercontent.com/gfwlist/gfwlist/master/gfwlist.txt"

var gfwExceptionDomain = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,62}$`)

func parseGFWListExceptions(raw []byte) ([]any, int, error) {
	decoded, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(raw)))
	if err != nil || !bytes.HasPrefix(bytes.TrimSpace(decoded), []byte("[AutoProxy")) {
		return nil, 0, errors.New("GFWList 清单格式无效，保留原直连例外")
	}
	seen := map[string]bool{}
	targets := []any{}
	skipped := 0
	for _, line := range strings.Split(string(decoded), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "@@") {
			continue
		}
		domain, ok := strings.CutPrefix(line, "@@||")
		domain = strings.ToLower(strings.TrimSuffix(domain, "^"))
		if !ok || len(domain) > 253 || !gfwExceptionDomain.MatchString(domain) {
			skipped++
			continue
		}
		target := "domain:" + domain
		if !seen[target] {
			targets = append(targets, target)
			seen[target] = true
		}
	}
	if len(targets) == 0 || len(targets) > 500 {
		return nil, skipped, errors.New("GFWList 直连域名数量超出可接受范围，保留原直连例外")
	}
	return targets, skipped, nil
}

func (a *App) previewGFWListExceptions(ctx context.Context, draft M) (M, error) {
	if str(draft["profile"]) != "gfwlist" || str(draft["id"]) == "" {
		return nil, errors.New("请选择 GFWList 规则集")
	}
	raw, err := a.downloadRuleSource(ctx, gfwExceptionSource)
	if err != nil {
		return nil, err
	}
	targets, skipped, err := parseGFWListExceptions(raw)
	if err != nil {
		return nil, err
	}
	rule := M{"name": "GFWList 直连例外", "source": gfwExceptionSource, "layer": "direct_exception", "type": "domain", "action": "direct", "enabled": true, "network": "tcp,udp", "targets": targets, "port": ""}
	return M{"ok": true, "rules": []any{rule}, "domains": len(targets), "skipped": skipped, "updated": now()}, nil
}
