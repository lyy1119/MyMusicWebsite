import { api } from './client';
import type {
  CreatePlaylistPayload,
  Playlist,
  PlaylistDetail,
  PlaylistItem,
  PlaylistPage,
  UpdatePlaylistPayload,
} from './types';

/** 我的歌单（后端只回当前用户拥有的）。 */
export async function listPlaylists(page = 1, pageSize = 20): Promise<PlaylistPage> {
  const { data } = await api.get<PlaylistPage>('/playlists', {
    params: { page, page_size: pageSize },
  });
  return data;
}

/** 歌单详情（含条目）。非本人歌单需要分享授权。 */
export async function getPlaylist(id: string): Promise<PlaylistDetail> {
  const { data } = await api.get<PlaylistDetail>(`/playlists/${encodeURIComponent(id)}`);
  return data;
}

/** 新建歌单；audience 角色会收到 403。 */
export async function createPlaylist(payload: CreatePlaylistPayload): Promise<Playlist> {
  const { data } = await api.post<Playlist>('/playlists', payload);
  return data;
}

export async function updatePlaylist(id: string, payload: UpdatePlaylistPayload): Promise<Playlist> {
  const { data } = await api.patch<Playlist>(`/playlists/${encodeURIComponent(id)}`, payload);
  return data;
}

export async function deletePlaylist(id: string): Promise<void> {
  await api.delete(`/playlists/${encodeURIComponent(id)}`);
}

/** 加入条目；重复添加后端返回 409。 */
export async function addPlaylistItem(
  playlistId: string,
  entryId: string,
  position?: number,
): Promise<PlaylistItem> {
  const { data } = await api.post<PlaylistItem>(
    `/playlists/${encodeURIComponent(playlistId)}/items`,
    position === undefined ? { entry_id: entryId } : { entry_id: entryId, position },
  );
  return data;
}

/** 调整顺序：position 是浮点排序位。后端可能回 204，也可能回条目体，这里都忽略。 */
export async function movePlaylistItem(
  playlistId: string,
  itemId: string,
  position: number,
): Promise<void> {
  await api.patch(`/playlists/${encodeURIComponent(playlistId)}/items/${encodeURIComponent(itemId)}`, {
    position,
  });
}

export async function removePlaylistItem(playlistId: string, itemId: string): Promise<void> {
  await api.delete(
    `/playlists/${encodeURIComponent(playlistId)}/items/${encodeURIComponent(itemId)}`,
  );
}
