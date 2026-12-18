package gateway

import "testing"

func TestRetiredServiceMonitorLayouts(t *testing.T) {
	a, runner := fixture(t)
	calls := len(runner.calls)
	legacy := M{"services_layout": "sidebar", "range_value": 6}
	for _, module := range []string{"xray", "warp", "wireguard"} {
		for _, view := range []string{"traffic", "latency", "connections"} {
			prefix := "monitor_" + module + "_" + view
			legacy[prefix+"_layout"] = "double"
			legacy[prefix+"_sections"] = []any{}
		}
	}
	a.settings["presentation"] = clone(legacy)
	before := fingerprint(a.settings)
	policy := a.presentationPolicy()
	for key, value := range legacy {
		if key == "services_layout" || key == "range_value" {
			continue
		}
		if _, ok := policy[key]; ok {
			t.Fatal("retired preference exposed", key)
		}
		if err := a.savePresentation(M{key: value, "range_value": 12}); err == nil || fingerprint(a.settings) != before {
			t.Fatal("legacy layout write must fail atomically", key)
		}
	}
	if err := a.savePresentation(M{"content_width_percent": 90}); err != nil {
		t.Fatal(err)
	}
	var stored M
	if err := readJSON(a.base+"/manager-settings.json", &stored); err != nil {
		t.Fatal(err)
	}
	p := obj(stored["presentation"])
	if p["monitor_warp_latency_sections"] != nil || p["monitor_wireguard_connections_layout"] != nil ||
		p["services_layout"] != "sidebar" || num(p["range_value"]) != 6 || num(p["content_width_percent"]) != 90 || len(runner.calls) != calls {
		t.Fatal("unexpected presentation migration or service changes")
	}
}
