package gateway

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestStaticEntryIgnoresOldCacheValidators(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "index.html")
	if err := os.WriteFile(entry, []byte("<html>new-release</html>"), 0600); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(entry, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	app := &App{ui: dir}
	for _, path := range []string{"/", "/monitoring"} {
		r := httptest.NewRequest("GET", "http://192.168.1.8:18880"+path, nil)
		r.RemoteAddr = "192.168.1.10:5500"
		r.Header.Set("If-Modified-Since", "Fri, 13 Nov 2026 10:06:12 GMT")
		r.Header.Set("If-None-Match", "old-build")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "new-release") {
			t.Fatal("browser was not sent current entry", path, w.Code, w.Header())
		}
	}
	r := httptest.NewRequest("GET", "http://192.168.1.8:18880/assets/deleted.js", nil)
	r.RemoteAddr = "192.168.1.10:5500"
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Code != 404 || strings.Contains(w.Body.String(), "<html>") {
		t.Fatal("missing script returned HTML")
	}
}

func TestPastedChineseFullStopRedirectsToRoot(t *testing.T) {
	app := &App{ui: t.TempDir()}
	r := httptest.NewRequest("GET", "http://192.168.1.8:18880/%E3%80%82", nil)
	r.RemoteAddr = "192.168.1.10:5500"
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/" {
		t.Fatal("pasted punctuation not normalized", w.Code)
	}
}

func TestStateSnapshotNegotiatesEncodingAndInvalidates(t *testing.T) {
	app := &App{}
	for _, content := range []string{"small", strings.Repeat("a", 30000), strings.Repeat("b", 30000)} {
		raw := "{\"value\":\"" + content + "\"}"
		app.stateJSON.Store(&stateResponse{raw: []byte(raw)})
		for _, encoding := range []string{"br, gzip;q=0.8", "gzip;q=0", "", "gzip"} {
			app.snapshotAt.Store(time.Now().UnixMilli())
			r := httptest.NewRequest("GET", "/api/state", nil)
			r.Header.Set("Accept-Encoding", encoding)
			w := httptest.NewRecorder()
			app.getAPI(w, r)
			h := w.Header()
			if w.Code != 200 || h.Get("Cache-Control") != "no-store" || h.Get("Vary") != "Accept-Encoding" || h.Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
				t.Fatal(w.Code, h)
			}
			compressed := h.Get("Content-Encoding") == "gzip"
			if compressed != (content != "small" && (encoding == "gzip" || encoding == "br, gzip;q=0.8")) {
				t.Fatal("unexpected encoding", encoding, h)
			}
			var reader io.Reader = w.Body
			if compressed {
				if w.Body.Len() >= len(raw) {
					t.Fatal("compression increased payload size")
				}
				z, err := gzip.NewReader(reader)
				if err != nil {
					t.Fatal(err)
				}
				defer z.Close()
				reader = z
			}
			data, err := io.ReadAll(reader)
			if err != nil || string(data) != raw {
				t.Fatal("unexpected snapshot content", err)
			}
		}
	}
}

func TestHashedBackgroundCache(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	app := &App{ui: dir}
	for name, body := range map[string]string{"gradient-old123.webp": "old", "gradient-new456.webp": "new"} {
		if err := os.WriteFile(filepath.Join(dir, "assets", name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/assets/"+name, nil)
		r.RemoteAddr = "192.168.1.10:5500"
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || w.Body.String() != body {
			t.Fatal(name, w.Code, w.Header())
		}
	}
}
