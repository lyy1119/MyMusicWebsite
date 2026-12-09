import { mediaUrl } from '../api/client';
import type { EntryKind, MediaRelation, Quality } from '../api/types';

/** 封面：?size=large|small + access_token */
export function coverUrl(entryId: string, size: 'large' | 'small' = 'large'): string {
  return mediaUrl(`/media/entries/${encodeURIComponent(entryId)}/cover`, { size });
}

/** 音频/视频流：支持 Range，quality 缺省交给后端默认。 */
export function streamUrl(entryId: string, kind: 'audio' | 'video', quality?: Quality): string {
  return mediaUrl(`/media/entries/${encodeURIComponent(entryId)}/stream`, { kind, quality });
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
