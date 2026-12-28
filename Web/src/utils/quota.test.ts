import { describe, expect, it } from 'vitest';
import { canUploadWithinQuota } from './quota';

describe('上传配额判定', () => {
  it('无限制（-1）可上传', () => {
    expect(canUploadWithinQuota(-1, 0)).toBe(true);
    expect(canUploadWithinQuota(-1, 999999)).toBe(true);
  });

  it('配额为 0 时只能收听', () => {
    expect(canUploadWithinQuota(0, 0)).toBe(false);
  });

  it('未用尽可上传，已用尽不能上传', () => {
    expect(canUploadWithinQuota(100, 99)).toBe(true);
    expect(canUploadWithinQuota(100, 100)).toBe(false);
    expect(canUploadWithinQuota(100, 120)).toBe(false);
  });
});
