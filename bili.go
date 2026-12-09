package main

import (
	"context"
	"crypto/md5"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

var (
	mixinKeyEncTab = []int{
		46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35,
		27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13,
		37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4,
		22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52,
	}
	preferredAudioIDs = []int{30280, 30232, 30216}
	htmlTagRe         = regexp.MustCompile(`<.*?>`)
	wbiFilterRe       = regexp.MustCompile(`[!'()*]`)
)

type BiliAPIError struct {
	Code    int
	Message string
}

func (e *BiliAPIError) Error() string { return e.Message }

type AudioStreamInfo struct {
	URL        string
	BackupURLs []string
	MimeType   string
	QualityID  int
	Kbps       int
	Codec      string
	Label      string
	ExpiresAt  time.Time
}

type BiliAPIClient struct {
	jar             *cookiejar.Jar
	apiHTTP         *http.Client
	apiProxyHTTP    *http.Client
	streamHTTP      *http.Client
	streamProxyHTTP *http.Client

	initMu       sync.Mutex
	buvidReady   bool
	mixinKey     string
	mixinExpires time.Time

	cacheMu    sync.RWMutex
	audioCache map[string]AudioStreamInfo
}

func newTransport(useProxy bool, isStream bool) *http.Transport {
	dialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	t := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			// 优先 IPv4，规避部分电脑/路由器假 IPv6 导致的连接超时
			if conn, err := dialer.DialContext(ctx, "tcp4", addr); err == nil {
				return conn, nil
			}
			return dialer.DialContext(ctx, network, addr)
		},
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		// 强制 HTTP/1.1，显著提升在 VPN TUN 虚拟网卡及各类代理节点下的稳定性
		ForceAttemptHTTP2: false,
		TLSNextProto:      make(map[string]func(authority string, c *tls.Conn) http.RoundTripper),
	}
	if useProxy {
		t.Proxy = http.ProxyFromEnvironment
	} else {
		t.Proxy = nil
	}
	if isStream {
		t.DisableCompression = true
		t.ReadBufferSize = 128 * 1024
		t.WriteBufferSize = 128 * 1024
	}
	return t
}

func NewBiliAPIClient() *BiliAPIClient {
	jar, _ := cookiejar.New(nil)
	return &BiliAPIClient{
		jar:             jar,
		apiHTTP:         &http.Client{Jar: jar, Transport: newTransport(false, false), Timeout: 12 * time.Second},
		apiProxyHTTP:    &http.Client{Jar: jar, Transport: newTransport(true, false), Timeout: 12 * time.Second},
		streamHTTP:      &http.Client{Jar: jar, Transport: newTransport(false, true), Timeout: 0},
		streamProxyHTTP: &http.Client{Jar: jar, Transport: newTransport(true, true), Timeout: 0},
		audioCache:      make(map[string]AudioStreamInfo),
	}
}

// doAPI 优先直连 B 站（绕过失效/异常本地代理），直连失败时自动回退环境代理
func (c *BiliAPIClient) doAPI(req *http.Request) (*http.Response, error) {
	resp, err := c.apiHTTP.Do(req)
	if err == nil {
		return resp, nil
	}
	if req.Context().Err() != nil {
		return nil, err
	}
	req2 := req.Clone(req.Context())
	if resp2, err2 := c.apiProxyHTTP.Do(req2); err2 == nil {
		return resp2, nil
	}
	return nil, err
}

func (c *BiliAPIClient) doStream(req *http.Request) (*http.Response, error) {
	resp, err := c.streamHTTP.Do(req)
	if err == nil {
		return resp, nil
	}
	if req.Context().Err() != nil {
		return nil, err
	}
	req2 := req.Clone(req.Context())
	if resp2, err2 := c.streamProxyHTTP.Do(req2); err2 == nil {
		return resp2, nil
	}
	return nil, err
}

func (c *BiliAPIClient) newRequest(ctx context.Context, method, rawURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Referer", "https://www.bilibili.com/")
	req.Header.Set("Origin", "https://www.bilibili.com")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	return req, nil
}

func (c *BiliAPIClient) Warmup() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = c.ensureBuvid(ctx, false)
	_, _ = c.getMixinKey(ctx, false)
}

func (c *BiliAPIClient) ensureBuvid(ctx context.Context, force bool) error {
	c.initMu.Lock()
	defer c.initMu.Unlock()
	if c.buvidReady && !force {
		return nil
	}
	req, err := c.newRequest(ctx, http.MethodGet, "https://api.bilibili.com/x/frontend/finger/spi")
	if err != nil {
		return err
	}
	resp, err := c.doAPI(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var parsed struct {
		Data struct {
			B3 string `json:"b_3"`
			B4 string `json:"b_4"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return err
	}
	u, _ := url.Parse("https://bilibili.com/")
	var cookies []*http.Cookie
	if parsed.Data.B3 != "" {
		cookies = append(cookies, &http.Cookie{Name: "buvid3", Value: parsed.Data.B3, Path: "/", Domain: ".bilibili.com"})
	}
	if parsed.Data.B4 != "" {
		cookies = append(cookies, &http.Cookie{Name: "buvid4", Value: parsed.Data.B4, Path: "/", Domain: ".bilibili.com"})
	}
	cookies = append(cookies, &http.Cookie{Name: "b_nut", Value: strconv.FormatInt(time.Now().Unix(), 10), Path: "/", Domain: ".bilibili.com"})
	c.jar.SetCookies(u, cookies)
	c.buvidReady = true
	return nil
}

func (c *BiliAPIClient) getMixinKey(ctx context.Context, force bool) (string, error) {
	c.initMu.Lock()
	defer c.initMu.Unlock()
	if !force && c.mixinKey != "" && time.Now().Before(c.mixinExpires) {
		return c.mixinKey, nil
	}
	req, err := c.newRequest(ctx, http.MethodGet, "https://api.bilibili.com/x/web-interface/nav")
	if err != nil {
		return "", err
	}
	resp, err := c.doAPI(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var parsed struct {
		Data struct {
			WbiImg struct {
				ImgURL string `json:"img_url"`
				SubURL string `json:"sub_url"`
			} `json:"wbi_img"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", err
	}
	rawKey := extractWbiKeyPart(parsed.Data.WbiImg.ImgURL) + extractWbiKeyPart(parsed.Data.WbiImg.SubURL)
	if len(rawKey) < 64 {
		return "", &BiliAPIError{Code: -1, Message: "无法获取 B 站 WBI 签名密钥"}
	}
	var sb strings.Builder
	for i := 0; i < 32; i++ {
		sb.WriteByte(rawKey[mixinKeyEncTab[i]])
	}
	c.mixinKey = sb.String()
	c.mixinExpires = time.Now().Add(time.Hour)
	return c.mixinKey, nil
}

func extractWbiKeyPart(raw string) string {
	if idx := strings.LastIndex(raw, "/"); idx >= 0 {
		raw = raw[idx+1:]
	}
	if dot := strings.Index(raw, "."); dot > 0 {
		raw = raw[:dot]
	}
	return raw
}

func buildSignedQuery(params map[string]string, mixinKey string) string {
	merged := make(map[string]string, len(params)+1)
	for k, v := range params {
		merged[k] = v
	}
	merged["wts"] = strconv.FormatInt(time.Now().Unix(), 10)

	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sb strings.Builder
	for i, k := range keys {
		if i > 0 {
			sb.WriteByte('&')
		}
		v := wbiFilterRe.ReplaceAllString(merged[k], "")
		sb.WriteString(url.QueryEscape(k))
		sb.WriteByte('=')
		sb.WriteString(strings.ReplaceAll(url.QueryEscape(v), "+", "%20"))
	}
	unsigned := sb.String()
	sum := md5.Sum([]byte(unsigned + mixinKey))
	return unsigned + "&w_rid=" + hex.EncodeToString(sum[:])
}

func (c *BiliAPIClient) getWbiJSON(ctx context.Context, baseURL string, params map[string]string) ([]byte, error) {
	if err := c.ensureBuvid(ctx, false); err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		mixin, err := c.getMixinKey(ctx, attempt > 0)
		if err != nil {
			return nil, err
		}
		q := buildSignedQuery(params, mixin)
		req, err := c.newRequest(ctx, http.MethodGet, baseURL+"?"+q)
		if err != nil {
			return nil, err
		}
		resp, err := c.doAPI(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode == 412 {
			if attempt == 0 {
				_ = c.ensureBuvid(ctx, true)
				continue
			}
			return nil, &BiliAPIError{Code: 412, Message: "触发 B 站风控校验 (412)，请稍后再试"}
		}
		if readErr != nil {
			return nil, readErr
		}
		var header struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(body, &header); err != nil {
			return nil, err
		}
		if header.Code == -352 {
			if attempt == 0 {
				_ = c.ensureBuvid(ctx, true)
				continue
			}
			return nil, &BiliAPIError{Code: -352, Message: "B 站安全风控 (-352)，已刷新密钥，请稍后重试"}
		}
		if header.Code != 0 {
			msg := header.Message
			if msg == "" {
				msg = fmt.Sprintf("B 站接口错误 (%d)", header.Code)
			}
			return nil, &BiliAPIError{Code: header.Code, Message: msg}
		}
		return body, nil
	}
	return nil, &BiliAPIError{Code: -1, Message: "请求失败"}
}

func (c *BiliAPIClient) SearchVideos(ctx context.Context, keyword string, page int) ([]SearchResultItem, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return []SearchResultItem{}, nil
	}
	if page < 1 {
		page = 1
	}
	body, err := c.getWbiJSON(ctx, "https://api.bilibili.com/x/web-interface/wbi/search/type", map[string]string{
		"search_type": "video",
		"keyword":     keyword,
		"page":        strconv.Itoa(page),
		"page_size":   "20",
	})
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Data struct {
			Result []struct {
				Bvid         string `json:"bvid"`
				Title        string `json:"title"`
				Author       string `json:"author"`
				Pic          string `json:"pic"`
				Duration     string `json:"duration"`
				Play         int64  `json:"play"`
				IsUnionVideo int    `json:"is_union_video"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	items := make([]SearchResultItem, 0, len(parsed.Data.Result))
	for _, r := range parsed.Data.Result {
		if r.Bvid == "" {
			continue
		}
		cleanTitle := strings.TrimSpace(html.UnescapeString(htmlTagRe.ReplaceAllString(r.Title, "")))
		items = append(items, SearchResultItem{
			Bvid:            r.Bvid,
			Title:           cleanTitle,
			Author:          r.Author,
			Cover:           normalizeImageURL(r.Pic),
			Duration:        parseDurationStr(r.Duration),
			PlayCount:       r.Play,
			IsSeasonOrMulti: r.IsUnionVideo > 0,
		})
	}
	return items, nil
}

func (c *BiliAPIClient) GetVideoDetail(ctx context.Context, bvid string) (*VideoAlbumDetail, error) {
	_ = c.ensureBuvid(ctx, false)
	req, err := c.newRequest(ctx, http.MethodGet, "https://api.bilibili.com/x/web-interface/view?bvid="+url.QueryEscape(bvid))
	if err != nil {
		return nil, err
	}
	resp, err := c.doAPI(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var parsed struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Bvid     string `json:"bvid"`
			Title    string `json:"title"`
			Pic      string `json:"pic"`
			Duration int    `json:"duration"`
			Cid      int64  `json:"cid"`
			Owner    struct {
				Name string `json:"name"`
			} `json:"owner"`
			Pages []struct {
				Cid      int64  `json:"cid"`
				Part     string `json:"part"`
				Duration int    `json:"duration"`
			} `json:"pages"`
			UgcSeason *struct {
				Title    string `json:"title"`
				Sections []struct {
					Episodes []struct {
						Bvid  string `json:"bvid"`
						Cid   int64  `json:"cid"`
						Title string `json:"title"`
						Arc   struct {
							Pic      string `json:"pic"`
							Duration int    `json:"duration"`
						} `json:"arc"`
					} `json:"episodes"`
				} `json:"sections"`
			} `json:"ugc_season"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	if parsed.Code != 0 {
		msg := parsed.Message
		if msg == "" {
			msg = fmt.Sprintf("获取视频信息失败 (%d)", parsed.Code)
		}
		return nil, &BiliAPIError{Code: parsed.Code, Message: msg}
	}

	d := parsed.Data
	mainCover := normalizeImageURL(d.Pic)
	detail := &VideoAlbumDetail{
		Bvid:       d.Bvid,
		Title:      d.Title,
		Author:     d.Owner.Name,
		Cover:      mainCover,
		AlbumType:  "single",
		AlbumTitle: d.Title,
	}

	if len(d.Pages) > 1 {
		detail.AlbumType = "multipage"
		for i, p := range d.Pages {
			part := p.Part
			if strings.TrimSpace(part) == "" {
				part = fmt.Sprintf("P%d %s", i+1, d.Title)
			}
			dur := p.Duration
			if dur <= 0 {
				dur = d.Duration
			}
			detail.Tracks = append(detail.Tracks, TrackItem{
				Bvid:       d.Bvid,
				Cid:        p.Cid,
				Title:      part,
				Author:     d.Owner.Name,
				Cover:      mainCover,
				Duration:   dur,
				AlbumTitle: d.Title,
			})
		}
		return detail, nil
	}

	if d.UgcSeason != nil {
		seasonTitle := d.UgcSeason.Title
		if strings.TrimSpace(seasonTitle) == "" {
			seasonTitle = d.Title
		}
		var tracks []TrackItem
		for _, sec := range d.UgcSeason.Sections {
			for _, ep := range sec.Episodes {
				if ep.Bvid == "" || ep.Cid <= 0 {
					continue
				}
				epCover := normalizeImageURL(ep.Arc.Pic)
				if epCover == "" {
					epCover = mainCover
				}
				epTitle := ep.Title
				if strings.TrimSpace(epTitle) == "" {
					epTitle = d.Title
				}
				tracks = append(tracks, TrackItem{
					Bvid:       ep.Bvid,
					Cid:        ep.Cid,
					Title:      epTitle,
					Author:     d.Owner.Name,
					Cover:      epCover,
					Duration:   ep.Arc.Duration,
					AlbumTitle: seasonTitle,
				})
			}
		}
		if len(tracks) > 1 {
			matched := -1
			for i, t := range tracks {
				if strings.EqualFold(t.Bvid, d.Bvid) && (d.Cid <= 0 || t.Cid == d.Cid) {
					matched = i
					break
				}
			}
			if matched < 0 {
				for i, t := range tracks {
					if strings.EqualFold(t.Bvid, d.Bvid) {
						matched = i
						break
					}
				}
			}
			if matched < 0 {
				tracks = append([]TrackItem{{
					Bvid:       d.Bvid,
					Cid:        d.Cid,
					Title:      d.Title,
					Author:     d.Owner.Name,
					Cover:      mainCover,
					Duration:   d.Duration,
					AlbumTitle: seasonTitle,
				}}, tracks...)
				matched = 0
			}
			detail.AlbumType = "season"
			detail.AlbumTitle = seasonTitle
			detail.SelectedIndex = matched
			detail.Tracks = tracks
			return detail, nil
		}
	}

	detail.Tracks = []TrackItem{{
		Bvid:       d.Bvid,
		Cid:        d.Cid,
		Title:      d.Title,
		Author:     d.Owner.Name,
		Cover:      mainCover,
		Duration:   d.Duration,
		AlbumTitle: d.Title,
	}}
	return detail, nil
}

func (c *BiliAPIClient) GetAudioStreamURL(ctx context.Context, bvid string, cid int64, forceRefresh bool) (AudioStreamInfo, error) {
	key := fmt.Sprintf("%s:%d", bvid, cid)
	if !forceRefresh {
		c.cacheMu.RLock()
		if cached, ok := c.audioCache[key]; ok && time.Now().Before(cached.ExpiresAt) {
			c.cacheMu.RUnlock()
			return cached, nil
		}
		c.cacheMu.RUnlock()
	}

	body, err := c.getWbiJSON(ctx, "https://api.bilibili.com/x/player/wbi/playurl", map[string]string{
		"bvid":  bvid,
		"cid":   strconv.FormatInt(cid, 10),
		"fnval": "16",
		"fnver": "0",
		"fourk": "1",
	})
	if err != nil {
		return AudioStreamInfo{}, err
	}

	type dashAudio struct {
		ID         int      `json:"id"`
		BaseURL    string   `json:"baseUrl"`
		BaseURL2   string   `json:"base_url"`
		BackupURL  []string `json:"backupUrl"`
		BackupURL2 []string `json:"backup_url"`
		Bandwidth  int64    `json:"bandwidth"`
		MimeType   string   `json:"mimeType"`
		MimeType2  string   `json:"mime_type"`
		Codecs     string   `json:"codecs"`
	}
	var parsed struct {
		Data struct {
			Dash *struct {
				Audio []dashAudio `json:"audio"`
			} `json:"dash"`
			Durl []struct {
				URL string `json:"url"`
			} `json:"durl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return AudioStreamInfo{}, err
	}

	var bestURL string
	var backupURLs []string
	mimeType := "audio/mp4"
	qualityID := 0
	var bandwidth int64
	codec := "AAC"

	if parsed.Data.Dash != nil && len(parsed.Data.Dash.Audio) > 0 {
		var chosen *dashAudio
		for _, pid := range preferredAudioIDs {
			for i := range parsed.Data.Dash.Audio {
				if parsed.Data.Dash.Audio[i].ID == pid {
					chosen = &parsed.Data.Dash.Audio[i]
					break
				}
			}
			if chosen != nil {
				break
			}
		}
		if chosen == nil {
			var maxBw int64 = -1
			for i := range parsed.Data.Dash.Audio {
				if parsed.Data.Dash.Audio[i].Bandwidth >= maxBw {
					maxBw = parsed.Data.Dash.Audio[i].Bandwidth
					chosen = &parsed.Data.Dash.Audio[i]
				}
			}
		}
		if chosen != nil {
			bestURL = chosen.BaseURL
			if bestURL == "" {
				bestURL = chosen.BaseURL2
			}
			if len(chosen.BackupURL) > 0 {
				backupURLs = chosen.BackupURL
			} else if len(chosen.BackupURL2) > 0 {
				backupURLs = chosen.BackupURL2
			}
			if chosen.MimeType != "" {
				mimeType = chosen.MimeType
			} else if chosen.MimeType2 != "" {
				mimeType = chosen.MimeType2
			}
			qualityID = chosen.ID
			bandwidth = chosen.Bandwidth
			if strings.Contains(strings.ToLower(chosen.Codecs), "flac") {
				codec = "FLAC"
			}
		}
	}

	if bestURL == "" && len(parsed.Data.Durl) > 0 {
		bestURL = parsed.Data.Durl[0].URL
		mimeType = "video/mp4"
		codec = "MP4"
	}
	if bestURL == "" {
		return AudioStreamInfo{}, &BiliAPIError{Code: -404, Message: "未获取到可播放的音频流"}
	}

	kbps := 128
	if bandwidth > 0 {
		kbps = int(math.Round(float64(bandwidth) / 1000.0))
		if kbps < 32 {
			kbps = 32
		}
	} else {
		switch qualityID {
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
	if qualityID == 30251 {
		label = "Hi-Res FLAC"
	}

	info := AudioStreamInfo{
		URL:        bestURL,
		BackupURLs: backupURLs,
		MimeType:   mimeType,
		QualityID:  qualityID,
		Kbps:       kbps,
		Codec:      codec,
		Label:      label,
		ExpiresAt:  time.Now().Add(10 * time.Minute),
	}
	c.cacheMu.Lock()
	c.audioCache[key] = info
	c.cacheMu.Unlock()
	return info, nil
}

func (c *BiliAPIClient) TryGetCachedAudioQuality(bvid string, cid int64) (AudioStreamInfo, bool) {
	c.cacheMu.RLock()
	defer c.cacheMu.RUnlock()
	info, ok := c.audioCache[fmt.Sprintf("%s:%d", bvid, cid)]
	return info, ok
}

func normalizeImageURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		return "https:" + raw
	}
	if strings.HasPrefix(strings.ToLower(raw), "http://") {
		return "https://" + raw[len("http://"):]
	}
	return raw
}

func parseDurationStr(raw string) int {
	if raw == "" {
		return 0
	}
	parts := strings.Split(raw, ":")
	total := 0
	for _, p := range parts {
		if n, err := strconv.Atoi(p); err == nil {
			total = total*60 + n
		}
	}
	return total
}
