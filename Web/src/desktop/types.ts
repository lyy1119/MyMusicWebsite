/** 桌面歌词（Rainmeter）相关类型：本地设置 + 连接状态 + 与插件的消息协议。 */

export interface DesktopLyricsSettings {
  /** 是否启用桌面歌词桥接 */
  enabled: boolean;
  /** 插件 WebSocket 地址（Rainmeter 插件默认监听 ws://127.0.0.1:18765/ws） */
  url: string;
  /** 连接密钥（配对令牌）：与 Rainmeter 皮肤文件里的 Token 一致 */
  token: string;
}

export const DESKTOP_LYRICS_DEFAULTS: DesktopLyricsSettings = {
  enabled: false,
  url: 'ws://127.0.0.1:18765/ws',
  token: '',
};

export type DesktopBridgeState =
  | 'disabled'
  | 'connecting'
  | 'connected'
  | 'disconnected'
  | 'error';

export interface DesktopBridgeStatus {
  state: DesktopBridgeState;
  /** 最近一次错误/提示 */
  detail: string;
  sessionId: string | null;
  /** 最近一次成功发送消息的时间 */
  lastSentAt: number | null;
  trackId: string | null;
  trackTitle: string | null;
  lyricsStatus: 'none' | 'loading' | 'ready' | 'unavailable' | 'error';
}

/* ------------------------------ 与插件的消息协议 ------------------------------ */

export type DesktopPlaybackState = 'idle' | 'playing' | 'paused' | 'buffering' | 'seeking' | 'ended';

export interface DesktopLyricLine {
  atMs: number;
  texts: string[];
}

export interface DesktopPlayback {
  state: DesktopPlaybackState;
  positionMs: number;
  durationMs: number;
  rate: number;
}

export interface DesktopHelloMessage {
  v: 1;
  type: 'hello';
  clientId: string;
  pairingToken: string;
  capabilities: string[];
}

export interface DesktopSnapshotMessage {
  v: 1;
  type: 'snapshot';
  sessionId: string;
  seq: number;
  trackEpoch: number;
  track: { id: string; title: string; artist: string; album: string };
  lyrics: {
    revision: number;
    status: 'loading' | 'ready' | 'unavailable' | 'error';
    lines: DesktopLyricLine[];
  };
  playback: DesktopPlayback;
}

export interface DesktopStateMessage {
  v: 1;
  type: 'state';
  sessionId: string;
  seq: number;
  trackEpoch: number;
  trackId: string;
  playback: DesktopPlayback;
  reason: string;
}

export interface DesktopWelcomeMessage {
  v: 1;
  type: 'welcome';
  sessionId: string;
}

export interface DesktopAckMessage {
  v: 1;
  type: 'ack';
  seq: number;
}

export interface DesktopErrorMessage {
  v: 1;
  type: 'error';
  code: string;
}

export type DesktopIncomingMessage =
  | DesktopWelcomeMessage
  | DesktopAckMessage
  | DesktopErrorMessage;
