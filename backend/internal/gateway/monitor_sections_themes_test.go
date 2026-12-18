package gateway

import "testing"

func TestSavedServiceThemesValidation(t *testing.T) {
	a, runner := fixture(t)
	calls := len(runner.calls)
	theme := M{"id": "custom-qa", "name": "自定义主题", "values": M{"services_host_style": "radial-wave", "services_xray_style": "radial-diamond-compact", "services_cards": []any{"service-host", "service-xray"}, "overview_text": M{"label_size": 16}}}
	if err := a.savePresentation(M{"service_custom_themes": []any{theme}}); err != nil {
		t.Fatal(err)
	}
	if err := a.savePresentation(M{"content_width_percent": 90}); err != nil {
		t.Fatal(err)
	}
	if len(arr(a.presentationPolicy()["service_custom_themes"])) != 1 || len(runner.calls) != calls {
		t.Fatal("theme lost or service mutated")
	}
	for _, bad := range []any{
		nil, "invalid", []any{theme, theme},
		[]any{M{"id": "custom-invalid", "name": "bad", "values": M{"service_custom_themes": []any{theme}}}},
		[]any{M{"id": "custom-invalid", "name": "bad", "values": M{"content_width_percent": 90}}},
		[]any{M{"id": "custom-invalid", "name": "bad", "values": M{"services_host_style": "invalid"}}},
		[]any{M{"id": "custom-invalid", "name": "bad", "values": M{"overview_text": M{"value_size": 99}}}},
	} {
		before := fingerprint(a.settings)
		if a.savePresentation(M{"service_custom_themes": bad}) == nil || fingerprint(a.settings) != before {
			t.Fatal("invalid saved theme changed settings")
		}
	}
}
