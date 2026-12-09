package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

//go:embed wwwroot/*
var embeddedWwwroot embed.FS

type LocalHTTPServer struct {
	bili    *BiliAPIClient
	store   *AppStateStore
	lyrics  *LyricService
	server  *http.Server
	baseURL string
}

func StartLocalHTTPServer(bili *BiliAPIClient, store *AppStateStore) (*LocalHTTPServer, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	s := &LocalHTTPServer{
		bili:    bili,
		store:   store,
		lyrics:  NewLyricService(bili),
		baseURL: "http://127.0.0.1:" + strconv.Itoa(port),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/search", s.handleSearch)
	mux.HandleFunc("/api/video", s.handleVideo)
	mux.HandleFunc("/api/audio", s.handleAudio)
	mux.HandleFunc("/api/audio-quality", s.handleAudioQuality)
	mux.HandleFunc("/api/lyrics", s.handleLyrics)
	mux.HandleFunc("/api/image", s.handleImage)
	mux.HandleFunc("/api/state", s.handleState)

	subFS, _ := fs.Sub(embeddedWwwroot, "wwwroot")
	fileSrv := http.FileServer(http.FS(subFS))
	mux.Handle("/", fileSrv)

	s.server = &http.Server{Handler: mux}
	go func() {
		_ = s.server.Serve(ln)
	}()
	return s, nil
}

func (s *LocalHTTPServer) BaseURL() string { return s.baseURL }

func (s *LocalHTTPServer) Close() {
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
	var apiErr *BiliAPIError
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

func (s *LocalHTTPServer) handleSearch(w http.ResponseWriter, r *http.Request) {
	kw := r.URL.Query().Get("keyword")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	items, err := s.bili.SearchVideos(r.Context(), kw, page)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *LocalHTTPServer) handleVideo(w http.ResponseWriter, r *http.Request) {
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

func (s *LocalHTTPServer) handleAudio(w http.ResponseWriter, r *http.Request) {
	bvid := strings.TrimSpace(r.URL.Query().Get("bvid"))
	cid, _ := strconv.ParseInt(r.URL.Query().Get("cid"), 10, 64)
	if bvid == "" || cid <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	rangeHdr := r.Header.Get("Range")
	for attempt := 0; attempt < 2; attempt++ {
		info, err := s.bili.GetAudioStreamURL(r.Context(), bvid, cid, attempt > 0)
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, err)
			return
		}

		// 依次尝试主 CDN 节点与备用 CDN 节点，提升起播流畅度
		candidates := make([]string, 0, 1+len(info.BackupURLs))
		candidates = append(candidates, info.URL)
		candidates = append(candidates, info.BackupURLs...)

		var upResp *http.Response
		needRefresh := false
		for _, targetURL := range candidates {
			if targetURL == "" {
				continue
			}
			upReq, err := s.bili.newRequest(r.Context(), http.MethodGet, targetURL)
			if err != nil {
				continue
			}
			if rangeHdr != "" {
				upReq.Header.Set("Range", rangeHdr)
			}
			resp, err := s.bili.doStream(upReq)
			if err != nil {
				if r.Context().Err() != nil {
					return
				}
				continue
			}
			if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusGone {
				resp.Body.Close()
				needRefresh = true
				continue
			}
			if resp.StatusCode >= 500 {
				resp.Body.Close()
				continue
			}
			upResp = resp
			break
		}

		if upResp == nil {
			if needRefresh && attempt == 0 {
				continue
			}
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer upResp.Body.Close()

		ct := upResp.Header.Get("Content-Type")
		if ct == "" {
			ct = info.MimeType
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", "no-store")
		if cr := upResp.Header.Get("Content-Range"); cr != "" {
			w.Header().Set("Content-Range", cr)
		}
		if cl := upResp.Header.Get("Content-Length"); cl != "" {
			w.Header().Set("Content-Length", cl)
		}
		w.WriteHeader(upResp.StatusCode)

		// 128KB 缓冲区 + 即时 Flush，降低首包延迟与中途缓冲卡顿
		buf := make([]byte, 128*1024)
		flusher, canFlush := w.(http.Flusher)
		for {
			n, readErr := upResp.Body.Read(buf)
			if n > 0 {
				if _, writeErr := w.Write(buf[:n]); writeErr != nil {
					return
				}
				if canFlush {
					flusher.Flush()
				}
			}
			if readErr != nil {
				return
			}
		}
	}
}

func (s *LocalHTTPServer) handleAudioQuality(w http.ResponseWriter, r *http.Request) {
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

func (s *LocalHTTPServer) handleLyrics(w http.ResponseWriter, r *http.Request) {
	bvid := strings.TrimSpace(r.URL.Query().Get("bvid"))
	cid, _ := strconv.ParseInt(r.URL.Query().Get("cid"), 10, 64)
	title := r.URL.Query().Get("title")
	author := r.URL.Query().Get("author")
	res := s.lyrics.GetLyrics(r.Context(), bvid, cid, title, author)
	writeJSON(w, http.StatusOK, res)
}

func (s *LocalHTTPServer) handleImage(w http.ResponseWriter, r *http.Request) {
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
	upReq, err := s.bili.newRequest(r.Context(), http.MethodGet, rawURL)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	upResp, err := s.bili.doStream(upReq)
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

func (s *LocalHTTPServer) handleState(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.store.GetSnapshot())
	case http.MethodPost:
		var incoming AppState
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
