import { API_BASE, api } from './client';
import { tokenStore } from '../auth/token';
import type { HistoryFilter, HistoryPage, RecordHistoryPayload } from './types';

export async function fetchHistory(
  status: HistoryFilter,
  page = 1,
  pageSize = 20,
): Promise<HistoryPage> {
  const { data } = await api.get<HistoryPage>('/me/history', {
    params: { status, page, page_size: pageSize },
  });
  return data;
}

export async function recordHistory(payload: RecordHistoryPayload): Promise<void> {
  if (!tokenStore.getAccessToken()) return;
  await api.post('/me/history', payload);
}

export async function deleteHistoryItem(entryId: string): Promise<void> {
  await api.delete(`/me/history/${encodeURIComponent(entryId)}`);
}

export async function clearHistory(): Promise<void> {
  await api.delete('/me/history');
}

/**
 * 离开/隐藏页面时补报一次进度。
 * axios 请求在 unload 后可能被浏览器取消，这里用 fetch keepalive 兜底；
 * 由于 sendBeacon 无法自定义请求头，只能手动带上 Bearer。
 */
export function recordHistoryKeepalive(payload: RecordHistoryPayload): void {
  const token = tokenStore.getAccessToken();
  if (!token) return;
  const headers = { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` };
  try {
    void fetch(`${API_BASE}/me/history`, {
      method: 'POST',
      headers,
      body: JSON.stringify(payload),
      keepalive: true,
    }).catch(() => undefined);
  } catch {
    // 忽略：页面已在卸载中
  }
}

/** 进入播放页时取“未听完”的续播点（entry_id -> position_ms）。 */
export async function fetchResumePositions(): Promise<Map<string, number>> {
  const map = new Map<string, number>();
  if (!tokenStore.getAccessToken()) return map;
  try {
    const page = await fetchHistory('in_progress', 1, 50);
    for (const item of page.items) {
      if (!item.completed && item.position_ms > 0) map.set(item.entry_id, item.position_ms);
    }
  } catch {
    // 历史接口不可用不应阻塞播放
  }
  return map;
}
