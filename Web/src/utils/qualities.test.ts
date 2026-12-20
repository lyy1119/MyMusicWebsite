import { describe, expect, it } from 'vitest';
import {
  audioQualityOptions,
  availableAudioQualities,
  availableVideoQualities,
  filterQualities,
  isQualityAllowed,
  pickDefaultQuality,
  videoQualityOptions,
  type QualitySource,
} from './qualities';

const audioTrack = (allowed?: QualitySource['allowedQualities']): QualitySource => ({
  qualities: ['hires', 'lossless', 'lossless_ogg', 'hq', 'standard', 'fluent'],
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
  it('不限制时列出全部档位，且不再有「自动」', () => {
    const values = audioQualityOptions(audioTrack()).map((o) => o.value);
    expect(values).toEqual(['hires', 'lossless', 'lossless_ogg', 'hq', 'standard', 'fluent']);
  });

  it('被关闭的档位不出现在菜单里', () => {
    const options = audioQualityOptions(audioTrack({ audio: ['hq', 'fluent'] }));
    expect(options.map((o) => o.value)).toEqual(['hq', 'fluent']);
  });

  it('只剩低档位时不再补「自动」', () => {
    const options = audioQualityOptions(audioTrack({ audio: ['fluent'] }));
    expect(options).toEqual([{ value: 'fluent', label: '流畅' }]);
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

describe('默认码率选择', () => {
  it('默认档位存在时直接用它（不会因为更高档而改选）', () => {
    expect(pickDefaultQuality(['hires', 'lossless', 'hq', 'fluent'], 'hq')).toBe('hq');
    expect(pickDefaultQuality(['medium', 'fluent'], 'fluent')).toBe('fluent');
  });

  it('默认档位不存在时取可用里最高的一档', () => {
    // 用户偏好无损，但作品只有 高品质/流畅 → 取最高（hq）
    expect(pickDefaultQuality(['hq', 'fluent'], 'lossless')).toBe('hq');
    // 用户偏好 1080p，但 MV 只有 720p/480p → 取最高（medium）
    expect(pickDefaultQuality(['medium', 'fluent'], 'high')).toBe('medium');
  });

  it('可用列表为空时返回偏好值本身', () => {
    expect(pickDefaultQuality([], 'high')).toBe('high');
  });

  it('availableAudioQualities 会应用白名单且从高到低', () => {
    expect(availableAudioQualities(audioTrack())).toEqual([
      'hires', 'lossless', 'lossless_ogg', 'hq', 'standard', 'fluent',
    ]);
    expect(availableAudioQualities(audioTrack({ audio: ['hq'] }))).toEqual(['hq']);
  });

  it('availableVideoQualities 从高到低并处理缺失档位', () => {
    expect(availableVideoQualities(videoTrack())).toEqual(['high', 'medium', 'fluent', 'original']);
    expect(availableVideoQualities(videoTrack({ video: ['medium', 'fluent'] }))).toEqual([
      'medium', 'fluent',
    ]);
  });
});

describe('原声档位', () => {
  it('原声档位不出现在默认选档（available）里，但仍出现在菜单里并带（原声）后缀', () => {
    const track: QualitySource = {
      qualities: ['hq', 'standard', 'fluent'],
      originalAudioQuality: 'hq',
    };
    expect(availableAudioQualities(track)).toEqual(['standard', 'fluent']);
    const labels = audioQualityOptions(track).map((o) => o.label);
    expect(labels).toEqual(['高品质（原声）', '标准', '流畅']);
  });

  it('原声不出现在默认选档时，默认档位回退到可用最高档', () => {
    const track: QualitySource = { qualities: ['hq', 'standard', 'fluent'], originalAudioQuality: 'hq' };
    // 用户默认 hq，但 hq 是原声，不参与默认选档 → 取可用最高（standard）
    expect(pickDefaultQuality(availableAudioQualities(track), 'hq')).toBe('standard');
  });
});
