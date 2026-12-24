import { authorize, createRefresh, retryUnauthorized, type SessionRequest } from '../../../Shared/auth';
import axios, { type AxiosError } from 'axios';
import { tokenStore } from '../auth/token';
import { loginUrl } from '../utils/basePath';
import type { LoginResponse } from './types';

const rawBase = import.meta.env.VITE_API_BASE?.trim();
const normalizedBase = rawBase ? rawBase.replace(/\/+$/, '') : '';

/** API 根路径，默认 /api；可通过 VITE_API_BASE 覆盖。 */
export const API_BASE = normalizedBase || '/api';

// 注意：这里不要设置默认 Content-Type。
// axios v1 的 transformRequest 看到 Content-Type 含 application/json 时，
// 会把 FormData 序列化成 JSON（formDataToJSON），导致 multipart 上传失败。
// 普通对象请求 axios 会自动补 application/json；FormData 则交给浏览器补 boundary。
export const api = axios.create({
  baseURL: API_BASE,
  timeout: 20_000,
  headers: {
    Accept: 'application/json',
  },
});

api.interceptors.request.use((config) => {
  authorize(config, tokenStore);
  return config;
});

export const refreshSession = createRefresh(tokenStore, async (refresh_token) => {
  // 使用独立客户端，防止刷新请求递归进入拦截器。
  const { data } = await axios.post<LoginResponse>(
    `${API_BASE}/auth/refresh`, { refresh_token }, { timeout: 20_000 },
  );
  return data;
});

let redirecting = false;
export function clearSessionAndRedirect(): void {
  tokenStore.clear();
  window.dispatchEvent(new Event('pmusic:auth-cleared'));
  if (window.location.pathname !== loginUrl() && !redirecting) {
    redirecting = true;
    window.location.replace(loginUrl());
  }
}

api.interceptors.response.use(
  (response) => {
    const { sessionId } = response.config as SessionRequest;
    if (sessionId !== undefined && sessionId !== tokenStore.generation()) {
      throw new Error('SESSION_CHANGED');
    }
    return response;
  },
  async (error: AxiosError) => {
    const original = error.config;
    if (error.response?.status === 401 && original &&
        await retryUnauthorized(original, tokenStore, refreshSession, clearSessionAndRedirect)) {
      return api(original);
    }
    return Promise.reject(error);
  },
);
