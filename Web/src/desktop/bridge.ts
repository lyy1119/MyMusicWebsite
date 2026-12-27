import { api } from '../api/client';
import { getCurrentTime, getSnapshot, subscribe, subscribeTrackChange } from '../player';
import { useEffect } from 'react';
import { parseLrc } from '../utils/lrc';
import {
  getDesktopBridgeStatus,
  loadDesktopLyricsSettings,
  setDesktopBridgeStatus,
  subscribeDesktopLyricsSettings,
} from './store';
import type {
  DesktopLyricLine,
  DesktopLyricsSettings,
  DesktopPlayback,
  DesktopSnapshotMessage,
  DesktopStateMessage,
} from './types';

/**
 * 桌面歌词桥接（Web 侧）；
 *
 * - 模块级单例，与路由 / 页面生命周期解耦：任何页面（包括不在播放详情页）都保持同步
 * - 播放状态全部来自现有播放器（`player/index.ts` 的 getSnapshot / subscribe / getCurrentTime），
 *   不新建 audio 元素、不改动播放器的核心逻辑
 * - 歌词独立拉取（GET /media/entries/{id}/lyrics + 同样的 parseLrc 解析），
 *   不依赖播放页面的 React 状态
 * - 启用开关、地址、连接密钥都来自本地设置（localStorage，见 store.ts）
 * - 连接失败自动重连（2s 起，最多 10s），重连后重新发送完整快照
 */

let started = false;
let ws: WebSocket | null = null;
let reconnectTimer: number | null = null;
let reconnectDelay = 2000;
let stateTimer: number | null = null;
let settings: DesktopLyricsSettings = loadDesktopLyricsSettings();
let sessionId: string | null = null;
let clientId = '';
let seq = 0;
let trackEpoch = 0;
let lastTrackId: string | null = null;
let lastPlaying: boolean | null = null;

let lyricRevision = 0;
let lyricStatus: DesktopSnapshotMessage['lyrics']['status'] = 'unavailable';
let lyricLines: DesktopLyricLine[] = [];
let lastSentDurationMs = 0;
let authTimer: number | null = null;
let lyricRequestId = 0;
let lyricAbort: AbortController | null = null;

function makeClientId(): string {
  const random = Math.random().toString(36).slice(2, 10);
  return `web-${random}`;
}

function clampPosition(positionMs: number, durationMs: number): number {
  if (!Number.isFinite(positionMs) || positionMs < 0) return 0;
  return Math.min(positionMs, Math.max(durationMs, 0));
}

function buildPlayback(): DesktopPlayback {
  const snap = getSnapshot();
  const hasTrack = snap.current != null;
  const durationMs = Math.max(1, Math.round((snap.duration || 0) * 1000));
  const positionMs = clampPosition(Math.round(getCurrentTime() * 1000), durationMs);
  // ended：单曲播放 / 列表播到末尾后停住，插件据此显示占位文字，不再按 0 秒位置匹配歌词
  let state: DesktopPlayback['state'] = 'idle';
  if (hasTrack) {
    if (snap.playing) state = 'playing';
    else if (snap.ended) state = 'ended';
    else state = 'paused';
  }
  return {
    state,
    positionMs,
    durationMs,
    rate: 1,
  };
}

function send(message: unknown): void {
  if (!ws || ws.readyState !== WebSocket.OPEN) return;
  try {
    ws.send(JSON.stringify(message));
    setDesktopBridgeStatus({ lastSentAt: Date.now() });
  } catch {
    // 发送失败交给 onclose 走重连
  }
}

function currentLyricLines(durationMs: number): DesktopLyricLine[] {
  // 只发送不超过时长的歌词行（与插件的时间轴边界约定一致）
  return lyricLines.filter((line) => line.atMs >= 0 && line.atMs <= durationMs);
}

function sendSnapshot(): void {
  if (!sessionId) return;
  const snap = getSnapshot();
  const track = snap.current;
  const playback = buildPlayback();
  const durationMs = Math.round((snap.duration || 0) * 1000);
  // 时长未知（0）时保留完整时间轴，等时长确定后再发一次完整快照
  const lines = durationMs > 0 ? currentLyricLines(durationMs) : lyricLines;
  lastSentDurationMs = durationMs;
  const message: DesktopSnapshotMessage = {
    v: 1,
    type: 'snapshot',
    sessionId,
    seq: ++seq,
    trackEpoch,
    track: track
      ? {
          id: track.id,
          title: track.title ?? '',
          artist: track.artist ?? '',
          album: track.album ?? '',
        }
      : { id: '', title: '', artist: '', album: '' },
    lyrics: {
      revision: lyricRevision,
      status: lyricStatus,
      // loading 时保留上一首的歌词，避免切歌瞬间显示占位；结果不可用或出错时才清空
      lines: lyricStatus === 'unavailable' || lyricStatus === 'error' ? [] : lines,
    },
    playback,
  };
  send(message);
  setDesktopBridgeStatus({
    trackId: track?.id ?? null,
    trackTitle: track?.title ?? null,
    lyricsStatus:
      lyricStatus === 'ready' ? 'ready' : lyricStatus === 'loading' ? 'loading' : lyricStatus,
  });
}

function sendPing(): void {
  if (!ws || ws.readyState !== WebSocket.OPEN) return;
  try {
    ws.send(JSON.stringify({ v: 1, type: 'ping' }));
    setDesktopBridgeStatus({ lastSentAt: Date.now() });
  } catch {
    // 忽略
  }
}

function sendState(reason: string): void {
  if (!sessionId) return;
  const snap = getSnapshot();
  const track = snap.current;
  if (!track) return;
  const message: DesktopStateMessage = {
    v: 1,
    type: 'state',
    sessionId,
    seq: ++seq,
    trackEpoch,
    trackId: track.id,
    playback: buildPlayback(),
    reason,
  };
  send(message);
}

/** 拉取当前曲目的歌词（与播放页用同样的接口与解析器），并刷新快照。 */
function loadLyricsFor(trackId: string, epoch: number): void {
  lyricAbort?.abort();
  const controller = new AbortController();
  lyricAbort = controller;
  lyricRequestId += 1;
  const requestId = lyricRequestId;
  // 先保留上一首的歌词，等新歌词到达或确认不可用再替换，避免切歌瞬间的占位闪烁
  lyricStatus = 'loading';
  sendSnapshot();

  api
    .get<string>(`/media/entries/${encodeURIComponent(trackId)}/lyrics`, {
      signal: controller.signal,
      responseType: 'text',
    })
    .then((response) => {
      if (requestId !== lyricRequestId || epoch !== trackEpoch) return;
      const text = typeof response.data === 'string' ? response.data : '';
      const parsed = parseLrc(text);
      lyricLines = parsed.blocks.map((block) => ({
        atMs: Math.max(0, Math.round(block.time * 1000)),
        texts: block.texts.length > 0 ? block.texts : [''],
      }));
      lyricStatus = lyricLines.length > 0 ? 'ready' : 'unavailable';
      lyricRevision += 1;
      sendSnapshot();
    })
    .catch(() => {
      if (requestId !== lyricRequestId || epoch !== trackEpoch) return;
      lyricLines = [];
      lyricStatus = 'unavailable';
      lyricRevision += 1;
      sendSnapshot();
    });
}

function syncTrack(force = false): void {
  if (!settings.enabled) return;
  const snap = getSnapshot();
  const trackId = snap.current?.id ?? null;
  if (trackId !== lastTrackId || force) {
    lastTrackId = trackId;
    trackEpoch += 1;
    lastPlaying = null;
    if (trackId) {
      loadLyricsFor(trackId, trackEpoch);
    } else {
      lyricLines = [];
      lyricStatus = 'unavailable';
      lyricRevision += 1;
      sendSnapshot();
      setDesktopBridgeStatus({ trackId: null, trackTitle: null, lyricsStatus: 'none' });
    }
    return;
  }
  // 播放/暂停变化：立即通知（不等待周期校准）
  const playing = snap.playing;
  if (lastPlaying !== null && lastPlaying !== playing) {
    sendState(playing ? 'playing' : snap.ended ? 'ended' : 'pause');
  }
  lastPlaying = playing;
}

/** 连接失败时的排查提示（把常见的浏览器限制说清楚） */
function connectionHint(): string {
  const pageHttps = typeof location !== 'undefined' && location.protocol === 'https:';
  if (pageHttps && settings.url.startsWith('ws://')) {
    return '无法建立本地 WebSocket：请确认 Rainmeter 已加载皮肤且插件在监听，浏览器询问「本地网络访问」时请允许；也请检查站点 CSP 是否允许 connect-src ws://127.0.0.1:*';
  }
  return '无法连接插件：请确认 Rainmeter 已加载我的皮肤且插件监听在 ' + settings.url;
}

function scheduleReconnect(): void {
  if (!settings.enabled || reconnectTimer != null) return;
  const delay = reconnectDelay;
  reconnectDelay = Math.min(10000, reconnectDelay * 2);
  reconnectTimer = window.setTimeout(() => {
    reconnectTimer = null;
    connect();
  }, delay);
}

function cleanupSocket(): void {
  if (reconnectTimer != null) {
    window.clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  sessionId = null;
  seq = 0;
  const socket = ws;
  ws = null;
  if (socket) {
    socket.onopen = null;
    socket.onmessage = null;
    socket.onerror = null;
    socket.onclose = null;
    try {
      socket.close();
    } catch {
      // 忽略
    }
  }
}

function stop(): void {
  cleanupSocket();
  if (stateTimer != null) {
    window.clearInterval(stateTimer);
    stateTimer = null;
  }
  lyricAbort?.abort();
  lyricAbort = null;
  setDesktopBridgeStatus({ state: 'disabled', detail: '', sessionId: null });
}

function parseIncoming(data: unknown): void {
  if (typeof data !== 'string') return;
  let message: { type?: string; sessionId?: string; code?: string };
  try {
    message = JSON.parse(data) as { type?: string; sessionId?: string; code?: string };
  } catch {
    return;
  }
  if (message.type === 'welcome' && typeof message.sessionId === 'string') {
    if (authTimer != null) {
      window.clearTimeout(authTimer);
      authTimer = null;
    }
    sessionId = message.sessionId;
    startStateTimer();
    seq = 0;
    reconnectDelay = 2000;
    setDesktopBridgeStatus({
      state: 'connected',
      detail: '',
      sessionId,
    });
    // 握手完成后重新发送完整快照（不依赖旧增量状态）
    syncTrack(true);
    sendSnapshot();
    return;
  }
  if (message.type === 'error') {
    setDesktopBridgeStatus({
      state: 'error',
      detail: `插件返回错误：${message.code ?? 'UNKNOWN'}`,
    });
  }
}

function connect(): void {
  if (!settings.enabled) return;
  if (!settings.token) {
    setDesktopBridgeStatus({ state: 'error', detail: '尚未填写连接密钥（与 Rainmeter 皮肤文件里的 Token 一致）' });
    return;
  }
  cleanupSocket();
  setDesktopBridgeStatus({ state: 'connecting', detail: '' });

  let socket: WebSocket;
  try {
    socket = new WebSocket(settings.url);
  } catch (err) {
    setDesktopBridgeStatus({
      state: 'error',
      detail: `地址无效：${err instanceof Error ? err.message : String(err)}`,
    });
    scheduleReconnect();
    return;
  }
  ws = socket;

  startStateTimer();
  socket.onopen = () => {
    if (ws !== socket) return;
    if (authTimer != null) window.clearTimeout(authTimer);
    authTimer = window.setTimeout(() => {
      authTimer = null;
      if (ws === socket && !sessionId) {
        setDesktopBridgeStatus({ state: 'error', detail: '认证超时：插件没有返回 welcome（检查皮肤 Token 与端口）' });
        socket.close();
      }
    }, 6000);
    send({
      v: 1,
      type: 'hello',
      clientId,
      pairingToken: settings.token,
      capabilities: ['lyrics', 'playbackState'],
    });
  };
  socket.onmessage = (event) => {
    if (ws !== socket) return;
    parseIncoming(event.data);
  };
  socket.onerror = () => {
    if (ws !== socket) return;
    if (getDesktopBridgeStatus().state !== 'error') {
      setDesktopBridgeStatus({ state: 'error', detail: connectionHint() });
    }
  };
  socket.onclose = (event) => {
    if (ws !== socket) return;
    if (authTimer != null) {
      window.clearTimeout(authTimer);
      authTimer = null;
    }
    ws = null;
    sessionId = null;
    const current = getDesktopBridgeStatus();
    if (current.state === 'error' && current.detail) {
      // 保留更具体的应用层错误（认证失败 / 认证超时 / 插件返回错误）
      scheduleReconnect();
      return;
    }
    setDesktopBridgeStatus({
      state: 'disconnected',
      detail: event.code ? `${connectionHint()}（close code ${event.code}）` : connectionHint(),
    });
    scheduleReconnect();
  };
}

function startStateTimer(): void {
  if (stateTimer != null) return;
  stateTimer = window.setInterval(() => {
    if (!sessionId || !settings.enabled) return;
    const snap = getSnapshot();
    // 有曲目时 500ms 校准一次真实播放位置；空闲时 2 秒发一次 ping 维持连接活性
    if (snap.current) {
      // 媒体时长刚确定（例如元数据稍后才到）：补发一次完整快照，避免歌词被裁剪后不再发送
      const durationMs = Math.round((snap.duration || 0) * 1000);
      if (durationMs > 0 && Math.abs(durationMs - lastSentDurationMs) > 1000) {
        sendSnapshot();
        return;
      }
      sendState('periodic');
    } else if (Date.now() - (getDesktopBridgeStatus().lastSentAt ?? 0) > 2000) {
      sendPing();
    }
  }, 500);
}

function applySettings(next: DesktopLyricsSettings): void {
  const changed =
    next.enabled !== settings.enabled ||
    next.url !== settings.url ||
    next.token !== settings.token;
  settings = next;
  if (!next.enabled) {
    stop();
    return;
  }
  if (changed || !ws) {
    connect();
  }
  startStateTimer();
}

const unsubscribers: (() => void)[] = [];

/** 启动桥接（幂等）：订阅本地设置与播放器状态。 */
export function startDesktopLyricsBridge(): void {
  if (started || typeof window === 'undefined') return;
  started = true;
  clientId = makeClientId();
  settings = loadDesktopLyricsSettings();

  unsubscribers.push(subscribeDesktopLyricsSettings(applySettings));
  unsubscribers.push(subscribe(() => syncTrack()));
  unsubscribers.push(
    subscribeTrackChange(() => {
      syncTrack();
    }),
  );

  applySettings(settings);
}

/** 停止桥接并释放所有监听（主要用于组件卸载/测试）。 */
export function stopDesktopLyricsBridge(): void {
  if (!started) return;
  started = false;
  for (const unsubscribe of unsubscribers.splice(0)) unsubscribe();
  stop();
}

/** 播放器状态变化时立即同步（供 subscribe 回调里直接调用） */
export function reportDesktopPlayerSync(): void {
  if (started) syncTrack();
}

/** 组件：应用根部挂载桥接（不含 UI）。 */
export function DesktopLyricsBridge(): null {
  useEffect(() => {
    startDesktopLyricsBridge();
    return () => {
      // 保留桥接直到页面卸载；StrictMode 下重复挂载不会重建连接（start 幂等）
    };
  }, []);
  return null;
}
