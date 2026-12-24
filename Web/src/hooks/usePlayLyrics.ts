import { useEffect, useState } from 'react';
import axios from 'axios';
import { api } from '../api/client';
import type { MediaEntry } from '../api/types';
import { parseLrc, type LyricBlock } from '../utils/lrc';

export function usePlayLyrics(id: string, entry: MediaEntry | null) {
  const [lyrics, setLyrics] = useState<LyricBlock[]>([]);
  const [lyricsStatus, setLyricsStatus] = useState<'loading' | 'ready' | 'empty' | 'error'>('loading');
  /* ---------------------- 歌词 ---------------------- */

  const lyricsEligible = entry != null && entry.id === id && entry.kind !== 'mv';
  // 歌词文件变了（换了一份/改了编码）就换 URL，避开浏览器与 Service Worker 的旧缓存
  const lyricsVersion = entry
    ? `${entry.lyrics_file_id ?? ''}-${entry.lyrics?.updated_at ?? ''}`
    : '';

  useEffect(() => {
    const controller = new AbortController();
    setLyrics([]);
    // MV 不展示歌词：连请求都不发
    if (!lyricsEligible) {
      setLyricsStatus('empty');
      return () => controller.abort();
    }

    let cancelled = false;
    setLyricsStatus('loading');

    // 用 axios 实例拉歌词：401 时能复用 token 刷新逻辑（fetch 无法自动刷新）
    api
      .get<string>(`/media/entries/${encodeURIComponent(id)}/lyrics`, {
        signal: controller.signal,
        responseType: 'text',
        params: lyricsVersion ? { v: lyricsVersion } : undefined,
      })
      .then((response) => {
        if (cancelled) return;
        const text = typeof response.data === 'string' ? response.data : '';
        const parsed = parseLrc(text);
        if (parsed.blocks.length === 0) {
          setLyrics([]);
          setLyricsStatus('empty');
        } else {
          setLyrics(parsed.blocks);
          setLyricsStatus('ready');
        }
      })
      .catch((err: unknown) => {
        if (cancelled || controller.signal.aborted) return;
        if (axios.isAxiosError(err) && err.response?.status === 404) {
          setLyrics([]);
          setLyricsStatus('empty');
          return;
        }
        setLyrics([]);
        setLyricsStatus('error');
      });

    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [id, lyricsEligible, lyricsVersion]);

  return { lyrics, lyricsStatus };
}
