// 电视只跟随原来的音频时钟。视频事件永远不改变音乐的播放、进度或队列。
class Television {
  constructor(panel, audio) {
    this.panel = panel;
    this.audio = audio;
    this.video = panel.querySelector("video");
    this.display = panel.querySelector(".tv-display");
    this.source = "";
    this.timeout = null;
    this.displayTimer = null;
    this.lastSeek = -Infinity;

    this.video.muted = true;
    this.video.volume = 0;
    this.video.addEventListener("loadedmetadata", () => this.sync(true));
    for (const type of ["loadeddata", "canplay", "playing", "seeked"]) {
      this.video.addEventListener(type, () => this.sync());
    }
    this.video.addEventListener("error", () => {
      if (this.video.error) this.unavailable();
    });
    panel.querySelector(".tv-retry").addEventListener("click", () => this.connect());

    for (const type of ["play", "playing", "waiting", "timeupdate", "ratechange", "ended"]) {
      audio.addEventListener(type, () => this.sync());
    }
    for (const type of ["pause", "seeking", "seeked"]) {
      audio.addEventListener(type, () => this.sync(true));
    }
  }

  tune(source, index) {
    this.panel.style.setProperty("--channel-angle", Math.max(0, index) * 30 + "deg");
    if (this.source === source) return;
    this.disconnect();
    this.source = source;
    if (!source) return;
    this.show("CH " + String(index + 1).padStart(2, "0"));
    this.connect();
  }

  connect() {
    if (!this.source) return;
    this.panel.dataset.signal = "tuning";
    this.video.preload = "auto";
    this.video.src = this.source;
    this.watchBuffer();
  }

  watchBuffer() {
    if (this.timeout !== null) return;
    this.timeout = setTimeout(() => this.unavailable(), 15000);
  }

  disconnect() {
    clearTimeout(this.timeout);
    this.timeout = null;
    clearTimeout(this.displayTimer);
    this.display.textContent = "";
    this.lastSeek = -Infinity;
    this.panel.dataset.signal = "idle";
    if (!this.video.hasAttribute("src")) return;
    this.video.pause();
    this.video.removeAttribute("src");
    this.video.load(); // 取消进行中的 Range 请求，释放解码器。
  }

  unavailable() {
    if (!this.source || !this.video.hasAttribute("src")) return;
    this.disconnect();
    this.panel.dataset.signal = "offline";
  }

  show(message) {
    clearTimeout(this.displayTimer);
    this.display.textContent = message;
    this.displayTimer = setTimeout(() => { this.display.textContent = ""; }, 1200);
  }

  sync(forceSeek = false) {
    const { video, audio } = this;
    if (!this.source || !video.hasAttribute("src") || !video.readyState) return;
    const running = !audio.paused && !audio.ended && !audio.seeking &&
      !audio.error && audio.readyState >= HTMLMediaElement.HAVE_FUTURE_DATA;
    if (!running && !video.paused) video.pause();

    // 有些视频末帧比音频末尾早几百毫秒，停在最后一帧，换曲仍由 audio 决定。
    const target = Number.isFinite(video.duration)
      ? Math.min(audio.currentTime, Math.max(0, video.duration - 0.04)) : audio.currentTime;
    const delta = target - video.currentTime;
    const drift = Math.abs(delta);
    const now = performance.now();
    const buffered = video.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA && !video.seeking;
    // 手动定位和暂停时对齐到约一帧。起播、缓冲后的自动跳转留出解码时间。
    const realign = buffered && drift > 0.16 && now - this.lastSeek > 750;
    if (forceSeek ? drift > 0.04 : realign) {
      this.lastSeek = now;
      video.currentTime = target;
      this.watchBuffer();
      return;
    }
    if (buffered) {
      clearTimeout(this.timeout);
      this.timeout = null;
      if (this.panel.dataset.signal !== "live") this.panel.dataset.signal = "live";
    } else if (running) {
      this.watchBuffer();
    }

    if (!running || video.seeking || (video.ended && delta > -0.1)) return;
    // 微小偏移用短暂的变速消除，避免重复寻址导致画面卡顿。
    const correction = drift < 0.035 ? 0 : Math.min(0.08, Math.max(-0.08, delta * 0.65));
    const rate = audio.playbackRate * (1 + correction);
    if (Math.abs(video.playbackRate - rate) > 0.005) video.playbackRate = rate;
    if (video.paused) {
      const source = this.source;
      video.play().catch((err) => {
        if (source === this.source && err.name !== "AbortError") this.unavailable();
      });
    }
  }
}
