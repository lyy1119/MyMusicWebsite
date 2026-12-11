import { describe, expect, it } from 'vitest';
import {
  audioQualityOptions,
  filterQualities,
  isQualityAllowed,
  videoQualityOptions,
  type QualitySource,
} from './qualities';

const audioTrack = (allowed?: QualitySource['allowedQualities']): QualitySource => ({
  qualities: ['hires', 'lossless', 'lossless_ogg', 'hq', 'fluent'],
  allowedQualities: allowed,
});

const videoTrack = (allowed?: QualitySource['allowedQualities']): QualitySource => ({
  qualities: [],
  hasWebVideo: true,
  hasWebVideo720: true,
  hasWebVideoLow: true,
  hasOriginalVideo: true,
  originalVideoLabel: '1080p',
  allowedQualities: allowed,
});

describe('isQualityAllowed', () => {
  it('未设置白名单时全部允许', () => {
    expect(isQualityAllowed(null, 'audio', 'hires')).toBe(true);
    expect(isQualityAllowed(undefined, 'video', 'original')).toBe(true);
  });

  it('未列出的类型视为不限制', () => {
    expect(isQualityAllowed({ audio: ['hq'] }, 'video', 'original')).toBe(true);
  });

  it('列出的类型只允许命中的档位', () => {
    const allowed = { audio: ['hq', 'fluent'] };
    expect(isQualityAllowed(allowed, 'audio', 'hq')).toBe(true);
    expect(isQualityAllowed(allowed, 'audio', 'hires')).toBe(false);
  });

  it('空数组表示该类型全部禁止', () => {
    expect(isQualityAllowed({ audio: [] }, 'audio', 'hq')).toBe(false);
  });
});

describe('filterQualities', () => {
  it('保持原顺序并过滤被关闭的档位', () => {
    expect(filterQualities(['hires', 'lossless', 'hq'], { audio: ['hq'] }, 'audio')).toEqual(['hq']);
  });
});

describe('audioQualityOptions', () => {
  it('不限制时列出全部档位并以「自动」结尾', () => {
    const values = audioQualityOptions(audioTrack()).map((o) => o.value);
    expect(values).toEqual(['hires', 'lossless', 'lossless_ogg', 'hq', 'fluent', null]);
  });

  it('被关闭的档位不出现在菜单里', () => {
    const options = audioQualityOptions(audioTrack({ audio: ['hq', 'fluent'] }));
    expect(options.map((o) => o.value)).toEqual(['hq', 'fluent', null]);
  });

  it('「自动」始终保留（后端会在允许范围内兜底）', () => {
    const options = audioQualityOptions(audioTrack({ audio: ['fluent'] }));
    expect(options[options.length - 1]).toEqual({ value: null, label: '自动' });
  });
});

describe('videoQualityOptions', () => {
  it('不限制时列出四档', () => {
    const options = videoQualityOptions(videoTrack());
    expect(options.map((o) => o.value)).toEqual(['fluent', 'medium', 'high', 'original']);
  });

  it('被关闭的清晰度不出现', () => {
    const options = videoQualityOptions(videoTrack({ video: ['fluent'] }));
    expect(options.map((o) => o.value)).toEqual(['fluent']);
  });

  it('原画被关闭时连同原始分辨率标签一起隐藏', () => {
    const options = videoQualityOptions(videoTrack({ video: ['fluent', 'medium', 'high'] }));
    expect(options.some((o) => o.value === 'original')).toBe(false);
  });

  it('没有视频档位时返回空数组', () => {
    expect(videoQualityOptions({ qualities: [] })).toEqual([]);
  });
});
