import { useMemo, useState } from 'react';
import type { MediaEntry } from '../api/types';
import { AUDIO_QUALITY_ORDER, VIDEO_QUALITY_ORDER } from '../utils/qualities';

export function useEntryQualities(entry: MediaEntry | null, setError: (error: string | null) => void) {
  /** 允许播放的画质（null 表示不限制） */
  const [allowedAudio, setAllowedAudio] = useState<string[] | null>(null);
  const [allowedVideo, setAllowedVideo] = useState<string[] | null>(null);
  // 该条目实际拥有的画质（只有存在的档位才需要勾选）
  const availableAudio = useMemo(() => {
    if (!entry) return [] as string[];
    const set = new Set<string>();
    for (const rel of entry.relations ?? []) {
      if (rel.role !== 'audio') continue;
      set.add(rel.quality ?? 'hires');
    }
    return AUDIO_QUALITY_ORDER.filter((q) => set.has(q)) as string[];
  }, [entry]);
  const availableVideo = useMemo(() => {
    if (!entry) return [] as string[];
    const set = new Set<string>();
    for (const rel of entry.relations ?? []) {
      if (rel.role === 'video_web_low') set.add('fluent');
      if (rel.role === 'video_web_720') set.add('medium');
      if (rel.role === 'video_web') set.add('high');
      if (rel.role === 'video') set.add('original');
    }
    return VIDEO_QUALITY_ORDER.filter((q) => set.has(q)) as string[];
  }, [entry]);

  const isAllowed = (kind: 'audio' | 'video', quality: string): boolean => {
    const list = kind === 'audio' ? allowedAudio : allowedVideo;
    return list === null || list.includes(quality);
  };

  const toggleQuality = (kind: 'audio' | 'video', quality: string, available: string[]) => {
    const current = kind === 'audio' ? allowedAudio : allowedVideo;
    // null 表示当前全允许：展开成完整列表再取消勾选
    const base = current ?? available;
    const next = base.includes(quality)
      ? base.filter((q) => q !== quality)
      : [...base, quality];
    const lostPlayback = kind === 'audio' && available.some((q) => q !== 'original')
      && !next.some((q) => q !== 'original' && available.includes(q));
    if (next.length === 0 || lostPlayback) {
      setError('至少要保留一个可播放画质，否则该作品无法播放');
      return;
    }
    setError(null);
    if (kind === 'audio') setAllowedAudio(next);
    else setAllowedVideo(next);
  };

  return { availableAudio, availableVideo, isAllowed, toggleQuality, setAllowedAudio, setAllowedVideo };
}
