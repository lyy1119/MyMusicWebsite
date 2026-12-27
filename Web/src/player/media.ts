import { releaseDelivery } from './delivery';
import { snapshot, update } from './state';

/**
 * 全局唯一播放器（音频 + 视频）。
 *
 * 两个模块级媒体元素，都不在 React 树里：
 * - `<audio>`：挂 body，常驻、不可见；
 * - `<video>`：挂 body，但由播放页 / MiniPlayer 通过 claimVideoSlot() 认领后
 *   被搬进对应容器里显示（DOM 移动不会打断播放）。
 *
 * 同一时刻只有一个元素持有 src 并在播，切条目时另一个会被清空 src 并暂停，
 * 避免同时出声。页面只是这个单例的视图。
 */

/** 目标位置贴着开头就不必 seek。 */
const SEEK_MIN_SEC = 0.5;
/** 目标位置最多到 duration 前 2 秒，再靠近就从头播（否则会立刻 ended）。 */
const SEEK_END_GUARD_SEC = 2;

/**
 * 切档 / 恢复进度的刻度收敛：
 * - 无效位置、接近开头（<=0.5s）→ 0
 * - 时长未知（NaN/0）→ 0（绝不能拿它算“末尾”）
 * - 接近或超过结尾 → 0（避免一加载就触发 ended 跳下一首）
 */
export function clampSeekTarget(target: number | null | undefined, duration: number): number {
  if (target == null || !Number.isFinite(target) || target <= SEEK_MIN_SEC) return 0;
  if (!Number.isFinite(duration) || duration <= 0) return 0;
  if (target >= duration - SEEK_END_GUARD_SEC) return 0;
  return target;
}

/* ------------------------------ 媒体元素 ------------------------------ */

export const audioEl: HTMLAudioElement = new Audio();
audioEl.preload = 'metadata';
audioEl.className = 'global-audio';

export const videoEl: HTMLVideoElement = document.createElement('video');
videoEl.preload = 'metadata';
videoEl.className = 'global-video';
// 移动端 Safari 必须显式 playsinline，否则会抢全屏
videoEl.setAttribute('playsinline', '');
videoEl.setAttribute('webkit-playsinline', '');
videoEl.playsInline = true;
videoEl.controls = false;

// 不进 React 树，但挂到 body 上：部分浏览器要求媒体元素在文档内才能稳定后台播放
if (typeof document !== 'undefined' && document.body) {
  document.body.appendChild(audioEl);
  document.body.appendChild(videoEl);
}
export function activeEl(): HTMLMediaElement {
  return snapshot.mode === 'video' ? videoEl : audioEl;
}

export function inactiveEl(): HTMLMediaElement {
  return snapshot.mode === 'video' ? audioEl : videoEl;
}

/** 把音量同步到两个媒体元素（切歌、切换音视频时也保持一致）。 */
export function applyVolume(volume: number): void {
  audioEl.volume = volume;
  videoEl.volume = volume;
}
/** 停掉并卸载某个元素（清 src 才能真正止住声音与下载）。 */
export function teardown(el: HTMLMediaElement): void {
  releaseDelivery(el);
  el.pause();
  el.removeAttribute('src');
  el.load();
}

// 跨 load 和 loadedmetadata 的一次性指令。
export const pending = { seekSec: null as number | null, autoPlay: true };

/**
 * 直接读取底层媒体时钟的当前播放时间（秒）。
 *
 * `snapshot.currentSec` 只在 `timeupdate` 时更新（浏览器约 4 次/秒），
 * 做歌词同步太粗；需要高精度的地方（歌词、逐帧动画）请调用本函数，
 * 它直接读 `HTMLMediaElement.currentTime`，不经过任何缓存/React 状态。
 * 配合 requestAnimationFrame 使用，检测精度可达一帧（60Hz ≈ 16.7ms）。
 */
export function getCurrentTime(): number {
  if (!snapshot.current) return 0;
  const media = activeEl();
  const t = media.currentTime;
  return Number.isFinite(t) && t > 0 ? t : 0;
}

/** 手动 seek（进度条 / 点歌词）：只夹到 [0, duration-0.2]，不改变“从头播”的语义。 */
export function seek(seconds: number): void {
  const media = activeEl();
  const duration = Number.isFinite(media.duration) ? media.duration : 0;
  const raw = Number.isFinite(seconds) ? seconds : 0;
  const limit = duration > 0 ? Math.max(0, duration - 0.2) : Math.max(0, raw);
  const target = Math.max(0, Math.min(raw, limit));
  try {
    media.currentTime = target;
  } catch {
    return;
  }
  update({ currentSec: target, ended: false });
}
