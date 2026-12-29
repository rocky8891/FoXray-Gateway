package gateway

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"sync"
)

// Keep both representations on the same immutable snapshot. Encoding happens
// on demand outside the state locks, only once across concurrent readers.
type stateResponse struct {
	raw        []byte
	once       sync.Once
	compressed []byte
}

var stateEncoders = sync.Pool{New: func() any {
	writer, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return writer
}}

func (s *stateResponse) write(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Add("Vary", "Accept-Encoding")
	body := s.raw
	if len(body) >= 4096 && acceptsGzip(r.Header.Get("Accept-Encoding")) {
		s.once.Do(func() {
			var buf bytes.Buffer
			writer := stateEncoders.Get().(*gzip.Writer)
			writer.Reset(&buf)
			_, err := writer.Write(s.raw)
			if closeErr := writer.Close(); err == nil && closeErr == nil && buf.Len() < len(s.raw) {
				s.compressed = buf.Bytes()
			}
			writer.Reset(io.Discard)
			stateEncoders.Put(writer)
		})
		if s.compressed != nil {
			h.Set("Content-Encoding", "gzip")
			body = s.compressed
		}
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}
