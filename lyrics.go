package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type LyricLine struct {
	TimeSec float64 `json:"time"`
	Text    string  `json:"text"`
}

type LyricResult struct {
	Found  bool        `json:"found"`
	Source string      `json:"source,omitempty"`
	Title  string      `json:"title,omitempty"`
	Lines  []LyricLine `json:"lines"`
}

type LyricService struct {
	bili       *BiliAPIClient
	httpClient *http.Client
	mu         sync.RWMutex
	cache      map[string]LyricResult
}

var (
	bookTitleRe    = regexp.MustCompile(`《([^》]+)》`)
	cnBracketRe    = regexp.MustCompile(`【([^】]+)】`)
	parenRe        = regexp.MustCompile(`\([^)]*\)|（[^）]*）|\[[^\]]*\]`)
	noiseWordsRe   = regexp.MustCompile(`(?i)\b(4k|8k|hdr|hi-res|hires|flac|ape|wav|mp3|mv|live|official|audio|video|hd|1080p|60fps|cover|ver\.?)\b`)
	cnNoiseRe      = regexp.MustCompile(`蓝光|无损|高音质|纯享|完整版|现场版|官方版|录音棚|百万豪装|大声听|合集|音乐|现场|實錄|实录|超清|杜比|全景声|立体声|歌词版|动态歌词|音樂|現場`)
	multiSpaceRe   = regexp.MustCompile(`\s+`)
	lrcTimeTagRe   = regexp.MustCompile(`\[(\d{1,2}):(\d{2})(?:\.(\d{1,3}))?\]`)
	tradToSimpMap  = strings.NewReplacer(
		"應", "应", "該", "该", "楊", "杨", "愛", "爱", "夢", "梦", "風", "风", "雲", "云",
		"聲", "声", "聽", "听", "說", "说", "話", "话", "時", "时", "間", "间", "開", "开",
		"關", "关", "門", "门", "來", "来", "過", "过", "還", "还", "這", "这", "個", "个",
		"們", "们", "為", "为", "與", "与", "無", "无", "從", "从", "讓", "让", "給", "给",
		"對", "对", "錯", "错", "點", "点", "頭", "头", "臉", "脸", "眼", "眼", "淚", "泪",
		"心", "心", "裡", "里", "邊", "边", "後", "后", "長", "长", "遠", "远", "離", "离",
		"別", "别", "見", "见", "覺", "觉", "記", "记", "憶", "忆", "忘", "忘", "寫", "写",
		"歌", "歌", "詞", "词", "曲", "曲", "唱", "唱", "樂", "乐", "飛", "飞", "鳥", "鸟",
		"魚", "鱼", "海", "海", "藍", "蓝", "紅", "红", "綠", "绿", "黃", "黄", "黑", "黑",
		"白", "白", "夜", "夜", "星", "星", "光", "光", "陽", "阳", "陰", "阴", "雨", "雨",
		"雪", "雪", "花", "花", "葉", "叶", "樹", "树", "山", "山", "國", "国", "華", "华",
		"東", "东", "車", "车", "電", "电", "機", "机", "學", "学", "會", "会", "經", "经",
		"結", "结", "線", "线", "終", "终", "總", "总", "萬", "万", "億", "亿", "實", "实",
		"錄", "录", "現", "现", "場", "场", "難", "难", "歡", "欢", "傷", "伤", "痛", "痛",
		"溫", "温", "柔", "柔", "輕", "轻", "重", "重", "靜", "静", "動", "动", "變", "变",
		"壞", "坏", "舊", "旧", "新", "新", "親", "亲", "獨", "独", "孤", "孤", "單", "单",
		"雙", "双", "兩", "两", "幾", "几", "誰", "谁", "麼", "么", "樣", "样", "當", "当",
		"買", "买", "賣", "卖", "錢", "钱", "寶", "宝", "貝", "贝", "麗", "丽", "美", "美",
		"歲", "岁", "歷", "历", "史", "史", "世", "世", "界", "界", "間", "间", "處", "处",
		"號", "号", "問", "问", "題", "题", "答", "答", "案", "案", "願", "愿", "望", "望",
		"張", "张", "陳", "陈", "劉", "刘", "黃", "黄", "趙", "赵", "吳", "吴", "周", "周",
		"林", "林", "鄭", "郑", "謝", "谢", "鄧", "邓", "蘇", "苏", "葉", "叶", "羅", "罗",
		"許", "许", "馬", "马", "孫", "孙", "蔡", "蔡", "鍾", "钟", "盧", "卢", "蕭", "萧",
		"陶", "陶", "喆", "喆", "傑", "杰", "倫", "伦", "奕", "奕", "迅", "迅", "榮", "荣",
	)
)

func NewLyricService(bili *BiliAPIClient) *LyricService {
	return &LyricService{
		bili:       bili,
		httpClient: &http.Client{Timeout: 8 * time.Second},
		cache:      make(map[string]LyricResult),
	}
}

func (ls *LyricService) GetLyrics(ctx context.Context, bvid string, cid int64, rawTitle, author string) LyricResult {
	cacheKey := fmt.Sprintf("%s:%d:%s", bvid, cid, rawTitle)
	ls.mu.RLock()
	if cached, ok := ls.cache[cacheKey]; ok {
		ls.mu.RUnlock()
		return cached
	}
	ls.mu.RUnlock()

	// 1. 优先尝试 B 站视频自带 CC/官方字幕
	if bvid != "" && cid > 0 {
		if res, ok := ls.fetchFromBiliSubtitle(ctx, bvid, cid); ok {
			ls.storeCache(cacheKey, res)
			return res
		}
	}

	// 2. 严格匹配网易云 LRC（必须精确核验歌名出现在原视频标题中，宁缺毋滥、绝不硬匹配）
	if res, ok := ls.fetchStrictNetease(ctx, rawTitle); ok {
		ls.storeCache(cacheKey, res)
		return res
	}

	empty := LyricResult{Found: false, Lines: []LyricLine{}}
	ls.storeCache(cacheKey, empty)
	return empty
}

func (ls *LyricService) storeCache(key string, res LyricResult) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if len(ls.cache) > 200 {
		ls.cache = make(map[string]LyricResult)
	}
	ls.cache[key] = res
}

func (ls *LyricService) fetchFromBiliSubtitle(ctx context.Context, bvid string, cid int64) (LyricResult, bool) {
	if ls.bili == nil {
		return LyricResult{}, false
	}
	body, err := ls.bili.getWbiJSON(ctx, "https://api.bilibili.com/x/player/wbi/v2", map[string]string{
		"bvid": bvid,
		"cid":  strconv.FormatInt(cid, 10),
	})
	if err != nil {
		return LyricResult{}, false
	}

	var parsed struct {
		Data struct {
			Subtitle struct {
				Subtitles []struct {
					Lan         string `json:"lan"`
					SubtitleURL string `json:"subtitle_url"`
				} `json:"subtitles"`
			} `json:"subtitle"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Data.Subtitle.Subtitles) == 0 {
		return LyricResult{}, false
	}

	var subURL string
	for _, s := range parsed.Data.Subtitle.Subtitles {
		if s.SubtitleURL == "" {
			continue
		}
		if strings.HasPrefix(s.Lan, "zh") {
			subURL = s.SubtitleURL
			break
		}
		if subURL == "" {
			subURL = s.SubtitleURL
		}
	}
	if subURL == "" {
		return LyricResult{}, false
	}
	if strings.HasPrefix(subURL, "//") {
		subURL = "https:" + subURL
	}

	req, err := ls.bili.newRequest(ctx, http.MethodGet, subURL)
	if err != nil {
		return LyricResult{}, false
	}
	resp, err := ls.httpClient.Do(req)
	if err != nil {
		return LyricResult{}, false
	}
	defer resp.Body.Close()

	var subData struct {
		Body []struct {
			From    float64 `json:"from"`
			Content string  `json:"content"`
		} `json:"body"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&subData); err != nil || len(subData.Body) == 0 {
		return LyricResult{}, false
	}

	lines := make([]LyricLine, 0, len(subData.Body))
	for _, item := range subData.Body {
		txt := strings.TrimSpace(item.Content)
		if txt == "" {
			continue
		}
		lines = append(lines, LyricLine{TimeSec: item.From, Text: txt})
	}
	if len(lines) == 0 {
		return LyricResult{}, false
	}
	return LyricResult{Found: true, Source: "bilibili", Lines: lines}, true
}

func extractStrictSearchQuery(rawTitle string) (query string, explicitSong string) {
	t := strings.TrimSpace(rawTitle)
	if t == "" {
		return "", ""
	}

	// 1. 优先提取《歌名》
	if m := bookTitleRe.FindStringSubmatchIndex(t); len(m) >= 4 {
		song := strings.TrimSpace(t[m[2]:m[3]])
		prefix := cleanNoise(t[:m[0]])
		if song != "" {
			if prefix != "" && len([]rune(prefix)) <= 16 {
				return prefix + " " + song, song
			}
			return song, song
		}
	}

	// 2. 检查【...】里是否是歌名（排除纯画质/标签如【4K蓝光/Hi-Res】）
	for _, m := range cnBracketRe.FindAllStringSubmatchIndex(t, -1) {
		inside := strings.TrimSpace(t[m[2]:m[3]])
		cleanedInside := cleanNoise(inside)
		if cleanedInside != "" && len([]rune(cleanedInside)) <= 20 {
			before := cleanNoise(t[:m[0]])
			if before != "" && len([]rune(before)) <= 20 {
				return before + " " + cleanedInside, cleanedInside
			}
			return cleanedInside, cleanedInside
		}
	}

	// 3. 常规清洗（保留主体，不删【】内有效文字）
	cleaned := cleanNoise(t)
	return cleaned, ""
}

func cleanNoise(s string) string {
	s = parenRe.ReplaceAllString(s, " ")
	s = noiseWordsRe.ReplaceAllString(s, " ")
	s = cnNoiseRe.ReplaceAllString(s, " ")
	s = strings.NewReplacer("【", " ", "】", " ", "《", " ", "》", " ", "「", " ", "」", " ", "|", " ", "/", " ", "_", " ", "-", " ").Replace(s)
	return strings.TrimSpace(multiSpaceRe.ReplaceAllString(s, " "))
}

func normalizeForCompare(s string) string {
	s = tradToSimpMap.Replace(strings.ToLower(s))
	var sb strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func (ls *LyricService) fetchStrictNetease(ctx context.Context, rawTitle string) (LyricResult, bool) {
	query, explicitSong := extractStrictSearchQuery(rawTitle)
	if query == "" {
		return LyricResult{}, false
	}

	// 整场演唱会不强行匹配单曲歌词
	lowerRaw := strings.ToLower(rawTitle)
	if strings.Contains(rawTitle, "演唱会") || strings.Contains(rawTitle, "演唱會") || strings.Contains(lowerRaw, "concert") {
		return LyricResult{}, false
	}

	normRawTitle := normalizeForCompare(rawTitle)
	normExplicit := normalizeForCompare(explicitSong)

	searchURL := "https://music.163.com/api/search/get/web?type=1&limit=6&s=" + url.QueryEscape(tradToSimpMap.Replace(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, searchURL, nil)
	if err != nil {
		return LyricResult{}, false
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Referer", "https://music.163.com/")

	resp, err := ls.httpClient.Do(req)
	if err != nil {
		return LyricResult{}, false
	}
	defer resp.Body.Close()

	var searchData struct {
		Result struct {
			Songs []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"songs"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&searchData); err != nil {
		return LyricResult{}, false
	}

	for _, song := range searchData.Result.Songs {
		normSong := normalizeForCompare(song.Name)
		if len([]rune(normSong)) < 2 {
			continue
		}

		// 严格核验：如果提取到了明确歌名，必须与搜到的歌名一致；否则搜到的歌名必须完整出现在原视频标题中
		matched := false
		if normExplicit != "" {
			matched = normSong == normExplicit || strings.Contains(normSong, normExplicit) || strings.Contains(normExplicit, normSong)
		} else {
			matched = strings.Contains(normRawTitle, normSong)
		}
		if !matched {
			continue
		}

		lrcURL := fmt.Sprintf("https://music.163.com/api/song/lyric?id=%d&lv=1&tv=1", song.ID)
		lrcReq, err := http.NewRequestWithContext(ctx, http.MethodGet, lrcURL, nil)
		if err != nil {
			continue
		}
		lrcReq.Header.Set("User-Agent", browserUA)
		lrcReq.Header.Set("Referer", "https://music.163.com/")

		lrcResp, err := ls.httpClient.Do(lrcReq)
		if err != nil {
			continue
		}
		var lrcData struct {
			Lrc struct {
				Lyric string `json:"lyric"`
			} `json:"lrc"`
		}
		err = json.NewDecoder(lrcResp.Body).Decode(&lrcData)
		lrcResp.Body.Close()
		if err != nil || strings.TrimSpace(lrcData.Lrc.Lyric) == "" {
			continue
		}

		lines := parseLRC(lrcData.Lrc.Lyric)
		if len(lines) > 0 {
			return LyricResult{
				Found:  true,
				Source: "netease",
				Title:  song.Name,
				Lines:  lines,
			}, true
		}
	}
	return LyricResult{}, false
}

func parseLRC(raw string) []LyricLine {
	var out []LyricLine
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		matches := lrcTimeTagRe.FindAllStringSubmatch(line, -1)
		if len(matches) == 0 {
			continue
		}
		text := strings.TrimSpace(lrcTimeTagRe.ReplaceAllString(line, ""))
		if text == "" {
			continue
		}
		for _, m := range matches {
			min, _ := strconv.Atoi(m[1])
			sec, _ := strconv.Atoi(m[2])
			ms := 0.0
			if len(m) > 3 && m[3] != "" {
				fracStr := m[3]
				val, _ := strconv.Atoi(fracStr)
				switch len(fracStr) {
				case 1:
					ms = float64(val) / 10.0
				case 2:
					ms = float64(val) / 100.0
				default:
					ms = float64(val) / 1000.0
				}
			}
			out = append(out, LyricLine{
				TimeSec: float64(min*60+sec) + ms,
				Text:    text,
			})
		}
	}

	for i := 1; i < len(out); i++ {
		j := i
		for j > 0 && out[j-1].TimeSec > out[j].TimeSec {
			out[j-1], out[j] = out[j], out[j-1]
			j--
		}
	}
	return out
}
