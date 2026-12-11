/**
 * 画质（音质/清晰度）相关纯逻辑：选项生成、白名单判定、标签。
 * 抽成独立模块是为了能被单元测试直接引用（player.ts 会创建 Audio 元素，node 里跑不了）。
 */

export type QualityKind = 'audio' | 'video';

/** 音频档位（从高到低） */
export const AUDIO_QUALITY_ORDER = ['hires', 'lossless', 'lossless_ogg', 'hq', 'fluent'] as const;
/** 视频档位（从高到低） */
export const VIDEO_QUALITY_ORDER = ['high', 'medium', 'fluent', 'original'] as const;

export const AUDIO_QUALITY_LABELS: Record<string, string> = {
  hires: 'Hi-Res',
  lossless: '无损',
  lossless_ogg: '无损 Ogg',
  hq: '高品质 320k',
  fluent: '流畅 128k',
};

export const VIDEO_QUALITY_LABELS: Record<string, string> = {
  high: '高清 1080p',
  medium: '标清 720p',
  fluent: '流畅 480p',
  original: '原画',
};

/** 播放页菜单里用的短标签（与详情页略有差别：不带码率后缀） */
export const VIDEO_MENU_LABELS: Record<string, string> = {
  fluent: '流畅 480p',
  medium: '标清 720p',
  high: '高清 1080p',
};

export const AUDIO_MENU_LABELS: Record<string, string> = {
  hires: 'Hi-Res',
  lossless: '无损',
  lossless_ogg: '无损 Ogg',
  hq: '高品质',
  fluent: '流畅',
};

/** 上传者设置的白名单；null/undefined 表示不限制 */
export interface AllowedQualitiesInput {
  audio?: string[];
  video?: string[];
}

/**
 * 判断某档位是否被允许。
 * 规则与后端一致：整体为 null ⇒ 允许；某类型未列出 ⇒ 该类型允许；列出则必须命中。
 */
export function isQualityAllowed(
  allowed: AllowedQualitiesInput | null | undefined,
  kind: QualityKind,
  quality: string,
): boolean {
  if (!allowed) return true;
  const list = allowed[kind];
  if (!list) return true;
  return list.includes(quality);
}

/** 某类型下可选档位（过滤掉不存在的与被关闭的）；保持传入顺序 */
export function filterQualities(
  available: readonly string[],
  allowed: AllowedQualitiesInput | null | undefined,
  kind: QualityKind,
): string[] {
  return available.filter((quality) => isQualityAllowed(allowed, kind, quality));
}

export interface QualityOption {
  value: string | null;
  label: string;
}

/** 曲目上决定「有哪些档位」的字段子集（便于测试与复用） */
export interface QualitySource {
  qualities: readonly string[];
  hasWebVideo?: boolean;
  hasWebVideo720?: boolean;
  hasWebVideoLow?: boolean;
  hasOriginalVideo?: boolean;
  originalVideoLabel?: string | null;
  allowedQualities?: AllowedQualitiesInput | null;
}

/** 生成播放页的清晰度菜单项（视频） */
export function videoQualityOptions(track: QualitySource): QualityOption[] {
  const options: QualityOption[] = [];
  if (track.hasWebVideoLow && isQualityAllowed(track.allowedQualities, 'video', 'fluent')) {
    options.push({ value: 'fluent', label: VIDEO_MENU_LABELS.fluent });
  }
  if (track.hasWebVideo720 && isQualityAllowed(track.allowedQualities, 'video', 'medium')) {
    options.push({ value: 'medium', label: VIDEO_MENU_LABELS.medium });
  }
  if (track.hasWebVideo && isQualityAllowed(track.allowedQualities, 'video', 'high')) {
    options.push({ value: 'high', label: VIDEO_MENU_LABELS.high });
  }
  if (track.hasOriginalVideo && isQualityAllowed(track.allowedQualities, 'video', 'original')) {
    const label = track.originalVideoLabel ? `原画 ${track.originalVideoLabel}` : '原画';
    options.push({ value: 'original', label });
  }
  return options;
}

/** 生成播放页的音质菜单项（含末尾的「自动」） */
export function audioQualityOptions(track: QualitySource): QualityOption[] {
  const options = AUDIO_QUALITY_ORDER.filter(
    (q) => track.qualities.includes(q) && isQualityAllowed(track.allowedQualities, 'audio', q),
  ).map((q) => ({ value: q as string | null, label: AUDIO_MENU_LABELS[q] ?? q }));
  options.push({ value: null, label: '自动' });
  return options;
}
