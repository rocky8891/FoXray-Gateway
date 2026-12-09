package gateway

import (
	"slices"
	"testing"
)

func TestParseRuntimeDNSServers(t *testing.T) {
	raw := "172.20.0.1 | 223.5.5.5 | 114.114.114.114 | 8.8.8.8\nfe80::1%lan0|2001:db8::53\n"
	want := []string{"172.20.0.1", "223.5.5.5", "114.114.114.114", "8.8.8.8", "fe80::1%lan0", "2001:db8::53"}
	if got := parseRuntimeDNSServers(raw); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
