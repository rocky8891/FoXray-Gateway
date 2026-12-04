package gateway

import (
	"encoding/base64"
	"os"
	"reflect"
	"testing"
)

func TestGFWListExceptionParsing(t *testing.T) {
	feed := "[AutoProxy 0.2.9]\n@@||EXAMPLE.COM^\n@@||example.com\n||proxy.example\n@@||example.net/path\n@@||example.org^$third-party\n@@||*.sub.example\n@@/example/\n"
	targets, skipped, err := parseGFWListExceptions([]byte(base64.StdEncoding.EncodeToString([]byte(feed))))
	if err != nil || skipped != 4 || !reflect.DeepEqual(targets, []any{"domain:example.com"}) {
		t.Fatalf("unexpected result: %v, skipped=%d, err=%v", targets, skipped, err)
	}
	for _, invalid := range []string{"<html>", base64.StdEncoding.EncodeToString([]byte("[AutoProxy 0.2.9]\n||proxy.example\n"))} {
		if _, _, err := parseGFWListExceptions([]byte(invalid)); err == nil {
			t.Fatal("accepted an invalid or empty exception list")
		}
	}
	if path := os.Getenv("FOXRAY_GFW_FIXTURE"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		targets, skipped, err := parseGFWListExceptions(raw)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("upstream: %d domains, %d skipped", len(targets), skipped)
	}
}
