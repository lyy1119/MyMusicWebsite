import { mediaUrl } from '../api/client';
import type { CoverSize, EntryKind, MediaRelation, Quality } from '../api/types';

/**
 * 封面：?size=large(512) | medium(128) | small(64) + access_token
 * 媒体库卡片用 medium，列表小图用 small，详情/播放用 large。
 */
export function coverUrl(entryId: string, size: CoverSize = 'large', version?: number): string {
  return mediaUrl(`/media/entries/${encodeURIComponent(entryId)}/cover`, { size, v: version });
}

/** 下载封面（512×512，后端按附件返回，文件名「标题 - 封面.ext」）。 */
export function coverDownloadUrl(entryId: string): string {
  return mediaUrl(`/media/entries/${encodeURIComponent(entryId)}/cover`, {
    size: 'large',
    download: 1,
  });
}

/** 音频/视频流：支持 Range，quality 缺省交给后端默认。 */
export function streamUrl(entryId: string, kind: 'audio' | 'video', quality?: Quality, playerId?: string): string {
  return mediaUrl(`/media/entries/${encodeURIComponent(entryId)}/stream`, {
    kind, quality, player_id: playerId,
  });
}

/** 按码率下载：/media/entries/{id}/download?kind=…&quality=...（会带上 access_token） */
export function downloadUrl(entryId: string, quality: string, kind: 'audio' | 'video'): string {
  return mediaUrl(`/media/entries/${encodeURIComponent(entryId)}/download`, { kind, quality });
}

/** 下载歌词原始文件（保留原文件名；带 access_token，浏览器可直接导航）。 */
export function lyricDownloadUrl(lyricId: string): string {
  return mediaUrl(`/lyrics/${encodeURIComponent(lyricId)}/download`, {});
}

/** 歌词原文（text/plain，可能 404）。 */
export function lyricsUrl(entryId: string): string {
  return mediaUrl(`/media/entries/${encodeURIComponent(entryId)}/lyrics`, {});
}

export function kindToStreamKind(kind: EntryKind): 'audio' | 'video' {
  return kind === 'mv' ? 'video' : 'audio';
}

/**
 * “有没有视频”：原始 video 与后端转码的 video_web 都算，
 * 只看 role === 'video' 会漏掉只有通用版本的条目。
 */
export function hasVideoRelation(relations: MediaRelation[] | undefined): boolean {
  return relations?.some((relation) => relation.role === 'video' || relation.role === 'video_web') ?? false;
}
