import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { MediaEntry, MediaEntrySummary } from '../../api/types';
import { appendQueueItem, toPlayQueue, toQueueItem } from '../queue';
import { playerTrackFromEntry } from '../metadata';

const getEntry = vi.hoisted(() => vi.fn<(id: string) => Promise<MediaEntry>>());
vi.mock('../../api/client', () => ({ mediaUrl: (path: string) => path }));
vi.mock('../../api/entries', () => ({ getEntry }));
vi.mock('../../api/history', () => ({ recordHistory: async () => {}, recordHistoryKeepalive: () => {} }));

const song = (id: string, gain = 0.25) => ({
  id, gain, kind: 'song', title: id, artist: 'artist', album: 'album',
  duration_ms: 10000, cover_url: null, qualities: ['hq', 'standard'],
  allowed_qualities: { audio: ['standard'] },
} as MediaEntrySummary);
const legacy = { id: 'old', title: 'old', kind: 'song' as const, artist: null, duration_ms: 10000, cover_url: null };

it('仅 Stream 时新队列不使用 HLS，保留作品关联，兼容旧服务端', () => {
  const hls = { 'audio:standard': 'version' };
  const entry = { ...song('mode'), hls, hls_enabled: false };
  expect(toQueueItem(entry).track?.hls).toBeUndefined();
  expect(entry.hls).toEqual(hls);
  expect(playerTrackFromEntry({ ...entry, hls_enabled: true }).hls).toEqual(hls);
  expect(playerTrackFromEntry({ ...song('legacy'), hls }).hls).toEqual(hls);
});

it('列表、追加队列和详情共用同一份播放参数，包括 MV 档位', () => {
  const mv = { ...song('mv'), kind: 'mv' as const, has_web_video_720: true, has_web_video_low: true,
    has_original_video: true, original_video_label: '4K' };
  const track = playerTrackFromEntry(mv);
  expect(track).toMatchObject({ gain: 0.25, album: 'album', hasWebVideo720: true,
    hasWebVideoLow: true, hasOriginalVideo: true, originalVideoLabel: '4K' });
  expect(toPlayQueue([mv])[0].track).toEqual(track);
  expect(appendQueueItem([], mv)?.[0].track).toEqual(track);
  expect(toQueueItem(legacy).track).toBeUndefined();
});

it.each([0, -1, NaN, Infinity])('非法增益 %s 回退到 1', gain => {
  expect(playerTrackFromEntry(song('a', gain)).gain).toBe(1);
});

class Media extends EventTarget {
  currentTime = 0;
  duration = 10;
  paused = true;
  setAttribute() {}
  removeAttribute() {}
  load = vi.fn();
  play = vi.fn(async () => { this.paused = false; this.dispatchEvent(new Event('play')); });
  pause() { this.paused = true; }
}

describe('播放器调度与音频图', () => {
  let audio: Media;
  let gain: { value: number };
  let storage: Map<string, string>;
  const key = 'pmusic_playback_session_v1';
  beforeEach(() => {
    vi.resetModules();
    getEntry.mockReset();
    storage = new Map();
    vi.stubGlobal('sessionStorage', {
      getItem: (k: string) => storage.get(k),
      setItem: (k: string, value: string) => storage.set(k, value),
    });
    audio = new Media();
    gain = { value: 1 };
    vi.stubGlobal('Audio', class { constructor() { return audio; } });
    vi.stubGlobal('document', { createElement: () => new Media(), addEventListener: vi.fn() });
    vi.stubGlobal('window', {
      addEventListener: vi.fn(), setInterval: vi.fn(),
      AudioContext: class {
        createGain() { return { gain, connect: vi.fn() }; }
        createMediaElementSource() { return { connect: vi.fn() }; }
      },
    });
    vi.stubGlobal('navigator', {});
  });
  afterEach(() => vi.unstubAllGlobals());

  it('直接播放、自动切歌、上一首和移除当前项都同步应用各自增益', async () => {
    const p = await import('../index');
    const entries = [song('a'), song('b', 1.5)];
    p.setQueue(toPlayQueue(entries), 0);
    p.playTrack(entries[0]);
    expect(audio.play).toHaveBeenCalledOnce();
    expect(gain.value).toBe(0.25);
    expect(p.getSnapshot().quality).toBe('standard');
    audio.currentTime = 10;
    audio.dispatchEvent(new Event('ended'));
    expect(gain.value).toBe(1.5);
    p.previous();
    expect(gain.value).toBe(0.25);
    p.removeFromQueue(0);
    expect(gain.value).toBe(1.5);
    expect(getEntry).not.toHaveBeenCalled();
  });

  it('同 ID 新参数不重载，暂停切档不自行起播', async () => {
    const p = await import('../index');
    p.setQueue(toPlayQueue([song('a')]), 0);
    p.goToIndex(0);
    p.refreshCurrentTrack(song('a', 0.8));
    expect(audio.load).toHaveBeenCalledOnce();
    expect(gain.value).toBe(0.8);
    p.pause();
    p.setQuality('hq');
    audio.dispatchEvent(new Event('loadedmetadata'));
    expect(audio.paused).toBe(true);
    p.setQueue(toPlayQueue([song('a', 0.7)]), 0);
    p.goToIndex(0);
    expect(gain.value).toBe(0.7);
  });

  it('旧版暂停会话补齐参数并恢复位置', async () => {
    storage.set(key, JSON.stringify({ current: legacy, queue: [legacy], index: 0, position: 4, playing: false }));
    getEntry.mockResolvedValue(song('old') as MediaEntry);
    const p = await import('../index');
    await vi.waitFor(() => expect(p.getSnapshot().current?.id).toBe('old'));
    audio.dispatchEvent(new Event('loadedmetadata'));
    expect(audio.currentTime).toBe(4);
    expect(audio.paused).toBe(true);
    expect(gain.value).toBe(0.25);
  });

  it('单曲播放 / 列表播放到末尾置 ended，拖动或重新起播后复位', async () => {
    const p = await import('../index');
    const entries = [song('a'), song('b')];
    p.setQueue(toPlayQueue(entries), 0);
    p.playTrack(entries[0]);
    p.setRepeatMode('single');
    audio.currentTime = 10;
    audio.dispatchEvent(new Event('ended'));
    expect(p.getSnapshot()).toMatchObject({ playing: false, ended: true, currentSec: 0 });
    expect(p.getSnapshot().current?.id).toBe('a');

    p.seek(3);
    expect(p.getSnapshot()).toMatchObject({ ended: false, currentSec: 3 });

    p.setQueue(toPlayQueue([entries[1]]), 0);
    p.goToIndex(0);
    p.setRepeatMode('sequential');
    audio.currentTime = 10;
    audio.dispatchEvent(new Event('ended'));
    expect(p.getSnapshot()).toMatchObject({ playing: false, ended: true, currentSec: 0 });

    p.playTrack(entries[0]);
    expect(p.getSnapshot()).toMatchObject({ ended: false, current: { id: 'a' } });
  });

  it.each(['next', 'pause', 'resetForAccountSwitch'] as const)('延迟详情不能覆盖 %s', async action => {
    const p = await import('../index');
    let resolve!: (entry: MediaEntry) => void;
    getEntry.mockReturnValue(new Promise(done => { resolve = done; }));
    p.setQueue(toPlayQueue([song('a'), legacy, song('c')]), 0);
    p.goToIndex(0);
    p.next();
    p[action]();
    resolve(song('old') as MediaEntry);
    await Promise.resolve();
    expect(p.getSnapshot().current?.id).toBe(action === 'next' ? 'c' : action === 'pause' ? 'a' : undefined);
  });
});
