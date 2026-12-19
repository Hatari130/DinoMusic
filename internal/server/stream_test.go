package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Hatari130/DinoMusic/internal/bili"
)

func TestStreamRangesAndFallback(t *testing.T) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=3-6" {
			t.Errorf("unexpected range %q", r.Header.Get("Range"))
		}
		if r.URL.Path == "/expired" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", "4")
		w.Header().Set("Content-Range", "bytes 3-6/10")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("3456"))
	}))
	defer cdn.Close()
	s := &Server{bili: bili.NewClient()}
	for _, mime := range []string{"video/mp4", "audio/mp4"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Range", "bytes=3-6")
		stream := bili.MediaStream{URL: cdn.URL + "/expired", MimeType: mime}
		if !s.proxyStream(httptest.NewRecorder(), req, stream) {
			t.Error("expired URL should trigger a refresh")
		}
		stream.BackupURLs = []string{cdn.URL + "/backup"}
		w := httptest.NewRecorder()
		if s.proxyStream(w, req, stream) || w.Code != 206 || w.Body.String() != "3456" {
			t.Fatalf("backup failed: %d %q", w.Code, w.Body)
		}
		for k, want := range map[string]string{
			"Content-Type": mime, "Cache-Control": "no-store", "Accept-Ranges": "bytes",
			"Content-Range": "bytes 3-6/10", "Content-Length": "4",
		} {
			if got := w.Header().Get(k); got != want {
				t.Errorf("%s = %q, want %q", k, got, want)
			}
		}
	}
}

func TestMissingStreamParameters(t *testing.T) {
	s := &Server{}
	for _, path := range []string{"/api/video-stream?bvid=BV1", "/api/video-stream?cid=2", "/api/audio?bvid=BV1&cid=-1"} {
		w := httptest.NewRecorder()
		s.handleStream(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d", path, w.Code)
		}
	}
}
