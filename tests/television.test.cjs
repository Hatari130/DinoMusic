// node --test tests/television.test.cjs
const test = require("node:test");
const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { join } = require("node:path");
const { runInNewContext } = require("node:vm");

const script = readFileSync(join(__dirname, "../web/television.js"), "utf8");

function setup() {
  let time = 1000;
  const timers = new Set();
  const Television = runInNewContext(script + "\nTelevision", {
    HTMLMediaElement: { HAVE_CURRENT_DATA: 2, HAVE_FUTURE_DATA: 3 },
    performance: { now: () => time },
    setTimeout: fn => { timers.add(fn); return fn; },
    clearTimeout: fn => timers.delete(fn)
  });
  const retry = new EventTarget();
  const audio = Object.assign(new EventTarget(), {
    readyState: 4, currentTime: 20, playbackRate: 1, paused: false
  });
  const video = Object.assign(new EventTarget(), {
    readyState: 0, duration: 180, currentTime: 0, playbackRate: 1, paused: true,
    hasAttribute(name) { return !!this[name]; },
    removeAttribute(name) { delete this[name]; },
    load() { this.readyState = 0; this.currentTime = 0; this.error = null; },
    pause() { this.paused = true; },
    async play() { this.paused = false; }
  });
  const panel = {
    dataset: {}, style: { setProperty() {} },
    querySelector(name) { return { video, ".tv-retry": retry, ".tv-display": {} }[name]; }
  };
  const tv = new Television(panel, audio);
  function loadVideo() {
    video.readyState = 1;
    video.dispatchEvent(new Event("loadedmetadata"));
    video.readyState = 4;
    video.dispatchEvent(new Event("canplay"));
  }
  return { tv, video, audio, retry, panel, timers, loadVideo, tick(ms) { time += ms; } };
}

test("从其他设备切入时只追赶音轨，退出后释放视频及计时器", () => {
  const { tv, video, audio, panel, loadVideo, timers } = setup();
  tv.tune("part1", 0);
  loadVideo();
  assert.equal(video.currentTime, 20);
  assert.equal(video.paused, false);
  assert.equal(video.muted, true);
  assert.equal(video.volume, 0);
  assert.equal(panel.dataset.signal, "live");
  tv.tune("", 0);
  assert.equal(video.src, undefined);
  assert.equal(video.paused, true);
  assert.equal(timers.size, 0);
  assert.equal(audio.paused, false);
  assert.equal(audio.currentTime, 20);
});

test("小偏差变速校正，大偏差定位，暂停拖动后保持暂停", () => {
  const { tv, video, audio, loadVideo, tick } = setup();
  tv.tune("part1", 0);
  loadVideo();
  tick(1000);
  video.currentTime = 19.92;
  audio.dispatchEvent(new Event("timeupdate"));
  assert.ok(video.playbackRate > 1 && video.playbackRate <= 1.08);
  assert.equal(video.currentTime, 19.92);
  video.currentTime = 19.7;
  audio.dispatchEvent(new Event("timeupdate"));
  assert.equal(video.currentTime, 20);
  video.currentTime = 20.07;
  audio.paused = true;
  audio.dispatchEvent(new Event("pause"));
  assert.equal(video.currentTime, 20);
  assert.equal(video.paused, true);
  audio.currentTime = 45;
  audio.dispatchEvent(new Event("seeked"));
  assert.equal(video.currentTime, 45);
  assert.equal(video.paused, true);
});

test("无画面时回退封面，重试只加载当前分 P，超时不影响音频", () => {
  const { tv, video, audio, panel, retry, timers } = setup();
  tv.tune("part1", 0);
  tv.tune("part2", 1);
  video.error = { code: 4 };
  video.dispatchEvent(new Event("error"));
  assert.equal(panel.dataset.signal, "offline");
  assert.equal(video.src, undefined);
  retry.dispatchEvent(new Event("click"));
  assert.equal(video.src, "part2");
  for (const expire of timers) expire();
  assert.equal(panel.dataset.signal, "offline");
  assert.equal(timers.size, 0);
  assert.equal(audio.paused, false);
  assert.equal(audio.currentTime, 20);
});
