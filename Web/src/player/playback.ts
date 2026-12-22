import type { PlayerTrack, PlayMode } from './types';

import type { EntryKind, MediaEntry, PlayQueueItem, Quality } from '../api/types';

import { streamUrl } from '../utils/media';

import {
  availableAudioQualities,
  availableVideoQualities,
  audioQualityOptions,
  pickDefaultQuality,
  videoQualityOptions,
  type QualityOption,
} from '../utils/qualities';

export function playerTrackFromEntry(entry: MediaEntry): PlayerTrack {
  return {
    id: entry.id,
    title: entry.title,
    artist: entry.artist,
    album: entry.album,
    kind: entry.kind,
    durationMs: entry.duration_ms,
    qualities: entry.qualities,
    gain: entry.gain,
    hasWebVideo: entry.has_web_video,
    hasWebVideo720: entry.has_web_video_720,
    hasWebVideoLow: entry.has_web_video_low,
    hasOriginalVideo: entry.has_original_video,
    originalVideoLabel: entry.original_video_label,
    allowedQualities: entry.allowed_qualities ?? null,
  };
}

export function playerTrackFromQueueItem(item: PlayQueueItem): PlayerTrack {
  return {
    id: item.id,
    title: item.title,
    artist: item.artist,
    kind: item.kind,
    durationMs: item.duration_ms,
    qualities: [],
  };
}

/** 条目默认播放模式：MV 放视频，歌曲放音频。 */
export function defaultMode(kind: EntryKind): PlayMode {
  return kind === 'mv' ? 'video' : 'audio';
}

/**
 * 默认音质 / 清晰度（来自用户设置）。
 * 不再有「自动」档：默认音质 hq（高品质），默认画质 high（1080p）；
 * 曲目没有这个档位时，自动取它可用的最高档（见 pickDefaultQuality）。
 */
let defaultAudioQuality = 'hq';
let defaultVideoQuality = 'high';

/** 用户设置变化时由 AuthProvider 调用（播放器不依赖 React 上下文）。 */
export function setDefaultQualities(audio: string, video: string): void {
  defaultAudioQuality = audio || 'hq';
  defaultVideoQuality = video || 'high';
}

/** 按模式与曲目可用档位挑默认码率（偏好档位不存在 → 取可用里最高的一档）。 */
export function defaultQualityFor(track: PlayerTrack, mode: PlayMode): string {
  if (mode === 'video') {
    return pickDefaultQuality(availableVideoQualities(track), defaultVideoQuality);
  }
  return pickDefaultQuality(availableAudioQualities(track), defaultAudioQuality);
}

export function buildSrc(track: PlayerTrack, mode: PlayMode, quality: string | null): string {
  const q = (quality ?? defaultQualityFor(track, mode)) as Quality;
  return streamUrl(track.id, mode, q);
}

/** 当前曲目可切换的码率/清晰度选项；空数组表示没得选。 */
export function qualityOptions(track: PlayerTrack | null, mode: PlayMode): QualityOption[] {
  if (!track) return [];
  // 具体过滤逻辑在 utils/qualities.ts（纯函数，便于单测）；
  // 上传者关掉的档位不会出现在菜单里，后端也会二次校验。
  return mode === 'video' ? videoQualityOptions(track) : audioQualityOptions(track);
}
