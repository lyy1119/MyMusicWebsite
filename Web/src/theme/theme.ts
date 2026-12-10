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

/**
 * 应用控件主题色：只覆写 --accent 系列变量，其余颜色继续跟随明暗主题。
 * 传入空串则恢复内置默认色（移除内联覆盖）。
 */
export function applyAccent(color: string): void {
  const root = document.documentElement;
  if (!color) {
    root.style.removeProperty('--accent');
    root.style.removeProperty('--accent-strong');
    root.style.removeProperty('--accent-soft');
    return;
  }
  root.style.setProperty('--accent', color);
  // strong 用同色加深，soft 用同色低透明度，保证深浅两种主题下都可读
  root.style.setProperty('--accent-strong', `color-mix(in srgb, ${color} 78%, #000)`);
  root.style.setProperty('--accent-soft', `color-mix(in srgb, ${color} 20%, transparent)`);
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
