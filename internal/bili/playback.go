package bili

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// 两条轨道来自同一个分 P 的播放信息，地址仅保存在内存中。
type MediaStream struct {
	URL        string
	BackupURLs []string
	MimeType   string
}

type AudioStreamInfo struct {
	MediaStream
	QualityID int
	Kbps      int
	Codec     string
	Label     string
}

type PlaybackStreams struct {
	Audio     AudioStreamInfo
	Video     MediaStream
	ExpiresAt time.Time
}

type dashTrack struct {
	ID         int      `json:"id"`
	BaseURL    string   `json:"baseUrl"`
	BaseURL2   string   `json:"base_url"`
	BackupURL  []string `json:"backupUrl"`
	BackupURL2 []string `json:"backup_url"`
	Bandwidth  int64    `json:"bandwidth"`
	MimeType   string   `json:"mimeType"`
	MimeType2  string   `json:"mime_type"`
	Codecs     string   `json:"codecs"`
	CodecID    int      `json:"codecid"`
	Width      int      `json:"width"`
	Height     int      `json:"height"`
}

func (t dashTrack) stream(defaultMime string) MediaStream {
	stream := MediaStream{URL: t.BaseURL, BackupURLs: t.BackupURL, MimeType: t.MimeType}
	if stream.URL == "" {
		stream.URL = t.BaseURL2
	}
	if len(stream.BackupURLs) == 0 {
		stream.BackupURLs = t.BackupURL2
	}
	if stream.MimeType == "" {
		stream.MimeType = t.MimeType2
	}
	if stream.MimeType == "" {
		stream.MimeType = defaultMime
	}
	return stream
}

func selectAudio(tracks []dashTrack) AudioStreamInfo {
	var best dashTrack
	priority := func(id int) int {
		switch id {
		case 30280:
			return 3
		case 30232:
			return 2
		case 30216:
			return 1
		}
		return 0
	}
	for _, t := range tracks {
		if t.BaseURL == "" && t.BaseURL2 == "" {
			continue
		}
		if priority(t.ID) > priority(best.ID) || (priority(t.ID) == priority(best.ID) && t.Bandwidth >= best.Bandwidth) {
			best = t
		}
	}
	codec := "AAC"
	if strings.Contains(strings.ToLower(best.Codecs), "flac") {
		codec = "FLAC"
	}
	kbps := 128
	if best.Bandwidth > 0 {
		kbps = max(32, int(math.Round(float64(best.Bandwidth)/1000)))
	} else {
		switch best.ID {
		case 30251:
			kbps = 1000
		case 30280:
			kbps = 192
		case 30232:
			kbps = 132
		case 30216:
			kbps = 64
		}
	}
	label := fmt.Sprintf("%dK %s", kbps, codec)
	if best.ID == 30251 {
		label = "Hi-Res FLAC"
	}
	return AudioStreamInfo{MediaStream: best.stream("audio/mp4"), QualityID: best.ID, Kbps: kbps, Codec: codec, Label: label}
}

// Windows 上优先使用 AVC。小屏优先 480P，其次 360P、720P，再选其它可用的低码率版本。
func videoRank(t dashTrack) (codec, quality int) {
	codecs := strings.ToLower(t.Codecs)
	switch {
	case t.CodecID == 7 || strings.HasPrefix(codecs, "avc"):
		codec = 0
	case t.CodecID == 13 || strings.HasPrefix(codecs, "av01"):
		codec = 1
	default:
		codec = 2
	}
	switch t.ID {
	case 32:
		quality = 0
	case 16:
		quality = 1
	case 64:
		quality = 2
	default:
		quality = 3
		if t.ID == 0 {
			switch min(t.Width, t.Height) {
			case 480:
				quality = 0
			case 360:
				quality = 1
			case 720:
				quality = 2
			}
		}
	}
	return codec, quality
}

func selectVideo(tracks []dashTrack) MediaStream {
	var best dashTrack
	bestCodec, bestQuality := 3, 4
	for _, t := range tracks {
		if t.BaseURL == "" && t.BaseURL2 == "" {
			continue
		}
		codec, quality := videoRank(t)
		if codec < bestCodec || (codec == bestCodec && (quality < bestQuality ||
			(quality == bestQuality && t.Bandwidth < best.Bandwidth))) {
			best, bestCodec, bestQuality = t, codec, quality
		}
	}
	return best.stream("video/mp4")
}

func parsePlaybackStreams(body []byte) (PlaybackStreams, error) {
	var parsed struct {
		Data struct {
			Dash struct {
				Audio []dashTrack `json:"audio"`
				Video []dashTrack `json:"video"`
			} `json:"dash"`
			Durl []struct {
				URL        string   `json:"url"`
				BackupURLs []string `json:"backup_url"`
			} `json:"durl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return PlaybackStreams{}, err
	}
	data := parsed.Data
	streams := PlaybackStreams{Audio: selectAudio(data.Dash.Audio), Video: selectVideo(data.Dash.Video)}
	if len(data.Durl) > 0 && data.Durl[0].URL != "" {
		// 少数视频返回音画合一的 MP4。电视端始终静音，避免叠音。
		mp4 := MediaStream{URL: data.Durl[0].URL, BackupURLs: data.Durl[0].BackupURLs, MimeType: "video/mp4"}
		if streams.Audio.URL == "" {
			streams.Audio = AudioStreamInfo{MediaStream: mp4, Codec: "MP4", Label: "MP4"}
		}
		if streams.Video.URL == "" {
			streams.Video = mp4
		}
	}
	if streams.Audio.URL == "" {
		return PlaybackStreams{}, &APIError{Code: -404, Message: "未获取到可播放的音频流"}
	}
	return streams, nil
}
