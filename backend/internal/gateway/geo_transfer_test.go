package gateway

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func geoTestField(number int, value []byte) []byte {
	b := binary.AppendUvarint(nil, uint64(number<<3|2))
	b = binary.AppendUvarint(b, uint64(len(value)))
	return append(b, value...)
}

func geoTestSite(tag string) []byte {
	domain := append([]byte{8, 2}, geoTestField(2, []byte("example.com"))...)
	entry := append(geoTestField(1, []byte(tag)), geoTestField(2, domain)...)
	return geoTestField(1, entry)
}

func TestGeoUploadPreviewsWithoutChangingActiveLibrary(t *testing.T) {
	a, _ := fixture(t)
	a.readonly = false
	a.cfg["rule_sets"] = []any{M{"name": "required", "rules": []any{M{"type": "geosite", "targets": []any{"google"}}}}}
	r := httptest.NewRequest("POST", "http://localhost/api/rulesets/geo-upload-preview?kind=geosite&filename=geosite.dat", bytes.NewReader(geoTestSite("cn")))
	r.RemoteAddr = "127.0.0.1:32000"
	r.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	var preview M
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if str(preview["token"]) == "" || obj(preview["entry"])["source"] != "local-upload" || len(arr(preview["missing"])) != 1 {
		t.Fatal("upload did not validate referenced labels")
	}
	if len(a.geoLibrary()) != 0 {
		t.Fatal("preview changed the installed library")
	}
	pending := filepath.Join(a.base, "private", "geo-library", "geosite-pending.json")
	before, _ := os.ReadFile(pending)
	if _, err := a.geoStage("geosite", "local-upload", "bad.dat", []byte("<html>not a library</html>"), ""); err == nil {
		t.Fatal("invalid data accepted")
	}
	after, _ := os.ReadFile(pending)
	if !bytes.Equal(before, after) {
		t.Fatal("invalid upload replaced the valid preview")
	}
}

func TestGeoUploadUsesManagementAuthenticationAndOriginChecks(t *testing.T) {
	a, _ := fixture(t)
	a.readonly = false
	g, err := NewManagementSecurity(a, "127.0.0.1:18880")
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	for _, test := range []struct {
		mode, origin, path string
		status             int
	}{
		{"account", "http://localhost", "/api/rulesets/geo-upload-preview?kind=geosite&filename=test.dat", 401},
		{"off", "https://evil.invalid", "/api/rulesets/geo-upload-preview?kind=geosite&filename=test.dat", 403},
		{"off", "http://localhost", "/api/config", 403},
		{"off", "http://localhost", "/api/rulesets/geo-upload-preview?kind=geosite&filename=test.dat", 200},
		{"off", "http://localhost", "/api/rulesets/geo-upload-preview?kind=geosite&filename=test.txt", 400},
		{"off", "http://localhost", "/api/rulesets/geo-upload-preview?kind=unknown&filename=test.dat", 400},
	} {
		g.mode = test.mode
		r := httptest.NewRequest("POST", "http://localhost"+test.path, bytes.NewReader(geoTestSite("cn")))
		r.RemoteAddr = "127.0.0.1:32000"
		r.Header.Set("Content-Type", "application/octet-stream")
		r.Header.Set("Origin", test.origin)
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != test.status {
			t.Fatalf("%s %s: %d, %s", test.mode, test.path, w.Code, w.Body.String())
		}
	}
}

func TestGeoDownloadAllowsSlowBodyAndRetainsBoundedTransfer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			return
		case <-time.After(9 * time.Second):
		}
		_, _ = w.Write(geoTestSite("cn"))
	}))
	defer server.Close()
	client := publicFeedHTTPClient(geoDownloadTimeout, true)
	// Keep the production timeout and body handling, but allow this local test server.
	client.Transport.(*http.Transport).DialContext = (&net.Dialer{}).DialContext
	defer client.CloseIdleConnections()
	if client.Timeout != 300*time.Second {
		t.Fatal("Geo transfer does not reserve 300 seconds")
	}
	if _, err := readPublicFeed(context.Background(), server.URL, 64, client); err != nil {
		t.Fatal("valid download lasting longer than 8 seconds failed:", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := readPublicFeed(ctx, server.URL, 64, client); err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatal("canceled body download did not stop with a clear timeout")
	}
	req := httptest.NewRequest("GET", "https://127.0.0.1/library.dat", nil)
	// Every redirect is checked again by the public-address dialer, and insecure URLs are rejected here.
	req.URL.Scheme = "http"
	if err := client.CheckRedirect(req, []*http.Request{}); err == nil {
		t.Fatal("insecure redirect allowed")
	}
}

func TestGeoDownloadStatusCannotReturnAnotherPreview(t *testing.T) {
	a, _ := fixture(t)
	if _, err := a.geoStage("geosite", "local-upload", "test.dat", geoTestSite("cn"), "first"); err != nil {
		t.Fatal(err)
	}
	a.jobs.items = []*Job{{ID: "first", Group: "rules.geo.download", Status: "success"}, {ID: "second", Group: "rules.geo.download", Status: "success"}}
	if a.geoDownloadStatus("geosite", "first")["preview"] == nil {
		t.Fatal("completed task lost its preview")
	}
	if a.geoDownloadStatus("geosite", "second")["status"] != "error" {
		t.Fatal("task reused another download preview")
	}
}

func TestGeoTransferLive(t *testing.T) {
	if os.Getenv("FOXRAY_GEO_TRANSFER_LIVE") != "1" {
		t.Skip("public network integration test disabled")
	}
	for _, kind := range []string{"geoip", "geosite"} {
		t.Run(kind, func(t *testing.T) {
			a, _ := fixture(t)
			started := time.Now()
			task, err := a.geoDownload(M{"kind": kind}, "")
			if err != nil {
				t.Fatal(err)
			}
			for {
				status := a.geoDownloadStatus(kind, str(task["id"]))
				if status["status"] == "success" {
					entry := obj(obj(status["preview"])["entry"])
					raw, err := os.ReadFile(a.geoPath(str(entry["sha256"])))
					if err != nil {
						t.Fatal(err)
					}
					if _, err := a.geoStage(kind, "local-upload", kind+".dat", raw, ""); err != nil {
						t.Fatal(err)
					}
					t.Logf("download + local upload validation: %d bytes, %v tags, %s", len(raw), entry["tags"], time.Since(started).Round(time.Millisecond))
					return
				}
				if status["status"] != "running" || time.Since(started) > 310*time.Second {
					t.Fatalf("download status: %v", status)
				}
				time.Sleep(250 * time.Millisecond)
			}
		})
	}
}
