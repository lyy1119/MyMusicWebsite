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

/** 发送指定用途的邮箱验证码（修改密码等敏感操作用）。 */
export async function requestEmailCodeFor(
  email: string,
  purpose: RequestCodePayload['purpose'],
): Promise<void> {
  await api.post('/auth/request-code', { email, purpose } satisfies RequestCodePayload);
}

/**
 * 设置 / 修改 / 删除登录密码。
 * 必须带上邮箱验证码（purpose=password_change）；new_password 传空串表示删除密码。
 */
export async function setPassword(payload: {
  code: string;
  newPassword: string;
}): Promise<{ has_password: boolean }> {
  const { data } = await api.post<{ has_password: boolean }>('/me/password', {
    code: payload.code,
    new_password: payload.newPassword,
  });
  return data;
}

export interface RegisterPayload {
  handle: string;
  email: string;
  note?: string;
}

/** 提交注册申请（公开接口，管理员审核后才会创建账号）。 */
export async function submitRegistration(payload: RegisterPayload): Promise<void> {
  await api.post('/auth/register', payload);
}
