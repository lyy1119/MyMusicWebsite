import { createContext } from 'react';
import type { ColorScheme, LoginResponse, Me, UIStyle, UpdateMePayload } from '../api/types';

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
  /** 界面样式偏好（导航 / 播放组件），未登录时为默认值 */
  uiPrefs: UIPrefs;
  setUIPrefs: (patch: Partial<UIPrefs>) => Promise<void>;
  /** 控件主题色（#rrggbb），空串表示内置默认色 */
  accent: string;
  setAccent: (color: string) => Promise<void>;
}

export interface UIPrefs {
  navStyle: UIStyle;
  playerStyle: UIStyle;
  /** 播放页封面毛玻璃背景 */
  coverBackground: boolean;
  coverBackgroundSongs: boolean;
  coverBackgroundMV: boolean;
  /** 模糊强度（px） */
  coverBackgroundBlur: number;
  /** 默认音质：hires / lossless / lossless_ogg / hq / fluent */
  defaultAudioQuality: string;
  /** 默认画质：high / medium / fluent / original */
  defaultVideoQuality: string;
}

/** 三种取值的默认值：都走「经典」（顶栏导航 + 贴底播放条） */
export const DEFAULT_UI_PREFS: UIPrefs = {
  navStyle: 'classic',
  playerStyle: 'classic',
  coverBackground: false,
  coverBackgroundSongs: true,
  coverBackgroundMV: true,
  coverBackgroundBlur: 40,
  defaultAudioQuality: 'hq',
  defaultVideoQuality: 'high',
};

/** 模糊强度可调范围（与后端 store.CoverBlur* 保持一致） */
export const COVER_BLUR_MIN = 0;
export const COVER_BLUR_MAX = 80;

export const AuthContext = createContext<AuthContextValue | null>(null);
