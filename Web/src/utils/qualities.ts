/**
 * 画质（音质/清晰度）相关纯逻辑：选项生成、白名单判定、标签。
 * 抽成独立模块是为了能被单元测试直接引用（player.ts 会创建 Audio 元素，node 里跑不了）。
 */

import type { MediaEntry, User } from '../api/types';

export type QualityKind = 'audio' | 'video';

/** 音频档位（从高到低） */
export const AUDIO_QUALITY_ORDER = [
  'hires',
  'lossless',
  'lossless_ogg',
  'hq',
  'standard',
  'fluent',
  'original',
] as const;
export const DEFAULT_AUDIO_TIERS = AUDIO_QUALITY_ORDER.filter(
  (q) => q !== 'original' && q !== 'lossless_ogg',
);

export function normalizeAudioPreference(q: string): string {
  if (q === 'lossless_ogg') return 'lossless';
  return DEFAULT_AUDIO_TIERS.find((tier) => tier === q) ?? 'hq';
}

/** 视频档位（从高到低） */
export const VIDEO_QUALITY_ORDER = ['high', 'medium', 'fluent', 'original'] as const;

export const AUDIO_QUALITY_LABELS: Record<string, string> = {
  hires: 'Hi-Res',
  lossless: '无损',
  lossless_ogg: '无损 Ogg',
  hq: '高品质 320k',
  standard: '标准 192k',
  fluent: '流畅 98k',
  original: '原声',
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
  standard: '标准',
  fluent: '流畅',
  original: '原声',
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

/** 生成播放页的音质菜单项（含末尾的「原声」档，可手动选） */
export function audioQualityOptions(track: QualitySource): QualityOption[] {
  return AUDIO_QUALITY_ORDER.filter(
    (q) => track.qualities.includes(q) && isQualityAllowed(track.allowedQualities, 'audio', q),
  ).map((q) => ({ value: q as string | null, label: AUDIO_MENU_LABELS[q] ?? q }));
}

/**
 * 该曲目实际可用的音质档位（按从高到低排序，已应用上传者的白名单）。
 * 「原声」(original) 不参与默认音质判断：默认选档与回退都排除它（手动选择仍走菜单）。
 */
export function availableAudioQualities(track: QualitySource): string[] {
  return filterQualities(
    AUDIO_QUALITY_ORDER.filter((q) => q !== 'original' && track.qualities.includes(q)),
    track.allowedQualities,
    'audio',
  );
}

/** 该曲目实际可用的清晰度档位（按从高到低排序，已应用白名单） */
export function availableVideoQualities(track: QualitySource): string[] {
  const list: string[] = [];
  if (track.hasWebVideo) list.push('high');
  if (track.hasWebVideo720) list.push('medium');
  if (track.hasWebVideoLow) list.push('fluent');
  if (track.hasOriginalVideo) list.push('original');
  return filterQualities(list, track.allowedQualities, 'video');
}

/**
 * 按用户偏好选默认档位：偏好档位存在就用它，否则取可用里最高的一档。
 * 可用列表为空（元数据未就绪）时返回偏好值本身。
 */
export function pickDefaultQuality(
  available: readonly string[],
  preferred: string,
): string {
  if (available.includes(preferred)) return preferred;
  return available.length > 0 ? available[0] : preferred;
}

/** 下载白名单按媒体类型区分。所有者与管理员仍由服务端核实身份。 */
export function availableDownloads(
  entry: Pick<MediaEntry, 'downloadable' | 'download_options' | 'allowed_qualities' | 'owner_id'>,
  user: User | null,
) {
  const owner = user && (user.role === 'admin' || user.id === entry.owner_id);
  const options = entry.download_options ?? [];
  if (owner) return options;
  if (!entry.downloadable) return [];
  return options.filter(({ kind, quality }) => isQualityAllowed(entry.allowed_qualities, kind, quality));
}
