package bili

import (
	"context"
	"testing"
	"time"
)

func TestPlaybackSelectsSeparateTracks(t *testing.T) {
	streams, err := parsePlaybackStreams([]byte(`{"data":{"dash":{
		"audio":[
			{"id":30251,"baseUrl":"hi","codecs":"flac","bandwidth":910000},
			{"id":30280,"base_url":"audio","backup_url":["backup-a"],"bandwidth":192200}
		],
		"video":[
			{"id":80,"baseUrl":"1080","codecs":"avc1.640028"},
			{"id":32,"baseUrl":"hevc","codecid":12},
			{"id":32,"baseUrl":"av1","codecid":13},
			{"id":16,"baseUrl":"360","codecid":7},
			{"id":32,"baseUrl":"480","backupUrl":["backup-v"],"codecs":"avc1.64001e","mimeType":"video/mp4"}
		]
	}}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, v := streams.Audio, streams.Video
	if a.URL != "audio" || a.BackupURLs[0] != "backup-a" || a.MimeType != "audio/mp4" || a.Label != "192K AAC" {
		t.Errorf("unexpected audio: %+v", a)
	}
	if v.URL != "480" || v.BackupURLs[0] != "backup-v" || v.MimeType != "video/mp4" {
		t.Errorf("unexpected video: %+v", v)
	}
}

func TestVideoFallbacks(t *testing.T) {
	for _, tt := range []struct {
		name, json, want string
	}{
		{"no video", `{"audio":[{"baseUrl":"audio"}]}`, ""},
		{"empty URL", `{"audio":[{"baseUrl":"audio"}],"video":[{"id":32,"codecid":7},{"id":16,"base_url":"360","codecid":7},{"id":64,"baseUrl":"720","codecid":7}]}`, "360"},
		{"no AVC", `{"audio":[{"baseUrl":"audio"}],"video":[{"id":32,"baseUrl":"av1","codecs":"av01.0.04M.08"}]}`, "av1"},
		{"portrait", `{"audio":[{"baseUrl":"audio"}],"video":[{"width":720,"height":1280,"base_url":"large"},{"width":480,"height":854,"base_url":"small"}]}`, "small"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parsePlaybackStreams([]byte(`{"data":{"dash":` + tt.json + `}}`))
			if err != nil || got.Audio.URL != "audio" || got.Video.URL != tt.want {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestMuxedMP4AndMissingAudio(t *testing.T) {
	got, err := parsePlaybackStreams([]byte(`{"data":{"durl":[{"url":"mp4","backup_url":["mirror"]}]}}`))
	if err != nil || got.Audio.URL != "mp4" || got.Video.URL != "mp4" || got.Video.BackupURLs[0] != "mirror" {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, data := range []string{`{}`, `{"data":{"dash":{"video":[{"baseUrl":"silent"}]}}}`, "bad JSON"} {
		if _, err := parsePlaybackStreams([]byte(data)); err == nil {
			t.Errorf("accepted invalid response %q", data)
		}
	}
}

func TestStreamCacheSeparatesParts(t *testing.T) {
	c := NewClient()
	c.streamCache["BV1:42"] = PlaybackStreams{
		Audio: AudioStreamInfo{MediaStream: MediaStream{URL: "audio"}},
		Video: MediaStream{URL: "video"}, ExpiresAt: time.Now().Add(time.Minute),
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 不允许访问网络
	got, err := c.GetPlaybackStreams(ctx, "BV1", 42, false)
	if err != nil || got.Audio.URL != "audio" || got.Video.URL != "video" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, ok := c.TryGetCachedAudioQuality("BV1", 43); ok {
		t.Fatal("another part used this cache entry")
	}
}
