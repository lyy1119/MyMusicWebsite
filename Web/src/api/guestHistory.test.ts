import { afterEach, expect, it, vi } from 'vitest';
import { AxiosError, type AxiosAdapter } from 'axios';
import { api } from './client';
import { tokenStore } from '../auth/token';
import { getEntry } from './entries';
import { fetchResumePositions, recordHistory, recordHistoryKeepalive } from './history';

const previous = api.defaults.adapter;
const progress = { entry_id: 'song', position_ms: 1234, duration_ms: 10000, source: 'direct' } as const;

afterEach(() => {
  api.defaults.adapter = previous;
  tokenStore.clear();
  vi.unstubAllGlobals();
});

it('游客不读续播点，也不发送普通和卸载进度请求', async () => {
  const send = vi.fn();
  api.defaults.adapter = send;
  vi.stubGlobal('fetch', send);
  expect(await fetchResumePositions()).toEqual(new Map());
  await recordHistory(progress);
  recordHistoryKeepalive(progress);
  expect(send).not.toHaveBeenCalled();
});

it('匿名 401 先返回，稍后到达的公开作品仍然有效', async () => {
  const events = new EventTarget();
  const expired = vi.fn();
  events.addEventListener('pmusic:session-expired', expired);
  vi.stubGlobal('window', events);
  const generation = tokenStore.generation();
  let release!: () => void;
  const wait = new Promise<void>((resolve) => { release = resolve; });
  const adapter: AxiosAdapter = async (config) => {
    if (config.url === '/me/history') {
      const response = { config, status: 401, statusText: 'Unauthorized', headers: {}, data: {} };
      throw new AxiosError('未登录', 'ERR_BAD_REQUEST', config, undefined, response);
    }
    await wait;
    return { config, status: 200, statusText: 'OK', headers: {}, data: { visibility: 'global' } };
  };
  api.defaults.adapter = adapter;
  const entry = getEntry('song');
  await expect(api.get('/me/history')).rejects.toMatchObject({ response: { status: 401 } });
  release();
  await expect(entry).resolves.toMatchObject({ visibility: 'global' });
  expect(tokenStore.generation()).toBe(generation);
  expect(expired).not.toHaveBeenCalled();
});

it('已登录用户仍可续播和上报进度', async () => {
  tokenStore.setTokens({ access_token: 'mock', refresh_token: 'mock-refresh' });
  const send = vi.fn(async (config) => ({
    config, status: 200, statusText: 'OK', headers: {}, data: { items: [progress] },
  }));
  api.defaults.adapter = send;
  const keepalive = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal('fetch', keepalive);
  expect((await fetchResumePositions()).get('song')).toBe(1234);
  await recordHistory(progress);
  recordHistoryKeepalive(progress);
  expect(send).toHaveBeenCalledTimes(2);
  expect(keepalive).toHaveBeenCalledOnce();
});
