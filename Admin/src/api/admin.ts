import { api } from './client';
import type {
  AuditLogPage,
  GcResponse,
  JobPage,
  ListAuditLogsParams,
  ListJobsParams,
  SiteSettings,
  Stats,
} from './types';

export async function getSettings(): Promise<SiteSettings> {
  const { data } = await api.get<SiteSettings>('/admin/settings');
  return data;
}

export async function updateSettings(payload: SiteSettings): Promise<SiteSettings> {
  const { data } = await api.patch<SiteSettings>('/admin/settings', payload);
  return data;
}

export async function listAuditLogs(params: ListAuditLogsParams): Promise<AuditLogPage> {
  const { data } = await api.get<AuditLogPage>('/admin/audit-logs', { params });
  return data;
}

export async function getStats(): Promise<Stats> {
  const { data } = await api.get<Stats>('/admin/stats');
  return data;
}

export async function listJobs(params: ListJobsParams): Promise<JobPage> {
  const { data } = await api.get<JobPage>('/admin/jobs', { params });
  return data;
}

export async function triggerGc(): Promise<GcResponse> {
  const { data } = await api.post<GcResponse>('/admin/maintenance/gc');
  return data;
}
