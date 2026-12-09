import { api } from './client';
import type { ListEntriesQuery, MediaEntry, MediaEntryPage } from './types';

/** 资料库分页列表。sort 默认 -created_at。 */
export async function listEntries(query: ListEntriesQuery): Promise<MediaEntryPage> {
  const { data } = await api.get<MediaEntryPage>('/media/entries', {
    params: {
      page: query.page ?? 1,
      page_size: query.page_size ?? 20,
      q: query.q?.trim() || undefined,
      kind: query.kind || undefined,
      sort: query.sort,
    },
  });
  return data;
}

export async function getEntry(id: string): Promise<MediaEntry> {
  const { data } = await api.get<MediaEntry>(`/media/entries/${encodeURIComponent(id)}`);
  return data;
}
