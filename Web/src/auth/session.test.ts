import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  authorize, createRefresh, createTokenStore, retryUnauthorized, type SessionRequest,
} from '../../../Shared/auth';

function storage() {
  const data = new Map<string, string>();
  return {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => data.set(key, value),
    removeItem: (key: string) => data.delete(key),
  };
}

const tokens = (id: string) => ({ access_token: id, refresh_token: id + '-refresh' });
function deferred() {
  let resolve!: (data: ReturnType<typeof tokens>) => void;
  let reject!: (reason: Error) => void;
  const promise = new Promise<ReturnType<typeof tokens>>((done, fail) => {
    resolve = done;
    reject = fail;
  });
  return { promise, resolve, reject };
}

beforeEach(() => {
  vi.stubGlobal('localStorage', storage());
  vi.stubGlobal('sessionStorage', storage());
});
afterEach(() => vi.unstubAllGlobals());

describe.each(['pmusic_web', 'pmusic_admin'])('%s 会话', (prefix) => {
  it('刷新中退出后不会恢复凭据', async () => {
    const store = createTokenStore(prefix);
    store.setTokens(tokens('A'));
    const task = deferred();
    const refresh = createRefresh(store, () => task.promise);
    const pending = refresh();
    store.clear();
    task.resolve(tokens('A2'));
    await expect(pending).rejects.toThrow('SESSION_CHANGED');
    expect(store.getAccessToken()).toBeNull();
    expect(createTokenStore(prefix).getRefreshToken()).toBeNull();
  });

  it('换号时旧任务既不能覆盖新令牌，也不能清除新任务', async () => {
    const store = createTokenStore(prefix);
    store.setTokens(tokens('A'));
    const first = deferred();
    const second = deferred();
    const post = vi.fn().mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    const refresh = createRefresh(store, post);
    const old = refresh();
    store.setTokens(tokens('B'));
    const next = refresh();
    first.resolve(tokens('A2'));
    await expect(old).rejects.toThrow('SESSION_CHANGED');
    expect(store.getAccessToken()).toBe('B');
    expect(refresh()).toBe(next);
    second.resolve(tokens('B2'));
    await expect(next).resolves.toBe('B2');
    expect(post).toHaveBeenCalledTimes(2);
    expect(createTokenStore(prefix).getRefreshToken()).toBe('B2-refresh');
  });

  it('过期请求的 401 与失败回调不会清除后续会话', async () => {
    const store = createTokenStore(prefix);
    store.setTokens(tokens('A'));
    const request: SessionRequest = { url: '/me', headers: { set: vi.fn() } };
    authorize(request, store);
    const expire = vi.fn();
    const task = deferred();
    const refresh = createRefresh(store, () => task.promise);
    const retry = retryUnauthorized(request, store, refresh, expire);
    store.setTokens(tokens('B'));
    task.reject(new Error('expired'));
    expect(await retry).toBe(false);
    expect(await retryUnauthorized(request, store, refresh, expire)).toBe(false);
    expect(expire).not.toHaveBeenCalled();
    expect(() => authorize(request, store)).toThrow('SESSION_CHANGED');
  });

  it('同一会话只重放一次，使用刷新后的凭据', async () => {
    const store = createTokenStore(prefix);
    store.setTokens(tokens('A'));
    const request = { url: '/me', headers: { set: vi.fn() } };
    const expire = vi.fn();
    const refresh = createRefresh(store, async () => tokens('A2'));
    authorize(request, store);
    expect(await retryUnauthorized(request, store, refresh, expire)).toBe(true);
    authorize(request, store);
    expect(request.headers.set).toHaveBeenLastCalledWith('Authorization', 'Bearer A2');
    expect(await retryUnauthorized(request, store, refresh, expire)).toBe(false);
    expect(expire).toHaveBeenCalledOnce();
  });
});

it('另一个标签页已换号时禁止旧刷新结果写入共享存储', async () => {
  const previous = createTokenStore('web');
  previous.setTokens(tokens('A'));
  const task = deferred();
  const pending = createRefresh(previous, () => task.promise)();
  const current = createTokenStore('web');
  current.setTokens(tokens('B'));
  task.resolve(tokens('A2'));
  await expect(pending).rejects.toThrow('SESSION_CHANGED');
  expect(previous.getRefreshToken()).toBeNull();
  previous.clear();
  expect(current.getRefreshToken()).toBe('B-refresh');
});
