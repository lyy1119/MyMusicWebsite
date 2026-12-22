import type { PlayQueueItem } from '../api/types';
import { REPEAT_MODES, type RepeatMode, type PlayerTrack, type PlayMode } from './types';
import { snapshot, update, emitTrackChange } from './state';
import { activeEl, inactiveEl, audioEl, videoEl, teardown, applyVolume, pending, seek } from './media';
import { bindMediaEvents } from './mediaEvents';
import { applyGain } from './audioGraph';
import { VOLUME_STORAGE_KEY, persistRepeatMode } from './preferences';
import { readSavedSession, persistPlaybackSession } from './persistence';
import { initMediaSession, setMediaPlaybackState, updateMediaSession } from './mediaSession';
import { report, resetReport, flushProgress } from './history';
import { buildSrc, defaultQualityFor, defaultMode, playerTrackFromQueueItem } from './playback';

import { appendQueueItem, planQueueRemoval, type QueueTrackInput } from './queue';

const REPORT_INTERVAL_MS = 15_000;

/** 设置输出音量（0..1）：作用于音频与视频，并写入本地缓存。 */
export function setVolume(next: number): void {
  const volume = Math.min(1, Math.max(0, Number.isFinite(next) ? next : 1));
  applyVolume(volume);
  try {
    localStorage.setItem(VOLUME_STORAGE_KEY, String(volume));
  } catch {
    // 忽略
  }
  update({ volume });
}

/**
 * 临时「播放意图」：点击「播放 / 看 MV / 继续播放」这类明确要播放的入口时，
 * 先记下目标条目，由播放页在加载该条目时消费掉。
 * 用模块变量而不是路由 state，是为了让浏览器前进/后退回到播放页时不再自动播放。
 */
let playIntent: { entryId: string; at: number } | null = null;

export function requestPlayIntent(entryId: string): void {
  playIntent = { entryId, at: Date.now() };
}

export function consumePlayIntent(entryId: string): boolean {
  const intent = playIntent;
  playIntent = null;
  if (!intent || intent.entryId !== entryId) return false;
  // 超过 10 秒的意图视为过期（比如跳转被中途取消）
  return Date.now() - intent.at < 10000;
}

/** 模块启动时恢复会话（只做一次）。没有保存的会话就什么都不做。 */
function restorePlaybackSession(): void {
  const saved = readSavedSession();
  if (!saved || !saved.current) return;
  const track = saved.current;
  const mode = saved.mode;
  const quality = saved.quality ?? defaultQualityFor(track, mode);
  update({
    current: track,
    mode,
    quality,
    playing: false,
    currentSec: saved.position,
    duration: Math.max(0, (track.durationMs ?? 0) / 1000),
    queue: saved.queue,
    index: saved.index,
    error: null,
  });
  // 先写元数据，再装载媒体；只有保存时正在播放才自动起播
  updateMediaSession(track);
  pending.seekSec = saved.position > 0.5 ? saved.position : null;
  pending.autoPlay = saved.playing;
  if (!saved.playing) setMediaPlaybackState('paused');
  applyGain(track.gain);
  const media = activeEl();
  media.src = buildSrc(track, mode, quality);
  media.load();
  if (saved.playing) {
    void media.play().catch((err: unknown) => {
      // 自动播放策略可能拦截刷新后的续播：记录原因，保持暂停等用户点播放
      console.warn('[player] 刷新后续播被拦截', { track: track.id, error: err });
      update({ playing: false });
    });
  }
}

/** 系统「停止」：暂停 + 回到开头，队形与当前曲目不丢。 */
function haltPlaybackKeepQueue(): void {
  const media = activeEl();
  media.pause();
  try {
    media.currentTime = 0;
  } catch {
    // 忽略
  }
  update({ currentSec: 0 });
  pending.seekSec = null;
  setMediaPlaybackState('paused');
  try {
    navigator.mediaSession?.setPositionState?.({
      duration: Number.isFinite(media.duration) ? media.duration : 0,
      playbackRate: 1,
      position: 0,
    });
  } catch {
    // 忽略
  }
}

/* ------------------------------ 播放动作 ------------------------------ */

/**
 * 切到指定曲目并起播。
 * mode 缺省按条目类型决定（MV 走视频）；opts.mode 用于老数据「听音频 / 看 MV」切换。
 * seekTo 传原始目标位置，真正落到元素上之前会用 clampSeekTarget 收敛。
 */
export function playTrack(
  track: PlayerTrack,
  opts?: { seekTo?: number | null; mode?: PlayMode; quality?: string | null },
): void {
  const previous = snapshot.current;
  // 换到另一首：上一首的续播点一并清掉（收听记录保留，但不再"继续播放"）
  if (previous && previous.id !== track.id) report({ force: true, completed: true });

  const mode = opts?.mode ?? defaultMode(track.kind);
  pending.seekSec =
    opts?.seekTo != null && Number.isFinite(opts.seekTo) ? (opts.seekTo as number) : null;
  resetReport();

  const effectiveQuality =
    opts?.quality !== undefined ? opts.quality : defaultQualityFor(track, mode);

  update({
    current: track,
    mode,
    playing: false,
    currentSec: 0,
    duration: Math.max(0, (track.durationMs ?? 0) / 1000),
    error: null,
    miniVideoOpen: true,
    quality: effectiveQuality,
  });

  // 声音平衡：按条目的 gain 设置 GainNode（切换媒体元素后重新接一次图）
  applyGain(track.gain);

  // 先让另一个元素彻底停下，避免两个元素同时出声
  teardown(inactiveEl());

  // Media Session：元数据要在发起播放请求**之前**写好，
  // 否则系统媒体面板可能先拿到空/旧信息（尤其在 load() 触发 emptied 之后）
  updateMediaSession(track);

  const media = activeEl();
  pending.autoPlay = true;
  media.src = buildSrc(track, mode, effectiveQuality);
  media.load();
  void media.play().catch((err: unknown) => {
    // 播放被拒（自动播放策略、解码失败、会话被系统打断等）时把具体原因打出来，
    // 而不是只把状态改成「未播放」让问题无从排查
    console.warn('[player] play() 失败', {
      track: track.id,
      mode,
      quality: effectiveQuality,
      error: err,
    });
    update({ playing: false });
  });
  if (opts?.seekTo == null) freshStartAt.set(track.id, Date.now());
  else freshStartAt.delete(track.id);
  if (!previous || previous.id !== track.id) emitTrackChange(track);
}

/**
 * 切换码率/清晰度：保持当前位置重新起播。
 * 已取消「自动」档；传 null/undefined 直接忽略。
 */
export function setQuality(quality: string | null): void {
  const track = snapshot.current;
  if (!track || !quality) return;
  if (snapshot.quality === quality) return;

  const media = activeEl();
  const position = media.currentTime;
  const wasPlaying = !media.paused;

  update({ quality, error: null });
  pending.autoPlay = true;
  media.src = buildSrc(track, snapshot.mode, quality);
  media.load();
  pending.seekSec = position > 0.5 ? position : null;
  if (wasPlaying) {
    void media.play().catch((err: unknown) => {
      // 同上：切档后的 play() 失败也要留下可排查的原因
      console.warn('[player] 切档后 play() 失败', {
        track: track.id,
        mode: snapshot.mode,
        quality,
        error: err,
      });
      update({ playing: false });
    });
  }
}

/** 设置循环方式并持久化。 */
export function setRepeatMode(mode: RepeatMode): void {
  if (snapshot.repeatMode === mode) return;
  persistRepeatMode(mode);
  update({ repeatMode: mode });
}

/** 按 单曲播放 → 列表循环 → 随机 → 单曲循环 的顺序循环切换。 */
export function cycleRepeatMode(): RepeatMode {
  const current = snapshot.repeatMode;
  const nextMode = REPEAT_MODES[(REPEAT_MODES.indexOf(current) + 1) % REPEAT_MODES.length];
  setRepeatMode(nextMode);
  return nextMode;
}

export function resume(): void {
  if (!snapshot.current) return;
  // 视频模式下点播放：把小窗重新展开（用户可能刚把它关掉）
  if (snapshot.mode === 'video' && !snapshot.miniVideoOpen) update({ miniVideoOpen: true });
  const media = activeEl();
  if (media.paused) {
    void media.play().catch(() => update({ playing: false }));
  }
}

export function pause(): void {
  const media = activeEl();
  if (!media.paused) media.pause();
}

export function toggle(): void {
  if (activeEl().paused) resume();
  else pause();
}

export function goToIndex(nextIndex: number): void {
  const item = snapshot.queue[nextIndex];
  if (!item) return;
  // 切歌时把「上一首」的续播点清掉（标记完成），否则下次打开会从半截接着放
  report({ force: true, completed: true });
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

/** 刚由队列切换到的曲目（10 秒内）——此时不该再拿历史续播点去 seek。 */
const freshStartAt = new Map<string, number>();
export function playerStartsTrackFresh(trackId: string): boolean {
  const at = freshStartAt.get(trackId);
  return at !== undefined && Date.now() - at < 10_000;
}

export function stop(): void {
  haltPlayback();
  update({ queue: [], index: -1 });
}

/**
 * 切换账号（登录/退出）时清空播放器。
 *
 * 关键点：**不写历史**。否则「同一设备上 A 退出、B 登录」时，
 * A 正在播的那首进度会被记到 B 名下，B 下次打开就会从 A 的位置续播。
 */
export function resetForAccountSwitch(): void {
  haltPlayback({ report: false });
  update({ queue: [], index: -1 });
  resetReport();
  pending.seekSec = null;
}

/** 只停播放，保留队列（移除正在播放的最后一首时用）。 */
function haltPlayback(opts?: { report?: boolean }): void {
  if (opts?.report !== false) report({ force: true, completed: true });
  teardown(audioEl);
  teardown(videoEl);
  pending.seekSec = null;
  update({
    current: null,
    mode: 'audio',
    playing: false,
    currentSec: 0,
    duration: 0,
    error: null,
    miniVideoOpen: true,
  });
  if ('mediaSession' in navigator) {
    try {
      navigator.mediaSession.metadata = null;
    } catch {
      // 忽略
    }
    setMediaPlaybackState('none');
  }

}

export function setQueue(items: PlayQueueItem[], index: number): void {
  const same =
    items.length === snapshot.queue.length &&
    items.every((item, itemIndex) => item.id === snapshot.queue[itemIndex]?.id);
  if (same && index === snapshot.index) return;
  update({ queue: items, index });
}

/**
 * 把条目追加到「当前播放队列」队尾（只在本地，不入库）。
 * 已在队列中时不做任何事并返回 false，调用方负责给用户提示。
 */
export function addToQueue(track: QueueTrackInput): boolean {
  const nextQueue = appendQueueItem(snapshot.queue, track);
  if (!nextQueue) return false;
  update({ queue: nextQueue });
  return true;
}

/**
 * 从当前播放队列移除一条（只影响本地队列）：
 * 删正在播放的那首就接着播「接下它位置」的下一条，没有下一条则停播（队列保留）；
 * 删当前之前的条目则当前下标前移，播放不中断。
 */
export function removeFromQueue(index: number): void {
  const plan = planQueueRemoval(snapshot.queue, snapshot.index, index);
  switch (plan.kind) {
    case 'none':
      return;
    case 'empty':
      stop();
      return;
    case 'shift':
    case 'halt':
      update({ queue: plan.queue, index: plan.index });
      if (plan.kind === 'halt') haltPlayback();
      return;
    case 'play':
      update({ queue: plan.queue, index: plan.index });
      playTrack(playerTrackFromQueueItem(plan.queue[plan.index]));
      return;
  }
}

/** 关掉离开播放页后的视频小窗（暂停画面，迷你条仍在，可再展开）。 */
export function closeMiniVideo(): void {
  if (snapshot.mode !== 'video') return;
  pause();
  update({ miniVideoOpen: false });
}

// 模块初始化：先把音量应用到媒体元素
applyVolume(snapshot.volume);

bindMediaEvents(audioEl, 'audio', goToIndex);
bindMediaEvents(videoEl, 'video', goToIndex);

/* ------------------------------ 全局副作用 ------------------------------ */

window.setInterval(() => report(), REPORT_INTERVAL_MS);
window.addEventListener('pagehide', () => {
  persistPlaybackSession();
  flushProgress();
});
window.addEventListener('beforeunload', () => {
  persistPlaybackSession();
  flushProgress();
});
document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'hidden') {
    persistPlaybackSession();
    flushProgress();
  }
});
initMediaSession({ resume, pause, seek, next, previous, haltPlaybackKeepQueue });
// 刷新后恢复播放会话：只有保存时正在播放才会继续播
restorePlaybackSession();
