import { describe, expect, it, vi } from 'vitest';
import { ListRequests } from '../../../Shared/requests';

function callbacks() {
  return { success: vi.fn(), failure: vi.fn(), finish: vi.fn() };
}

describe('分页请求顺序', () => {
  it('切换筛选后，旧请求的成功和失败都不能修改新页', async () => {
    const requests = new ListRequests();
    const handlers = callbacks();
    let resolve!: (v: string) => void;
    let reject!: (e: Error) => void;
    const first = requests.run(() => new Promise<string>((done) => { resolve = done; }), handlers);
    const second = requests.run(() => new Promise<string>((_, fail) => { reject = fail; }), handlers);
    await requests.run(async () => 'new', handlers);
    reject(new Error('old'));
    resolve('old');
    await Promise.all([first, second]);
    expect(handlers.success.mock.calls).toEqual([['new']]);
    expect(handlers.failure).not.toHaveBeenCalled();
    expect(handlers.finish).toHaveBeenCalledTimes(1);
  });

  it('连续追加只读一次，失败后可重试', async () => {
    const requests = new ListRequests();
    const handlers = callbacks();
    const read = vi.fn().mockRejectedValueOnce(new Error()).mockResolvedValueOnce(2);
    await Promise.all([requests.run(read, handlers, 'append'), requests.run(read, handlers, 'append')]);
    expect(read).toHaveBeenCalledTimes(1);
    await requests.run(read, handlers, 'append');
    expect(handlers.failure).toHaveBeenCalledTimes(1);
    expect(handlers.success).toHaveBeenCalledWith(2);
  });

  it('卸载后不提交分页结果', async () => {
    const requests = new ListRequests();
    const handlers = callbacks();
    const pending = requests.run(async () => 1, handlers);
    requests.invalidate();
    await pending;
    expect(handlers.success).not.toHaveBeenCalled();
    expect(handlers.finish).not.toHaveBeenCalled();
  });
});
