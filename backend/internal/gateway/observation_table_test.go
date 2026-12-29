package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"
)

func TestObservationTableFullWindowSortFilterAndCounts(t *testing.T) {
	a, _ := fixture(t)
	at := time.Now()
	for i := 0; i < 60; i++ {
		result := "selected"
		dnsResult := "NOERROR"
		if i%2 == 0 {
			result = "blocked"
			dnsResult = "TIMEOUT"
		}
		a.proxyObservations.mu.Lock()
		a.proxyObservations.addLocked(proxyObservation{Time: float64(at.Unix()) + float64(i)/100, Source: "192.0.2.1", Destination: fmt.Sprintf("target-%02d", i), Result: result, Outbound: "WARP", Entry: "Xray", Rule: "未采集", Exit: "未确认"}, at)
		a.proxyObservations.mu.Unlock()
		a.dnsObservations.add(&dnsQueryObservation{Time: float64(at.Unix()) + float64(i)/100, Domain: fmt.Sprintf("target-%02d.example", i), Source: "192.0.2.1", Result: dnsResult, DurationMS: float64(i), Type: "A", Entry: "系统 DNS 入口", FinalAction: "direct"}, at)
	}
	p := a.proxyObservations.view(url.Values{"f_result": {"blocked"}, "sort": {"destination"}, "direction": {"asc"}, "page": {"2"}, "page_size": {"10"}, "node": {"upstream:WARP"}})
	rows := p["items"].([]proxyObservation)
	if p["total"] != 30 || len(rows) != 10 || rows[0].Destination != "target-20" {
		t.Fatalf("proxy full-window semantics: %+v", p)
	}
	if p["nodes"].([]*dnsTopologyNode)[0].Count != 30 {
		t.Fatal("proxy topology counted page only")
	}
	d := a.dnsObservations.view(url.Values{"q": {"example"}, "f_result": {"TIMEOUT"}, "min_duration_ms": {"20"}, "sort": {"duration_ms"}, "direction": {"desc"}, "page": {"2"}, "page_size": {"5"}})
	dnsRows := d["items"].([]M)
	if d["total"] != 20 || len(dnsRows) != 5 || num(dnsRows[0]["duration_ms"]) != 48 {
		t.Fatalf("DNS full-window semantics: %+v", d)
	}
	latest := float64(at.Unix()) + 0.58
	if p["matched_latest"] != latest || d["matched_latest"] != latest || p["latest"] == latest {
		t.Fatal("the latest matching timestamp must ignore page order and unrelated traffic", p["matched_latest"], d["matched_latest"])
	}
	before := d["total"]
	d = a.dnsObservations.view(url.Values{"f_result": {"TIMEOUT"}, "min_duration_ms": {"20"}, "sort": {"domain"}, "direction": {"asc"}, "page": {"999"}, "page_size": {"5"}})
	if d["total"] != before || d["page"] != 4 {
		t.Fatal("sort changed totals or page did not clamp")
	}
	for _, store := range []M{a.proxyObservations.view(url.Values{}), a.dnsObservations.view(url.Values{})} {
		if store["total"] != 60 {
			t.Fatal("table filters changed retained store")
		}
	}
}
func TestObservationTableRejectsInvalidNewParameters(t *testing.T) {
	a, _ := fixture(t)
	invalid := []string{"sort=unknown", "direction=sideways", "f_unknown=x", "min_source=1", "min_time=NaN", "max_time=Inf", "min_time=20&max_time=10", "f_source=a&f_source=b"}
	for _, base := range []string{"/api/proxy/observations", "/api/network/dns/observations"} {
		for _, query := range invalid {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, base+"?"+query, nil)
			r.RemoteAddr = "127.0.0.1:12345"
			a.ServeHTTP(w, r)
			if w.Code != 400 {
				t.Fatal(query, w.Code)
			}
		}
	}
	for _, fields := range [][]string{proxyObservationFields, dnsObservationFields} {
		if err := validateObservationQuery(url.Values{"min_time": {strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)}, "sort": {"time"}, "direction": {"desc"}}, fields); err != nil {
			t.Fatal(err)
		}
	}
}

func TestObservationBudgetAndDNSQuickStates(t *testing.T) {
	if got := dnsDomainState(&dnsQueryObservation{Result: "BLOCKED", FinalAction: "block"}); got != "blocked" {
		t.Fatal(got)
	}
	if got := dnsDomainState(&dnsQueryObservation{RuleStatus: "missing", FinalAction: "direct"}); got != "rule_missing" {
		t.Fatal(got)
	}
	if got := dnsDomainState(&dnsQueryObservation{Rule: "default · 默认直连", FinalAction: "direct"}); got != "default_direct" {
		t.Fatal(got)
	}
	budget := observationBudget([]M{{"id": "one"}}, 1, []*dnsTopologyNode{{ID: "source:one"}}, []*dnsTopologyEdge{}, 1)
	if !yes(budget["within_response_budget"]) || num(budget["page_points"]) != 2 || num(budget["max_page_items"]) != maxObservationPageSize {
		t.Fatal(budget)
	}
	a, _ := fixture(t)
	at := time.Now()
	for i := 0; i < maxObservationPageSize+20; i++ {
		a.dnsObservations.add(&dnsQueryObservation{Time: now(), Domain: fmt.Sprintf("%d.example", i), Result: "NOERROR"}, at)
	}
	view := a.dnsObservations.view(url.Values{"page_size": {"10000"}})
	if num(view["page_size"]) != maxObservationPageSize || len(view["items"].([]M)) != maxObservationPageSize {
		t.Fatal("topology page budget not enforced", view["page_size"], len(view["items"].([]M)))
	}
}
