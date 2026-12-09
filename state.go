package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

type TrackItem struct {
	Bvid       string `json:"bvid"`
	Cid        int64  `json:"cid"`
	Title      string `json:"title"`
	Author     string `json:"author"`
	Cover      string `json:"cover"`
	Duration   int    `json:"duration"`
	AlbumTitle string `json:"albumTitle,omitempty"`
}

type SearchResultItem struct {
	Bvid            string `json:"bvid"`
	Title           string `json:"title"`
	Author          string `json:"author"`
	Cover           string `json:"cover"`
	Duration        int    `json:"duration"`
	PlayCount       int64  `json:"playCount"`
	IsSeasonOrMulti bool   `json:"isSeasonOrMulti"`
}

type VideoAlbumDetail struct {
	Bvid          string      `json:"bvid"`
	Title         string      `json:"title"`
	Author        string      `json:"author"`
	Cover         string      `json:"cover"`
	AlbumType     string      `json:"albumType"`
	AlbumTitle    string      `json:"albumTitle"`
	SelectedIndex int         `json:"selectedIndex"`
	Tracks        []TrackItem `json:"tracks"`
}

type UserPlaylist struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Tracks []TrackItem `json:"tracks"`
}

type AppSettings struct {
	AutoHideOnSearchPlay bool   `json:"autoHideOnSearchPlay"`
	Skin                 string `json:"skin"`
	ShowFloatingLyrics   *bool  `json:"showFloatingLyrics,omitempty"`
}

type AppState struct {
	Queue        []TrackItem    `json:"queue"`
	CurrentIndex int            `json:"currentIndex"`
	Volume       float64        `json:"volume"`
	LoopMode     string         `json:"loopMode"`
	Playlists    []UserPlaylist `json:"playlists"`
	Settings     AppSettings    `json:"settings"`
}

type AppStateStore struct {
	mu       sync.Mutex
	filePath string
	state    AppState
}

func getAppDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = os.Getenv("APPDATA")
	}
	full := filepath.Join(dir, "DinoMusic")
	_ = os.MkdirAll(full, 0o755)
	return full
}

func NewAppStateStore() *AppStateStore {
	statePath := filepath.Join(getAppDataDir(), "state.json")
	// 平滑迁移旧版 BiliTray 歌单与配置，避免用户数据丢失
	if _, err := os.Stat(statePath); os.IsNotExist(err) {
		if cfgDir, err2 := os.UserConfigDir(); err2 == nil && cfgDir != "" {
			oldPath := filepath.Join(cfgDir, "BiliTray", "state.json")
			if raw, err3 := os.ReadFile(oldPath); err3 == nil {
				_ = os.WriteFile(statePath, raw, 0o644)
			}
		}
	}
	s := &AppStateStore{
		filePath: statePath,
	}
	s.state = s.loadFromDisk()
	return s
}

func (s *AppStateStore) GetSnapshot() AppState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *AppStateStore) Save(st AppState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ensureStateDefaults(&st)
	s.state = st
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	tmp := s.filePath + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, s.filePath)
	}
}

func (s *AppStateStore) loadFromDisk() AppState {
	var st AppState
	if raw, err := os.ReadFile(s.filePath); err == nil {
		if json.Unmarshal(raw, &st) == nil {
			ensureStateDefaults(&st)
			return st
		}
	}
	st = AppState{
		CurrentIndex: -1,
		Volume:       0.75,
		LoopMode:     "list",
		Settings:     AppSettings{Skin: "vinyl"},
	}
	ensureStateDefaults(&st)
	return st
}

func ensureStateDefaults(st *AppState) {
	if st.Queue == nil {
		st.Queue = []TrackItem{}
	}
	if st.Playlists == nil || len(st.Playlists) == 0 {
		st.Playlists = []UserPlaylist{
			{ID: "favorites", Name: "我喜欢的音乐", Tracks: []TrackItem{}},
		}
	}
	if st.Volume < 0 {
		st.Volume = 0
	} else if st.Volume > 1 {
		st.Volume = 1
	}
	if st.LoopMode != "list" && st.LoopMode != "single" && st.LoopMode != "shuffle" {
		st.LoopMode = "list"
	}
	if st.Settings.Skin == "" {
		st.Settings.Skin = "vinyl"
	}
	if st.Settings.ShowFloatingLyrics == nil {
		t := true
		st.Settings.ShowFloatingLyrics = &t
	}
	if st.CurrentIndex >= len(st.Queue) {
		st.CurrentIndex = len(st.Queue) - 1
	}
}
