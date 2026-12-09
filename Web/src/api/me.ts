import { api } from './client';
import type { Me, UpdateMePayload } from './types';

export async function fetchMe(): Promise<Me> {
  const { data } = await api.get<Me>('/me');
  return data;
}

export async function updateMe(payload: UpdateMePayload): Promise<Me> {
  const { data } = await api.patch<Me>('/me', payload);
  return data;
}
