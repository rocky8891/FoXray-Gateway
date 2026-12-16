package gateway

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Validate the final rule list including derived rules, probes and DNS. Never
// report a node identifier or pass raw Xray output back to the management API.
func validateGeneratedRouting(engine M) error {
	outs := map[string]bool{}
	for _, v := range arr(engine["outbounds"]) {
		tag := str(obj(v)["tag"])
		if tag == "" || outs[tag] {
			return errors.New("核心配置预检失败，出站标识为空或重复")
		}
		outs[tag] = true
	}
	seen := map[string]int{}
	for i, v := range arr(obj(engine["routing"])["rules"]) {
		row := obj(v)
		if !outs[str(row["outboundTag"])] {
			return fmt.Errorf("核心配置预检失败，第 %d 条规则引用了不存在的出口", i+1)
		}
		tag := str(row["ruleTag"])
		if tag == "" {
			continue
		}
		if n := seen[tag]; n != 0 {
			return fmt.Errorf("核心配置预检失败，第 %d 和第 %d 条规则标识重复%s", n, i+1, publicRuleLabel(tag))
		}
		seen[tag] = i + 1
	}
	return nil
}

var publicRuleFormat = regexp.MustCompile("^(P[0-9]{1,6}|default|legacy[.]default[.][0-9]{1,6})([.]quic)?$")

func publicRuleLabel(tag string) string {
	if publicRuleFormat.MatchString(tag) {
		return "（" + tag + "）"
	}
	return ""
}

func routingPreflightError(output string, err error) error {
	var failure *commandFailure
	if errors.As(err, &failure) {
		output += "\n" + failure.stderr
	}
	why := "请检查节点与分流规则"
	if _, tail, found := strings.Cut(output, "duplicate ruleTag "); found {
		why = "分流规则标识重复"
		if fields := strings.Fields(tail); len(fields) > 0 {
			why += publicRuleLabel(fields[0])
		}
	} else if strings.Contains(output, "invalid port") {
		why = "端口或端口范围无效"
	} else if strings.Contains(output, "invalid IP") {
		why = "IP 地址或网段无效"
	} else if strings.Contains(output, "invalid regexp") {
		why = "正则表达式无效"
	}
	return errors.New("核心配置校验失败，" + why + "。未切换核心配置")
}
