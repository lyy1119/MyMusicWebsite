import { api } from './client';
import type {
  CreateMediaEntryRequest,
  ListMediaEntriesParams,
  MediaEntry,
  MediaEntryPage,
  MediaEntryPreview,
  UpdateMediaEntryRequest,
} from './types';

/** 封面尺寸：large = 512×512，small = 64×64。 */
export type CoverSize = 'large' | 'small';

export async function listEntries(params: ListMediaEntriesParams): Promise<MediaEntryPage> {
  const { data } = await api.get<MediaEntryPage>('/media/entries', { params });
  return data;
}

export async function getEntry(id: string): Promise<MediaEntry> {
  const { data } = await api.get<MediaEntry>(`/media/entries/${encodeURIComponent(id)}`);
  return data;
}

/** 对已上传文件做一次元数据识别，用于新建条目前的预填。 */
export async function previewEntry(fileId: string): Promise<MediaEntryPreview> {
  const { data } = await api.post<MediaEntryPreview>('/media/entries/preview', {
    file_id: fileId,
  });
  return data;
}

export async function createEntry(payload: CreateMediaEntryRequest): Promise<MediaEntry> {
  const { data } = await api.post<MediaEntry>('/media/entries', payload);
  return data;
}

export async function updateEntry(
  id: string,
  payload: UpdateMediaEntryRequest,
): Promise<MediaEntry> {
  const { data } = await api.patch<MediaEntry>(`/media/entries/${encodeURIComponent(id)}`, payload);
  return data;
}

export async function deleteEntry(id: string): Promise<void> {
  await api.delete(`/media/entries/${encodeURIComponent(id)}`);
}

/**
 * 取封面二进制。
 * 封面接口需要 Bearer，不能直接塞进 <img src>，所以这里用 blob 转 objectURL 展示。
 * 无封面时后端返回 404，由调用方按“没有封面”处理。
 */
export async function fetchEntryCover(entryId: string, size: CoverSize = 'small'): Promise<Blob> {
  const { data } = await api.get<Blob>(`/media/entries/${encodeURIComponent(entryId)}/cover`, {
    params: { size },
    responseType: 'blob',
    headers: { Accept: 'image/*' },
  });
  return data;
}

export interface BatchDeleteResult {
  deleted: number;
  total: number;
  skipped: { id: string; reason: string }[];
}

/** 批量删除条目（逐条校验归属，管理员可删任意条目）。 */
/** 从源文件提取封面（音频内嵌封面 / MV 视频首帧）。 */
export async function extractCover(id: string): Promise<MediaEntry> {
  const { data } = await api.post<MediaEntry>(
    `/media/entries/${encodeURIComponent(id)}/cover/extract`,
  );
  return data;
}

/** 从源文件重新提取标签并更新条目元数据。 */
export async function extractMeta(id: string): Promise<MediaEntry> {
  const { data } = await api.post<MediaEntry>(
    `/media/entries/${encodeURIComponent(id)}/meta/extract`,
  );
  return data;
}

export async function batchDeleteEntries(ids: string[]): Promise<BatchDeleteResult> {
  const { data } = await api.post<BatchDeleteResult>('/media/entries/batch-delete', { ids });
  return data;
}
