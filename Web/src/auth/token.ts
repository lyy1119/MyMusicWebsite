import type { LoginResponse } from '../api/types';

const ACCESS_KEY = 'pmusic_web_access_token';
const REFRESH_KEY = 'pmusic_web_refresh_token';

function readSession(key: string): string | null {
  try {
    return sessionStorage.getItem(key);
  } catch {
    return null;
  }
}

function readLocal(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function writeSession(key: string, value: string) {
  try {
    sessionStorage.setItem(key, value);
  } catch {
    // 隐私模式下可能不可用，内存变量仍然有效
  }
}

function writeLocal(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // 同上
  }
}

function remove(key: string, area: 'session' | 'local') {
  try {
    (area === 'session' ? sessionStorage : localStorage).removeItem(key);
  } catch {
    // ignore
  }
}

// access token 以内存为准，sessionStorage 仅作为刷新页面后的兜底。
let memoryAccessToken: string | null = readSession(ACCESS_KEY);

export { tokenExpiresAt } from '../../../Shared/upload';

export const tokenStore = {
  getAccessToken(): string | null {
    return memoryAccessToken ?? readSession(ACCESS_KEY);
  },

  getRefreshToken(): string | null {
    return readLocal(REFRESH_KEY);
  },

  setTokens(tokens: Pick<LoginResponse, 'access_token' | 'refresh_token'>): void {
    memoryAccessToken = tokens.access_token;
    writeSession(ACCESS_KEY, tokens.access_token);
    writeLocal(REFRESH_KEY, tokens.refresh_token);
  },

  setAccessToken(accessToken: string): void {
    memoryAccessToken = accessToken;
    writeSession(ACCESS_KEY, accessToken);
  },

  clear(): void {
    memoryAccessToken = null;
    remove(ACCESS_KEY, 'session');
    remove(REFRESH_KEY, 'local');
  },
};
