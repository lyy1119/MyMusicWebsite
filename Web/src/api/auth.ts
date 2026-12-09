import { api } from './client';
import type { LoginPayload, LoginResponse, RequestCodePayload } from './types';

/** 发送邮箱验证码（202 无响应体）。 */
export async function requestEmailCode(email: string): Promise<void> {
  const payload: RequestCodePayload = { email, purpose: 'login' };
  await api.post('/auth/request-code', payload);
}

export async function login(payload: LoginPayload): Promise<LoginResponse> {
  const { data } = await api.post<LoginResponse>('/auth/login', payload);
  return data;
}

export async function logout(): Promise<void> {
  await api.post('/auth/logout');
}
