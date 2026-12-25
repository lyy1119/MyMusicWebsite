import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { loadDelivery, releaseDelivery } from '../delivery';
import type { PlayerTrack } from '../types';

const mock = vi.hoisted(() => ({
  supported: true,
  destroy: vi.fn(),
  manifest: vi.fn(),
  error: (_event: string, _data: { fatal: boolean }) => {},
  setup: (_xhr: XMLHttpRequest, _url: string) => {},
}));

vi.mock('hls.js/light', () => ({
  default: class {
    static Events = { ERROR: 'error' };
    static isSupported() { return mock.supported; }
    constructor(options: { xhrSetup: typeof mock.setup }) { mock.setup = options.xhrSetup; }
    on(_name: string, callback: typeof mock.error) { mock.error = callback; }
    attachMedia() {}
    loadSource = mock.manifest;
    destroy = mock.destroy;
  },
}));
vi.mock('../../api/client', () => ({ API_BASE: '/api' }));
vi.mock('../../auth/token', () => ({ tokenStore: { getAccessToken: () => 'test-only' } }));
vi.mock('../playback', () => ({ buildSrc: (track: PlayerTrack) => '/stream/' + track.id }));

const track: PlayerTrack = {
  id: 'song', title: 'Song', artist: null, kind: 'song', durationMs: 90000,
  gain: 1, qualities: ['hq'], hls: { 'audio:hq': 'version' },
};

function fixture(paused = false) {
  const media = {
    paused, currentTime: 15, src: '', load: vi.fn(), play: vi.fn(async () => {}),
  } as unknown as HTMLMediaElement;
  const pending = { autoPlay: !paused, seekSec: null };
  return { media, pending };
}

beforeEach(() => {
  vi.stubGlobal('location', { href: 'https://example.test/play/song' });
  mock.supported = true;
  vi.clearAllMocks();
});
afterEach(() => { vi.unstubAllGlobals(); });

it('无索引或不支持 MSE 时直接走 Range', () => {
  const { media, pending } = fixture();
  loadDelivery(media, { ...track, hls: undefined }, 'audio', 'hq', pending);
  mock.supported = false;
  loadDelivery(media, track, 'audio', 'hq', pending);
  expect(media.load).toHaveBeenCalledTimes(2);
  expect(mock.manifest).not.toHaveBeenCalled();
});

it('仅向当前清单与对应媒体地址附加凭证', () => {
  const { media, pending } = fixture();
  loadDelivery(media, track, 'audio', 'hq', pending);
  const prefix = 'https://example.test/api/media/entries/song/hls/audio/hq/version/';
  expect(mock.manifest).toHaveBeenCalledWith(prefix + 'index.m3u8');
  const xhr = { open: vi.fn(), setRequestHeader: vi.fn() } as unknown as XMLHttpRequest;
  expect(() => mock.setup(xhr, 'https://elsewhere.test/media.m4s')).toThrow();
  expect(() => mock.setup(xhr, prefix + 'other')).toThrow();
  expect(xhr.open).not.toHaveBeenCalled();
  mock.setup(xhr, prefix + 'media.m4s');
  expect(xhr.setRequestHeader).toHaveBeenCalledWith('Authorization', 'Bearer test-only');
  releaseDelivery(media);
});

it.each([true, false])('致命错误仅回退一次并保留位置和暂停状态 %s', (paused) => {
  const { media, pending } = fixture(paused);
  loadDelivery(media, track, 'audio', 'hq', pending);
  mock.error('error', { fatal: false });
  expect(media.load).not.toHaveBeenCalled();
  mock.error('error', { fatal: true });
  mock.error('error', { fatal: true });
  expect(pending).toEqual({ autoPlay: !paused, seekSec: 15 });
  expect(media.load).toHaveBeenCalledTimes(1);
  expect(media.play).toHaveBeenCalledTimes(paused ? 0 : 1);
});

it('切歌后旧 HLS 会话迟到的错误不会覆盖下一首', () => {
  const { media, pending } = fixture();
  loadDelivery(media, track, 'audio', 'hq', pending);
  const stale = mock.error;
  loadDelivery(media, { ...track, id: 'next', hls: undefined }, 'audio', 'hq', pending);
  stale('error', { fatal: true });
  expect(mock.destroy).toHaveBeenCalledOnce();
  expect(media.src).toBe('/stream/next');
});
