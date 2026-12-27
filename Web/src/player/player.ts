import { getEntry } from '../api/entries';
import type { PlayQueueItem, MediaEntrySummary } from '../api/types';
import { type PlayerTrack, type PlayMode } from './types';
import { snapshot, update, emitTrackChange } from './state';
import { activeEl, inactiveEl, audioEl, videoEl, teardown, applyVolume, pending, seek } from './media';
import { bindMediaEvents } from './mediaEvents';
import { applyAudioParams } from './audioGraph';
import { markStart } from './intent';
import { readSavedSession, persistPlaybackSession } from './persistence';
import { initMediaSession, setMediaPlaybackState, updateMediaSession } from './mediaSession';
import { report, resetReport, flushProgress } from './history';
import { loadDelivery } from './delivery';
import { defaultQualityFor, defaultMode } from './playback';
import { playerTrackFromEntry } from './metadata';
import { toQueueItem, appendQueueItem, planQueueRemoval, type QueueTrackInput } from './queue';

const REPORT_INTERVAL_MS = 15_000;

/** 模块启动时恢复会话（只做一次）。没有保存的会话就什么都不做。 */
function restorePlaybackSession(): void {
  const saved = readSavedSession();
  if (!saved || !saved.current) return;
  const { current, queue, index, mode, quality, position, playing } = saved;
  update({ queue, index });
  playTrack({
    id: current.id, kind: current.kind, artist: current.artist,
    title: current.title, duration_ms: current.durationMs, cover_url: null,
    track: current,
  }, { mode, quality: quality ?? undefined, seekTo: position, restore: { playing } });
}

/** 系统「停止」：暂停 + 回到开头，队列与当前曲目不丢。 */
function haltPlaybackKeepQueue(): void {
  cancelPending();
  const media = activeEl();
  media.pause();
  try {
    media.currentTime = 0;
  } catch {
    // 忽略
  }
  update({ currentSec: 0, ended: false });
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
interface PlayOptions {
  seekTo?: number | null;
  mode?: PlayMode;
  quality?: string | null;
  restore?: { playing: boolean };
}

let requestId = 0;
let resolving = false;

function cancelPending(): void {
  requestId++;
  pending.autoPlay = false;
  if (resolving) {
    resolving = false;
    update({ index: snapshot.queue.findIndex(row => row.id === snapshot.current?.id) });
  }
}

// 列表摘要命中时同步启动，保留浏览器的用户手势。旧会话和历史队列才需要补查。
export function playTrack(input: QueueTrackInput, opts?: PlayOptions): void {
  const item = toQueueItem(input);
  const id = ++requestId;
  resolving = false;
  const cached = item.track;
  if (cached && cached.id === item.id && Array.isArray(cached.qualities)
      && Number.isFinite(cached.gain) && cached.gain > 0) {
    startTrack(cached, opts);
    if (opts?.restore) {
      void getEntry(item.id).then(entry => {
        if (id === requestId) refreshCurrentTrack(entry);
      }).catch(() => { /* 临时离线时保留会话快照 */ });
    }
    return;
  }
  resolving = true;
  void getEntry(item.id).then(entry => {
    if (id !== requestId) return;
    if (entry.id !== item.id) throw new Error('曲目 ID 不匹配');
    resolving = false;
    startTrack(playerTrackFromEntry(entry), opts);
  }).catch(() => {
    if (id !== requestId) return;
    resolving = false;
    const index = snapshot.queue.findIndex(row => row.id === snapshot.current?.id);
    update({ index, error: '无法获取播放信息，请重试' });
  });
}

function cacheTrack(track: PlayerTrack): PlayQueueItem[] {
  const { queue, index } = snapshot;
  if (queue[index]?.id !== track.id || queue[index].track === track) return queue;
  const next = queue.slice();
  next[index] = { ...next[index], track };
  return next;
}

/** 详情到达时只更新参数，不重载媒体、不重复触发切歌事件。 */
export function refreshCurrentTrack(entry: MediaEntrySummary): void {
  if (snapshot.current?.id !== entry.id) return;
  const track = playerTrackFromEntry(entry);
  update({ current: track, queue: cacheTrack(track) });
  applyAudioParams(track);
  updateMediaSession(track);
  persistPlaybackSession();
}

function startTrack(track: PlayerTrack, opts?: PlayOptions): void {
  const previous = snapshot.current;
  // 换到另一首：上一首的续播点一并清掉（收听记录保留，但不再"继续播放"）
  if (previous && previous.id !== track.id) report({ force: true, completed: true });

  const mode = opts?.mode ?? defaultMode(track.kind);
  pending.seekSec =
    opts?.seekTo != null && Number.isFinite(opts.seekTo) ? (opts.seekTo as number) : null;
  resetReport();

  const effectiveQuality =
    opts?.quality && !(mode === 'audio' && opts.quality === 'original')
      ? opts.quality : defaultQualityFor(track, mode);

  update({
    current: track,
    queue: cacheTrack(track),
    mode,
    playing: false,
    ended: false,
    currentSec: opts?.restore ? pending.seekSec ?? 0 : 0,
    duration: Math.max(0, (track.durationMs ?? 0) / 1000),
    error: null,
    miniVideoOpen: true,
    quality: effectiveQuality,
  });

  // 声音平衡：按条目的 gain 设置 GainNode（切换媒体元素后重新接一次图）
  applyAudioParams(track);

  // 先让另一个元素彻底停下，避免两个元素同时出声
  teardown(inactiveEl());

  // Media Session：元数据要在发起播放请求**之前**写好，
  // 否则系统媒体面板可能先拿到空/旧信息（尤其在 load() 触发 emptied 之后）
  updateMediaSession(track);

  const media = activeEl();
  pending.autoPlay = opts?.restore?.playing ?? true;
  loadDelivery(media, track, mode, effectiveQuality, pending);
  if (!pending.autoPlay) return;
  const started = requestId;
  void media.play().catch((err: unknown) => {
    if (started !== requestId || media !== activeEl() || snapshot.quality !== effectiveQuality) return;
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
  if (opts?.restore) return;
  markStart(track.id, opts?.seekTo == null);
  if (!previous || previous.id !== track.id) emitTrackChange(track);
}

export function resume(): void {
  if (!snapshot.current) return;
  // 视频模式下点播放：把小窗重新展开（用户可能刚把它关掉）
  if (snapshot.mode === 'video' && !snapshot.miniVideoOpen) update({ miniVideoOpen: true });
  const media = activeEl();
  applyAudioParams(snapshot.current);
  pending.autoPlay = true;
  if (media.paused) {
    void media.play().catch(() => update({ playing: false }));
  }
}

export function pause(): void {
  cancelPending();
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
  update({ index: nextIndex });
  playTrack(item);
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
  cancelPending();
  if (opts?.report !== false) report({ force: true, completed: true });
  teardown(audioEl);
  teardown(videoEl);
  pending.seekSec = null;
  update({
    current: null,
    mode: 'audio',
    playing: false,
    ended: false,
    currentSec: 0,
    duration: 0,
    error: null,
    miniVideoOpen: true,
  });
  persistPlaybackSession();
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
  if (items === snapshot.queue && index === snapshot.index) return;
  if (resolving && items[index]?.id !== snapshot.queue[snapshot.index]?.id) cancelPending();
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
      playTrack(plan.queue[plan.index]);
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
