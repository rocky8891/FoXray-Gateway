package gateway

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net/url"
	"testing"
)

func encodeGeoSiteDat(groups map[string][]string) []byte {
	var out []byte
	varInt := func(n uint64) []byte {
		var buf [10]byte
		return buf[:binary.PutUvarint(buf[:], n)]
	}
	bytesField := func(field uint64, payload []byte) []byte {
		b := append(varInt(field<<3|2), varInt(uint64(len(payload)))...)
		return append(b, payload...)
	}
	for tag, domains := range groups {
		entry := bytesField(1, []byte(tag))
		for _, d := range domains {
			dom := append(varInt(1<<3|0), varInt(2)...) // type=2 (domain:)
			dom = append(dom, bytesField(2, []byte(d))...)
			entry = append(entry, bytesField(2, dom)...)
		}
		out = append(out, bytesField(1, entry)...)
	}
	return out
}

func TestGeoViewQueryPaginationAndSearch(t *testing.T) {
	a, _ := fixture(t)
	uninstalled := a.geoViewQuery(url.Values{"kind": {"geosite"}, "tag": {"google"}})
	if yes(uninstalled["installed"]) {
		t.Fatalf("expected installed=false before geo install, got %+v", uninstalled)
	}

	domains := make([]string, 0, 125)
	for i := 1; i <= 120; i++ {
		domains = append(domains, fmt.Sprintf("svc-%03d.google.com", i))
	}
	domains = append(domains, "youtube.com", "ytimg.com", "googlevideo.com", "gmail.com", "gstatic.com")
	raw := encodeGeoSiteDat(map[string][]string{"google": domains, "cn": {"baidu.com"}})
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	if err := atomicFile(a.geoPath(hash), raw, 0600); err != nil {
		t.Fatal(err)
	}
	a.cfg["geo_library"] = M{"geosite": M{"sha256": hash, "tags": 2, "updated": now()}}

	page1 := a.geoViewQuery(url.Values{"kind": {"geosite"}, "tag": {"google"}, "page": {"1"}, "page_size": {"50"}})
	if !yes(page1["installed"]) || !yes(page1["tag_found"]) || int(num(page1["total_count"])) != 125 || int(num(page1["count"])) != 125 || len(page1["items"].([]string)) != 50 {
		t.Fatalf("unexpected page1 response: %+v", page1)
	}
	page3 := a.geoViewQuery(url.Values{"kind": {"geosite"}, "tag": {"google"}, "page": {"3"}, "page_size": {"50"}})
	if int(num(page3["page"])) != 3 || len(page3["items"].([]string)) != 25 {
		t.Fatalf("unexpected page3 response: %+v", page3)
	}
	searched := a.geoViewQuery(url.Values{"kind": {"geosite"}, "tag": {"google"}, "q": {"YOU"}})
	items := searched["items"].([]string)
	if int(num(searched["total_count"])) != 125 || int(num(searched["count"])) != 1 || len(items) != 1 || items[0] != "domain:youtube.com" {
		t.Fatalf("unexpected search response: %+v", searched)
	}
	missing := a.geoViewQuery(url.Values{"kind": {"geosite"}, "tag": {"missing-tag"}})
	if yes(missing["tag_found"]) || int(num(missing["count"])) != 0 || len(missing["items"].([]string)) != 0 {
		t.Fatalf("unexpected missing tag response: %+v", missing)
	}
}
