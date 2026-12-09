import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { logout as logoutRequest } from '../api/auth';
import { fetchMe, updateMe } from '../api/me';
import type { ColorScheme, LoginResponse, Me, UpdateMePayload } from '../api/types';
import { tokenStore } from './token';
import { AuthContext, type AuthStatus } from './context';
import { applyTheme, getStoredTheme, isColorScheme, setStoredTheme } from '../theme/theme';

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>('loading');
  const [me, setMe] = useState<Me | null>(null);
  const [colorScheme, setColorSchemeState] = useState<ColorScheme>(() => getStoredTheme());

  /** 把主题模式落地：localStorage + CSS 变量 + 状态。 */
  const syncTheme = useCallback((scheme: ColorScheme | undefined | null) => {
    const next = isColorScheme(scheme) ? scheme : getStoredTheme();
    setStoredTheme(next);
    applyTheme(next);
    setColorSchemeState(next);
  }, []);

  const reloadMe = useCallback(async (): Promise<Me | null> => {
    const next = await fetchMe();
    setMe(next);
    setStatus('authenticated');
    syncTheme(next.preferences?.color_scheme);
    return next;
  }, [syncTheme]);

  // 启动时：有 token 就恢复会话（access 过期会由拦截器用 refresh 单飞刷新）
  useEffect(() => {
    let cancelled = false;
    if (!tokenStore.getAccessToken() && !tokenStore.getRefreshToken()) {
      setStatus('anonymous');
      return () => {
        cancelled = true;
      };
    }
    fetchMe()
      .then((next) => {
        if (cancelled) return;
        setMe(next);
        setStatus('authenticated');
        syncTheme(next.preferences?.color_scheme);
      })
      .catch(() => {
        if (cancelled) return;
        tokenStore.clear();
        setStatus('anonymous');
      });
    return () => {
      cancelled = true;
    };
  }, [syncTheme]);

  // 会话彻底失效（refresh 也失败）时由 client 拦截器广播
  useEffect(() => {
    const onExpired = () => {
      setMe(null);
      setStatus('anonymous');
    };
    window.addEventListener('pmusic:session-expired', onExpired);
    return () => window.removeEventListener('pmusic:session-expired', onExpired);
  }, []);

  const signIn = useCallback(
    async (tokens: LoginResponse): Promise<Me> => {
      tokenStore.setTokens(tokens);
      const next = await fetchMe();
      setMe(next);
      setStatus('authenticated');
      syncTheme(next.preferences?.color_scheme);
      return next;
    },
    [syncTheme],
  );

  const signOut = useCallback(async () => {
    try {
      await logoutRequest();
    } catch {
      // 退出接口失败也要清本地会话
    } finally {
      tokenStore.clear();
      setMe(null);
      setStatus('anonymous');
    }
  }, []);

  const saveMe = useCallback(
    async (patch: UpdateMePayload): Promise<Me> => {
      const next = await updateMe(patch);
      setMe(next);
      if (patch.color_scheme) syncTheme(next.preferences?.color_scheme ?? patch.color_scheme);
      return next;
    },
    [syncTheme],
  );

  const setColorScheme = useCallback(
    async (mode: ColorScheme) => {
      const previous = getStoredTheme();
      // 先本地生效，视觉上不等待网络
      setStoredTheme(mode);
      applyTheme(mode);
      setColorSchemeState(mode);
      try {
        const next = await updateMe({ color_scheme: mode });
        setMe(next);
      } catch (error) {
        setStoredTheme(previous);
        applyTheme(previous);
        setColorSchemeState(previous);
        throw error;
      }
    },
    [],
  );

  const value = useMemo(
    () => ({
      status,
      me,
      signIn,
      signOut,
      reloadMe,
      saveMe,
      canUpload: me?.role === 'admin' || me?.role === 'user',
      colorScheme,
      setColorScheme,
    }),
    [status, me, signIn, signOut, reloadMe, saveMe, colorScheme, setColorScheme],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
