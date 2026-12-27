import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DesktopSnapshotMessage, DesktopStateMessage } from './types';

const host = vi.hoisted(() => ({
  snapshot: null as unknown,
  listeners: new Set<() => void>(),
  reachLyrics: vi.fn(),
}));

vi.mock('../player', () => ({
  getSnapshot: () => host.snapshot,
  subscribe: (listener: () => void) => {
    host.listeners.add(listener);
    return () => host.listeners.delete(listener);
  },
  subscribeTrackChange: () => () => undefined,
  getCurrentTime: () => (host.snapshot as { currentSec: number }).currentSec,
}));
vi.mock('../api/client', () => ({ api: { get: host.reachLyrics } }));

class FakeSocket {
  static OPEN = 1;
  static instances: FakeSocket[] = [];
  readyState = 1;
  sent: unknown[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((event: { data: string }) => void) | null = null;
  onerror: (() => void) | null = null;
  onclose: ((event: { code: number }) => void) | null = null;
  constructor(public url: string) {
    FakeSocket.instances.push(this);
  }
  send(data: string) {
    this.sent.push(JSON.parse(data));
  }
  close() {
    this.readyState = 3;
  }
}

const track = (id: string) => ({ id, title: id, artist: null, album: null });
const snap = (patch: Record<string, unknown> = {}) => ({
  current: track('a'),
  playing: true,
  ended: false,
  duration: 100,
  currentSec: 0,
  ...patch,
});
const last = <T,>(socket: FakeSocket): T => socket.sent[socket.sent.length - 1] as T;

describe('桌面歌词桥接', () => {
  let intervals: (() => void)[];

  beforeEach(() => {
    vi.resetModules();
    FakeSocket.instances = [];
    host.listeners.clear();
    host.reachLyrics.mockReset();
    host.snapshot = snap();
    intervals = [];
    const storage = new Map<string, string>([
      ['pmusic_desktop_lyrics_v1', JSON.stringify({ enabled: true, url: 'ws://127.0.0.1:18765/ws', token: 'secret' })],
    ]);
    vi.stubGlobal('localStorage', {
      getItem: (key: string) => storage.get(key) ?? null,
      setItem: (key: string, value: string) => storage.set(key, value),
    });
    vi.stubGlobal('WebSocket', FakeSocket);
    vi.stubGlobal('window', {
      addEventListener: vi.fn(),
      setTimeout: vi.fn(() => 1),
      clearTimeout: vi.fn(),
      setInterval: (callback: () => void) => {
        intervals.push(callback);
        return intervals.length;
      },
      clearInterval: vi.fn(),
    });
    vi.stubGlobal('location', { protocol: 'http:' });
  });

  afterEach(async () => {
    const bridge = await import('./bridge');
    bridge.stopDesktopLyricsBridge();
    vi.unstubAllGlobals();
  });

  async function connect() {
    const bridge = await import('./bridge');
    bridge.startDesktopLyricsBridge();
    const socket = FakeSocket.instances[0];
    socket.onopen?.();
    socket.onmessage?.({ data: JSON.stringify({ type: 'welcome', sessionId: 's1' }) });
    return { bridge, socket };
  }

  it('单曲 / 列表播放结束时发送 ended 状态，插件显示占位文字', async () => {
    host.reachLyrics.mockResolvedValue({ data: '[00:01.00]第一句\n[00:05.00]第二句' });
    const { socket } = await connect();
    await vi.waitFor(() => expect(last<DesktopSnapshotMessage>(socket).lyrics.status).toBe('ready'));

    // 先同步一次播放中的状态（welcome 后首次变化不立即发 state，由周期消息补上）
    for (const listener of host.listeners) listener();
    host.snapshot = snap({ playing: false, ended: true, currentSec: 0 });
    for (const listener of host.listeners) listener();
    const state = last<DesktopStateMessage>(socket);
    expect(state.type).toBe('state');
    expect(state.playback.state).toBe('ended');
    expect(state.reason).toBe('ended');

    for (const tick of intervals) tick();
    expect(last<DesktopStateMessage>(socket).playback.state).toBe('ended');
  });

  it('切歌 loading 时保留上一首的歌词，确认不可用后才清空', async () => {
    host.reachLyrics.mockResolvedValue({ data: '[00:01.00]A 的第一句\n[00:05.00]A 的第二句' });
    const { socket } = await connect();
    await vi.waitFor(() => expect(last<DesktopSnapshotMessage>(socket).lyrics.status).toBe('ready'));

    host.reachLyrics.mockResolvedValue({ data: '' });
    host.snapshot = snap({ current: track('b') });
    for (const listener of host.listeners) listener();
    const loading = last<DesktopSnapshotMessage>(socket);
    expect(loading.lyrics.status).toBe('loading');
    expect(loading.lyrics.lines.map(line => line.atMs)).toEqual([1000, 5000]);

    await vi.waitFor(() => expect(last<DesktopSnapshotMessage>(socket).lyrics.status).toBe('unavailable'));
    expect(last<DesktopSnapshotMessage>(socket).lyrics.lines).toEqual([]);
  });
});
