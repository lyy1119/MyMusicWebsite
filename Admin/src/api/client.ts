import axios, { AxiosError, type InternalAxiosRequestConfig } from 'axios';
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

type RetriableConfig = InternalAxiosRequestConfig & { _retry?: boolean };

api.interceptors.request.use((config) => {
  const url = config.url ?? '';
  // 登录/发码是公开接口，不应带旧 access token 干扰后端路由。
  if (url.includes('/auth/login') || url.includes('/auth/request-code')) {
    return config;
  }
  const token = tokenStore.getAccessToken();
  if (token) {
    config.headers.set('Authorization', `Bearer ${token}`);
  }
  return config;
});

let refreshPromise: Promise<string> | null = null;
let redirecting = false;

async function requestRefresh(): Promise<string> {
  const refreshToken = tokenStore.getRefreshToken();
  if (!refreshToken) {
    throw new Error('NO_REFRESH_TOKEN');
  }
  // 刷新请求使用裸 axios，避免再次进入 401 拦截器造成递归。
  const { data } = await axios.post<LoginResponse>(
    `${API_BASE}/auth/refresh`,
    { refresh_token: refreshToken },
    {
      timeout: 20_000,
      headers: { 'Content-Type': 'application/json' },
    },
  );
  tokenStore.setTokens(data);
  return data.access_token;
}

/** 单飞（single-flight）刷新：并发 401 只触发一次 refresh。 */
export function refreshSession(): Promise<string> {
  if (!refreshPromise) {
    refreshPromise = requestRefresh().finally(() => {
      refreshPromise = null;
    });
  }
  return refreshPromise;
}

export function clearSessionAndRedirect(): void {
  tokenStore.clear();
  window.dispatchEvent(new Event('pmusic:auth-cleared'));
  if (window.location.pathname !== loginUrl() && !redirecting) {
    redirecting = true;
    window.location.replace(loginUrl());
  }
}

const AUTH_ENDPOINTS = ['/auth/login', '/auth/refresh', '/auth/request-code', '/auth/logout'];

api.interceptors.response.use(
  (response) => response,
  async (error: AxiosError) => {
    const original = error.config as RetriableConfig | undefined;
    const status = error.response?.status;
    const url = original?.url ?? '';
    const isAuthEndpoint = AUTH_ENDPOINTS.some((endpoint) => url.includes(endpoint));

    // 访问令牌过期：刷新一次并重放原请求。
    if (
      status === 401 &&
      original &&
      !original._retry &&
      !isAuthEndpoint &&
      tokenStore.getRefreshToken()
    ) {
      original._retry = true;
      try {
        await refreshSession();
        return api(original);
      } catch {
        clearSessionAndRedirect();
        return Promise.reject(error);
      }
    }

    // 没有刷新令牌，或重放后仍是 401。
    if (status === 401 && !isAuthEndpoint) {
      clearSessionAndRedirect();
    }

    return Promise.reject(error);
  },
);
