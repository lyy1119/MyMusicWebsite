import Hls from 'hls.js/light';
import { API_BASE } from '../api/client';
import { tokenStore } from '../auth/token';
import { buildSrc } from './playback';
import type { PlayerTrack, PlayMode } from './types';

const sessions = new WeakMap<HTMLMediaElement, Hls>();

export function releaseDelivery(media: HTMLMediaElement) {
  const session = sessions.get(media);
  sessions.delete(media);
  session?.destroy();
}

interface PendingPlayback {
  autoPlay: boolean;
  seekSec: number | null;
}

// 所有切歌、切档、恢复操作共用一个入口。仅当前会话允许回退，避免旧请求覆盖新曲目。
export function loadDelivery(
  media: HTMLMediaElement, track: PlayerTrack, mode: PlayMode,
  quality: string | null, pending: PendingPlayback,
) {
  releaseDelivery(media);
  const loadRange = () => {
    media.src = buildSrc(track, mode, quality);
    media.load();
  };
  const version = quality && track.hls?.[`${mode}:${quality}`];
  if (!version || !Hls.isSupported()) return loadRange();

  const path = [mode, quality, version].map((part) => encodeURIComponent(part!)).join('/');
  const manifest = new URL(
    `${API_BASE}/media/entries/${encodeURIComponent(track.id)}/hls/${path}/index.m3u8`, location.href,
  );
  const segment = new URL('media.m4s', manifest);
  const hls = new Hls({
    maxBufferLength: 18,
    maxMaxBufferLength: 30,
    maxBufferSize: 0,
    backBufferLength: 12,
    startPosition: pending.seekSec ?? 0,
    // 清单中不存令牌。只向当前 API 的两条精确地址发送认证头。
    xhrSetup(xhr, url) {
      if (url !== manifest.href && url !== segment.href) throw new Error('意外的媒体地址');
      xhr.open('GET', url, true);
      const token = tokenStore.getAccessToken();
      if (token) xhr.setRequestHeader('Authorization', `Bearer ${token}`);
    },
  });
  sessions.set(media, hls);
  const fallback = () => {
    if (sessions.get(media) !== hls) return;
    const resume = !media.paused;
    const position = media.currentTime || pending.seekSec;
    releaseDelivery(media);
    pending.seekSec = position;
    pending.autoPlay = resume;
    loadRange();
    if (resume) void media.play().catch(() => undefined);
  };
  hls.on(Hls.Events.ERROR, (_, data) => {
    if (data.fatal) fallback();
  });
  try {
    hls.attachMedia(media);
    hls.loadSource(manifest.href);
  } catch {
    fallback();
  }
}
