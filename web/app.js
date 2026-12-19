(() => {
  "use strict";

  const BV_REGEX = /BV[0-9A-Za-z]{10}/i;

  const state = {
    queue: [],
    currentIndex: -1,
    volume: 0.75,
    muted: false,
    loopMode: "list", // list | single | shuffle
    playlists: [{ id: "favorites", name: "我喜欢的音乐", tracks: [] }],
    settings: { autoHideOnSearchPlay: false, skin: "vinyl", showFloatingLyrics: true },
    // 运行时视图状态（不持久化）
    activeTab: "album", // album | queue | playlists | lyrics
    selectedPlaylistId: null,
    currentAlbum: null, // { bvid, albumTitle, albumType, tracks }
    searchResults: [],
    searchAlbumPreview: null,
    isSearching: false,
    isPinned: false,
    isLoadingAudio: false,
    drawerOpen: false,
    lyricsMode: false,
    // 同步歌词状态
    lyrics: {
      trackKey: "",
      query: "",
      loading: false,
      found: false,
      lines: [],
      activeIndex: -1
    }
  };

  const els = {
    app: document.getElementById("app"),
    searchInput: document.getElementById("searchInput"),
    clearSearchBtn: document.getElementById("clearSearchBtn"),
    pinBtn: document.getElementById("pinBtn"),
    hideBtn: document.getElementById("hideBtn"),
    searchView: document.getElementById("searchView"),
    searchStatus: document.getElementById("searchStatus"),
    searchBody: document.getElementById("searchBody"),
    autoHideSwitch: document.getElementById("autoHideSwitch"),
    coverWrap: document.getElementById("coverWrap"),
    rimArc: document.getElementById("rimArc"),
    coverImg: document.getElementById("coverImg"),
    cdTime: document.getElementById("cdTime"),
    syncCoverImgs: Array.from(document.querySelectorAll("[data-sync-cover]")),
    skinPanels: Array.from(document.querySelectorAll("[data-skin-panel]")),
    skinChips: Array.from(document.querySelectorAll("[data-skin-choice]")),
    cassetteTitle: document.getElementById("cassetteTitle"),
    reels: Array.from(document.querySelectorAll(".tape-reel-slot"), (slot) => ({
      pack: slot.querySelector(".tape-pack"),
      hub: slot.querySelector(".tape-hub")
    })),
    tvScreen: document.getElementById("tvScreen"),
    tvZoomBtn: document.getElementById("tvZoomBtn"),
    tvChannel: document.getElementById("tvChannel"),
    tvVolume: document.getElementById("tvVolume"),
    stageLyricsContainer: document.getElementById("stageLyricsContainer"),
    titleMarqueeBox: document.getElementById("titleMarqueeBox"),
    titleMarqueeTrack: document.getElementById("titleMarqueeTrack"),
    trackTitle: document.getElementById("trackTitle"),
    trackTitleDup: document.getElementById("trackTitleDup"),
    trackAuthor: document.getElementById("trackAuthor"),
    qualityBadge: document.getElementById("qualityBadge"),
    favBtn: document.getElementById("favBtn"),
    progressSlider: document.getElementById("progressSlider"),
    currentTimeLabel: document.getElementById("currentTimeLabel"),
    durationLabel: document.getElementById("durationLabel"),
    controlsRow: document.getElementById("controlsRow"),
    loopBtn: document.getElementById("loopBtn"),
    loopIcon: document.getElementById("loopIcon"),
    prevBtn: document.getElementById("prevBtn"),
    playPauseBtn: document.getElementById("playPauseBtn"),
    playIcon: document.getElementById("playIcon"),
    pauseIcon: document.getElementById("pauseIcon"),
    loadingSpinner: document.getElementById("loadingSpinner"),
    nextBtn: document.getElementById("nextBtn"),
    lyricsToggleBtn: document.getElementById("lyricsToggleBtn"),
    muteBtn: document.getElementById("muteBtn"),
    volumeSlider: document.getElementById("volumeSlider"),
    pillBtns: Array.from(document.querySelectorAll(".pill-btn")),
    tabBtns: Array.from(document.querySelectorAll(".tab-btn")),
    drawerBackdrop: document.getElementById("drawerBackdrop"),
    drawerSheet: document.getElementById("drawerSheet"),
    closeDrawerBtn: document.getElementById("closeDrawerBtn"),
    tabContent: document.getElementById("tabContent"),
    albumCount: document.getElementById("albumCount"),
    queueCount: document.getElementById("queueCount"),
    toast: document.getElementById("toast"),
    audio: document.getElementById("audioEl"),
    colorCanvas: document.getElementById("colorCanvas")
  };

  let isSeeking = false;
  let searchDebounceTimer = null;
  let saveStateTimer = null;
  let toastTimer = null;
  let playRequestSeq = 0;
  const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
  const television = new Television(document.getElementById("television"), els.audio);
  let screenClickTimer = null;
  let trackSequence = 0;

  // ==================== 宿主桥接 ====================
  function postToHost(payload) {
    try {
      if (window.chrome && window.chrome.webview) {
        window.chrome.webview.postMessage(JSON.stringify(payload));
      }
    } catch {
      // 浏览器直接打开预览时忽略
    }
  }

  function handleHostMessage(raw) {
    const msg = typeof raw === "string" ? safeJsonParse(raw) : raw;
    if (!msg || !msg.type) return;
    switch (msg.type) {
      case "togglePlay":
        togglePlayPause();
        break;
      case "prev":
        playPrev();
        break;
      case "next":
        playNext(false);
        break;
      case "focusSearch":
        els.app.classList.add("ui-active");
        els.searchInput.focus();
        els.searchInput.select();
        break;
    }
  }

  window.__biliHostCmd = handleHostMessage;

  function setupHostListener() {
    if (!window.chrome || !window.chrome.webview) return;
    window.chrome.webview.addEventListener("message", (event) => {
      handleHostMessage(event.data);
    });
  }

  // ==================== 工具函数 ====================
  function safeJsonParse(str) {
    try { return JSON.parse(str); } catch { return null; }
  }

  function proxyImageUrl(rawUrl) {
    if (!rawUrl) return "";
    return `/api/image?url=${encodeURIComponent(rawUrl)}`;
  }

  function formatTime(sec) {
    if (!Number.isFinite(sec) || sec < 0) return "00:00";
    const s = Math.floor(sec);
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    const r = s % 60;
    const mm = String(m).padStart(2, "0");
    const ss = String(r).padStart(2, "0");
    return h > 0 ? `${h}:${mm}:${ss}` : `${mm}:${ss}`;
  }

  function trackKey(t) {
    return t ? `${t.bvid}:${t.cid}` : "";
  }

  function currentTrack() {
    if (state.currentIndex < 0 || state.currentIndex >= state.queue.length) return null;
    return state.queue[state.currentIndex];
  }

  function showToast(text, duration = 2200) {
    els.toast.textContent = text;
    els.toast.classList.remove("hidden");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => els.toast.classList.add("hidden"), duration);
  }

  function escapeHtml(str) {
    return String(str ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  // ==================== 封面主色提取 ====================
  function extractAccentFromCover(imgEl) {
    try {
      const canvas = els.colorCanvas;
      const ctx = canvas.getContext("2d", { willReadFrequently: true });
      if (!ctx) return;
      ctx.clearRect(0, 0, 24, 24);
      ctx.drawImage(imgEl, 0, 0, 24, 24);
      const data = ctx.getImageData(0, 0, 24, 24).data;

      let rSum = 0, gSum = 0, bSum = 0, wSum = 0;
      for (let i = 0; i < data.length; i += 4) {
        const r = data[i], g = data[i + 1], b = data[i + 2];
        const max = Math.max(r, g, b);
        const min = Math.min(r, g, b);
        const sat = max === 0 ? 0 : (max - min) / max;
        const luma = 0.299 * r + 0.587 * g + 0.114 * b;
        // 过滤过暗/过灰像素，优先鲜明色彩
        if (luma < 30 || luma > 235) continue;
        const weight = 0.25 + sat * 2.5;
        rSum += r * weight;
        gSum += g * weight;
        bSum += b * weight;
        wSum += weight;
      }

      if (wSum > 0) {
        const rgb = [rSum / wSum, gSum / wSum, bSum / wSum];
        // 只给深色面板上的控件补光，唱片仍使用原始封面色。
        const luma = .299 * rgb[0] + .587 * rgb[1] + .114 * rgb[2];
        const lift = Math.max(0, (165 - luma) / (255 - luma));
        const style = document.documentElement.style;
        const bright = rgb.map((value) => Math.round(value + (255 - value) * lift));
        style.setProperty("--accent-rgb", bright.join(", "));
        style.setProperty("--record-ink", rgb.map((value) => Math.round(value * .52)).join(" "));
      }
    } catch {
      // 保持当前主题色
    }
  }

  // ==================== 状态持久化 ====================
  async function loadState() {
    try {
      const res = await fetch("/api/state");
      if (!res.ok) return;
      const data = await res.json();
      if (Array.isArray(data.queue)) state.queue = data.queue;
      if (typeof data.currentIndex === "number") state.currentIndex = data.currentIndex;
      if (typeof data.volume === "number") state.volume = Math.max(0, Math.min(1, data.volume));
      if (data.loopMode) state.loopMode = data.loopMode;
      if (Array.isArray(data.playlists) && data.playlists.length > 0) state.playlists = data.playlists;
      if (data.settings) {
        state.settings = { ...state.settings, ...data.settings };
        if (typeof data.settings.showFloatingLyrics !== "boolean") {
          state.settings.showFloatingLyrics = true;
        }
      }
    } catch {
      // 使用默认状态
    }

    applyVolumeUI();
    applyLoopUI();
    applySkin(state.settings.skin || "vinyl", false);
    els.autoHideSwitch.checked = !!state.settings.autoHideOnSearchPlay;

    const track = currentTrack();
    if (track) {
      renderCurrentTrackMeta(track);
      fetchAlbumForTrack(track.bvid, false);
      fetchLyricsForTrack(track);
    }
    renderActiveTab();
    updateCounts();
  }

  function scheduleSaveState() {
    clearTimeout(saveStateTimer);
    saveStateTimer = setTimeout(() => {
      // 严禁保存任何临时音频直链，仅保存曲目元数据
      const payload = {
        queue: state.queue.map(sanitizeTrack),
        currentIndex: state.currentIndex,
        volume: state.volume,
        loopMode: state.loopMode,
        playlists: state.playlists.map((p) => ({
          id: p.id,
          name: p.name,
          tracks: (p.tracks || []).map(sanitizeTrack)
        })),
        settings: state.settings
      };
      fetch("/api/state", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload)
      }).catch(() => {});
    }, 300);
  }

  function sanitizeTrack(t) {
    return {
      bvid: t.bvid,
      cid: t.cid,
      title: t.title,
      author: t.author,
      cover: t.cover,
      duration: t.duration || 0,
      albumTitle: t.albumTitle || ""
    };
  }

  // ==================== 播放核心 ====================
  async function playTrackAtIndex(index, options = {}) {
    if (index < 0 || index >= state.queue.length) return;
    const sequence = ++trackSequence;
    state.currentIndex = index;
    clearTimeout(screenClickTimer);
    television.tune("", index);
    const track = state.queue[index];

    renderCurrentTrackMeta(track);
    updateCounts();
    renderActiveTab();
    scheduleSaveState();

    setLoadingAudio(true);
    els.audio.pause();
    els.audio.src = `/api/audio?bvid=${encodeURIComponent(track.bvid)}&cid=${encodeURIComponent(track.cid)}`;
    els.audio.currentTime = 0;

    try {
      await els.audio.play();
      if (sequence !== trackSequence) return;
      if (options.fromSearch && state.settings.autoHideOnSearchPlay) {
        postToHost({ type: "hide" });
      }
    } catch (err) {
      if (sequence !== trackSequence || err.name === "AbortError") return;
      setLoadingAudio(false);
      showToast("播放失败，可能触发风控或视频不可用");
    }

    // 若当前专辑未加载或不是同一视频，顺带拉取分P/合集信息
    if (!state.currentAlbum || state.currentAlbum.bvid !== track.bvid) {
      fetchAlbumForTrack(track.bvid, false);
    }
    fetchLyricsForTrack(track);
  }

  async function togglePlayPause() {
    const track = currentTrack();
    if (!track) {
      showToast("播放队列为空，先搜一首歌吧");
      return;
    }
    if (!els.audio.src) {
      await playTrackAtIndex(state.currentIndex);
      return;
    }
    if (els.audio.paused) {
      const sequence = trackSequence;
      try {
        await els.audio.play();
      } catch (err) {
        if (sequence === trackSequence && err.name !== "AbortError") await playTrackAtIndex(state.currentIndex);
      }
    } else {
      els.audio.pause();
    }
  }

  function playNext(isAutoEnded) {
    if (state.queue.length === 0) return;
    if (isAutoEnded && state.loopMode === "single") {
      els.audio.currentTime = 0;
      els.audio.play().catch(() => {});
      return;
    }

    let nextIdx;
    if (state.loopMode === "shuffle" && state.queue.length > 1) {
      do {
        nextIdx = Math.floor(Math.random() * state.queue.length);
      } while (nextIdx === state.currentIndex);
    } else {
      nextIdx = (state.currentIndex + 1) % state.queue.length;
    }
    playTrackAtIndex(nextIdx);
  }

  function playPrev(changeChannel = false) {
    if (state.queue.length === 0) return;
    if (!changeChannel && els.audio.currentTime > 4) {
      els.audio.currentTime = 0;
      return;
    }
    const prevIdx = (state.currentIndex - 1 + state.queue.length) % state.queue.length;
    playTrackAtIndex(prevIdx);
  }

  function enqueueAndPlayTrack(track, options = {}) {
    const key = trackKey(track);
    let idx = state.queue.findIndex((t) => trackKey(t) === key);
    if (idx === -1) {
      state.queue.push(sanitizeTrack(track));
      idx = state.queue.length - 1;
    }
    closeSearchView();
    playTrackAtIndex(idx, options);
  }

  function playAlbumTracks(tracks, startIndex = 0, options = {}) {
    if (!tracks || tracks.length === 0) return;
    state.queue = tracks.map(sanitizeTrack);
    closeSearchView();
    playTrackAtIndex(Math.max(0, Math.min(startIndex, state.queue.length - 1)), options);
  }

  function appendTracksToQueue(tracks) {
    if (!tracks || tracks.length === 0) return;
    const existing = new Set(state.queue.map(trackKey));
    let added = 0;
    for (const t of tracks) {
      const k = trackKey(t);
      if (!existing.has(k)) {
        state.queue.push(sanitizeTrack(t));
        existing.add(k);
        added++;
      }
    }
    updateCounts();
    renderActiveTab();
    scheduleSaveState();
    showToast(added > 0 ? `已加入队列 ${added} 首曲目` : "这些曲目已在队列中");
  }

  // ==================== 专辑 & 搜索 API ====================
  async function fetchAlbumForTrack(bvid, switchToAlbumTab) {
    try {
      const res = await fetch(`/api/video?bvid=${encodeURIComponent(bvid)}`);
      if (!res.ok) return null;
      const detail = await res.json();
      state.currentAlbum = detail;
      updateCounts();
      if (switchToAlbumTab && detail.tracks && detail.tracks.length > 1) {
        setActiveTab("album");
      } else if (state.activeTab === "album") {
        renderActiveTab();
      }
      return detail;
    } catch {
      return null;
    }
  }

  async function executeSearch(rawInput) {
    const query = rawInput.trim();
    if (!query) {
      closeSearchView();
      return;
    }

    openSearchView();
    state.searchAlbumPreview = null;

    // 检测是否粘贴了 BV 号或 B 站视频链接
    const bvMatch = query.match(BV_REGEX);
    if (bvMatch) {
      const bvid = bvMatch[0];
      els.searchStatus.textContent = `正在解析 ${bvid}...`;
      els.searchBody.innerHTML = `<div class="empty-hint">正在解析视频与分P/合集信息...</div>`;
      try {
        const res = await fetch(`/api/video?bvid=${encodeURIComponent(bvid)}`);
        const data = await res.json();
        if (!res.ok || data.error) {
          throw new Error(data.message || "解析失败");
        }
        if (data.tracks && data.tracks.length === 1) {
          state.currentAlbum = data;
          enqueueAndPlayTrack(data.tracks[0], { fromSearch: true });
        } else {
          state.searchAlbumPreview = data;
          renderSearchAlbumPreview(data);
        }
      } catch (err) {
        els.searchStatus.textContent = "解析失败";
        els.searchBody.innerHTML = `<div class="empty-hint">${escapeHtml(err.message)}</div>`;
      }
      return;
    }

    state.isSearching = true;
    els.searchStatus.textContent = `正在搜索 “${query}”...`;
    els.searchBody.innerHTML = `<div class="empty-hint">正在从 B 站检索音乐...</div>`;

    try {
      const res = await fetch(`/api/search?keyword=${encodeURIComponent(query)}&page=1`);
      const data = await res.json();
      if (!res.ok || data.error) {
        throw new Error(data.message || "搜索失败");
      }
      state.searchResults = data.items || [];
      els.searchStatus.textContent = `找到 ${state.searchResults.length} 条结果`;
      renderSearchResults();
    } catch (err) {
      els.searchStatus.textContent = "搜索受限或网络异常";
      els.searchBody.innerHTML = `<div class="empty-hint">${escapeHtml(err.message)}</div>`;
    } finally {
      state.isSearching = false;
    }
  }

  async function openSearchResultDirectPlay(item) {
    const reqId = ++playRequestSeq;
    showToast(`正在加载：${item.title}`, 1600);
    try {
      const res = await fetch(`/api/video?bvid=${encodeURIComponent(item.bvid)}`);
      const detail = await res.json();
      if (reqId !== playRequestSeq) return;
      if (!res.ok || detail.error || !detail.tracks || detail.tracks.length === 0) {
        throw new Error(detail.message || "未获取到可播放曲目");
      }
      state.currentAlbum = detail;
      const idx = Math.max(0, Math.min(detail.selectedIndex ?? 0, detail.tracks.length - 1));
      enqueueAndPlayTrack(detail.tracks[idx], { fromSearch: true });
      if (detail.tracks.length > 1) {
        setActiveTab("album");
      }
    } catch (err) {
      if (reqId !== playRequestSeq) return;
      showToast(err.message || "加载失败");
    }
  }

  async function openSearchResultAlbum(item) {
    els.searchStatus.textContent = "正在展开专辑/分P...";
    els.searchBody.innerHTML = `<div class="empty-hint">正在加载曲目列表...</div>`;
    try {
      const res = await fetch(`/api/video?bvid=${encodeURIComponent(item.bvid)}`);
      const detail = await res.json();
      if (!res.ok || detail.error) {
        throw new Error(detail.message || "获取专辑信息失败");
      }
      state.searchAlbumPreview = detail;
      renderSearchAlbumPreview(detail);
    } catch (err) {
      showToast(err.message || "展开失败");
      renderSearchResults();
    }
  }

  function syncUiActiveState() {
    const searchOpen = !els.searchView.classList.contains("hidden");
    const inputFocused = document.activeElement === els.searchInput;
    const keepVisible = searchOpen || state.drawerOpen || inputFocused;
    els.app.classList.toggle("ui-active", keepVisible);
    syncTelevision();
  }

  function openDrawer(tab) {
    state.drawerOpen = true;
    els.drawerBackdrop.classList.remove("hidden");
    els.drawerSheet.classList.remove("hidden");
    setActiveTab(tab || state.activeTab);
    syncUiActiveState();
  }

  function closeDrawer() {
    state.drawerOpen = false;
    els.drawerBackdrop.classList.add("hidden");
    els.drawerSheet.classList.add("hidden");
    syncUiActiveState();
  }

  // ==================== 视图渲染 ====================
  function openSearchView() {
    closeDrawer();
    els.searchView.classList.remove("hidden");
    els.clearSearchBtn.classList.remove("hidden");
    syncUiActiveState();
  }

  function closeSearchView() {
    els.searchView.classList.add("hidden");
    if (els.searchInput.value.trim() && document.activeElement === els.searchInput) {
      els.searchInput.blur();
    }
    if (!els.searchInput.value.trim()) {
      els.clearSearchBtn.classList.add("hidden");
    }
    syncUiActiveState();
  }

  function renderSearchResults() {
    if (!state.searchResults.length) {
      els.searchBody.innerHTML = `<div class="empty-hint">未找到相关视频，换个关键词试试</div>`;
      return;
    }

    els.searchBody.innerHTML = "";
    for (const item of state.searchResults) {
      const row = document.createElement("div");
      row.className = "search-item";
      row.innerHTML = `
        <div class="search-thumb-wrap">
          <img class="search-thumb" src="${proxyImageUrl(item.cover)}" loading="lazy" alt="" />
          <span class="search-dur-tag">${formatTime(item.duration)}</span>
        </div>
        <div class="search-info">
          <div class="search-title">${escapeHtml(item.title)}</div>
          <div class="search-meta">
            <span>${escapeHtml(item.author)}</span>
            ${item.isSeasonOrMulti ? `<span class="album-pill">多P/合集</span>` : ""}
          </div>
        </div>
        <button class="search-expand-btn" title="查看专辑 / 分P 曲目" aria-label="展开专辑">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M4 6h16M4 12h16M4 18h10" stroke-linecap="round"></path>
          </svg>
        </button>
      `;

      row.addEventListener("click", () => openSearchResultDirectPlay(item));
      const expandBtn = row.querySelector(".search-expand-btn");
      expandBtn.addEventListener("click", (e) => {
        e.stopPropagation();
        openSearchResultAlbum(item);
      });
      els.searchBody.appendChild(row);
    }
  }

  function renderSearchAlbumPreview(detail) {
    const typeLabel = detail.albumType === "season" ? "合集" : (detail.albumType === "multipage" ? "多P专辑" : "单曲");
    els.searchStatus.textContent = `${typeLabel} · 共 ${detail.tracks.length} 首`;

    els.searchBody.innerHTML = "";

    const header = document.createElement("div");
    header.className = "album-preview-header";
    header.innerHTML = `
      <img class="album-preview-cover" src="${proxyImageUrl(detail.cover)}" alt="" />
      <div class="album-preview-meta">
        <div class="album-preview-title" title="${escapeHtml(detail.albumTitle)}">${escapeHtml(detail.albumTitle)}</div>
        <div class="album-preview-sub">${escapeHtml(detail.author)} · ${detail.tracks.length} 首</div>
        <div class="album-preview-actions">
          <button class="mini-btn" id="previewPlayAllBtn">播放整张</button>
          <button class="mini-btn" id="previewAppendBtn">整张加入队列</button>
          ${state.searchResults.length ? `<button class="mini-btn" id="previewBackBtn">返回</button>` : ""}
        </div>
      </div>
    `;
    els.searchBody.appendChild(header);

    header.querySelector("#previewPlayAllBtn").addEventListener("click", () => {
      state.currentAlbum = detail;
      playAlbumTracks(detail.tracks, 0, { fromSearch: true });
      setActiveTab("album");
    });
    header.querySelector("#previewAppendBtn").addEventListener("click", () => {
      state.currentAlbum = detail;
      appendTracksToQueue(detail.tracks);
    });
    const backBtn = header.querySelector("#previewBackBtn");
    if (backBtn) {
      backBtn.addEventListener("click", () => {
        state.searchAlbumPreview = null;
        els.searchStatus.textContent = `找到 ${state.searchResults.length} 条结果`;
        renderSearchResults();
      });
    }

    detail.tracks.forEach((track, i) => {
      const row = document.createElement("div");
      row.className = "track-row";
      row.innerHTML = `
        <span class="track-idx">${i + 1}</span>
        <div class="track-row-info">
          <div class="track-row-title">${escapeHtml(track.title)}</div>
        </div>
        <span class="track-row-dur">${formatTime(track.duration)}</span>
      `;
      row.addEventListener("click", () => {
        state.currentAlbum = detail;
        playAlbumTracks(detail.tracks, i, { fromSearch: true });
        setActiveTab("album");
      });
      els.searchBody.appendChild(row);
    });
  }

  function applySkin(skinName, save = true) {
    const valid = ["vinyl", "cd", "cassette", "tv"];
    if (skinName === "speaker") skinName = "tv";
    const skin = valid.includes(skinName) ? skinName : "vinyl";
    state.settings.skin = skin;
    state.lyricsMode = false;
    syncStageView();
    if (save) {
      scheduleSaveState();
    }
  }

  function toggleLyricsMode() {
    state.lyricsMode = !state.lyricsMode;
    syncStageView();
  }

  function syncStageView() {
    const activePanel = state.lyricsMode ? "lyrics" : (state.settings.skin || "vinyl");
    const switching = els.coverWrap.dataset.skin !== activePanel;
    els.coverWrap.dataset.skin = activePanel;
    const isTV = activePanel === "tv";
    clearTimeout(screenClickTimer);
    if (!isTV) setTVZoom(false);
    els.tvZoomBtn.classList.toggle("hidden", !isTV);
    const placeholder = isTV ? "搜索 B 站视频或粘贴 BV 号" : "搜索 B 站音乐或粘贴 BV 号";
    els.searchInput.placeholder = placeholder;
    els.searchInput.setAttribute("aria-label", placeholder);
    if (!currentTrack()) renderEmptyTrack();
    if (state.lyricsMode || isTV) {
      els.coverWrap.removeAttribute("role");
      els.coverWrap.removeAttribute("tabindex");
      els.coverWrap.removeAttribute("aria-label");
    } else {
      els.coverWrap.setAttribute("role", "button");
      els.coverWrap.tabIndex = 0;
      els.coverWrap.setAttribute("aria-label", "播放或暂停");
    }

    els.skinPanels.forEach((panel) => {
      panel.classList.toggle("hidden", panel.dataset.skinPanel !== activePanel);
    });
    if (switching) {
      // 切换设备时直接采用新机身的悬停比例，仅保留机身自己的淡入动画。
      els.coverWrap.getAnimations().find((a) => a.transitionProperty === "transform")?.finish();
    }
    els.skinChips.forEach((chip) => {
      const selected = chip.dataset.skinChoice === activePanel;
      chip.classList.toggle("active", selected);
      chip.setAttribute("aria-pressed", String(selected));
    });
    if (els.lyricsToggleBtn) {
      els.lyricsToggleBtn.classList.toggle("active", state.lyricsMode);
      els.lyricsToggleBtn.setAttribute("aria-pressed", String(state.lyricsMode));
    }
    if (state.lyricsMode) {
      renderStageLyrics();
    } else if (activePanel === "cassette") {
      updateReels(Number(els.progressSlider.value) / 1000);
    } else if (activePanel === "cd") {
      renderCdTime(els.currentTimeLabel.textContent);
    }
    syncTelevision();
  }

  function syncTelevision() {
    const track = currentTrack();
    const visible = els.coverWrap.dataset.skin === "tv" && !document.hidden &&
      !state.drawerOpen && els.searchView.classList.contains("hidden");
    // 等音轨拿到元数据后再接入画面，复用后端已经解析出的同一份播放地址。
    const ready = track && els.audio.readyState >= HTMLMediaElement.HAVE_METADATA && !els.audio.error;
    const source = visible && ready
      ? `/api/video-stream?bvid=${encodeURIComponent(track.bvid)}&cid=${encodeURIComponent(track.cid)}` : "";
    television.tune(source, state.currentIndex);
  }

  function setTVZoom(zoomed) {
    if (els.app.classList.contains("tv-zoomed") === zoomed) return;
    els.app.classList.toggle("tv-zoomed", zoomed);
    els.tvZoomBtn.setAttribute("aria-pressed", String(zoomed));
    els.tvZoomBtn.title = zoomed ? "还原小电视（Esc）" : "放大电视画面（双击屏幕）";
    els.tvZoomBtn.setAttribute("aria-label", zoomed ? "还原小电视" : "放大电视画面");
    els.tvScreen.title = zoomed ? "单击播放或暂停，双击还原" : "单击播放或暂停，双击放大";
    postToHost({ type: "tvZoom", zoomed });
    updateMarquee();
  }

  function setVolume(value) {
    state.volume = Math.max(0, Math.min(1, value));
    state.muted = state.volume === 0;
    applyVolumeUI();
    scheduleSaveState();
  }

  function toggleMute() {
    state.muted = !state.muted;
    applyVolumeUI();
  }

  function bindTelevision() {
    const { tvScreen, tvChannel, tvVolume } = els;
    const toggleZoom = () => setTVZoom(!els.app.classList.contains("tv-zoomed"));
    const playOrSearch = () => currentTrack() ? togglePlayPause() : els.searchInput.focus();
    els.tvZoomBtn.addEventListener("click", toggleZoom);
    window.addEventListener("resize", updateMarquee);
    document.addEventListener("visibilitychange", syncTelevision);

    // 延后单击，避免双击放大时暂停音乐。
    tvScreen.addEventListener("click", (e) => {
      clearTimeout(screenClickTimer);
      if (!e.detail) playOrSearch();
      else if (e.detail === 1) screenClickTimer = setTimeout(playOrSearch, 250);
    });
    tvScreen.addEventListener("dblclick", () => {
      clearTimeout(screenClickTimer);
      toggleZoom();
    });

    const tune = (step) => {
      if (!state.queue.length) return els.searchInput.focus();
      if (step > 0) playNext(false);
      else playPrev(true);
    };
    tvChannel.addEventListener("click", (e) => tune(e.shiftKey ? -1 : 1));
    let lastWheel = -Infinity;
    tvChannel.addEventListener("wheel", (e) => {
      e.preventDefault();
      if (!e.deltaY || e.timeStamp - lastWheel < 200) return;
      lastWheel = e.timeStamp;
      tune(Math.sign(e.deltaY));
    }, { passive: false });
    tvChannel.addEventListener("keydown", (e) => {
      if (!["ArrowUp", "ArrowRight", "ArrowDown", "ArrowLeft"].includes(e.key)) return;
      e.preventDefault();
      tune(["ArrowUp", "ArrowRight"].includes(e.key) ? 1 : -1);
    });

    function showLevel() {
      television.show("VOL " + els.volumeSlider.value);
    }
    tvVolume.addEventListener("keydown", (e) => {
      const steps = { ArrowUp: 5, ArrowDown: -5, ArrowRight: 5, ArrowLeft: -5, Home: -100, End: 100 };
      if (e.key in steps) setVolume(state.volume + steps[e.key] / 100);
      else if (e.key === "Enter" || e.code === "Space") toggleMute();
      else return;
      e.preventDefault();
      showLevel();
    });
    tvVolume.addEventListener("wheel", (e) => {
      e.preventDefault();
      setVolume(state.volume - Math.sign(e.deltaY) * 0.05);
      showLevel();
    }, { passive: false });
    let drag = null;
    tvVolume.addEventListener("pointerdown", (e) => {
      if (e.button !== 0 || !e.isPrimary) return;
      tvVolume.setPointerCapture(e.pointerId);
      drag = { x: e.clientX, y: e.clientY, volume: state.volume, moved: false };
    });
    tvVolume.addEventListener("pointermove", (e) => {
      if (!drag || !tvVolume.hasPointerCapture(e.pointerId)) return;
      const delta = e.clientX - drag.x + drag.y - e.clientY;
      if (!drag.moved && Math.abs(delta) < 3) return;
      drag.moved = true;
      setVolume(drag.volume + delta / 100);
      showLevel();
    });
    tvVolume.addEventListener("pointerup", (e) => {
      if (!drag || !tvVolume.hasPointerCapture(e.pointerId)) return;
      if (!drag.moved) toggleMute();
      showLevel();
      drag = null;
    });
    tvVolume.addEventListener("lostpointercapture", () => { drag = null; });
  }

  function updateReels(ratio) {
    // 空轴半径 20px，满卷半径 38px。面积与带长成正比，角速度与半径成反比。
    const core = 20 / 38;
    els.reels.forEach((reel, index) => {
      const amount = index === 0 ? 1 - ratio : ratio;
      const radius = Math.sqrt(core ** 2 + amount * (1 - core ** 2));
      reel.pack.style.setProperty("--tape-scale", radius.toFixed(4));
      // 改变转速而不跳转当前相位。
      if (reducedMotion.matches) return;
      if (!reel.spin || reel.spin.playState === "idle") {
        reel.spin = reel.hub.getAnimations().find((a) => a.animationName === "spinDisc");
      }
      reel.spin?.updatePlaybackRate(1 / radius);
    });
  }

  function renderCdTime(time) {
    // 数码管只更新变化的位。长音频自动增加小时位。
    if (els.cdTime.children.length !== time.length) {
      els.cdTime.replaceChildren(...Array.from(time, () => document.createElement("span")));
    }
    Array.from(els.cdTime.children).forEach((digit, index) => {
      if (digit.textContent === time[index]) return;
      digit.textContent = time[index];
      digit.classList.toggle("colon", time[index] === ":");
      if (time[index] !== ":") digit.style.setProperty("--digit", time[index]);
    });
  }

  function updateTurntableProgress(ratio, seconds) {
    const clamped = Math.max(0, Math.min(1, Number.isFinite(ratio) ? ratio : 0));
    const time = formatTime(seconds);
    if (els.currentTimeLabel.textContent !== time) {
      els.currentTimeLabel.textContent = time;
      if (els.coverWrap.dataset.skin === "cd") renderCdTime(time);
    }
    els.progressSlider.style.setProperty("--pct", `${(clamped * 100).toFixed(2)}%`);
    els.coverWrap.style.setProperty("--arm-progress", clamped.toFixed(4));
    els.rimArc.style.strokeDashoffset = (1 - clamped).toFixed(5);
    if (els.coverWrap.dataset.skin === "cassette") updateReels(clamped);
  }

  async function refreshAudioQualityBadge(track) {
    if (!track || !els.qualityBadge) return;
    try {
      const res = await fetch(`/api/audio-quality?bvid=${encodeURIComponent(track.bvid)}&cid=${encodeURIComponent(track.cid)}`);
      if (!res.ok) return;
      const data = await res.json();
      if (data.available && data.label && trackKey(currentTrack()) === trackKey(track)) {
        els.qualityBadge.textContent = data.label;
        els.qualityBadge.classList.remove("hidden");
      }
    } catch {
      // 忽略
    }
  }

  // 切歌时先露出默认印刷图案，避免慢请求或无封面沿用上一首图片和配色。
  function setCover(cover) {
    const url = proxyImageUrl(cover);
    if (url && els.coverImg.getAttribute("src") === url) return;
    for (const img of [els.coverImg, ...els.syncCoverImgs]) {
      img.classList.add("hidden");
      img.removeAttribute("src");
    }
    document.documentElement.style.removeProperty("--accent-rgb");
    document.documentElement.style.removeProperty("--record-ink");
    if (url) els.coverImg.src = url;
  }

  function clearPlayer() {
    ++trackSequence;
    clearTimeout(screenClickTimer);
    els.audio.pause();
    els.audio.removeAttribute("src");
    els.audio.load();
    television.tune("", -1);
    renderCurrentTrackMeta(null);
    setLoadingAudio(false);
  }

  function renderEmptyTrack() {
    const tv = els.coverWrap.dataset.skin === "tv";
    els.trackTitle.textContent = tv ? "搜一个 B 站视频" : "搜一首 B 站音乐";
    els.trackAuthor.textContent = tv ? "单击屏幕搜索 · 双击放大画面" : "Alt + S 搜索 · 点击设备播放或暂停";
    els.cassetteTitle.textContent = "Dino Mixtape";
  }

  function renderCurrentTrackMeta(track) {
    setCover(track?.cover);
    els.progressSlider.value = "0";
    updateTurntableProgress(0, 0);
    els.durationLabel.textContent = formatTime(track?.duration || 0);
    if (els.qualityBadge) {
      els.qualityBadge.textContent = "";
      els.qualityBadge.classList.add("hidden");
    }
    if (!track) {
      renderEmptyTrack();
    } else {
      els.trackTitle.textContent = track.title;
      els.trackAuthor.textContent = track.author || "Bilibili";
      els.cassetteTitle.textContent = track.title;
    }

    updateMarquee();
    updateFavButton();
    syncHostAndMediaSession();
  }

  function updateMarquee() {
    els.titleMarqueeBox.classList.remove("scrolling");
    els.trackTitleDup.classList.add("hidden");
    requestAnimationFrame(() => {
      const textWidth = els.trackTitle.scrollWidth;
      const boxWidth = els.titleMarqueeBox.clientWidth;
      if (textWidth > boxWidth + 4) {
        els.trackTitleDup.textContent = els.trackTitle.textContent;
        els.trackTitleDup.classList.remove("hidden");
        const duration = Math.max(8, Math.min(24, textWidth / 28));
        els.titleMarqueeBox.style.setProperty("--marquee-duration", `${duration.toFixed(1)}s`);
        els.titleMarqueeBox.classList.add("scrolling");
      }
    });
  }

  function setLoadingAudio(loading) {
    state.isLoadingAudio = loading;
    updatePlayButtonUI();
  }

  function updatePlayButtonUI() {
    const isPlaying = !els.audio.paused && !els.audio.ended;
    els.coverWrap.classList.toggle("playing", isPlaying);

    if (state.isLoadingAudio) {
      els.playIcon.classList.add("hidden");
      els.pauseIcon.classList.add("hidden");
      els.loadingSpinner.classList.remove("hidden");
    } else if (isPlaying) {
      els.playIcon.classList.add("hidden");
      els.pauseIcon.classList.remove("hidden");
      els.loadingSpinner.classList.add("hidden");
    } else {
      els.playIcon.classList.remove("hidden");
      els.pauseIcon.classList.add("hidden");
      els.loadingSpinner.classList.add("hidden");
    }
  }

  function syncHostAndMediaSession() {
    const track = currentTrack();
    const isPlaying = !els.audio.paused && !els.audio.ended && !!track;

    postToHost({
      type: "playbackState",
      isPlaying,
      title: track ? track.title : "",
      author: track ? track.author : ""
    });

    if ("mediaSession" in navigator && track) {
      navigator.mediaSession.metadata = new MediaMetadata({
        title: track.title,
        artist: track.author || "Bilibili",
        album: track.albumTitle || "DinoMusic",
        artwork: track.cover ? [{ src: proxyImageUrl(track.cover), sizes: "512x512", type: "image/jpeg" }] : []
      });
      navigator.mediaSession.playbackState = isPlaying ? "playing" : "paused";
    }
  }

  function applyVolumeUI() {
    const effective = state.muted ? 0 : state.volume;
    const pct = Math.round(effective * 100);
    els.audio.volume = effective;
    els.volumeSlider.value = String(pct);
    els.volumeSlider.style.setProperty("--pct", `${pct}%`);
    els.muteBtn.classList.toggle("active", state.muted || state.volume === 0);
    els.muteBtn.setAttribute("aria-pressed", String(effective === 0));
    els.tvVolume.style.setProperty("--volume-angle", Math.round(-135 + effective * 270) + "deg");
    els.tvVolume.setAttribute("aria-valuenow", String(pct));
    els.tvVolume.setAttribute("aria-valuetext", effective ? pct + "%" : "静音");
  }

  function applyLoopUI() {
    const modes = {
      list: {
        title: "循环模式：列表循环",
        svg: `<path d="M17 2l4 4-4 4" stroke-linecap="round" stroke-linejoin="round"></path>
              <path d="M3 11V9a4 4 0 014-4h14" stroke-linecap="round"></path>
              <path d="M7 22l-4-4 4-4" stroke-linecap="round" stroke-linejoin="round"></path>
              <path d="M21 13v2a4 4 0 01-4 4H3" stroke-linecap="round"></path>`
      },
      single: {
        title: "循环模式：单曲循环",
        svg: `<path d="M17 2l4 4-4 4" stroke-linecap="round" stroke-linejoin="round"></path>
              <path d="M3 11V9a4 4 0 014-4h14" stroke-linecap="round"></path>
              <path d="M7 22l-4-4 4-4" stroke-linecap="round" stroke-linejoin="round"></path>
              <path d="M21 13v2a4 4 0 01-4 4H3" stroke-linecap="round"></path>
              <text x="12" y="14.5" text-anchor="middle" font-size="8" fill="currentColor" stroke="none" font-weight="700">1</text>`
      },
      shuffle: {
        title: "循环模式：随机播放",
        svg: `<path d="M16 3h5v5M4 20L21 3M21 16v5h-5M15 15l6 6M4 4l5 5" stroke-linecap="round" stroke-linejoin="round"></path>`
      }
    };
    const cfg = modes[state.loopMode] || modes.list;
    els.loopBtn.title = cfg.title;
    els.loopIcon.innerHTML = cfg.svg;
    els.loopBtn.classList.toggle("active", state.loopMode !== "list");
  }

  // ==================== 收藏与底部 Tab ====================
  function getDefaultFavPlaylist() {
    return state.playlists[0];
  }

  function isTrackFavorited(track) {
    if (!track) return false;
    const key = trackKey(track);
    return state.playlists.some((pl) => (pl.tracks || []).some((t) => trackKey(t) === key));
  }

  function updateFavButton() {
    const loved = isTrackFavorited(currentTrack());
    els.favBtn.classList.toggle("loved", loved);
    els.favBtn.setAttribute("aria-pressed", String(loved));
    els.favBtn.title = loved ? "取消收藏" : "收藏到我喜欢的音乐";
  }

  function toggleFavoriteCurrent() {
    const track = currentTrack();
    if (!track) return;
    const fav = getDefaultFavPlaylist();
    const key = trackKey(track);
    const idx = fav.tracks.findIndex((t) => trackKey(t) === key);
    if (idx >= 0) {
      fav.tracks.splice(idx, 1);
      showToast("已从「我喜欢的音乐」移除");
    } else {
      fav.tracks.unshift(sanitizeTrack(track));
      showToast("已收藏到「我喜欢的音乐」");
    }
    updateFavButton();
    if (state.activeTab === "playlists") renderActiveTab();
    scheduleSaveState();
  }

  function updateCounts() {
    els.queueCount.textContent = String(state.queue.length);
    const albumLen = state.currentAlbum?.tracks?.length || 0;
    if (albumLen > 1) {
      els.albumCount.textContent = String(albumLen);
      els.albumCount.classList.remove("hidden");
    } else {
      els.albumCount.classList.add("hidden");
    }
  }

  function setActiveTab(tab) {
    state.activeTab = tab;
    for (const btn of els.tabBtns) {
      btn.classList.toggle("active", btn.dataset.tab === tab);
    }
    renderActiveTab();
  }

  // ==================== 纯粹全屏自动滚动歌词（宁缺毋滥） ====================
  async function fetchLyricsForTrack(track) {
    if (!track) {
      state.lyrics = { trackKey: "", query: "", loading: false, found: false, lines: [], activeIndex: -1 };
      renderStageLyrics();
      return;
    }

    const key = trackKey(track);
    if (state.lyrics.trackKey === key && !state.lyrics.loading) {
      return;
    }

    state.lyrics = {
      trackKey: key,
      query: track.title || "",
      loading: true,
      found: false,
      lines: [],
      activeIndex: -1
    };
    renderStageLyrics();

    try {
      const qs = new URLSearchParams({
        bvid: track.bvid || "",
        cid: String(track.cid || 0),
        title: track.title || "",
        author: track.author || ""
      });
      const res = await fetch(`/api/lyrics?${qs.toString()}`);
      if (!res.ok) throw new Error("fetch failed");
      const data = await res.json();
      if (trackKey(currentTrack()) !== key) return;

      state.lyrics = {
        trackKey: key,
        query: track.title || "",
        loading: false,
        found: !!data.found && Array.isArray(data.lines) && data.lines.length > 0,
        lines: Array.isArray(data.lines) ? data.lines : [],
        activeIndex: -1
      };
      renderStageLyrics();
      syncLyricByTime(els.audio.currentTime || 0, true);
    } catch {
      if (trackKey(currentTrack()) !== key) return;
      state.lyrics.loading = false;
      state.lyrics.found = false;
      renderStageLyrics();
    }
  }

  function renderStageLyrics() {
    const box = els.stageLyricsContainer;
    if (!box) return;
    box.innerHTML = "";

    if (state.lyrics.loading) {
      box.innerHTML = `<div class="stage-lyrics-empty">加载歌词中...</div>`;
      return;
    }

    if (!state.lyrics.found || state.lyrics.lines.length === 0) {
      box.innerHTML = `<div class="stage-lyrics-empty">暂无同步歌词</div>`;
      return;
    }

    state.lyrics.lines.forEach((line, i) => {
      const div = document.createElement("div");
      div.className = "stage-lyric-line" + (i === state.lyrics.activeIndex ? " active" : "");
      div.textContent = line.text;
      div.addEventListener("click", (e) => {
        e.stopPropagation();
        if (Number.isFinite(els.audio.duration) && els.audio.duration > 0) {
          els.audio.currentTime = Math.min(els.audio.duration - 0.5, line.time);
          syncLyricByTime(line.time, true);
        }
      });
      box.appendChild(div);
    });

    if (state.lyricsMode) {
      requestAnimationFrame(() => centerLyric(box.querySelector(".stage-lyric-line.active"), false));
    }
  }

  function centerLyric(node, smooth) {
    if (!node || !state.lyricsMode) return;
    const box = els.stageLyricsContainer;
    box.scrollTo({
      top: node.offsetTop - (box.clientHeight - node.offsetHeight) / 2,
      behavior: smooth && !reducedMotion.matches ? "smooth" : "instant"
    });
  }

  function syncLyricByTime(currentTime, forceUpdate = false) {
    const lines = state.lyrics.lines;
    if (!lines || lines.length === 0) return;

    let idx = -1;
    for (let i = 0; i < lines.length; i++) {
      if (currentTime + 0.15 >= lines[i].time) {
        idx = i;
      } else {
        break;
      }
    }

    if (!forceUpdate && idx === state.lyrics.activeIndex) return;
    state.lyrics.activeIndex = idx;

    const box = els.stageLyricsContainer;
    if (!box) return;
    const nodes = box.querySelectorAll(".stage-lyric-line");
    nodes.forEach((n, i) => n.classList.toggle("active", i === idx));
    centerLyric(nodes[idx], true);
  }

  function renderActiveTab() {
    if (state.activeTab === "album") renderAlbumTab();
    else if (state.activeTab === "queue") renderQueueTab();
    else renderPlaylistsTab();
  }

  function renderAlbumTab() {
    const album = state.currentAlbum;
    if (!album || !album.tracks || album.tracks.length === 0) {
      els.tabContent.innerHTML = `<div class="empty-hint">播放多 P 视频或合集时<br/>将在此自动展开全部曲目</div>`;
      return;
    }

    const curKey = trackKey(currentTrack());
    els.tabContent.innerHTML = "";

    const bar = document.createElement("div");
    bar.className = "list-bar";
    bar.innerHTML = `
      <span class="list-bar-title" title="${escapeHtml(album.albumTitle)}">${escapeHtml(album.albumTitle)}</span>
      <button class="mini-btn" id="albumAddAllBtn">整张入队</button>
    `;
    bar.querySelector("#albumAddAllBtn").addEventListener("click", () => appendTracksToQueue(album.tracks));
    els.tabContent.appendChild(bar);

    album.tracks.forEach((t, i) => {
      const row = document.createElement("div");
      row.className = "track-row" + (trackKey(t) === curKey ? " active" : "");
      row.innerHTML = `
        <span class="track-idx">${i + 1}</span>
        <div class="track-row-info">
          <div class="track-row-title">${escapeHtml(t.title)}</div>
        </div>
        <span class="track-row-dur">${formatTime(t.duration)}</span>
      `;
      row.addEventListener("click", () => playAlbumTracks(album.tracks, i));
      els.tabContent.appendChild(row);
    });
  }

  function renderQueueTab() {
    if (state.queue.length === 0) {
      els.tabContent.innerHTML = `<div class="empty-hint">播放队列为空</div>`;
      return;
    }

    els.tabContent.innerHTML = "";
    const bar = document.createElement("div");
    bar.className = "list-bar";
    bar.innerHTML = `
      <span>共 ${state.queue.length} 首</span>
      <button class="mini-btn danger" id="clearQueueBtn">清空队列</button>
    `;
    bar.querySelector("#clearQueueBtn").addEventListener("click", () => {
      state.queue = [];
      state.currentIndex = -1;
      clearPlayer();
      updateCounts();
      renderActiveTab();
      scheduleSaveState();
    });
    els.tabContent.appendChild(bar);

    state.queue.forEach((t, i) => {
      const row = document.createElement("div");
      row.className = "track-row" + (i === state.currentIndex ? " active" : "");
      row.innerHTML = `
        <span class="track-idx">${i + 1}</span>
        <div class="track-row-info">
          <div class="track-row-title">${escapeHtml(t.title)}</div>
          <div class="track-row-sub">${escapeHtml(t.author)}</div>
        </div>
        <button class="row-action-btn" title="移出队列" aria-label="删除">×</button>
      `;
      row.addEventListener("click", () => playTrackAtIndex(i));
      row.querySelector(".row-action-btn").addEventListener("click", (e) => {
        e.stopPropagation();
        const removingCurrent = i === state.currentIndex;
        state.queue.splice(i, 1);
        if (i < state.currentIndex) {
          state.currentIndex--;
          syncTelevision();
        } else if (removingCurrent) {
          if (state.queue.length === 0) {
            state.currentIndex = -1;
            clearPlayer();
          } else {
            state.currentIndex = Math.min(state.currentIndex, state.queue.length - 1);
            playTrackAtIndex(state.currentIndex);
          }
        }
        updateCounts();
        renderActiveTab();
        scheduleSaveState();
      });
      els.tabContent.appendChild(row);
    });
  }

  function renderPlaylistsTab() {
    els.tabContent.innerHTML = "";

    // 如果点开了某个具体歌单，展示歌单详情（像专辑一样整单播放）
    if (state.selectedPlaylistId) {
      const pl = state.playlists.find((p) => p.id === state.selectedPlaylistId);
      if (!pl) {
        state.selectedPlaylistId = null;
        renderPlaylistsTab();
        return;
      }

      const bar = document.createElement("div");
      bar.className = "list-bar";
      bar.innerHTML = `
        <button class="mini-btn" id="plBackBtn">← 返回</button>
        <span class="list-bar-title">${escapeHtml(pl.name)} (${pl.tracks.length})</span>
        <div style="display:flex;gap:4px;">
          <button class="mini-btn" id="plAddCurBtn" title="将当前播放曲目加入此歌单">+当前</button>
          <button class="mini-btn" id="plPlayAllBtn">整单播</button>
        </div>
      `;
      bar.querySelector("#plBackBtn").addEventListener("click", () => {
        state.selectedPlaylistId = null;
        renderPlaylistsTab();
      });
      bar.querySelector("#plAddCurBtn").addEventListener("click", () => {
        const cur = currentTrack();
        if (!cur) { showToast("当前没有播放曲目"); return; }
        if (!pl.tracks.some((t) => trackKey(t) === trackKey(cur))) {
          pl.tracks.unshift(sanitizeTrack(cur));
          showToast(`已加入「${pl.name}」`);
          updateFavButton();
          renderPlaylistsTab();
          scheduleSaveState();
        } else {
          showToast("曲目已在该歌单中");
        }
      });
      bar.querySelector("#plPlayAllBtn").addEventListener("click", () => {
        if (!pl.tracks.length) { showToast("歌单为空"); return; }
        playAlbumTracks(pl.tracks, 0);
      });
      els.tabContent.appendChild(bar);

      if (!pl.tracks.length) {
        const empty = document.createElement("div");
        empty.className = "empty-hint";
        empty.textContent = "歌单还没有曲目，点击「+当前」或爱心收藏";
        els.tabContent.appendChild(empty);
        return;
      }

      const curKey = trackKey(currentTrack());
      pl.tracks.forEach((t, i) => {
        const row = document.createElement("div");
        row.className = "track-row" + (trackKey(t) === curKey ? " active" : "");
        row.innerHTML = `
          <span class="track-idx">${i + 1}</span>
          <div class="track-row-info">
            <div class="track-row-title">${escapeHtml(t.title)}</div>
            <div class="track-row-sub">${escapeHtml(t.author)}</div>
          </div>
          <button class="row-action-btn" title="从歌单移除">×</button>
        `;
        row.addEventListener("click", () => playAlbumTracks(pl.tracks, i));
        row.querySelector(".row-action-btn").addEventListener("click", (e) => {
          e.stopPropagation();
          pl.tracks.splice(i, 1);
          updateFavButton();
          renderPlaylistsTab();
          scheduleSaveState();
        });
        els.tabContent.appendChild(row);
      });
      return;
    }

    // 歌单总览 + 新建歌单
    const createRow = document.createElement("div");
    createRow.className = "new-playlist-row";
    createRow.innerHTML = `
      <input id="newPlaylistInput" type="text" placeholder="新建自建歌单名称..." maxlength="24" />
      <button class="mini-btn" id="createPlaylistBtn">新建</button>
    `;
    const input = createRow.querySelector("#newPlaylistInput");
    const doCreate = () => {
      const name = input.value.trim();
      if (!name) return;
      state.playlists.push({
        id: "pl_" + Date.now().toString(36),
        name,
        tracks: []
      });
      input.value = "";
      renderPlaylistsTab();
      scheduleSaveState();
      showToast(`已创建歌单「${name}」`);
    };
    createRow.querySelector("#createPlaylistBtn").addEventListener("click", doCreate);
    input.addEventListener("keydown", (e) => { if (e.key === "Enter") doCreate(); });
    els.tabContent.appendChild(createRow);

    state.playlists.forEach((pl, idx) => {
      const row = document.createElement("div");
      row.className = "track-row";
      row.innerHTML = `
        <span class="track-idx">♪</span>
        <div class="track-row-info">
          <div class="track-row-title">${escapeHtml(pl.name)}</div>
          <div class="track-row-sub">${pl.tracks.length} 首曲目</div>
        </div>
        <button class="mini-btn" title="整单播放">播放</button>
        ${idx > 0 ? `<button class="row-action-btn" title="删除歌单">×</button>` : ""}
      `;
      row.addEventListener("click", () => {
        state.selectedPlaylistId = pl.id;
        renderPlaylistsTab();
      });
      row.querySelector(".mini-btn").addEventListener("click", (e) => {
        e.stopPropagation();
        if (!pl.tracks.length) { showToast("歌单为空"); return; }
        playAlbumTracks(pl.tracks, 0);
      });
      const delBtn = row.querySelector(".row-action-btn");
      if (delBtn) {
        delBtn.addEventListener("click", (e) => {
          e.stopPropagation();
          state.playlists.splice(idx, 1);
          updateFavButton();
          renderPlaylistsTab();
          scheduleSaveState();
        });
      }
      els.tabContent.appendChild(row);
    });
  }

  // ==================== 事件绑定 ====================
  function bindEvents() {
    bindTelevision();
    els.coverImg.addEventListener("load", () => {
      const url = proxyImageUrl(currentTrack()?.cover);
      if (!url || els.coverImg.getAttribute("src") !== url) return;
      els.coverImg.classList.remove("hidden");
      for (const img of els.syncCoverImgs) {
        img.src = url;
        img.classList.remove("hidden");
      }
      extractAccentFromCover(els.coverImg);
    });
    els.coverImg.addEventListener("error", () => els.coverImg.removeAttribute("src"));
    for (const img of els.syncCoverImgs) {
      img.addEventListener("error", () => img.classList.add("hidden"));
    }

    // 搜索框聚焦/失焦联动 hover 浮现层
    els.searchInput.addEventListener("focus", syncUiActiveState);
    els.searchInput.addEventListener("blur", () => setTimeout(syncUiActiveState, 120));

    // 搜索框（防抖 >= 400ms + 回车立即搜）
    els.searchInput.addEventListener("input", () => {
      const val = els.searchInput.value;
      els.clearSearchBtn.classList.toggle("hidden", !val && els.searchView.classList.contains("hidden"));
      clearTimeout(searchDebounceTimer);
      if (!val.trim()) {
        closeSearchView();
        return;
      }
      searchDebounceTimer = setTimeout(() => executeSearch(val), 450);
    });

    els.searchInput.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        clearTimeout(searchDebounceTimer);
        executeSearch(els.searchInput.value);
      }
    });

    els.clearSearchBtn.addEventListener("click", () => {
      clearTimeout(searchDebounceTimer);
      els.searchInput.value = "";
      closeSearchView();
      els.clearSearchBtn.classList.add("hidden");
    });

    // 图钉 & 收起
    els.pinBtn.addEventListener("click", () => {
      state.isPinned = !state.isPinned;
      els.pinBtn.classList.toggle("active", state.isPinned);
      els.pinBtn.setAttribute("aria-pressed", String(state.isPinned));
      els.pinBtn.title = state.isPinned ? "已固定（点击取消固定）" : "固定窗口（不自动收起）";
      postToHost({ type: "pinChanged", pinned: state.isPinned });
    });

    els.hideBtn.addEventListener("click", () => postToHost({ type: "hide" }));

    // 全局键盘：Esc 收起窗口，非输入框时空格暂停/播放
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape") {
        if (els.app.classList.contains("tv-zoomed")) setTVZoom(false);
        else postToHost({ type: "hide" });
        return;
      }
      if (e.defaultPrevented || e.target.closest(".skin-tv button, #tvZoomBtn")) return;
      if ((e.code === "Space" && document.activeElement?.tagName !== "INPUT") ||
          (e.key === "Enter" && e.target === els.coverWrap && !state.lyricsMode)) {
        e.preventDefault();
        togglePlayPause();
      }
    });

    // 自动收起开关
    els.autoHideSwitch.addEventListener("change", () => {
      state.settings.autoHideOnSearchPlay = els.autoHideSwitch.checked;
      scheduleSaveState();
    });

    // 点击设备主体切换播放/暂停（纯粹歌词模式下点击空白不误触）
    els.coverWrap.addEventListener("click", () => {
      if (els.coverWrap.getAttribute("role") === "button") {
        togglePlayPause();
      }
    });

    // 播放控制
    els.playPauseBtn.addEventListener("click", togglePlayPause);
    els.prevBtn.addEventListener("click", () => playPrev());
    els.nextBtn.addEventListener("click", () => playNext(false));
    if (els.lyricsToggleBtn) {
      els.lyricsToggleBtn.addEventListener("click", toggleLyricsMode);
    }
    els.favBtn.addEventListener("click", toggleFavoriteCurrent);

    els.loopBtn.addEventListener("click", () => {
      const order = ["list", "single", "shuffle"];
      state.loopMode = order[(order.indexOf(state.loopMode) + 1) % order.length];
      applyLoopUI();
      scheduleSaveState();
    });

    // 进度条拖拽
    els.progressSlider.addEventListener("input", () => {
      isSeeking = true;
      const ratio = Number(els.progressSlider.value) / 1000;
      const dur = els.audio.duration || currentTrack()?.duration || 0;
      updateTurntableProgress(ratio, ratio * dur);
    });

    els.progressSlider.addEventListener("change", () => {
      const dur = els.audio.duration;
      if (Number.isFinite(dur) && dur > 0) {
        els.audio.currentTime = (Number(els.progressSlider.value) / 1000) * dur;
      }
      isSeeking = false;
    });

    // 音量滑块 + 静音 + 滚轮调节
    els.volumeSlider.addEventListener("input", () => setVolume(Number(els.volumeSlider.value) / 100));
    els.muteBtn.addEventListener("click", toggleMute);
    els.controlsRow.addEventListener("wheel", (e) => {
      e.preventDefault();
      setVolume(state.volume - Math.sign(e.deltaY) * 0.05);
    }, { passive: false });

    // 皮肤切换按钮
    els.skinChips.forEach((chip) => {
      chip.addEventListener("click", () => applySkin(chip.dataset.skinChoice, true));
    });

    // 底部抽屉开关与 Tab 切换
    els.pillBtns.forEach((btn) => {
      btn.addEventListener("click", () => openDrawer(btn.dataset.tab));
    });
    els.tabBtns.forEach((btn) => {
      btn.addEventListener("click", () => setActiveTab(btn.dataset.tab));
    });
    els.closeDrawerBtn.addEventListener("click", closeDrawer);
    els.drawerBackdrop.addEventListener("click", closeDrawer);

    // Audio 事件
    els.audio.addEventListener("waiting", () => setLoadingAudio(true));
    els.audio.addEventListener("canplay", () => setLoadingAudio(false));
    els.audio.addEventListener("playing", () => {
      setLoadingAudio(false);
      syncHostAndMediaSession();
      refreshAudioQualityBadge(currentTrack());
    });
    els.audio.addEventListener("pause", () => {
      setLoadingAudio(false);
      syncHostAndMediaSession();
    });
    els.audio.addEventListener("ended", () => playNext(true));
    els.audio.addEventListener("error", () => {
      syncTelevision();
      setLoadingAudio(false);
      syncHostAndMediaSession();
    });

    els.audio.addEventListener("loadedmetadata", () => {
      syncTelevision();
      if (Number.isFinite(els.audio.duration)) {
        els.durationLabel.textContent = formatTime(els.audio.duration);
      }
    });

    els.audio.addEventListener("timeupdate", () => {
      if (isSeeking) return;
      const dur = els.audio.duration || currentTrack()?.duration || 0;
      const cur = els.audio.currentTime || 0;
      if (dur > 0) {
        els.durationLabel.textContent = formatTime(dur);
        const ratio = Math.min(1, cur / dur);
        els.progressSlider.value = String(Math.round(ratio * 1000));
        updateTurntableProgress(ratio, cur);
      }
      syncLyricByTime(cur);
    });

    // 物理多媒体键 MediaSession
    if ("mediaSession" in navigator) {
      navigator.mediaSession.setActionHandler("play", () => togglePlayPause());
      navigator.mediaSession.setActionHandler("pause", () => togglePlayPause());
      navigator.mediaSession.setActionHandler("previoustrack", () => playPrev());
      navigator.mediaSession.setActionHandler("nexttrack", () => playNext(false));
      navigator.mediaSession.setActionHandler("seekto", (details) => {
        if (typeof details.seekTime === "number" && Number.isFinite(els.audio.duration)) {
          els.audio.currentTime = details.seekTime;
        }
      });
    }
  }

  // 启动初始化
  setupHostListener();
  bindEvents();
  loadState();
})();
