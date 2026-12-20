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

/** 清除任务队列里选中的任务（运行中的任务不会被删除）。 */
export async function deleteJobs(
  ids: string[],
): Promise<{ deleted: number; skipped: string[]; total: number }> {
  const { data } = await api.post<{ deleted: number; skipped: string[]; total: number }>(
    '/admin/jobs/delete',
    { ids },
  );
  return data;
}

export async function triggerGc(): Promise<GcResponse> {
  const { data } = await api.post<GcResponse>('/admin/maintenance/gc');
  return data;
}

/** 为历史 MV 补转浏览器通用版本（后台执行），返回入队数量。 */
export async function triggerTranscode(force = false): Promise<{ queued: number }> {
  const { data } = await api.post<{ queued: number }>(
    '/admin/maintenance/transcode',
    undefined,
    force ? { params: { force: 1 } } : undefined,
  );
  return data;
}

/** 给「有视频但没封面」的历史条目批量补首帧封面（后台任务队列）。 */
export async function backfillCovers(): Promise<{ queued: number }> {
  const { data } = await api.post<{ queued: number }>('/admin/maintenance/covers');
  return data;
}
