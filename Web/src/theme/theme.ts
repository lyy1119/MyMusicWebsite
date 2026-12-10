import type { ColorScheme } from '../api/types';

export type ResolvedTheme = 'light' | 'dark';

/** 与 index.html 里的首屏内联脚本保持同一个 key。 */
export const THEME_STORAGE_KEY = 'pmusic_web_theme';

/** 控件主题色（#rrggbb）的本地存储 key，与首屏内联脚本一致。 */
export const ACCENT_STORAGE_KEY = 'pmusic_web_accent';

/** 主题色候选：内置的一组预设，方便一键切换。 */
export const ACCENT_PRESETS: { label: string; value: string }[] = [
  { label: '默认紫', value: '#9b85ff' },
  { label: '克莱因蓝', value: '#3d5afe' },
  { label: '青碧', value: '#12b886' },
  { label: '琥珀', value: '#f59f00' },
  { label: '珊瑚红', value: '#ff6b6b' },
  { label: '玫紫', value: '#e599f7' },
  { label: '石墨', value: '#8c92a6' },
];

const HEX_COLOR_RE = /^#[0-9a-fA-F]{6}$/;

export function isHexColor(value: unknown): value is string {
  return typeof value === 'string' && HEX_COLOR_RE.test(value);
}

export function getStoredAccent(): string {
  try {
    const stored = localStorage.getItem(ACCENT_STORAGE_KEY);
    if (isHexColor(stored)) return stored;
  } catch {
    // 隐私模式下忽略
  }
  return '';
}

export function setStoredAccent(color: string): void {
  try {
    if (color) localStorage.setItem(ACCENT_STORAGE_KEY, color);
    else localStorage.removeItem(ACCENT_STORAGE_KEY);
  } catch {
    // 忽略
  }
}

/* ------------------------------ 控件主题色 ------------------------------ */

export interface AccentPalette {
  accent: string;
  strong: string;
  soft: string;
}

function hexToRgb(hex: string): [number, number, number] | null {
  if (!isHexColor(hex)) return null;
  return [
    parseInt(hex.slice(1, 3), 16),
    parseInt(hex.slice(3, 5), 16),
    parseInt(hex.slice(5, 7), 16),
  ];
}

function toHex(value: number): string {
  return Math.max(0, Math.min(255, Math.round(value))).toString(16).padStart(2, '0');
}

/** 把颜色按比例混向目标色（ratio=0 返回原色，1 返回目标色）。 */
function mix(rgb: [number, number, number], target: [number, number, number], ratio: number): string {
  const [r, g, b] = rgb;
  return `#${toHex(r + (target[0] - r) * ratio)}${toHex(g + (target[1] - g) * ratio)}${toHex(
    b + (target[2] - b) * ratio,
  )}`;
}

/**
 * 由主题色推导出三档变量。
 * 不再使用 CSS color-mix：旧内核（Safari < 16.2 等）不支持时会让变量整条失效，
 * 表现为「某些控件突然没颜色」。这里直接算出十六进制与 rgba。
 */
export function accentPalette(color: string, dark = false): AccentPalette | null {
  const rgb = hexToRgb(color);
  if (!rgb) return null;
  const [r, g, b] = rgb;
  return {
    accent: color.toLowerCase(),
    // 深色主题下往白偏（提亮），浅色主题下往黑偏（加深），保证对比度
    strong: dark ? mix(rgb, [255, 255, 255], 0.32) : mix(rgb, [0, 0, 0], 0.2),
    // 低透明度版本：两种主题下都能作为浅色底
    soft: `rgba(${r}, ${g}, ${b}, ${dark ? 0.22 : 0.14})`,
  };
}

/**
 * 应用控件主题色：只覆写 --accent 系列变量，其余颜色继续跟随明暗主题。
 * 传入空值则恢复内置默认色（移除内联覆盖）。
 * 每次调用都根据当前生效的明暗主题重新推导 strong/soft。
 */
export function applyAccent(color?: string | null): void {
  const root = document.documentElement;
  const dark = root.dataset.theme === 'dark';
  const palette = color ? accentPalette(color, dark) : null;
  if (!palette) {
    root.style.removeProperty('--accent');
    root.style.removeProperty('--accent-strong');
    root.style.removeProperty('--accent-soft');
    return;
  }
  root.style.setProperty('--accent', palette.accent);
  root.style.setProperty('--accent-strong', palette.strong);
  root.style.setProperty('--accent-soft', palette.soft);
}

export const THEME_COLORS: Record<ResolvedTheme, string> = {
  light: '#f7f5ff',
  dark: '#14121f',
};

export function isColorScheme(value: unknown): value is ColorScheme {
  return value === 'light' || value === 'dark' || value === 'auto';
}

export function getStoredTheme(): ColorScheme {
  try {
    const stored = localStorage.getItem(THEME_STORAGE_KEY);
    if (isColorScheme(stored)) return stored;
  } catch {
    // 隐私模式下忽略
  }
  return 'auto';
}

export function setStoredTheme(mode: ColorScheme): void {
  try {
    localStorage.setItem(THEME_STORAGE_KEY, mode);
  } catch {
    // 忽略
  }
}

export function prefersDark(): boolean {
  try {
    return window.matchMedia('(prefers-color-scheme: dark)').matches;
  } catch {
    return false;
  }
}

export function resolveTheme(mode: ColorScheme): ResolvedTheme {
  if (mode === 'auto') return prefersDark() ? 'dark' : 'light';
  return mode;
}

export function applyResolvedTheme(resolved: ResolvedTheme): void {
  document.documentElement.dataset.theme = resolved;
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute('content', THEME_COLORS[resolved]);
}

/** 应用主题并返回最终生效的明暗值。 */
export function applyTheme(mode: ColorScheme): ResolvedTheme {
  const resolved = resolveTheme(mode);
  applyResolvedTheme(resolved);
  // 切换明暗后，主题色的 strong/soft 需要按新背景重新推导；
  // 否则「浅色下加深」的派生色会在深色主题里显得发闷。
  applyAccent(getStoredAccent());
  return resolved;
}

/** 跟随系统的 auto 模式需要在系统主题变化时重新应用。 */
export function initTheme(): () => void {
  const mode = getStoredTheme();
  applyTheme(mode);

  let media: MediaQueryList | null = null;
  try {
    media = window.matchMedia('(prefers-color-scheme: dark)');
  } catch {
    media = null;
  }
  if (!media) return () => undefined;

  const onChange = () => {
    if (getStoredTheme() === 'auto') applyTheme('auto');
  };
  media.addEventListener('change', onChange);
  return () => media?.removeEventListener('change', onChange);
}
