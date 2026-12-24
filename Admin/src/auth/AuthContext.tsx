import { createContext, useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { getMe, login as loginApi, logout as logoutApi } from '../api/auth';
import { clearSessionAndRedirect, refreshSession } from '../api/client';
import type { LoginRequest, Me } from '../api/types';
import { tokenStore } from './token';

export interface AuthContextValue {
  user: Me | null;
  loading: boolean;
  isAdmin: boolean;
  login: (payload: LoginRequest) => Promise<Me>;
  logout: () => Promise<void>;
  refreshUser: () => Promise<void>;
}

export const AuthContext = createContext<AuthContextValue | null>(null);

export const NON_ADMIN_MESSAGE = '该账号无管理权限';

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<Me | null>(null);
  const [loading, setLoading] = useState(true);

  // 启动时恢复会话：优先用 access token 调 /me；
  // 若只剩 refresh token，先刷新再拉取用户信息。
  useEffect(() => {
    let cancelled = false;
    const session = tokenStore.generation();

    async function bootstrap() {
      try {
        if (!tokenStore.getAccessToken() && tokenStore.getRefreshToken()) {
          await refreshSession();
        }

        if (tokenStore.getAccessToken()) {
          const me = await getMe();
          if (cancelled) return;

          if (me.role !== 'admin') {
            tokenStore.clear();
            setUser(null);
            return;
          }
          setUser(me);
        }
      } catch {
        if (!cancelled && session === tokenStore.generation()) setUser(null);
      } finally {
        if (!cancelled) setLoading(false);
      }
    }

    void bootstrap();
    return () => {
      cancelled = true;
    };
  }, []);

  // 拦截器在 refresh 失败后会广播该事件，确保内存中的用户状态同步清空。
  useEffect(() => {
    const handleCleared = () => setUser(null);
    window.addEventListener('pmusic:auth-cleared', handleCleared);
    return () => window.removeEventListener('pmusic:auth-cleared', handleCleared);
  }, []);

  const login = useCallback(async (payload: LoginRequest): Promise<Me> => {
    const result = await loginApi(payload);
    tokenStore.setTokens(result);

    const session = tokenStore.generation();
    if (result.user.role !== 'admin') {
      // 非管理员不允许进入后台：尽力通知服务端注销会话，然后清理本地令牌。
      try {
        await logoutApi();
      } catch {
        // 忽略注销失败，本地令牌必须清除
      }
      if (session === tokenStore.generation()) {
        tokenStore.clear();
        setUser(null);
      }
      throw new Error(NON_ADMIN_MESSAGE);
    }

    setUser(result.user);
    return result.user;
  }, []);

  const logout = useCallback(async () => {
    const session = tokenStore.generation();
    try {
      await logoutApi();
    } catch {
      // 网络/令牌失效时也允许本地退出
    }
    if (session !== tokenStore.generation()) return;
    tokenStore.clear();
    setUser(null);
  }, []);

  const refreshUser = useCallback(async () => {
    const session = tokenStore.generation();
    try {
      const me = await getMe();
      if (me.role !== 'admin') {
        clearSessionAndRedirect();
        setUser(null);
        return;
      }
      setUser(me);
    } catch {
      if (session === tokenStore.generation()) setUser(null);
    }
  }, []);

  const value = useMemo<AuthContextValue>(
    () => ({
      user,
      loading,
      isAdmin: user?.role === 'admin',
      login,
      logout,
      refreshUser,
    }),
    [user, loading, login, logout, refreshUser],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
