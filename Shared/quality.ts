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

export type Quality = typeof AUDIO_QUALITY_ORDER[number];
export type AudioTier = typeof DEFAULT_AUDIO_TIERS[number];

export const AUDIO_MENU_LABELS: Record<Quality, string> = {
  hires: 'Hi-Res',
  lossless: '无损',
  lossless_ogg: '无损 Ogg',
  hq: '高品质',
  standard: '标准',
  fluent: '流畅',
  original: '原声',
};
