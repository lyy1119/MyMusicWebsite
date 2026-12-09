import { api } from './client';
import type {
  LoginRequest,
  LoginResponse,
  Me,
  RequestCodeRequest,
  UpdateMeRequest,
} from './types';

export async function requestLoginCode(email: string): Promise<void> {
  const payload: RequestCodeRequest = { email, purpose: 'login' };
  await api.post('/auth/request-code', payload);
}

export async function login(payload: LoginRequest): Promise<LoginResponse> {
  const { data } = await api.post<LoginResponse>('/auth/login', payload);
  return data;
}

export async function logout(): Promise<void> {
  await api.post('/auth/logout');
}

export async function getMe(): Promise<Me> {
  const { data } = await api.get<Me>('/me');
  return data;
}

export async function updateMe(payload: UpdateMeRequest): Promise<Me> {
  const { data } = await api.patch<Me>('/me', payload);
  return data;
}
