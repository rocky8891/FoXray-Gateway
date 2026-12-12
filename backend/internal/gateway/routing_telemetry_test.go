package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareRoutingTelemetryPreservesSelectorsAndUnownedHooks(t *testing.T) {
	a, _ := fixture(t)
	engine := M{"inbounds": []any{}, "outbounds": []any{M{"tag": "out-direct", "protocol": "freedom"}}, "routing": M{"domainStrategy": "IPIfNonMatch", "rules": []any{
		M{"type": "field", "domain": []string{"full:one.example"}, "outboundTag": "out-direct", "webhook": M{"url": a.routingWebhookPath() + ":/routing"}},
		M{"type": "field", "domain": []string{"full:two.example"}, "outboundTag": "out-direct"},
		M{"type": "field", "port": "8443", "outboundTag": "out-direct", "webhook": M{"url": "http://127.0.0.1:9900/custom", "deduplication": 10}},
	}}}
	before := clone(engine)
	if err := writeJSON(filepath.Join(a.base, "engine.json"), engine); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(a.base, "candidate.json")
	result, err := PrepareRoutingTelemetry(a.base, destination)
	if err != nil {
		t.Fatal(err)
	}
	var candidate M
	raw, _ := os.ReadFile(destination)
	if json.Unmarshal(raw, &candidate) != nil {
		t.Fatal("invalid candidate")
	}
	rules := arr(obj(candidate["routing"])["rules"])
	if len(rules) != 3 || str(result["policy_version"]) == "" {
		t.Fatal(result)
	}
	hook0 := str(obj(obj(rules[0])["webhook"])["url"])
	hook1 := str(obj(obj(rules[1])["webhook"])["url"])
	if hook0 == hook1 || !strings.Contains(hook0, ":/routing/"+str(result["policy_version"])+"/") {
		t.Fatal("same-outbound rules lost identity")
	}
	for i := 0; i < 2; i++ {
		delete(obj(rules[i]), "webhook")
		delete(obj(arr(obj(before["routing"])["rules"])[i]), "webhook")
	}
	if fingerprint(candidate) != fingerprint(before) {
		t.Fatal("routing or unowned hook changed")
	}
	if _, err = PrepareRoutingTelemetry(a.base, destination); err == nil {
		t.Fatal("overwrote existing candidate")
	}
	original := M{}
	_ = readJSON(filepath.Join(a.base, "engine.json"), &original)
	if !strings.HasSuffix(str(obj(obj(arr(obj(original["routing"])["rules"])[0])["webhook"])["url"]), ":/routing") {
		t.Fatal("production file changed")
	}
}
