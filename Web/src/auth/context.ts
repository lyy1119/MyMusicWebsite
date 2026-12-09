import { createContext } from 'react';
import type { ColorScheme, LoginResponse, Me, UpdateMePayload } from '../api/types';

export type AuthStatus = 'loading' | 'anonymous' | 'authenticated';

export interface AuthContextValue {
  status: AuthStatus;
  me: Me | null;
  /** 登录成功后写入 token 并拉取 /api/me */
  signIn: (tokens: LoginResponse) => Promise<Me>;
  signOut: () => Promise<void>;
  reloadMe: () => Promise<Me | null>;
  /** PATCH /api/me，成功后同步本地 me */
  saveMe: (patch: UpdateMePayload) => Promise<Me>;
  /** 角色是否允许上传 */
  canUpload: boolean;
  /** 主题模式（来自 user_preferences，回退 localStorage） */
  colorScheme: ColorScheme;
  setColorScheme: (mode: ColorScheme) => Promise<void>;
}

export const AuthContext = createContext<AuthContextValue | null>(null);
