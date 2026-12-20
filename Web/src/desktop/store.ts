import {
  DESKTOP_LYRICS_DEFAULTS,
  LEGACY_WS_URL,
  type DesktopBridgeStatus,
  type DesktopLyricsSettings,
} from './types';

/**
 * 桌面歌词设置与状态：
 * - 设置**只保存在浏览器本地**（localStorage），不会写入服务器偏好；
 * - 连接密钥与 Rainmeter 皮肤文件里的 Token 保持一致（皮肤文件为准，网页只是本地填入）。
 */
const SETTINGS_KEY = 'pmusic_desktop_lyrics_v1';

function normalizeSettings(raw: unknown): DesktopLyricsSettings {
  const value = (raw ?? {}) as Partial<DesktopLyricsSettings>;
  // 旧版本默认是 ws://127.0.0.1:18765/ws：HTTPS 站点常被浏览器拦截，自动改用本机 TLS 代理的 wss
  let url =
    typeof value.url === 'string' && value.url.trim()
      ? value.url.trim()
      : DESKTOP_LYRICS_DEFAULTS.url;
  if (url === LEGACY_WS_URL) url = DESKTOP_LYRICS_DEFAULTS.url;
  return {
    enabled: value.enabled === true,
    url,
    token: typeof value.token === 'string' ? value.token.trim() : '',
  };
}

export function loadDesktopLyricsSettings(): DesktopLyricsSettings {
  try {
    const raw = localStorage.getItem(SETTINGS_KEY);
    if (!raw) return { ...DESKTOP_LYRICS_DEFAULTS };
    return normalizeSettings(JSON.parse(raw));
  } catch {
    return { ...DESKTOP_LYRICS_DEFAULTS };
  }
}

const settingsListeners = new Set<(settings: DesktopLyricsSettings) => void>();

export function saveDesktopLyricsSettings(patch: Partial<DesktopLyricsSettings>): void {
  const next = normalizeSettings({ ...loadDesktopLyricsSettings(), ...patch });
  try {
    localStorage.setItem(SETTINGS_KEY, JSON.stringify(next));
  } catch {
    // 隐私模式下忽略：设置只在本次会话有效
  }
  for (const listener of settingsListeners) listener(next);
}

export function subscribeDesktopLyricsSettings(
  listener: (settings: DesktopLyricsSettings) => void,
): () => void {
  settingsListeners.add(listener);
  return () => {
    settingsListeners.delete(listener);
  };
}

/** 浏览器跨标签页同步（另一标签页改了设置） */
if (typeof window !== 'undefined') {
  window.addEventListener('storage', (event) => {
    if (event.key !== SETTINGS_KEY) return;
    const next = loadDesktopLyricsSettings();
    for (const listener of settingsListeners) listener(next);
  });
}

/* ------------------------------ 连接状态 ------------------------------ */

const initialStatus: DesktopBridgeStatus = {
  state: 'disabled',
  detail: '',
  sessionId: null,
  lastSentAt: null,
  trackId: null,
  trackTitle: null,
  lyricsStatus: 'none',
};

let status: DesktopBridgeStatus = { ...initialStatus };
const statusListeners = new Set<() => void>();

export function getDesktopBridgeStatus(): DesktopBridgeStatus {
  return status;
}

export function setDesktopBridgeStatus(patch: Partial<DesktopBridgeStatus>): void {
  status = { ...status, ...patch };
  for (const listener of statusListeners) listener();
}

export function subscribeDesktopBridgeStatus(listener: () => void): () => void {
  statusListeners.add(listener);
  return () => {
    statusListeners.delete(listener);
  };
}
