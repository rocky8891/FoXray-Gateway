package gateway

import "testing"

func TestRetiredNodeOverview(t *testing.T) {
	a, _ := fixture(t)
	p := a.presentationPolicy()
	if p["overview_independent"] != true || num(p["overview_range_value"]) != 1 || p["overview_range_unit"] != "hour" || num(p["range_value"]) != 24 {
		t.Fatal("unexpected default time range")
	}
	a.settings["presentation"] = M{"default_overview_view": "nodes", "nodes_order": []any{"n1"}, "nodes_limit": 3, "overview_range_value": 6}
	p = a.presentationPolicy()
	if p["default_overview_view"] != "dashboard" || p["nodes_order"] != nil || p["nodes_limit"] != nil || num(p["overview_range_value"]) != 6 {
		t.Fatal("legacy presentation was not normalized")
	}
	if err := a.savePresentation(M{"overview_layout": "grid"}); err != nil {
		t.Fatal(err)
	}
	if obj(a.settings["presentation"])["nodes_order"] != nil {
		t.Fatal("retired setting remained after save")
	}
}
