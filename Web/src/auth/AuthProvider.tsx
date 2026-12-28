import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { logout as logoutRequest } from '../api/auth';
import { fetchMe, updateMe } from '../api/me';
import type { ColorScheme, LoginResponse, Me, UIStyle, UpdateMePayload } from '../api/types';
import { resetForAccountSwitch, setDefaultQualities, stop as stopPlayer } from '../player';
import { tokenStore } from './token';
import { AuthContext, DEFAULT_UI_PREFS, type AuthStatus, type UIPrefs } from './context';
import { canUploadWithinQuota } from '../utils/quota';
import {
  applyAccent,
  applyTheme,
  getStoredAccent,
  getStoredTheme,
  isColorScheme,
  isHexColor,
  setStoredAccent,
  setStoredTheme,
} from '../theme/theme';

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>('loading');
  const [me, setMe] = useState<Me | null>(null);
  const [colorScheme, setColorSchemeState] = useState<ColorScheme>(() => getStoredTheme());
  const [accent, setAccentState] = useState<string>(() => getStoredAccent());

  /** 把主题模式落地：localStorage + CSS 变量 + 状态。 */
  const syncTheme = useCallback((scheme: ColorScheme | undefined | null) => {
    const next = isColorScheme(scheme) ? scheme : getStoredTheme();
    setStoredTheme(next);
    applyTheme(next);
    setColorSchemeState(next);
  }, []);

  /**
   * 把控件主题色落地：localStorage + CSS 变量 + 状态。
   *
   * 区分「服务端没这个字段」与「服务端明确是空串」：
   *   - undefined（旧版后端）→ 回退本地缓存
   *   - 空串（用户点过恢复默认）→ 一律清空，不能再用本地旧值盖回去，
   *     否则会出现「恢复了默认，换个页面/重登又变回原来的颜色」
   */
  const syncAccent = useCallback((color: string | undefined | null) => {
    const next = color === undefined || color === null ? getStoredAccent() : isHexColor(color) ? color : '';
    setStoredAccent(next);
    applyAccent(next);
    setAccentState(next);
  }, []);

  const reloadMe = useCallback(async (): Promise<Me | null> => {
    const next = await fetchMe();
    setMe(next);
    setStatus('authenticated');
    syncTheme(next.preferences?.color_scheme);
    syncAccent(next.preferences?.accent);
    return next;
  }, [syncTheme, syncAccent]);

  // 启动时：有 token 就恢复会话（access 过期会由拦截器用 refresh 单飞刷新）
  useEffect(() => {
    let cancelled = false;
    const session = tokenStore.generation();
    if (!tokenStore.getAccessToken() && !tokenStore.getRefreshToken()) {
      setStatus('anonymous');
      return () => {
        cancelled = true;
      };
    }
    fetchMe()
      .then((next) => {
        if (cancelled || session !== tokenStore.generation()) return;
        setMe(next);
        setStatus('authenticated');
        syncTheme(next.preferences?.color_scheme);
        syncAccent(next.preferences?.accent);
      })
      .catch(() => {
        if (cancelled || session !== tokenStore.generation()) return;
        tokenStore.clear();
        setStatus('anonymous');
      });
    return () => {
      cancelled = true;
    };
  }, [syncTheme, syncAccent]);

  // 会话彻底失效（refresh 也失败）时由 client 拦截器广播
  useEffect(() => {
    const onExpired = () => {
      resetForAccountSwitch();
      setMe(null);
      setStatus('anonymous');
    };
    window.addEventListener('pmusic:session-expired', onExpired);
    return () => window.removeEventListener('pmusic:session-expired', onExpired);
  }, []);

  const signIn = useCallback(
    async (tokens: LoginResponse): Promise<Me> => {
      // 同一设备上换人登录：先把上一位用户的播放器状态清干净，
      // 否则队列/进度会被当成新用户的（续播点会串账号）
      try {
        resetForAccountSwitch();
      } catch {
        // 播放器未初始化时忽略
      }
      tokenStore.setTokens(tokens);
      const next = await fetchMe();
      setMe(next);
      setStatus('authenticated');
      syncTheme(next.preferences?.color_scheme);
      syncAccent(next.preferences?.accent);
      return next;
    },
    [syncTheme, syncAccent],
  );

  const signOut = useCallback(async () => {
    const session = tokenStore.generation();
    // 先停播：此时令牌还在，当前播放进度会正确记在本用户名下
    try {
      stopPlayer();
    } catch {
      // 播放器未初始化时忽略
    }
    try {
      await logoutRequest();
    } catch {
      // 退出接口失败也要清本地会话
    }
    if (session === tokenStore.generation()) {
      tokenStore.clear();
      setMe(null);
      setStatus('anonymous');
      // 令牌已清空，这里的兜底不会再写任何历史
      resetForAccountSwitch();
    }
  }, []);

  const saveMe = useCallback(
    async (patch: UpdateMePayload): Promise<Me> => {
      const next = await updateMe(patch);
      setMe(next);
      if (patch.color_scheme) syncTheme(next.preferences?.color_scheme ?? patch.color_scheme);
      if (patch.accent !== undefined) syncAccent(next.preferences?.accent ?? patch.accent);
      return next;
    },
    [syncTheme, syncAccent],
  );

  const setAccent = useCallback(
    async (color: string) => {
      const session = tokenStore.generation();
      const previous = getStoredAccent();
      // 先本地生效，视觉上不等待网络
      setStoredAccent(color);
      applyAccent(color);
      setAccentState(color);
      try {
        const next = await updateMe({ accent: color });
        setMe(next);
      } catch (error) {
        if (session !== tokenStore.generation()) throw error;
        setStoredAccent(previous);
        applyAccent(previous);
        setAccentState(previous);
        throw error;
      }
    },
    [],
  );

  const setColorScheme = useCallback(
    async (mode: ColorScheme) => {
      const session = tokenStore.generation();
      const previous = getStoredTheme();
      // 先本地生效，视觉上不等待网络
      setStoredTheme(mode);
      applyTheme(mode);
      setColorSchemeState(mode);
      try {
        const next = await updateMe({ color_scheme: mode });
        setMe(next);
      } catch (error) {
        if (session !== tokenStore.generation()) throw error;
        setStoredTheme(previous);
        applyTheme(previous);
        setColorSchemeState(previous);
        throw error;
      }
    },
    [],
  );

  const uiPrefs: UIPrefs = useMemo(
    () => ({
      navStyle: (me?.preferences?.nav_style as UIStyle) ?? DEFAULT_UI_PREFS.navStyle,
      playerStyle: (me?.preferences?.player_style as UIStyle) ?? DEFAULT_UI_PREFS.playerStyle,
      coverBackground: me?.preferences?.cover_background ?? DEFAULT_UI_PREFS.coverBackground,
      coverBackgroundSongs:
        me?.preferences?.cover_background_songs ?? DEFAULT_UI_PREFS.coverBackgroundSongs,
      coverBackgroundMV: me?.preferences?.cover_background_mv ?? DEFAULT_UI_PREFS.coverBackgroundMV,
      coverBackgroundBlur:
        me?.preferences?.cover_background_blur ?? DEFAULT_UI_PREFS.coverBackgroundBlur,
      defaultAudioQuality:
        me?.preferences?.default_audio_quality ?? DEFAULT_UI_PREFS.defaultAudioQuality,
      defaultVideoQuality:
        me?.preferences?.default_video_quality ?? DEFAULT_UI_PREFS.defaultVideoQuality,
    }),
    [me],
  );

  // 默认音质/画质同步给播放器模块（播放器不依赖 React 上下文）
  useEffect(() => {
    setDefaultQualities(uiPrefs.defaultAudioQuality, uiPrefs.defaultVideoQuality);
  }, [uiPrefs.defaultAudioQuality, uiPrefs.defaultVideoQuality]);


  /** 只改界面样式：先本地生效（乐观），失败回滚 */
  const setUIPrefs = useCallback(async (patch: Partial<UIPrefs>) => {
    const payload: UpdateMePayload = {};
    if (patch.navStyle) payload.nav_style = patch.navStyle;
    if (patch.playerStyle) payload.player_style = patch.playerStyle;
    if (patch.coverBackground !== undefined) payload.cover_background = patch.coverBackground;
    if (patch.coverBackgroundSongs !== undefined)
      payload.cover_background_songs = patch.coverBackgroundSongs;
    if (patch.coverBackgroundMV !== undefined)
      payload.cover_background_mv = patch.coverBackgroundMV;
    if (patch.coverBackgroundBlur !== undefined)
      payload.cover_background_blur = patch.coverBackgroundBlur;
    if (patch.defaultAudioQuality !== undefined)
      payload.default_audio_quality = patch.defaultAudioQuality;
    if (patch.defaultVideoQuality !== undefined)
      payload.default_video_quality = patch.defaultVideoQuality;
    if (Object.keys(payload).length === 0) return;
    const next = await updateMe(payload);
    setMe(next);
  }, []);

  // 兜底：无论从哪条路径改到 accent（登录、拉取、设置页、外部写入），
  // 都以状态为准重新应用到 DOM，避免某条路径漏调用导致颜色「时有时无」。
  useEffect(() => {
    applyAccent(accent);
  }, [accent, colorScheme]);

  const value = useMemo(
    () => ({
      status,
      me,
      signIn,
      signOut,
      reloadMe,
      saveMe,
      // 角色只有 admin / user；是否可上传由上传配额决定（0 或已用尽时只能收听）
      canUpload:
        me != null &&
        canUploadWithinQuota(
          me.quota?.limit_bytes ?? me.upload_limit_bytes,
          me.quota?.used_bytes ?? me.upload_used_bytes,
        ),
      colorScheme,
      setColorScheme,
      uiPrefs,
      setUIPrefs,
      accent,
      setAccent,
    }),
    [status, me, signIn, signOut, reloadMe, saveMe, colorScheme, setColorScheme],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
