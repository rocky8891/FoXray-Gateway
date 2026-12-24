package gateway

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestWarpDataCenterPreference(t *testing.T) {
	for raw, want := range map[string]string{"": "", "LAX": "LAX", "hKg": "HKG", "xyz": "XYZ"} {
		if got, err := warpDataCenter(raw); err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"LA", "LAXX", "L4X", "L-X", "L X", "LAX,HKG", "洛杉矶", "L\x00X"} {
		if _, err := warpDataCenter(raw); err == nil {
			t.Errorf("invalid data center %q accepted", raw)
		}
	}
}

func TestWarpChoicesQualityWindow(t *testing.T) {
	type choice struct {
		colo  string
		score float64
	}
	for _, tc := range []struct {
		name, prefer string
		items        []choice
		want         []int
	}{
		{"no preference", "", []choice{{"HKG", 95}, {"HKG", 94}, {"HKG", 93}, {"LAX", 92.5}, {"SJC", 92}}, []int{0, 3, 4}},
		{"preference at boundary", "LAX", []choice{{"HKG", 95}, {"HKG", 94}, {"LAX", 92}, {"SJC", 91}}, []int{2, 0, 3}},
		{"poor preferred route", "LAX", []choice{{"HKG", 95}, {"HKG", 94.9}, {"HKG", 94.8}, {"LAX", 91.7}}, []int{0, 1, 2}},
		{"unknown is not a new center", "", []choice{{"HKG", 95}, {"", 94.9}, {"HKG", 94.8}, {"LAX", 94}, {"SJC", 93}}, []int{0, 3, 4}},
		{"unknown evidence stays stable", "LAX", []choice{{"", 95}, {"", 95}, {"", 94}}, []int{0, 1, 2}},
		{"only one center", "LAX", []choice{{"LAX", 91}, {"LAX", 90}}, []int{0, 1}},
		{"empty", "LAX", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rows []any
			for i, v := range tc.items {
				rows = append(rows, M{"id": i, "eligible": true, "colo": v.colo, "quality_score": v.score})
			}
			orderWarpChoices(rows, M{"preferred_colo": tc.prefer})
			got := make([]int, len(rows))
			for i, item := range rows {
				r := obj(item)
				id := int(num(r["id"]))
				got[i] = id
				if num(r["quality_score"]) != tc.items[id].score {
					t.Fatalf("selection inflated the quality score of route %d", id)
				}
			}
			if !slices.Equal(got[:len(tc.want)], tc.want) {
				t.Fatalf("order %v; want prefix %v", got, tc.want)
			}
			slices.Sort(got)
			for i, id := range got {
				if i != id {
					t.Fatalf("candidate dropped or duplicated: %v", got)
				}
			}
		})
	}
}

func TestWarpChoiceCannotBypassVerification(t *testing.T) {
	a, _ := fixture(t)
	ready := roundSample("162.159.198.1:443")
	ready["colo"] = "HKG"
	pending := roundSample("162.159.198.2:443")
	pending["colo"] = "LAX"
	seedWarpRounds(t, a, ready, []int{650, 325, 0})
	seedWarpRounds(t, a, pending, []int{325, 0})
	rows := []any{pending, ready}
	a.rankWarp("masque", rows, M{"preferred_colo": "LAX"})
	if obj(rows[0])["endpoint"] != ready["endpoint"] || !yes(ready["recommended"]) || yes(pending["eligible"]) || yes(pending["recommended"]) {
		t.Fatal("two-round preferred candidate displaced a verified route", rows)
	}
	seedWarpRounds(t, a, pending, []int{650})
	a.rankWarp("masque", rows, M{"preferred_colo": "LAX"})
	if !yes(pending["recommended"]) || yes(ready["recommended"]) || num(ready["quality_score"]) != num(pending["quality_score"]) {
		t.Fatal("equal verified routes should resolve to one preferred recommendation without a score bonus", rows)
	}
}

func TestWarpDataCenterPolicyPersistence(t *testing.T) {
	a, _ := fixture(t)
	a.components["warp"] = true
	a.readonly = false
	save := func(code string) error {
		_, err := a.warpAction("/api/warp/policy", M{"auto": false, "interval": 600, "preferred_colo": code})
		return err
	}
	check := func(want string) {
		t.Helper()
		saved := M{}
		if err := readJSON(filepath.Join(a.base, "warp-endpoints.json"), &saved); err != nil || str(saved["preferred_colo"]) != want {
			t.Fatalf("saved policy %v, %v; expected %q", saved, err, want)
		}
	}
	if err := save("lax"); err != nil {
		t.Fatal(err)
	}
	check("LAX")
	if err := save("L4X"); err == nil {
		t.Fatal("invalid preference should not replace the prior policy")
	}
	check("LAX")
	if err := save(""); err != nil {
		t.Fatal(err)
	}
	check("")
}
