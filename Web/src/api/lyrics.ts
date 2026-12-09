import { api } from './client';
import type {
  CreateLyricPayload,
  ListLyricsQuery,
  Lyric,
  LyricPage,
  UpdateLyricPayload,
} from './types';

/**
 * 歌词库列表：后端返回「自己的 + 公开的」（管理员能看到全部）。
 * 歌词内容本体仍在 files 表里，登记只带 file_id。
 */
export async function listLyrics(query: ListLyricsQuery = {}): Promise<LyricPage> {
  const { data } = await api.get<LyricPage>('/lyrics', {
    params: {
      q: query.q?.trim() || undefined,
      mine: query.mine ? 1 : undefined,
      page: query.page ?? 1,
      page_size: query.page_size ?? 20,
    },
  });
  return data;
}

/** 登记一个已上传的歌词文件（.lrc / .txt），返回 201。 */
export async function createLyric(payload: CreateLyricPayload): Promise<Lyric> {
  const { data } = await api.post<Lyric>('/lyrics', {
    file_id: payload.file_id,
    ...(payload.name?.trim() ? { name: payload.name.trim() } : {}),
    ...(payload.visibility ? { visibility: payload.visibility } : {}),
    ...(payload.encoding ? { encoding: payload.encoding } : {}),
  });
  return data;
}

/** 改名 / 改可见性（只有 owner 或管理员）。 */
export async function updateLyric(id: string, payload: UpdateLyricPayload): Promise<Lyric> {
  const { data } = await api.patch<Lyric>(`/lyrics/${encodeURIComponent(id)}`, payload);
  return data;
}

/** 只删登记记录，不动物理文件（可能还被别的条目引用）。 */
export async function deleteLyric(id: string): Promise<void> {
  await api.delete(`/lyrics/${encodeURIComponent(id)}`);
}
