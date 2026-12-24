import { describe, expect, it, vi } from 'vitest';
import { tusOptions, uploadForm, uploadIdFromUrl, waitForUpload } from '../../../Shared/upload';
import { uploadWithTus } from './upload';

const tus = vi.hoisted(() => ({ start: vi.fn(), abort: vi.fn(async () => {}) }));
vi.mock('tus-js-client', () => ({
  Upload: class {
    start = tus.start;
    abort = tus.abort;
  },
}));
vi.mock('./client', () => ({ absoluteApiUrl: (path: string) => path, refreshSession: vi.fn(), api: {} }));

const file = new File(['demo'], 'demo.FLAC');
const options = { interval: 1, timeout: 1000 };

describe('两端上传协议', () => {
  it('直传与分片类型一致，刷新后只写一次鉴权头', async () => {
    const session = {
      generation: () => 0,
      getAccessToken: () => 'a.' + btoa('{"exp":1}') + '.c',
      getRefreshToken: () => 'refresh',
    };
    const config = tusOptions(file, session, async () => 'new', 60);
    expect(config.metadata.kind_hint).toBe('audio');
    expect(uploadForm(file).get('kind_hint')).toBe(config.metadata.kind_hint);
    const setHeader = vi.fn();
    await config.onBeforeRequest({ setHeader });
    expect(setHeader.mock.calls).toEqual([['Authorization', 'Bearer new']]);
    expect(uploadIdFromUrl('/uploads/abc/?v=1')).toBe('abc');
  });

  it('暂时查不到结果后重试并返回去重信息', async () => {
    const read = vi.fn().mockRejectedValueOnce({ response: { status: 404 } })
      .mockResolvedValueOnce({ state: 'completed', file: { id: 'a' }, deduplicated: true });
    await expect(waitForUpload(read, new AbortController().signal, options))
      .resolves.toEqual({ file: { id: 'a' }, deduplicated: true });
  });

  it('鉴权失败直接返回', async () => {
    const error = { response: { status: 401 } };
    const read = vi.fn().mockRejectedValue(error);
    await expect(waitForUpload(read, new AbortController().signal, options)).rejects.toBe(error);
    expect(read).toHaveBeenCalledTimes(1);
  });

  it('取消收尾轮询时立即结束等待', async () => {
    const controller = new AbortController();
    const read = vi.fn().mockResolvedValue({ state: 'processing' });
    const result = waitForUpload(read, controller.signal, { interval: 30000, timeout: 60000 });
    await Promise.resolve();
    controller.abort();
    await expect(result).rejects.toMatchObject({ name: 'AbortError' });
    expect(read).toHaveBeenCalledTimes(1);
  });

  it('tus 尚未返回时连续取消也只终止一次，队列可结束', async () => {
    const handle = uploadWithTus(file);
    handle.abort();
    handle.abort();
    await expect(handle.promise).rejects.toMatchObject({ name: 'AbortError' });
    expect(tus.abort).toHaveBeenCalledTimes(1);
  });
});

it('旧分片请求等待刷新期间换号，不再携带新账号凭据发送', async () => {
  let generation = 1;
  const config = tusOptions(file, {
    generation: () => generation,
    getAccessToken: () => 'a.' + btoa('{"exp":1}') + '.c',
    getRefreshToken: () => 'refresh',
  }, async () => {
    generation++;
    return 'other';
  }, 60);
  const setHeader = vi.fn();
  await expect(config.onBeforeRequest({ setHeader })).rejects.toThrow('SESSION_CHANGED');
  expect(setHeader).not.toHaveBeenCalled();
});
