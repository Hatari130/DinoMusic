package server

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Hatari130/DinoMusic/internal/bili"
	"github.com/Hatari130/DinoMusic/internal/storage"
)

type Server struct {
	bili    *bili.Client
	store   *storage.Store
	lyrics  *bili.LyricService
	server  *http.Server
	baseURL string
}

func Start(biliClient *bili.Client, store *storage.Store, webFS fs.FS) (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	s := &Server{
		bili:    biliClient,
		store:   store,
		lyrics:  bili.NewLyricService(biliClient),
		baseURL: "http://127.0.0.1:" + strconv.Itoa(port),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/search", s.handleSearch)
	mux.HandleFunc("/api/video", s.handleVideo)
	mux.HandleFunc("/api/audio", s.handleStream)
	mux.HandleFunc("/api/video-stream", s.handleStream)
	mux.HandleFunc("/api/audio-quality", s.handleAudioQuality)
	mux.HandleFunc("/api/lyrics", s.handleLyrics)
	mux.HandleFunc("/api/image", s.handleImage)
	mux.HandleFunc("/api/state", s.handleState)

	subFS, _ := fs.Sub(webFS, "web")
	fileSrv := http.FileServer(http.FS(subFS))
	mux.Handle("/", fileSrv)

	s.server = &http.Server{Handler: mux}
	go func() {
		_ = s.server.Serve(ln)
	}()
	return s, nil
}

func (s *Server) BaseURL() string { return s.baseURL }

func (s *Server) Close() {
	if s.server != nil {
		_ = s.server.Close()
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, httpStatus int, err error) {
	code := -500
	msg := err.Error()
	var apiErr *bili.APIError
	if errors.As(err, &apiErr) {
		code = apiErr.Code
		msg = apiErr.Message
		httpStatus = http.StatusBadRequest
	}
	writeJSON(w, httpStatus, map[string]any{
		"error":   true,
		"code":    code,
		"message": msg,
	})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	kw := r.URL.Query().Get("keyword")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	items, err := s.bili.SearchVideos(r.Context(), kw, page)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleVideo(w http.ResponseWriter, r *http.Request) {
	bvid := strings.TrimSpace(r.URL.Query().Get("bvid"))
	if bvid == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": true, "code": -400, "message": "缺少 bvid"})
		return
	}
	detail, err := s.bili.GetVideoDetail(r.Context(), bvid)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	bvid := strings.TrimSpace(r.URL.Query().Get("bvid"))
	cid, _ := strconv.ParseInt(r.URL.Query().Get("cid"), 10, 64)
	if bvid == "" || cid <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	video := r.URL.Path == "/api/video-stream"
	for attempt := 0; attempt < 2; attempt++ {
		streams, err := s.bili.GetPlaybackStreams(r.Context(), bvid, cid, attempt > 0)
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, err)
			return
		}

		info := streams.Audio.MediaStream
		if video {
			info = streams.Video
			if info.URL == "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
		}
		if !s.proxyStream(w, r, info) {
			return
		}
	}
	w.WriteHeader(http.StatusBadGateway)
}

// 只有所有候选地址均不可用且可能已过期时，才请求上层刷新播放地址。
func (s *Server) proxyStream(w http.ResponseWriter, r *http.Request, info bili.MediaStream) (refresh bool) {
	rangeHdr := r.Header.Get("Range")
	for _, targetURL := range append([]string{info.URL}, info.BackupURLs...) {
		if targetURL == "" {
			continue
		}
		upReq, err := s.bili.NewRequest(r.Context(), http.MethodGet, targetURL)
		if err != nil {
			continue
		}
		if rangeHdr != "" {
			upReq.Header.Set("Range", rangeHdr)
		}
		resp, err := s.bili.DoStream(upReq)
		if err != nil {
			if r.Context().Err() != nil {
				return false
			}
			continue
		}
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			refresh = true
			continue
		}
		if resp.StatusCode >= 500 {
			resp.Body.Close()
			continue
		}
		defer resp.Body.Close()
		ct := resp.Header.Get("Content-Type")
		if ct == "" || strings.HasPrefix(ct, "application/octet-stream") {
			ct = info.MimeType
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", "no-store")
		for _, key := range []string{"Content-Range", "Content-Length"} {
			if value := resp.Header.Get(key); value != "" {
				w.Header().Set(key, value)
			}
		}
		w.WriteHeader(resp.StatusCode)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		_, _ = io.CopyBuffer(w, resp.Body, make([]byte, 128*1024))
		return false
	}
	if !refresh {
		w.WriteHeader(http.StatusBadGateway)
	}
	return refresh
}

func (s *Server) handleAudioQuality(w http.ResponseWriter, r *http.Request) {
	bvid := strings.TrimSpace(r.URL.Query().Get("bvid"))
	cid, _ := strconv.ParseInt(r.URL.Query().Get("cid"), 10, 64)
	if bvid != "" && cid > 0 {
		if info, ok := s.bili.TryGetCachedAudioQuality(bvid, cid); ok {
			writeJSON(w, http.StatusOK, map[string]any{
				"available": true,
				"qualityId": info.QualityID,
				"kbps":      info.Kbps,
				"codec":     info.Codec,
				"label":     info.Label,
			})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": false})
}

func (s *Server) handleLyrics(w http.ResponseWriter, r *http.Request) {
	bvid := strings.TrimSpace(r.URL.Query().Get("bvid"))
	cid, _ := strconv.ParseInt(r.URL.Query().Get("cid"), 10, 64)
	title := r.URL.Query().Get("title")
	author := r.URL.Query().Get("author")
	res := s.lyrics.GetLyrics(r.Context(), bvid, cid, title, author)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleImage(w http.ResponseWriter, r *http.Request) {
	rawURL := r.URL.Query().Get("url")
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	host := strings.ToLower(u.Hostname())
	if host != "hdslb.com" && !strings.HasSuffix(host, ".hdslb.com") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	upReq, err := s.bili.NewRequest(r.Context(), http.MethodGet, rawURL)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	upResp, err := s.bili.DoStream(upReq)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer upResp.Body.Close()

	ct := upResp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/jpeg"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(upResp.StatusCode)
	_, _ = io.Copy(w, upResp.Body)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.store.GetSnapshot())
	case http.MethodPost:
		var incoming storage.AppState
		if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		s.store.Save(incoming)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
