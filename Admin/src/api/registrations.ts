import { api } from './client';
import type { RegistrationPage } from './types';

export async function listRegistrations(params: {
  status?: 'pending' | 'approved' | 'rejected';
  page?: number;
  page_size?: number;
}): Promise<RegistrationPage> {
  const { data } = await api.get<RegistrationPage>('/registrations', { params });
  return data;
}

/** 待审数量（侧边栏角标轮询用）。 */
export async function countPendingRegistrations(): Promise<number> {
  const { data } = await api.get<{ pending: number }>('/registrations/pending');
  return data.pending;
}

export async function approveRegistration(id: string): Promise<void> {
  await api.post(`/registrations/${encodeURIComponent(id)}/approve`);
}

export async function rejectRegistration(id: string, reason?: string): Promise<void> {
  await api.post(`/registrations/${encodeURIComponent(id)}/reject`, { reason });
}
