/**
 * 全局唯一播放器。
 *
 * 模块级单例 `new Audio()`（不进 React 树）+ 订阅式 store：
 * 路由从 /play/:id 跳走后 <audio> 依然存活，音乐不会中断。
 * 播放页、MiniPlayer 都只是这个单例的视图。
 */
import { recordHistory, recordHistoryKeepalive } from '../api/history';
import type {
  EntryKind,
  HistorySource,
  MediaEntry,
  PlayQueueItem,
  Quality,
  RecordHistoryPayload,
} from '../api/types';
import { pickQuality } from '../utils/format';
import { coverUrl, streamUrl } from '../utils/media';

export interface PlayerTrack {
  id: string;
  title: string;
  artist: string | null;
  kind: EntryKind;
  durationMs: number | null;
  qualities: Quality[];
}

export interface PlayerSnapshot {
  current: PlayerTrack | null;
  playing: boolean;
  /** 当前播放位置（秒） */
  currentSec: number;
  /** 媒体时长（秒）；元数据未就绪时退回条目记录时长 */
  duration: number;
  error: string | null;
  queue: PlayQueueItem[];
  index: number;
}

/** 目标位置贴着开头就不必 seek。 */
const SEEK_MIN_SEC = 0.5;
/** 目标位置最多到 duration 前 2 秒，再靠近就从头播（否则会立刻 ended）。 */
const SEEK_END_GUARD_SEC = 2;
/** ended 兜底：离结尾还差 1 秒以上的 ended 视为误触发。 */
const ENDED_GUARD_SEC = 1;
const REPORT_INTERVAL_MS = 15_000;
const REPORT_DEDUPE_MS = 5_000;
const MEDIA_ERR_SRC_NOT_SUPPORTED = 4;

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

const element: HTMLAudioElement = new Audio();
element.preload = 'metadata';
element.className = 'global-audio';
// 不进 React 树，但挂到 body 上：部分浏览器要求媒体元素在文档内才能稳定后台播放
if (typeof document !== 'undefined' && document.body) document.body.appendChild(element);

let snapshot: PlayerSnapshot = {
  current: null,
  playing: false,
  currentSec: 0,
  duration: 0,
  error: null,
  queue: [],
  index: -1,
};

/** 下一首元素拿到元数据后要跳到的位置（原始值，加载时再 clamp）。 */
let pendingSeekSec: number | null = null;
/** 播放页正处在 MV 视频模式：全局音频让位给页面内的 <video>。 */
let videoMode = false;
/** 进度上报上下文（source / playlist_id 由播放入口决定）。 */
let reportContext: { source: HistorySource; playlistId?: string } = { source: 'direct' };
let lastReport = { posMs: -1, at: 0 };

const listeners = new Set<() => void>();
const trackListeners = new Set<(track: PlayerTrack) => void>();

function emit(): void {
  for (const listener of listeners) listener();
}

function update(patch: Partial<PlayerSnapshot>): void {
  snapshot = { ...snapshot, ...patch };
  emit();
}

export function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function getSnapshot(): PlayerSnapshot {
  return snapshot;
}

/** 订阅“换曲”事件：播放页用它把路由同步到当前曲目。 */
export function subscribeTrackChange(listener: (track: PlayerTrack) => void): () => void {
  trackListeners.add(listener);
  return () => {
    trackListeners.delete(listener);
  };
}

function emitTrackChange(track: PlayerTrack): void {
  for (const listener of trackListeners) listener(track);
}

export function playerTrackFromEntry(entry: MediaEntry): PlayerTrack {
  return {
    id: entry.id,
    title: entry.title,
    artist: entry.artist,
    kind: entry.kind,
    durationMs: entry.duration_ms,
    qualities: entry.qualities,
  };
}

export function playerTrackFromQueueItem(item: PlayQueueItem): PlayerTrack {
  return {
    id: item.id,
    title: item.title,
    artist: item.artist,
    kind: item.kind,
    durationMs: item.duration_ms,
    qualities: [],
  };
}

/* ------------------------------ 进度上报 ------------------------------ */

function report(opts?: { keepalive?: boolean; force?: boolean }): void {
  const track = snapshot.current;
  if (!track) return;
  const positionMs = Math.round(element.currentTime * 1000);
  if (!Number.isFinite(positionMs) || positionMs <= 0) return;
  const liveDuration = Number.isFinite(element.duration) ? element.duration : 0;
  const durationMs = Math.round(
    (liveDuration > 0 ? liveDuration : (track.durationMs ?? 0) / 1000) * 1000,
  );
  // 同一位置 5 秒内不重复写库（暂停/切歌/隐藏页面可能连续触发）
  if (
    !opts?.force &&
    lastReport.posMs === positionMs &&
    Date.now() - lastReport.at < REPORT_DEDUPE_MS
  ) {
    return;
  }
  lastReport = { posMs: positionMs, at: Date.now() };

  const payload: RecordHistoryPayload = {
    entry_id: track.id,
    position_ms: positionMs,
    duration_ms: Math.max(0, durationMs),
    source: reportContext.source,
    ...(reportContext.playlistId ? { playlist_id: reportContext.playlistId } : {}),
  };
  if (opts?.keepalive) recordHistoryKeepalive(payload);
  else void recordHistory(payload).catch(() => undefined);
}

/* ------------------------------ Media Session ------------------------------ */

function absoluteUrl(path: string): string {
  try {
    return new URL(path, window.location.origin).href;
  } catch {
    return path;
  }
}

function updateMediaSession(track: PlayerTrack): void {
  if (!('mediaSession' in navigator)) return;
  try {
    navigator.mediaSession.metadata = new MediaMetadata({
      title: track.title,
      artist: track.artist || '未知艺术家',
      album: '',
      artwork: [
        { src: absoluteUrl(coverUrl(track.id, 'large')), sizes: '512x512', type: 'image/jpeg' },
      ],
    });
  } catch {
    // 环境不支持 MediaMetadata 时忽略
  }
}

function syncPositionState(): void {
  if (!('mediaSession' in navigator)) return;
  const duration = Number.isFinite(element.duration) ? element.duration : 0;
  if (duration <= 0) return;
  try {
    navigator.mediaSession.setPositionState({
      duration,
      playbackRate: 1,
      position: Math.min(Math.max(0, element.currentTime), duration),
    });
  } catch {
    // 位置越界等情况下浏览器会抛错，忽略即可
  }
}

function safeAction(action: MediaSessionAction, handler: MediaSessionActionHandler): void {
  if (!('mediaSession' in navigator)) return;
  try {
    navigator.mediaSession.setActionHandler(action, handler);
  } catch {
    // 不支持的动作
  }
}

function initMediaSession(): void {
  safeAction('play', () => resume());
  safeAction('pause', () => pause());
  safeAction('seekbackward', (details) => {
    seek(element.currentTime - (details.seekOffset ?? 10));
  });
  safeAction('seekforward', (details) => {
    seek(element.currentTime + (details.seekOffset ?? 10));
  });
  safeAction('nexttrack', () => next());
  safeAction('previoustrack', () => previous());
  safeAction('seekto', (details) => {
    if (typeof details.seekTime === 'number') seek(details.seekTime);
  });
}

/* ------------------------------ 播放动作 ------------------------------ */

/**
 * 切到指定曲目并起播（videoMode 为真时只装载不播，让位给页面内的 <video>）。
 * seekTo 传原始目标位置，真正落到元素上之前会用 clampSeekTarget 收敛。
 */
export function playTrack(track: PlayerTrack, opts?: { seekTo?: number | null }): void {
  const previous = snapshot.current;
  if (previous && previous.id !== track.id) report({ force: true });

  pendingSeekSec =
    opts?.seekTo != null && Number.isFinite(opts.seekTo) ? (opts.seekTo as number) : null;
  lastReport = { posMs: -1, at: 0 };

  update({
    current: track,
    playing: false,
    currentSec: 0,
    duration: Math.max(0, (track.durationMs ?? 0) / 1000),
    error: null,
  });

  element.src = streamUrl(track.id, 'audio', pickQuality(track.qualities));
  element.load();
  if (!videoMode) void element.play().catch(() => undefined);

  updateMediaSession(track);
  if (!previous || previous.id !== track.id) emitTrackChange(track);
}

export function resume(): void {
  if (!snapshot.current) return;
  // 主动恢复音频播放 ⇒ 退出视频模式
  videoMode = false;
  if (element.paused) {
    void element.play().catch(() => update({ playing: false }));
  }
}

export function pause(): void {
  if (!element.paused) element.pause();
}

export function toggle(): void {
  if (element.paused) resume();
  else pause();
}

/** 手动 seek（进度条 / 点歌词）：只夹到 [0, duration-0.2]，不改变“从头播”的语义。 */
export function seek(seconds: number): void {
  const duration = Number.isFinite(element.duration) ? element.duration : 0;
  const raw = Number.isFinite(seconds) ? seconds : 0;
  const limit = duration > 0 ? Math.max(0, duration - 0.2) : Math.max(0, raw);
  const target = Math.max(0, Math.min(raw, limit));
  try {
    element.currentTime = target;
  } catch {
    return;
  }
  update({ currentSec: target });
}

export function goToIndex(nextIndex: number): void {
  const item = snapshot.queue[nextIndex];
  if (!item) return;
  report({ force: true });
  update({ index: nextIndex });
  playTrack(playerTrackFromQueueItem(item));
}

export function next(): void {
  const { queue, index } = snapshot;
  if (queue.length < 2 || index < 0) return;
  goToIndex((index + 1) % queue.length);
}

export function previous(): void {
  const { queue, index } = snapshot;
  if (queue.length < 2 || index < 0) return;
  goToIndex((index - 1 + queue.length) % queue.length);
}

export function stop(): void {
  report({ force: true });
  element.pause();
  element.removeAttribute('src');
  element.load();
  pendingSeekSec = null;
  videoMode = false;
  update({
    current: null,
    playing: false,
    currentSec: 0,
    duration: 0,
    error: null,
    queue: [],
    index: -1,
  });
  if ('mediaSession' in navigator) {
    try {
      navigator.mediaSession.metadata = null;
    } catch {
      // 忽略
    }
  }
}

export function setQueue(items: PlayQueueItem[], index: number): void {
  const same =
    items.length === snapshot.queue.length &&
    items.every((item, itemIndex) => item.id === snapshot.queue[itemIndex]?.id);
  if (same && index === snapshot.index) return;
  update({ queue: items, index });
}

export function setContext(next: { source: HistorySource; playlistId?: string }): void {
  reportContext = { source: next.source, playlistId: next.playlistId };
}

/** 播放页进入/退出 MV 视频模式：进入时全局音频让位（不销毁，仅暂停）。 */
export function setVideoMode(enabled: boolean): void {
  videoMode = enabled;
  if (enabled) pause();
}

export function isVideoMode(): boolean {
  return videoMode;
}

/** 页面隐藏/卸载前的补报（供 PlayPage 之外的场景复用）。 */
export function flushProgress(): void {
  report({ keepalive: true });
}

/* ------------------------------ 元素事件 ------------------------------ */

element.addEventListener('loadedmetadata', () => {
  const duration = Number.isFinite(element.duration) ? element.duration : 0;
  const target = pendingSeekSec;
  pendingSeekSec = null;
  const applied = clampSeekTarget(target, duration);
  if (applied > 0) {
    try {
      element.currentTime = applied;
    } catch {
      // 忽略 seek 失败，从 0 播
    }
  }
  update({ duration, currentSec: applied > 0 ? applied : element.currentTime });
  syncPositionState();
  if (!videoMode && element.paused) void element.play().catch(() => undefined);
});

element.addEventListener('durationchange', () => {
  const duration = Number.isFinite(element.duration) ? element.duration : 0;
  if (duration > 0 && Math.abs(duration - snapshot.duration) > 0.5) update({ duration });
});

element.addEventListener('timeupdate', () => {
  update({ currentSec: element.currentTime });
  syncPositionState();
});

element.addEventListener('play', () => update({ playing: true }));

element.addEventListener('pause', () => {
  if (!snapshot.playing) return;
  update({ playing: false });
  report();
});

element.addEventListener('ended', () => {
  const duration = Number.isFinite(element.duration) ? element.duration : 0;
  // 兜底守卫：进度明显没到结尾却收到 ended，多半是切档 seek 引起的误触发
  if (duration > 0 && element.currentTime < duration - ENDED_GUARD_SEC) return;
  report({ force: true });
  const { queue, index } = snapshot;
  if (queue.length > 1 && index >= 0 && index < queue.length) {
    goToIndex((index + 1) % queue.length);
    return;
  }
  // 只有一首：单曲循环
  element.currentTime = 0;
  update({ currentSec: 0 });
  void element.play().catch(() => undefined);
});

element.addEventListener('error', () => {
  if (!snapshot.current) return;
  const code = element.error?.code;
  update({
    playing: false,
    error:
      code === MEDIA_ERR_SRC_NOT_SUPPORTED
        ? '音频格式不受浏览器支持，可能是音质档位不可用'
        : '音频加载失败，可能该音质档位不可用',
  });
});

/* ------------------------------ 全局副作用 ------------------------------ */

window.setInterval(() => report(), REPORT_INTERVAL_MS);
window.addEventListener('pagehide', () => flushProgress());
window.addEventListener('beforeunload', () => flushProgress());
document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'hidden') flushProgress();
});
initMediaSession();
