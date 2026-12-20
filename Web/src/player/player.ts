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
import { recordHistory, recordHistoryKeepalive } from '../api/history';
import type {
  EntryKind,
  HistorySource,
  MediaEntry,
  PlayQueueItem,
  Quality,
  RecordHistoryPayload,
} from '../api/types';
import { coverUrl, streamUrl } from '../utils/media';
import {
  availableAudioQualities,
  availableVideoQualities,
  audioQualityOptions,
  pickDefaultQuality,
  videoQualityOptions,
  type QualityOption,
} from '../utils/qualities';
import { appendQueueItem, planQueueRemoval, type QueueTrackInput } from './queue';

export type { QueueTrackInput, QueueRemovalPlan } from './queue';

/** 播放模式：audio 用全局 <audio>，video 用全局 <video>。 */
export type PlayMode = 'audio' | 'video';

/**
 * 循环方式（顺序与「播放范围」相关）：
 *   single  单曲播放：当前这首播完就停，不自动下一首
 *   all     列表循环：按队列顺序播完最后一首后回到第一首
 *   shuffle 随机播放：自动切歌时随机挑一首（不与当前重复）
 *   one     单曲循环：当前这首反复播放
 */
/**
 * 循环方式：
 *   single     单曲播放：播完当前这一首就停
 *   sequential 列表播放：按队列顺序播完整个列表后停止
 *   all        列表循环：播完最后一首回到第一首
 *   shuffle    随机播放：自动切歌时随机挑一首
 *   one        单曲循环：当前这首反复播放
 */
export type RepeatMode = 'single' | 'sequential' | 'all' | 'shuffle' | 'one';

export const REPEAT_MODES: RepeatMode[] = ['single', 'sequential', 'all', 'shuffle', 'one'];

export const REPEAT_LABELS: Record<RepeatMode, string> = {
  single: '单曲播放',
  sequential: '列表播放',
  all: '列表循环',
  shuffle: '随机播放',
  one: '单曲循环',
};

const REPEAT_STORAGE_KEY = 'pmusic_repeat_mode';


function loadRepeatMode(): RepeatMode {
  try {
    const saved = localStorage.getItem(REPEAT_STORAGE_KEY);
    if (saved && (REPEAT_MODES as string[]).includes(saved)) return saved as RepeatMode;
  } catch {
    // 隐私模式下 localStorage 不可用，用默认值
  }
  return 'all';
}

function persistRepeatMode(mode: RepeatMode): void {
  try {
    localStorage.setItem(REPEAT_STORAGE_KEY, mode);
  } catch {
    // 忽略
  }
}

export interface PlayerTrack {
  /** 上传者允许的画质白名单；undefined 表示不限制 */
  allowedQualities?: { audio?: string[]; video?: string[] } | null;
  id: string;
  title: string;
  artist: string | null;
  /** 专辑名（Media Session 的 album 字段用） */
  album?: string | null;
  kind: EntryKind;
  durationMs: number | null;
  qualities: Quality[];
  /** 声音平衡增益（线性振幅）；Web Audio 的 GainNode 用它，缺省 1 */
  gain?: number;
  /** 是否已有网页通用视频版本 / 低码率版本（MV 的清晰度切换依赖它） */
  hasWebVideo?: boolean;
  hasWebVideo720?: boolean;
  hasWebVideoLow?: boolean;
  /** 原始文件可直接播放（提供「原画」档） */
  hasOriginalVideo?: boolean;
  originalVideoLabel?: string | null;
}

export interface PlayerSnapshot {
  current: PlayerTrack | null;
  mode: PlayMode;
  playing: boolean;
  /** 当前播放位置（秒） */
  currentSec: number;
  /** 媒体时长（秒）；元数据未就绪时退回条目记录时长 */
  duration: number;
  error: string | null;
  queue: PlayQueueItem[];
  index: number;
  /** 离开播放页后的视频小窗是否展开（用户可以关掉它） */
  miniVideoOpen: boolean;
  /** 当前码率/清晰度；null 表示自动（音频走 AAC 兜底，视频走网页通用版） */
  quality: string | null;
  /** 循环方式 */
  repeatMode: RepeatMode;
  /** 输出音量 0..1 */
  volume: number;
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

/* ------------------------------ 媒体元素 ------------------------------ */

const audioEl: HTMLAudioElement = new Audio();
audioEl.preload = 'metadata';
audioEl.className = 'global-audio';

const videoEl: HTMLVideoElement = document.createElement('video');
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

/** 音量本地缓存 key；服务端偏好为准，这里只是让首屏立刻生效 */
const VOLUME_STORAGE_KEY = 'pmusic_volume';

function loadVolume(): number {
  try {
    const raw = localStorage.getItem(VOLUME_STORAGE_KEY);
    const value = raw === null ? Number.NaN : Number(raw);
    if (Number.isFinite(value) && value >= 0 && value <= 1) return value;
  } catch {
    // 隐私模式忽略
  }
  return 1;
}

function activeEl(): HTMLMediaElement {
  return snapshot.mode === 'video' ? videoEl : audioEl;
}

function inactiveEl(): HTMLMediaElement {
  return snapshot.mode === 'video' ? audioEl : videoEl;
}

/** 把音量同步到两个媒体元素（切歌、切换音视频时也保持一致）。 */
function applyVolume(volume: number): void {
  audioEl.volume = volume;
  videoEl.volume = volume;
}

/* ------------------------------ 声音平衡（Web Audio GainNode） ------------------------------ */

let audioCtx: AudioContext | null = null;
const gainNodes = new WeakMap<HTMLMediaElement, GainNode>();

/**
 * 给媒体元素接上 Web Audio：MediaElementSource → GainNode → destination。
 * 每个元素只能创建一次 MediaElementSource，所以用 WeakMap 记住已建好的节点。
 */
function ensureGainGraph(el: HTMLMediaElement): GainNode | null {
  try {
    if (!audioCtx) {
      const Ctor =
        window.AudioContext ??
        (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
      if (!Ctor) return null;
      audioCtx = new Ctor();
    }
    let node = gainNodes.get(el);
    if (!node) {
      const source = audioCtx.createMediaElementSource(el);
      node = audioCtx.createGain();
      node.gain.value = 1;
      source.connect(node);
      node.connect(audioCtx.destination);
      gainNodes.set(el, node);
    }
    // 浏览器自动播放策略要求用户手势后才能出声：每次使用时尝试恢复
    if (audioCtx.state === 'suspended') void audioCtx.resume().catch(() => undefined);
    return node;
  } catch {
    // 不支持 Web Audio 或创建失败：退化为不做增益的原始播放
    return null;
  }
}

/** 应用声音平衡增益（线性振幅，缺省 1）：作用于当前正在使用的媒体元素。 */
function applyGain(gain: number | undefined | null): void {
  const value = typeof gain === 'number' && Number.isFinite(gain) && gain > 0 ? gain : 1;
  const node = ensureGainGraph(activeEl());
  if (node) node.gain.value = value;
}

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

/* ------------------------------ 播放会话（刷新续播） ------------------------------ */

/**
 * 播放会话存在 sessionStorage（仅本标签页，刷新保留、关标签页清除）：
 * 记录「是否正在播放 + 当前曲目 + 进度 + 队列 + 模式/码率」。
 * 刷新后据此恢复：只有保存时正在播放，恢复后才自动继续播；暂停中的会话恢复为暂停。
 */
const SESSION_STORAGE_KEY = 'pmusic_playback_session_v1';

interface SavedPlaybackSession {
  current: PlayerTrack | null;
  mode: PlayMode;
  quality: string | null;
  playing: boolean;
  position: number;
  queue: PlayQueueItem[];
  index: number;
}

function readSavedSession(): SavedPlaybackSession | null {
  try {
    const raw = sessionStorage.getItem(SESSION_STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<SavedPlaybackSession>;
    if (!parsed || typeof parsed !== 'object') return null;
    if (!parsed.current || typeof parsed.current.id !== 'string') return null;
    return {
      current: parsed.current as PlayerTrack,
      mode: parsed.mode === 'video' ? 'video' : 'audio',
      quality: typeof parsed.quality === 'string' ? parsed.quality : null,
      playing: parsed.playing === true,
      position: typeof parsed.position === 'number' && Number.isFinite(parsed.position) ? parsed.position : 0,
      queue: Array.isArray(parsed.queue) ? (parsed.queue as PlayQueueItem[]) : [],
      index: typeof parsed.index === 'number' ? parsed.index : -1,
    };
  } catch {
    return null;
  }
}

/** 把当前播放状态写进 sessionStorage（供刷新后恢复）。 */
function persistPlaybackSession(): void {
  try {
    const media = activeEl();
    const position = snapshot.current && Number.isFinite(media.currentTime) ? media.currentTime : 0;
    const payload: SavedPlaybackSession = {
      current: snapshot.current,
      mode: snapshot.mode,
      quality: snapshot.quality,
      playing: snapshot.playing,
      position,
      queue: snapshot.queue,
      index: snapshot.index,
    };
    sessionStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(payload));
  } catch {
    // 隐私模式 / 配额不足：忽略，刷新后就不会自动续播
  }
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
  pendingSeekSec = saved.position > 0.5 ? saved.position : null;
  pendingAutoPlay = saved.playing;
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

/** 停掉并卸载某个元素（清 src 才能真正止住声音与下载）。 */
function teardown(el: HTMLMediaElement): void {
  el.pause();
  el.removeAttribute('src');
  el.load();
}

/* ------------------------------ 视频挂载点 ------------------------------ */

let videoSlotHost: HTMLElement | null = null;
let videoSlotOwner: object | null = null;
let videoBoxRaf: number | null = null;

/**
 * 把全局 <video> 定位到占位容器上。
 *
 * 这里刻意不搬动 DOM 节点：把正在播放的 <video> 从一个容器 appendChild 到另一个容器时，
 * 部分浏览器不会重绘首帧（表现为标题页黑屏，直到元素再次被搬动），而且会受祖先元素
 * transform / 布局未稳定的影响。改成「节点常驻 body、用 position: fixed 覆盖占位框」，
 * 只改几何不改树结构，稳定得多。
 */
function syncVideoBox(): void {
  const host = videoSlotHost;
  if (!host || !host.isConnected) {
    videoEl.style.opacity = '0';
    return;
  }
  const rect = host.getBoundingClientRect();
  const viewportH = window.innerHeight || document.documentElement.clientHeight || 0;
  const visible = rect.width > 1 && rect.height > 1 && rect.bottom > 0 && rect.top < viewportH;
  if (!visible) {
    videoEl.style.opacity = '0';
    return;
  }
  const radius = window.getComputedStyle(host).borderRadius;
  videoEl.style.left = `${Math.round(rect.left)}px`;
  videoEl.style.top = `${Math.round(rect.top)}px`;
  videoEl.style.width = `${Math.round(rect.width)}px`;
  videoEl.style.height = `${Math.round(rect.height)}px`;
  if (radius) videoEl.style.borderRadius = radius;
  videoEl.style.opacity = '1';
}

function isElementFullscreen(el: Element): boolean {
  return typeof document !== 'undefined' && document.fullscreenElement === el;
}

function startVideoBoxLoop(): void {
  if (videoBoxRaf !== null) return;
  const step = () => {
    // 视频元素自身进入全屏时由浏览器接管布局，此时不要写死内联几何
    if (!isElementFullscreen(videoEl)) syncVideoBox();
    videoBoxRaf = requestAnimationFrame(step);
  };
  videoBoxRaf = requestAnimationFrame(step);
}

/* ------------------------- 视频自身的全屏（原生） ------------------------- */

export function isVideoFullscreen(): boolean {
  return isElementFullscreen(videoEl);
}

export function canUseVideoFullscreen(): boolean {
  return typeof videoEl.requestFullscreen === 'function';
}

/** 让 <video> 自身进入全屏：使用浏览器原生视频全屏，界面由浏览器提供。 */
export async function enterVideoFullscreen(): Promise<void> {
  if (!canUseVideoFullscreen()) throw new Error('当前浏览器不支持视频全屏');
  // 全屏时只能看到视频本身，临时打开原生控件，否则无法暂停/拖动
  videoEl.controls = true;
  try {
    await videoEl.requestFullscreen();
  } catch (err) {
    videoEl.controls = false;
    throw err;
  }
}

export async function exitVideoFullscreen(): Promise<void> {
  if (isVideoFullscreen()) await document.exitFullscreen();
}

// 退出全屏（含用户按 Esc）后恢复我们的控制方式
if (typeof document !== 'undefined') {
  document.addEventListener('fullscreenchange', () => {
    if (document.fullscreenElement === videoEl) return;
    videoEl.controls = false;
    syncVideoBox();
  });
}

function stopVideoBoxLoop(): void {
  if (videoBoxRaf === null) return;
  cancelAnimationFrame(videoBoxRaf);
  videoBoxRaf = null;
}

/** 认领：视频覆盖到指定占位容器（播放页大画面 / MiniPlayer 小窗）。 */
export function claimVideoSlot(owner: object, host: HTMLElement): void {
  videoSlotOwner = owner;
  videoSlotHost = host;
  videoEl.classList.add('is-visible');
  // 小窗要盖在 mini-player 之上；播放页大画面则压在顶栏/底栏之下，避免滚动时盖住导航
  videoEl.style.zIndex = host.closest('.mini-player') ? '31' : '15';
  syncVideoBox();
  startVideoBoxLoop();
  applyVideoAspect();
  if (snapshot.mode === 'video' && snapshot.playing && videoEl.paused) {
    void videoEl.play().catch(() => undefined);
  }
}

/** 占位容器卸载时调用；只有当前认领者才真正释放，避免互相踩。 */
export function releaseVideoSlot(owner: object): void {
  if (videoSlotOwner !== owner) return;
  videoSlotOwner = null;
  videoSlotHost = null;
  stopVideoBoxLoop();
  videoEl.classList.remove('is-visible');
  syncVideoBox();
  applyVideoAspect();
}

function applyVideoAspect(): void {
  if (!videoSlotHost) return;
  const width = videoEl.videoWidth;
  const height = videoEl.videoHeight;
  if (width > 0 && height > 0) {
    videoSlotHost.style.setProperty('--video-aspect', `${width} / ${height}`);
  }
}

/**
 * 排查用：在控制台执行 __playerDebug() 能看到视频元素与占位框的真实状态。
 * 常见问题（黑屏）可以据此判断是「没解码」还是「位置/尺寸不对」。
 */
if (typeof window !== 'undefined') {
  (window as unknown as Record<string, unknown>).__playerDebug = () => {
    const host = videoSlotHost;
    const rect = host?.getBoundingClientRect();
    return {
      mode: snapshot.mode,
      playing: snapshot.playing,
      readyState: videoEl.readyState,
      networkState: videoEl.networkState,
      paused: videoEl.paused,
      currentTime: videoEl.currentTime,
      duration: videoEl.duration,
      videoWidth: videoEl.videoWidth,
      videoHeight: videoEl.videoHeight,
      errorCode: videoEl.error?.code ?? null,
      src: videoEl.currentSrc || videoEl.getAttribute('src'),
      hostClass: host?.className ?? null,
      hostConnected: host?.isConnected ?? null,
      hostRect: rect
        ? { x: Math.round(rect.x), y: Math.round(rect.y), w: Math.round(rect.width), h: Math.round(rect.height) }
        : null,
      videoStyle: {
        opacity: videoEl.style.opacity,
        left: videoEl.style.left,
        top: videoEl.style.top,
        width: videoEl.style.width,
        height: videoEl.style.height,
        zIndex: videoEl.style.zIndex,
      },
    };
  };
}

/* ------------------------------ 状态 ------------------------------ */

let snapshot: PlayerSnapshot = {
  current: null,
  mode: 'audio',
  playing: false,
  currentSec: 0,
  duration: 0,
  error: null,
  queue: [],
  index: -1,
  miniVideoOpen: true,
  quality: null,
  repeatMode: loadRepeatMode(),
  volume: loadVolume(),
};

// 模块初始化：先把音量应用到媒体元素
applyVolume(snapshot.volume);

/** 下一首元素拿到元数据后要跳到的位置（原始值，加载时再 clamp）。 */
let pendingSeekSec: number | null = null;
/**
 * 下一首元素拿到元数据后是否要自动起播。
 * 正常播放路径都是 true；只有「刷新页面恢复一个暂停中的会话」会设成 false，
 * 否则 loadedmetadata 里的自动 play() 会把暂停状态又变成播放。
 */
let pendingAutoPlay = true;
/** 进度上报上下文（source / playlist_id 由播放入口决定）。 */
let reportContext: { source: HistorySource; playlistId?: string } = { source: 'direct' };
let lastReport = { posMs: -1, at: 0 };
/** 上次把播放会话写进 sessionStorage 的时间（节流用） */
let lastSessionPersistAt = 0;

const listeners = new Set<() => void>();
const trackListeners = new Set<(track: PlayerTrack) => void>();

function emit(): void {
  for (const listener of listeners) listener();
}

function update(patch: Partial<PlayerSnapshot>): void {
  snapshot = { ...snapshot, ...patch };
  // 队列长度/位置变化时，系统媒体面板的「上一首/下一首」按钮要跟着出现或隐藏
  if ('queue' in patch || 'index' in patch) syncMediaSessionQueueActions();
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
    album: entry.album,
    kind: entry.kind,
    durationMs: entry.duration_ms,
    qualities: entry.qualities,
    gain: entry.gain,
    hasWebVideo: entry.has_web_video,
    hasWebVideo720: entry.has_web_video_720,
    hasWebVideoLow: entry.has_web_video_low,
    hasOriginalVideo: entry.has_original_video,
    originalVideoLabel: entry.original_video_label,
    allowedQualities: entry.allowed_qualities ?? null,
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

/** 条目默认播放模式：MV 放视频，歌曲放音频。 */
export function defaultMode(kind: EntryKind): PlayMode {
  return kind === 'mv' ? 'video' : 'audio';
}

/* ------------------------------ 进度上报 ------------------------------ */

function report(opts?: { keepalive?: boolean; force?: boolean; completed?: boolean }): void {
  const track = snapshot.current;
  if (!track) return;
  const media = activeEl();
  const positionMs = Math.round(media.currentTime * 1000);
  if (!Number.isFinite(positionMs) || positionMs <= 0) return;
  const liveDuration = Number.isFinite(media.duration) ? media.duration : 0;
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
    // 切歌/停止时标记完成：这一首不再作为「继续播放」的续播点
    ...(opts?.completed ? { completed: true } : {}),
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

/** 设置系统媒体面板的播放状态（部分平台需要显式设置才会同步按钮图标）。 */
function setMediaPlaybackState(state: MediaSessionPlaybackState): void {
  if (!('mediaSession' in navigator)) return;
  try {
    navigator.mediaSession.playbackState = state;
  } catch {
    // 旧环境可能没有该属性
  }
}

function updateMediaSession(track: PlayerTrack): void {
  if (!('mediaSession' in navigator)) return;
  try {
    // artwork 给多档，系统面板会按需挑尺寸；不写 type，交给浏览器按实际响应嗅探
    navigator.mediaSession.metadata = new MediaMetadata({
      title: track.title,
      artist: track.artist || '未知艺术家',
      album: track.album || '',
      artwork: [
        { src: absoluteUrl(coverUrl(track.id, 'large')), sizes: '512x512' },
        { src: absoluteUrl(coverUrl(track.id, 'medium')), sizes: '128x128' },
        { src: absoluteUrl(coverUrl(track.id, 'small')), sizes: '64x64' },
      ],
    });
  } catch {
    // 环境不支持 MediaMetadata 时忽略
  }
  setMediaPlaybackState(snapshot.playing ? 'playing' : 'paused');
}

function syncPositionState(): void {
  if (!('mediaSession' in navigator)) return;
  const media = activeEl();
  const duration = Number.isFinite(media.duration) ? media.duration : 0;
  if (duration <= 0) return;
  try {
    navigator.mediaSession.setPositionState({
      duration,
      playbackRate: Number.isFinite(media.playbackRate) && media.playbackRate > 0 ? media.playbackRate : 1,
      position: Math.min(Math.max(0, media.currentTime), duration),
    });
  } catch {
    // 位置越界等情况下浏览器会抛错，忽略即可
  }
}

function safeAction(action: MediaSessionAction, handler: MediaSessionActionHandler | null): void {
  if (!('mediaSession' in navigator)) return;
  try {
    navigator.mediaSession.setActionHandler(action, handler);
  } catch {
    // 不支持的动作
  }
}

/**
 * 队列只有一首时把「上一首 / 下一首」按钮关掉（传 null 取消注册），
 * 避免系统媒体面板显示无效按钮。
 */
function syncMediaSessionQueueActions(): void {
  const hasPrevNext = snapshot.queue.length > 1 && snapshot.index >= 0;
  safeAction('nexttrack', hasPrevNext ? () => next() : null);
  safeAction('previoustrack', hasPrevNext ? () => previous() : null);
}

function initMediaSession(): void {
  safeAction('play', () => resume());
  safeAction('pause', () => pause());
  // 停止：停播并回到开头，但保留队列（与 App 内的 stop() 清空队列区分开）
  safeAction('stop', () => {
    haltPlaybackKeepQueue();
  });
  safeAction('seekbackward', (details) => {
    seek(activeEl().currentTime - (details.seekOffset ?? 10));
  });
  safeAction('seekforward', (details) => {
    seek(activeEl().currentTime + (details.seekOffset ?? 10));
  });
  safeAction('seekto', (details) => {
    if (typeof details.seekTime === 'number') seek(details.seekTime);
  });
  syncMediaSessionQueueActions();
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
  pendingSeekSec = null;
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
  pendingSeekSec =
    opts?.seekTo != null && Number.isFinite(opts.seekTo) ? (opts.seekTo as number) : null;
  lastReport = { posMs: -1, at: 0 };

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
  pendingAutoPlay = true;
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
 * 默认音质 / 清晰度（来自用户设置）。
 * 不再有「自动」档：默认音质 hq（高品质），默认画质 high（1080p）；
 * 曲目没有这个档位时，自动取它可用的最高档（见 pickDefaultQuality）。
 */
let defaultAudioQuality = 'hq';
let defaultVideoQuality = 'high';

/** 用户设置变化时由 AuthProvider 调用（播放器不依赖 React 上下文）。 */
export function setDefaultQualities(audio: string, video: string): void {
  defaultAudioQuality = audio || 'hq';
  defaultVideoQuality = video || 'high';
}

/** 按模式与曲目可用档位挑默认码率（偏好档位不存在 → 取可用里最高的一档）。 */
export function defaultQualityFor(track: PlayerTrack, mode: PlayMode): string {
  if (mode === 'video') {
    return pickDefaultQuality(availableVideoQualities(track), defaultVideoQuality);
  }
  return pickDefaultQuality(availableAudioQualities(track), defaultAudioQuality);
}

function buildSrc(track: PlayerTrack, mode: PlayMode, quality: string | null): string {
  const q = (quality ?? defaultQualityFor(track, mode)) as Quality;
  return streamUrl(track.id, mode, q);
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
  pendingAutoPlay = true;
  media.src = buildSrc(track, snapshot.mode, quality);
  media.load();
  pendingSeekSec = position > 0.5 ? position : null;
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

/** 当前曲目可切换的码率/清晰度选项；空数组表示没得选。 */
export function qualityOptions(track: PlayerTrack | null, mode: PlayMode): QualityOption[] {
  if (!track) return [];
  // 具体过滤逻辑在 utils/qualities.ts（纯函数，便于单测）；
  // 上传者关掉的档位不会出现在菜单里，后端也会二次校验。
  return mode === 'video' ? videoQualityOptions(track) : audioQualityOptions(track);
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
  update({ currentSec: target });
}

/** 随机挑一个与当前不同的下标；队列只有一首时返回 0。 */
function pickShuffleIndex(currentIndex: number, length: number): number {
  if (length <= 1) return 0;
  let candidate = currentIndex;
  while (candidate === currentIndex) {
    candidate = Math.floor(Math.random() * length);
  }
  return candidate;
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
  lastReport = { posMs: -1, at: 0 };
  pendingSeekSec = null;
}

/** 只停播放，保留队列（移除正在播放的最后一首时用）。 */
function haltPlayback(opts?: { report?: boolean }): void {
  if (opts?.report !== false) report({ force: true, completed: true });
  teardown(audioEl);
  teardown(videoEl);
  pendingSeekSec = null;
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
  syncMediaSessionQueueActions();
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

export function setContext(next: { source: HistorySource; playlistId?: string }): void {
  reportContext = { source: next.source, playlistId: next.playlistId };
}

/** 关掉离开播放页后的视频小窗（暂停画面，迷你条仍在，可再展开）。 */
export function closeMiniVideo(): void {
  if (snapshot.mode !== 'video') return;
  pause();
  update({ miniVideoOpen: false });
}

/** 页面隐藏/卸载前的补报（供 PlayPage 之外的场景复用）。 */
export function flushProgress(): void {
  report({ keepalive: true });
}

/* ------------------------------ 元素事件 ------------------------------ */

/** 两个元素共用同一套事件处理；用 mode 守卫，非当前元素的噪声事件全部忽略。 */
function bindMediaEvents(media: HTMLMediaElement, mode: PlayMode): void {
  const isActive = () => snapshot.mode === mode;

  media.addEventListener('loadedmetadata', () => {
    if (!isActive()) return;
    const duration = Number.isFinite(media.duration) ? media.duration : 0;
    const target = pendingSeekSec;
    pendingSeekSec = null;
    const applied = clampSeekTarget(target, duration);
    if (applied > 0) {
      try {
        media.currentTime = applied;
      } catch {
        // 忽略 seek 失败，从 0 播
      }
    }
    update({ duration, currentSec: applied > 0 ? applied : media.currentTime });
    if (mode === 'video') applyVideoAspect();
    // load() 之后浏览器可能把会话信息清掉，这里重新确认元数据与状态
    if (snapshot.current) updateMediaSession(snapshot.current);
    syncPositionState();
    const autoPlay = pendingAutoPlay;
    pendingAutoPlay = true;
    if (media.paused && autoPlay) void media.play().catch(() => undefined);
  });

  // seek 完成（包括暂停时拖动进度条）后刷新系统媒体面板的进度
  media.addEventListener('seeked', () => {
    if (!isActive()) return;
    syncPositionState();
    persistPlaybackSession();
  });

  media.addEventListener('durationchange', () => {
    if (!isActive()) return;
    const duration = Number.isFinite(media.duration) ? media.duration : 0;
    if (duration > 0 && Math.abs(duration - snapshot.duration) > 0.5) update({ duration });
  });

  media.addEventListener('timeupdate', () => {
    if (!isActive()) return;
    update({ currentSec: media.currentTime });
    syncPositionState();
    // 顺带刷新会话里的进度（最多 3 秒一次，避免频繁写 sessionStorage）
    if (Date.now() - lastSessionPersistAt > 3000) {
      lastSessionPersistAt = Date.now();
      persistPlaybackSession();
    }
  });

  media.addEventListener('play', () => {
    if (!isActive()) return;
    // 用户手势后恢复 AudioContext 并确保增益仍生效
    applyGain(snapshot.current?.gain);
    update({ playing: true });
    setMediaPlaybackState('playing');
    persistPlaybackSession();
  });

  // playing：真正开始出声（含切歌/切档/模式切换后重新 load 完成）。
  // 切歌、切音质、音视频切换都会走 media.src + load()，浏览器在这一步可能把
  // Media Session 的会话状态短暂置为 empty/paused，这里再确认一次元数据与状态。
  media.addEventListener('playing', () => {
    if (!isActive()) return;
    if (!snapshot.playing) update({ playing: true });
    if (snapshot.current) updateMediaSession(snapshot.current);
    setMediaPlaybackState('playing');
    syncPositionState();
  });

  media.addEventListener('pause', () => {
    if (!isActive()) return;
    if (!snapshot.playing) return;
    update({ playing: false });
    setMediaPlaybackState('paused');
    // 暂停时也刷新一次位置（暂停状态下不会再触发 timeupdate）
    syncPositionState();
    persistPlaybackSession();
    report();
  });

  media.addEventListener('ended', () => {
    if (!isActive()) return;
    const duration = Number.isFinite(media.duration) ? media.duration : 0;
    // 兜底守卫：进度明显没到结尾却收到 ended，多半是切档 seek 引起的误触发
    if (duration > 0 && media.currentTime < duration - ENDED_GUARD_SEC) return;
    report({ force: true });
    const { queue, index, repeatMode } = snapshot;

    // 单曲播放：播完就停，并把进度归零，方便再点播放时从头开始
    if (repeatMode === 'single') {
      try {
        media.currentTime = 0;
      } catch {
        // 忽略
      }
      update({ playing: false, currentSec: 0 });
      return;
    }
    // 单曲循环：重头再来
    if (repeatMode === 'one') {
      media.currentTime = 0;
      update({ currentSec: 0 });
      void media.play().catch(() => undefined);
      return;
    }
    // 列表播放：顺序播到底就停，不回到开头
    if (repeatMode === 'sequential') {
      if (queue.length > 1 && index >= 0 && index < queue.length - 1) {
        goToIndex(index + 1);
        return;
      }
      try {
        media.currentTime = 0;
      } catch {
        // 忽略
      }
      update({ playing: false, currentSec: 0 });
      return;
    }

    if (queue.length > 1 && index >= 0 && index < queue.length) {
      if (repeatMode === 'shuffle') {
        goToIndex(pickShuffleIndex(index, queue.length));
        return;
      }
      goToIndex((index + 1) % queue.length);
      return;
    }
    // 队列只有一首时的列表循环 / 随机，等价于单曲循环
    media.currentTime = 0;
    update({ currentSec: 0 });
    void media.play().catch(() => undefined);
  });

  media.addEventListener('error', () => {
    if (!isActive()) return;
    if (!snapshot.current) return;
    const code = media.error?.code;
    update({
      playing: false,
      error:
        mode === 'video'
          ? code === MEDIA_ERR_SRC_NOT_SUPPORTED
            ? '视频编码不受浏览器支持，可能仍在转码为通用格式'
            : '视频加载失败，可能是文件缺失或网络异常'
          : code === MEDIA_ERR_SRC_NOT_SUPPORTED
            ? '音频格式不受浏览器支持，可能是该条目还没有可播放的档位'
            : '音频加载失败，可能该音质档位暂不可用',
    });
  });
}

bindMediaEvents(audioEl, 'audio');
bindMediaEvents(videoEl, 'video');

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
initMediaSession();
// 刷新后恢复播放会话：只有保存时正在播放才会继续播
restorePlaybackSession();
