import type { ColorScheme } from '../api/types';

export type ResolvedTheme = 'light' | 'dark';

/** 与 index.html 里的首屏内联脚本保持同一个 key。 */
export const THEME_STORAGE_KEY = 'pmusic_web_theme';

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
