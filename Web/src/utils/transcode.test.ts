import { expect, it, vi } from 'vitest';
import { manifestLabel, requestTranscode } from '../../../Shared/transcode';

it('单条与批量重转使用各自权限路径，只提交一次，无需单独请求封装', async () => {
  const post = vi.fn().mockResolvedValue({ data: { queued: 3 } });
  await requestTranscode({ post }, { scope: 'entry', id: 'song/1' });
  await requestTranscode({ post }, { scope: 'admin', force: true, ids: ['a', 'b'] });
  await expect(requestTranscode({ post }, { scope: 'admin', force: true, ids: [] })).rejects.toThrow();
  expect(post.mock.calls).toEqual([
    ['/media/entries/song%2F1/transcode'],
    ['/admin/maintenance/transcode', { ids: ['a', 'b'] }, { params: { force: 1 } }],
  ]);
});

it('M3U8 状态分开处理音频和视频，不给原声、原画或旧接口添加误导提示', () => {
  const hls = { 'audio:fluent': 'v1' };
  expect(manifestLabel(hls, 'audio', 'fluent')).toBe('M3U8 已关联');
  expect(manifestLabel(hls, 'video', 'fluent')).toBe('M3U8 未关联');
  expect(manifestLabel(hls, 'audio', 'original')).toBe('');
  expect(manifestLabel(hls, 'video', 'original')).toBe('');
  expect(manifestLabel(undefined, 'audio', 'hq')).toBe('');
});
