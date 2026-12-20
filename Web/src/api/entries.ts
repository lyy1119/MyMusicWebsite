import { api } from './client';
import type {
  LinkedMVSummary,
  ListEntriesQuery,
  MediaEntry,
  MediaEntryPage,
  UpdateEntryPayload,
  Visibility,
} from './types';

/** 媒体库分页列表。sort 默认 -created_at。 */
export async function listEntries(query: ListEntriesQuery): Promise<MediaEntryPage> {
  const { data } = await api.get<MediaEntryPage>('/media/entries', {
    params: {
      page: query.page ?? 1,
      page_size: query.page_size ?? 20,
      q: query.q?.trim() || undefined,
      kind: query.kind || undefined,
      sort: query.sort,
      owner_id: query.owner_id || undefined,
    },
  });
  return data;
}

export async function getEntry(id: string): Promise<MediaEntry> {
  const { data } = await api.get<MediaEntry>(`/media/entries/${encodeURIComponent(id)}`);
  return data;
}

/** 编辑条目（owner 或管理员）。后端对缺省字段保持不变。 */
export async function updateEntry(id: string, payload: UpdateEntryPayload): Promise<MediaEntry> {
  const { data } = await api.patch<MediaEntry>(`/media/entries/${encodeURIComponent(id)}`, payload);
  return data;
}

/** 从源文件提取封面（音频内嵌封面 / MV 视频首帧）并替换当前封面。 */
export async function extractCover(id: string): Promise<MediaEntry> {
  const { data } = await api.post<MediaEntry>(
    `/media/entries/${encodeURIComponent(id)}/cover/extract`,
  );
  return data;
}

/** 从源文件重新读取标签（标题/歌手/专辑/流派/年份/音轨号）并更新条目。 */
export async function extractMeta(id: string): Promise<MediaEntry> {
  const { data } = await api.post<MediaEntry>(
    `/media/entries/${encodeURIComponent(id)}/meta/extract`,
  );
  return data;
}

/** 换源：把条目当前的源文件换成刚上传的文件（owner 或管理员；不会自动转码）。 */
export async function replaceSource(id: string, fileId: string): Promise<MediaEntry> {
  const { data } = await api.post<MediaEntry>(
    `/media/entries/${encodeURIComponent(id)}/source`,
    { file_id: fileId },
  );
  return data;
}

/** 删除条目（owner 或管理员）：文件引用归零后进回收站，按站点设置延后清理。 */
export async function deleteEntry(id: string): Promise<void> {
  await api.delete(`/media/entries/${encodeURIComponent(id)}`);
}

/** 手动用视频首帧重新生成封面（owner 或管理员）。 */
export async function regenerateCover(id: string): Promise<MediaEntry> {
  const { data } = await api.post<MediaEntry>(`/media/entries/${encodeURIComponent(id)}/cover/regenerate`);
  return data;
}

/** 手动重新转码单个条目（owner 或管理员）：重新生成网页版产物，原始文件不动。 */
export async function retranscodeEntry(id: string): Promise<{ queued: number }> {
  const { data } = await api.post<{ queued: number }>(
    `/media/entries/${encodeURIComponent(id)}/transcode`,
  );
  return data;
}

export interface BatchDeleteResult {
  deleted: number;
  total: number;
  skipped: { id: string; reason: string }[];
}

/** 批量删除条目（逐条校验归属：所有者或管理员）。 */
export async function batchDeleteEntries(ids: string[]): Promise<BatchDeleteResult> {
  const { data } = await api.post<BatchDeleteResult>('/media/entries/batch-delete', { ids });
  return data;
}

export interface BatchUpdateResult {
  updated: number;
  total: number;
  skipped: { id: string; reason: string }[];
}

/** 批量设置可见性 / 是否允许下载（owner 或管理员）。 */
export async function batchUpdateEntries(
  ids: string[],
  patch: { visibility?: Visibility; downloadable?: boolean },
): Promise<BatchUpdateResult> {
  const { data } = await api.post<BatchUpdateResult>('/media/entries/batch-update', {
    ids,
    ...patch,
  });
  return data;
}

/** 挂载一个 MV 到歌曲（owner 或管理员）。返回更新后的条目。 */
export async function linkEntryMv(id: string, mvId: string): Promise<MediaEntry> {
  const { data } = await api.post<MediaEntry>(
    `/media/entries/${encodeURIComponent(id)}/mvs`,
    { mv_id: mvId },
  );
  return data;
}

/** 解除某条 MV 挂载关系（只删关系，不删 MV 本身）。返回更新后的条目。 */
export async function unlinkEntryMv(id: string, mvId: string): Promise<MediaEntry> {
  const { data } = await api.delete<MediaEntry>(
    `/media/entries/${encodeURIComponent(id)}/mvs/${encodeURIComponent(mvId)}`,
  );
  return data;
}

/** 列出某歌曲挂载的 MV。 */
export async function listEntryMvs(id: string): Promise<LinkedMVSummary[]> {
  const { data } = await api.get<{ items: LinkedMVSummary[] }>(
    `/media/entries/${encodeURIComponent(id)}/mvs`,
  );
  return data.items;
}
