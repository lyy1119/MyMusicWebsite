import axios, { AxiosError, type InternalAxiosRequestConfig } from 'axios';
import { tokenStore } from '../auth/token';
import type { LoginResponse } from './types';

const rawBase = import.meta.env.VITE_API_BASE?.trim();
const normalizedBase = rawBase ? rawBase.replace(/\/+$/, '') : '';

/** API 根路径，默认同源 /api；可用 VITE_API_BASE 覆盖。 */
export const API_BASE = normalizedBase || '/api';

/**
 * 拼出可供 <audio src> / <img src> 使用的地址。
 * 这类请求无法自定义请求头，所以 access_token 走查询参数（后端三个媒体接口支持）。
 */
export function mediaUrl(path: string, params: Record<string, string | number | undefined> = {}): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== '') search.set(key, String(value));
  }
  const token = tokenStore.getAccessToken();
  if (token) search.set('access_token', token);
  const query = search.toString();
  const base = `${API_BASE}${path}`;
  return query ? `${base}?${query}` : base;
}

/** 绝对地址（tus 客户端需要能独立解析的 endpoint）。 */
export function absoluteApiUrl(path: string): string {
  const base = `${API_BASE}${path}`;
  try {
    return new URL(base, window.location.origin).href;
  } catch {
    return base;
  }
}

// 注意：这里不要设置默认 Content-Type。
// axios v1 的 transformRequest 看到 Content-Type 含 application/json 时，
// 会把 FormData 序列化成 JSON（formDataToJSON），导致 multipart 上传失败。
// 普通对象请求 axios 会自动补 application/json；FormData 则交给浏览器补 boundary。
export const api = axios.create({
  baseURL: API_BASE,
  timeout: 30_000,
  headers: { Accept: 'application/json' },
});

type RetriableConfig = InternalAxiosRequestConfig & { _retry?: boolean };

// 公开接口：不带旧 token（避免后端误判）；其中 logout 仍要带 token，只是不参与 401 重放
const PUBLIC_ENDPOINTS = ['/auth/login', '/auth/request-code', '/auth/refresh'];
// 不参与「401 → refresh → 重放」的接口
const NO_RETRY_ENDPOINTS = [...PUBLIC_ENDPOINTS, '/auth/logout'];

api.interceptors.request.use((config) => {
  const url = config.url ?? '';
  if (PUBLIC_ENDPOINTS.some((endpoint) => url.includes(endpoint))) {
    return config;
  }
  const token = tokenStore.getAccessToken();
  if (token) {
    config.headers.set('Authorization', `Bearer ${token}`);
  }
  return config;
});

let refreshPromise: Promise<string> | null = null;

async function requestRefresh(): Promise<string> {
  const refreshToken = tokenStore.getRefreshToken();
  if (!refreshToken) throw new Error('NO_REFRESH_TOKEN');
  // 刷新请求用裸 axios，避免再次进入 401 拦截器造成递归。
  const { data } = await axios.post<LoginResponse>(
    `${API_BASE}/auth/refresh`,
    { refresh_token: refreshToken },
    { timeout: 20_000, headers: { 'Content-Type': 'application/json' } },
  );
  tokenStore.setTokens(data);
  return data.access_token;
}

/** 单飞（single-flight）刷新：并发多个 401 只触发一次 refresh。 */
export function refreshSession(): Promise<string> {
  if (!refreshPromise) {
    refreshPromise = requestRefresh().finally(() => {
      refreshPromise = null;
    });
  }
  return refreshPromise;
}

/** 登录态彻底失效：清 token 并通知 AuthContext（由它负责跳转登录页）。 */
export function expireSession(): void {
  tokenStore.clear();
  window.dispatchEvent(new Event('pmusic:session-expired'));
}

api.interceptors.response.use(
  (response) => response,
  async (error: AxiosError) => {
    const original = error.config as RetriableConfig | undefined;
    const status = error.response?.status;
    const url = original?.url ?? '';
    const isAuthEndpoint = NO_RETRY_ENDPOINTS.some((endpoint) => url.includes(endpoint));

    // access token 过期：刷新一次并重放原请求（只重试一次）。
    if (status === 401 && original && !original._retry && !isAuthEndpoint && tokenStore.getRefreshToken()) {
      original._retry = true;
      try {
        await refreshSession();
        return api(original);
      } catch {
        expireSession();
        return Promise.reject(error);
      }
    }

    if (status === 401 && !isAuthEndpoint) {
      expireSession();
    }

    return Promise.reject(error);
  },
);
