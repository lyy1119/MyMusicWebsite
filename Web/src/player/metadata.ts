import type { MediaEntrySummary } from '../api/types';
import type { PlayerTrack } from './types';

export function playerTrackFromEntry(entry: MediaEntrySummary): PlayerTrack {
  return {
    id: entry.id,
    title: entry.title,
    artist: entry.artist,
    album: entry.album,
    kind: entry.kind,
    durationMs: entry.duration_ms,
    qualities: entry.qualities.filter((q) => q !== 'original'),
    // 保留原始条目中的清单供编辑页展示，仅过滤本次播放可选的传输方式。
    hls: entry.hls_enabled === false ? undefined : entry.hls,
    gain: validGain(entry.gain),
    hasWebVideo: entry.has_web_video,
    hasWebVideo720: entry.has_web_video_720,
    hasWebVideoLow: entry.has_web_video_low,
    hasOriginalVideo: entry.has_original_video,
    originalVideoLabel: entry.original_video_label,
    allowedQualities: entry.allowed_qualities ?? null,
  };
}

export function validGain(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? value : 1;
}
