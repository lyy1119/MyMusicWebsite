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

/** 清除任务队列里选中的任务（includeRunning 时可连运行中的一起删）。 */
export async function deleteJobs(
  ids: string[],
  includeRunning = false,
): Promise<{ deleted: number; skipped: string[]; total: number }> {
  const { data } = await api.post<{ deleted: number; skipped: string[]; total: number }>(
    '/admin/jobs/delete',
    { ids, include_running: includeRunning },
  );
  return data;
}

/** 清空任务队列：includeRunning=false 时保留运行中的任务。 */
export async function clearAllJobs(includeRunning = false): Promise<{ deleted: number }> {
  const { data } = await api.post<{ deleted: number }>('/admin/jobs/clear-all', {
    include_running: includeRunning,
  });
  return data;
}

/** 一键清除已完成（成功）与失败的任务；includeRunning 时连运行中的一起清。 */
export async function clearFinishedJobs(
  includeRunning = false,
): Promise<{ deleted: number }> {
  const { data } = await api.post<{ deleted: number }>('/admin/jobs/clear-finished', {
    include_running: includeRunning,
  });
  return data;
}

export async function triggerGc(): Promise<GcResponse> {
  const { data } = await api.post<GcResponse>('/admin/maintenance/gc');
  return data;
}

export async function generateHls(ids: string[]): Promise<{ queued: number; entries: number }> {
  const { data } = await api.post<{ queued: number; entries: number }>('/admin/maintenance/hls', { ids });
  return data;
}

/** 转码/重转（后台执行），返回入队数量与涉及条目数；传 ids 时只处理这些条目。 */
export async function triggerTranscode(
  force = false,
  ids?: string[],
): Promise<{ queued: number; entries?: number }> {
  const { data } = await api.post<{ queued: number; entries?: number }>(
    '/admin/maintenance/transcode',
    ids && ids.length > 0 ? { ids } : undefined,
    force ? { params: { force: 1 } } : undefined,
  );
  return data;
}

/** 手动触发响度计算（后台执行）；传 ids 只处理所选条目，不传则处理全部。 */
export async function computeLoudness(ids?: string[]): Promise<{ queued: number; entries: number }> {
  const { data } = await api.post<{ queued: number; entries: number }>(
    '/admin/maintenance/loudness',
    ids && ids.length > 0 ? { ids } : undefined,
  );
  return data;
}

/** 给「有视频但没封面」的历史条目批量补首帧封面（后台任务队列）。 */
export async function backfillCovers(): Promise<{ queued: number }> {
  const { data } = await api.post<{ queued: number }>('/admin/maintenance/covers');
  return data;
}
