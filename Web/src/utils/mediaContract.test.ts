import { expect, it, vi } from 'vitest';
import { formatDuration as shared } from '../../../Shared/duration';
import { DEFAULT_AUDIO_TIERS } from '../../../Shared/quality';
import { formatDuration, pickQuality, qualityLabel } from './format';
import { coverUrl } from './media';

vi.mock('../auth/token', () => ({ tokenStore: { getAccessToken: () => 'demo+token' } }));

it('封面版本号、尺寸和凭据分别编码', () => {
  const parsed = new URL(coverUrl('a/b', 'large', 42), 'https://example.invalid');
  expect(parsed.pathname).toContain('/a%2Fb/cover');
  expect(parsed.searchParams.get('access_token')).toBe('demo+token');
  expect(parsed.searchParams.get('v')).toBe('42');
  expect(parsed.searchParams.get('size')).toBe('large');
});

it('时长按完整秒显示，并保留各界面空值样式', () => {
  expect(formatDuration(59999)).toBe('0:59');
  expect(shared(59999, '—')).toBe('0:59');
  expect(shared(3600000)).toBe('1:00:00');
  expect(shared(null, '—')).toBe('—');
  expect(formatDuration(null)).toBe('--:--');
});

it('展示排序兼容原声和旧副本，默认值只包含五档', () => {
  expect(DEFAULT_AUDIO_TIERS).toEqual(['hires', 'lossless', 'hq', 'standard', 'fluent']);
  expect(pickQuality(['original', 'standard', 'hq'])).toBe('hq');
  expect(qualityLabel('lossless_ogg')).toBe('无损 Ogg');
});
