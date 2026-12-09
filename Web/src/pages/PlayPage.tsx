import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
} from 'react';
import axios from 'axios';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import { api } from '../api/client';
import { getEntry } from '../api/entries';
import { fetchResumePositions, recordHistory, recordHistoryKeepalive } from '../api/history';
import type {
  MediaEntry,
  PlayLocationState,
  PlayQueueItem,
  RecordHistoryPayload,
} from '../api/types';
import { Cover } from '../components/Cover';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import {
  findActiveLine,
  parseLrc,
  type LrcLine,
} from '../utils/lrc';
import { coverUrl, streamUrl } from '../utils/media';
import {
  formatSeconds,
  pickQuality,
  qualityLabel,
  kindLabel,
} from '../utils/format';
import { getErrorMessage } from '../utils/problem';
import { toPlayQueue } from '../utils/queue';

type MediaKind = 'audio' | 'video';

/** 播放页：播放/暂停、进度拖动、上下首、歌词同步、15 秒进度上报。 */
export function PlayPage() {
  const { id = '' } = useParams();
  const location = useLocation();
  const navigate = useNavigate();

  // 进入时的上下文只取一次：之后换歌靠内部状态，location.state 不再覆盖
  const initial = useRef<PlayLocationState | null>(
    (location.state as PlayLocationState | null) ?? null,
  ).current;
  const source = initial?.source ?? 'direct';
  const playlistId = initial?.playlist_id;
  const mountIdRef = useRef(id);
  const tParamRef = useRef<string | null>(new URLSearchParams(location.search).get('t'));

  const [entry, setEntry] = useState<MediaEntry | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [mediaError, setMediaError] = useState<string | null>(null);

  const [queue, setQueue] = useState<PlayQueueItem[]>(() => initial?.queue ?? []);
  const [index, setIndex] = useState<number>(() => initial?.index ?? 0);

  const [mediaKind, setMediaKind] = useState<MediaKind>('audio');
  const [playing, setPlaying] = useState(false);
  const [currentSec, setCurrentSec] = useState(0);
  const [durationSec, setDurationSec] = useState(0);
  const [seekDraft, setSeekDraft] = useState<number | null>(null);

  const [lyrics, setLyrics] = useState<LrcLine[]>([]);
  const [lyricsStatus, setLyricsStatus] = useState<'loading' | 'ready' | 'empty' | 'error'>('loading');

  const audioRef = useRef<HTMLAudioElement | null>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const mediaKindRef = useRef<MediaKind>('audio');
  const entryRef = useRef<MediaEntry | null>(null);
  const queueRef = useRef<PlayQueueItem[]>(initial?.queue ?? []);
  const indexRef = useRef(index);
  const liveRef = useRef({ entryId: '', posMs: 0, durMs: 0 });
  const lastSentRef = useRef({ posMs: -1, at: 0 });
  const pendingSeekRef = useRef<number | null>(null);
  const appliedInitialSeekRef = useRef(false);
  const resumeMapRef = useRef<Map<string, number>>(new Map());
  const resumeReadyRef = useRef(false);
  const lyricsBoxRef = useRef<HTMLDivElement | null>(null);
  const lineRefs = useRef<(HTMLParagraphElement | null)[]>([]);

  const getMedia = useCallback(
    (): HTMLAudioElement | HTMLVideoElement | null =>
      mediaKind === 'video' ? videoRef.current : audioRef.current,
    [mediaKind],
  );

  useEffect(() => {
    indexRef.current = index;
  }, [index]);

  /* ---------------------- 载入条目 / 队列 ---------------------- */

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    setMediaError(null);
    setSeekDraft(null);
    setCurrentSec(0);
    setDurationSec(0);
    appliedInitialSeekRef.current = false;
    pendingSeekRef.current = null;

    getEntry(id)
      .then((data) => {
        if (cancelled) return;
        entryRef.current = data;
        setEntry(data);
        setMediaKind(data.kind === 'mv' ? 'video' : 'audio');

        const previous = queueRef.current;
        const found = previous.findIndex((item) => item.id === data.id);
        let nextQueue: PlayQueueItem[];
        let nextIndex: number;
        if (previous.length === 0 || found < 0) {
          nextQueue = toPlayQueue([data]);
          nextIndex = 0;
        } else {
          nextQueue = previous.map((item, itemIndex) =>
            itemIndex === found
              ? {
                  ...item,
                  title: data.title,
                  artist: data.artist,
                  cover_url: data.cover_url,
                  duration_ms: data.duration_ms,
                }
              : item,
          );
          nextIndex = found;
        }
        queueRef.current = nextQueue;
        setQueue(nextQueue);
        setIndex(nextIndex);
        document.title = `${data.title} · 个人音乐站`;
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setError(getErrorMessage(err, '作品加载失败'));
        setEntry(null);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [id]);

  /* ---------------------- 歌词 ---------------------- */

  useEffect(() => {
    let cancelled = false;
    const controller = new AbortController();
    setLyrics([]);
    setLyricsStatus('loading');

    // 用 axios 实例拉歌词：401 时能复用 token 刷新逻辑（fetch 无法自动刷新）
    api
      .get<string>(`/media/entries/${encodeURIComponent(id)}/lyrics`, {
        signal: controller.signal,
        responseType: 'text',
      })
      .then((response) => {
        if (cancelled) return;
        const text = typeof response.data === 'string' ? response.data : '';
        const parsed = parseLrc(text);
        if (parsed.lines.length === 0) {
          setLyrics([]);
          setLyricsStatus('empty');
        } else {
          setLyrics(parsed.lines);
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
  }, [id]);

  /* ---------------------- 上报进度 ---------------------- */

  const report = useCallback(
    (opts?: { keepalive?: boolean; force?: boolean }) => {
      const current = entryRef.current;
      const live = liveRef.current;
      if (!current || live.entryId !== current.id) return;
      const posMs = Math.max(0, Math.round(live.posMs));
      const durMs = Math.max(0, Math.round(live.durMs || current.duration_ms || 0));
      if (posMs <= 0) return;

      // 同一位置 5 秒内不重复写库（暂停/切歌/离开页面可能连续触发）
      if (!opts?.force && lastSentRef.current.posMs === posMs && Date.now() - lastSentRef.current.at < 5000) {
        return;
      }
      lastSentRef.current = { posMs, at: Date.now() };

      const payload: RecordHistoryPayload = {
        entry_id: current.id,
        position_ms: posMs,
        duration_ms: durMs,
        source,
        ...(playlistId ? { playlist_id: playlistId } : {}),
      };

      if (opts?.keepalive) recordHistoryKeepalive(payload);
      else void recordHistory(payload).catch(() => undefined);
    },
    [source, playlistId],
  );

  useEffect(() => {
    if (!entry) return;
    const timer = window.setInterval(() => report(), 15000);
    return () => window.clearInterval(timer);
  }, [entry, report]);

  // 离开页面 / 切后台时补报一次
  const flush = useCallback(() => report({ keepalive: true }), [report]);
  useEffect(() => {
    const onPageHide = () => flush();
    const onVisibilityChange = () => {
      if (document.visibilityState === 'hidden') flush();
    };
    window.addEventListener('pagehide', onPageHide);
    window.addEventListener('beforeunload', onPageHide);
    document.addEventListener('visibilitychange', onVisibilityChange);
    return () => {
      window.removeEventListener('pagehide', onPageHide);
      window.removeEventListener('beforeunload', onPageHide);
      document.removeEventListener('visibilitychange', onVisibilityChange);
      flush();
    };
  }, [flush]);

  /* ---------------------- 播放控制 ---------------------- */

  useEffect(() => {
    mediaKindRef.current = mediaKind;
  }, [mediaKind]);

  const applyInitialSeek = useCallback(() => {
    if (appliedInitialSeekRef.current) return;
    const el = mediaKindRef.current === 'video' ? videoRef.current : audioRef.current;
    if (!el) return;
    const duration = Number.isFinite(el.duration) ? el.duration : 0;
    if (duration <= 0) return;

    let target = 0;
    const queryTarget =
      id === mountIdRef.current && tParamRef.current != null ? Number(tParamRef.current) : NaN;
    if (Number.isFinite(queryTarget) && queryTarget > 0) {
      target = queryTarget;
    } else if (resumeReadyRef.current) {
      target = (resumeMapRef.current.get(id) ?? 0) / 1000;
    } else {
      return; // 等续播数据回来再决定
    }

    appliedInitialSeekRef.current = true;
    if (target > 1 && target < duration - 1.5) {
      el.currentTime = target;
      setCurrentSec(el.currentTime);
      liveRef.current = {
        entryId: id,
        posMs: Math.round(el.currentTime * 1000),
        durMs: Math.round(duration * 1000),
      };
    }
  }, [id]);

  /* ---------------------- 续播位置 ---------------------- */

  useEffect(() => {
    let cancelled = false;
    fetchResumePositions().then((map) => {
      if (cancelled) return;
      resumeMapRef.current = map;
      resumeReadyRef.current = true;
      if (!appliedInitialSeekRef.current) applyInitialSeek();
    });
    return () => {
      cancelled = true;
    };
  }, [applyInitialSeek]);

  function handleLoadedMetadata() {
    const el = getMedia();
    if (!el) return;
    const duration = Number.isFinite(el.duration) ? el.duration : 0;
    setDurationSec(duration);
    liveRef.current = {
      entryId: id,
      posMs: Math.round(el.currentTime * 1000),
      durMs: Math.round(duration * 1000),
    };

    if (pendingSeekRef.current != null) {
      const target = pendingSeekRef.current;
      pendingSeekRef.current = null;
      if (duration > 0) {
        el.currentTime = Math.min(Math.max(0, target), Math.max(0, duration - 0.5));
        setCurrentSec(el.currentTime);
      }
    } else {
      applyInitialSeek();
    }

    void el.play().catch(() => undefined);
  }

  function handleTimeUpdate() {
    const el = getMedia();
    if (!el) return;
    const position = el.currentTime;
    setCurrentSec(position);
    liveRef.current = {
      entryId: id,
      posMs: Math.round(position * 1000),
      durMs: Math.round((Number.isFinite(el.duration) ? el.duration : 0) * 1000),
    };
  }

  function togglePlay() {
    const el = getMedia();
    if (!el) return;
    if (el.paused) void el.play().catch(() => undefined);
    else el.pause();
  }

  function commitSeek(value: number) {
    const el = getMedia();
    if (!el) return;
    const limit = Number.isFinite(el.duration) ? el.duration : durationSec;
    el.currentTime = Math.max(0, Math.min(value, Math.max(0, limit - 0.2)));
    setCurrentSec(el.currentTime);
    setSeekDraft(null);
  }

  const goTo = useCallback(
    (nextIndex: number) => {
      const list = queueRef.current;
      const next = list[nextIndex];
      if (!next) return;
      report({ force: true });
      const el = getMedia();
      if (el) el.pause();
      pendingSeekRef.current = null;
      appliedInitialSeekRef.current = false;
      lastSentRef.current = { posMs: -1, at: 0 };
      setSeekDraft(null);
      setIndex(nextIndex);
      setMediaKind(next.kind === 'mv' ? 'video' : 'audio');
      navigate(`/play/${next.id}`, {
        replace: true,
        state: { queue: list, index: nextIndex, source, playlist_id: playlistId } satisfies PlayLocationState,
      });
    },
    [getMedia, navigate, playlistId, report, source],
  );

  function handleEnded() {
    report({ force: true });
    const list = queueRef.current;
    if (list.length <= 1) {
      // 没有列表就单曲循环
      const el = getMedia();
      if (el) {
        el.currentTime = 0;
        setCurrentSec(0);
        void el.play().catch(() => undefined);
      }
      return;
    }
    goTo((indexRef.current + 1) % list.length);
  }

  function handleMediaError() {
    setMediaError(
      mediaKind === 'video' ? '视频加载失败，可能后端未转码该档位' : '音频加载失败，可能该音质档位不可用',
    );
    setPlaying(false);
  }

  /* ---------------------- 派生值 ---------------------- */

  const quality = entry ? pickQuality(entry.qualities) : undefined;
  const src = entry
    ? mediaKind === 'video'
      ? streamUrl(entry.id, 'video')
      : streamUrl(entry.id, 'audio', quality)
    : '';
  const displayDuration = durationSec > 0 ? durationSec : (entry?.duration_ms ?? 0) / 1000;
  const shownPosition = seekDraft ?? currentSec;
  const progressPercent = displayDuration > 0 ? Math.min(100, (shownPosition / displayDuration) * 100) : 0;
  const activeIndex = useMemo(
    () => (lyrics.length > 0 ? findActiveLine(lyrics, shownPosition) : -1),
    [lyrics, shownPosition],
  );

  const hasAudioRelation = entry?.relations?.some((relation) => relation.role === 'audio') ?? false;
  const hasVideoRelation = entry?.relations?.some((relation) => relation.role === 'video') ?? false;
  const canSwitchKind = hasAudioRelation && hasVideoRelation;

  useEffect(() => {
    const box = lyricsBoxRef.current;
    const line = activeIndex >= 0 ? lineRefs.current[activeIndex] : null;
    if (!box || !line) return;
    const top = line.offsetTop - box.clientHeight / 2 + line.offsetHeight / 2;
    box.scrollTo({ top: Math.max(0, top), behavior: 'smooth' });
  }, [activeIndex]);

  function toggleKind() {
    const el = getMedia();
    const position = el?.currentTime ?? currentSec;
    pendingSeekRef.current = position > 0.5 ? position * 1000 : null;
    report({ force: true });
    if (el) el.pause();
    setMediaKind((kind) => (kind === 'video' ? 'audio' : 'video'));
    setCurrentSec(position);
    setMediaError(null);
  }

  if (loading) {
    return (
      <div className="page page--immersive">
        <Loading label="正在加载作品…" />
      </div>
    );
  }

  if (error || !entry) {
    return (
      <div className="page page--immersive">
        <div className="player__topbar">
          <Link to="/" className="icon-btn" aria-label="返回资料库">
            <Icon name="chevron-left" size={20} />
          </Link>
        </div>
        <ErrorBanner message={error ?? '作品不存在'} />
        <EmptyState
          title="无法播放"
          description="作品可能已被删除，或你没有访问权限。"
          action={
            <Link to="/" className="btn btn--primary">
              返回资料库
            </Link>
          }
        />
      </div>
    );
  }

  const rangeStyle = { '--progress': `${progressPercent}%` } as CSSProperties;
  const canSkip = queue.length > 1;

  return (
    <div className="page page--immersive play">
      <div className="player">
        <div className="player__topbar">
          <Link to="/" className="icon-btn" aria-label="返回资料库">
            <Icon name="chevron-left" size={20} />
          </Link>
          <span className="player__counter">
            {queue.length > 1 ? `${index + 1} / ${queue.length}` : '正在播放'}
          </span>
          <span className="icon-btn icon-btn--ghost" aria-hidden="true">
            {kindLabel(entry.kind)}
          </span>
        </div>

        {mediaKind === 'video' ? (
          <video
            key={`video-${entry.id}`}
            ref={videoRef}
            className="player__video"
            src={src}
            poster={coverUrl(entry.id, 'large')}
            playsInline
            preload="metadata"
            onClick={togglePlay}
            onLoadedMetadata={handleLoadedMetadata}
            onTimeUpdate={handleTimeUpdate}
            onPlay={() => setPlaying(true)}
            onPause={() => {
              setPlaying(false);
              report();
            }}
            onEnded={handleEnded}
            onError={handleMediaError}
          />
        ) : (
          <Cover entryId={entry.id} title={entry.title} className="player__cover" eager />
        )}

        {mediaKind === 'audio' && (
          <audio
            key={`audio-${entry.id}`}
            ref={audioRef}
            className="player__audio"
            src={src}
            preload="metadata"
            onLoadedMetadata={handleLoadedMetadata}
            onTimeUpdate={handleTimeUpdate}
            onPlay={() => setPlaying(true)}
            onPause={() => {
              setPlaying(false);
              report();
            }}
            onEnded={handleEnded}
            onError={handleMediaError}
          />
        )}

        <div className="player__info">
          <h1 className="player__title">{entry.title}</h1>
          <p className="player__sub">
            {entry.artist || '未知艺术家'}
            {entry.album ? ` · ${entry.album}` : ''}
          </p>
          <div className="player__tags">
            {entry.kind === 'mv' && <span className="tag tag--accent">MV</span>}
            {entry.qualities.map((item) => (
              <span key={item} className={`tag${item === quality ? ' tag--strong' : ''}`}>
                {qualityLabel(item)}
              </span>
            ))}
            {entry.release_year ? <span className="muted">{entry.release_year}</span> : null}
          </div>
        </div>

        <div className="player__timeline">
          <span className="player__time">{formatSeconds(shownPosition)}</span>
          <input
            className="player__range"
            type="range"
            min={0}
            max={Math.max(displayDuration, 0.1)}
            step={0.5}
            value={Math.min(shownPosition, Math.max(displayDuration, 0.1))}
            style={rangeStyle}
            aria-label="播放进度"
            onChange={(event) => setSeekDraft(Number(event.target.value))}
            onPointerUp={(event) => commitSeek(Number((event.target as HTMLInputElement).value))}
            onPointerCancel={() => setSeekDraft(null)}
            onKeyUp={(event) => commitSeek(Number((event.target as HTMLInputElement).value))}
            onBlur={() => setSeekDraft(null)}
          />
          <span className="player__time">{formatSeconds(displayDuration)}</span>
        </div>

        <div className="player__controls">
          <button
            type="button"
            className="player__btn"
            aria-label="上一首"
            disabled={!canSkip}
            onClick={() => goTo((index - 1 + queue.length) % queue.length)}
          >
            <Icon name="prev" size={24} />
          </button>

          <button
            type="button"
            className="player__btn player__btn--main"
            aria-label={playing ? '暂停' : '播放'}
            aria-pressed={playing}
            onClick={togglePlay}
          >
            <Icon name={playing ? 'pause' : 'play'} size={30} filled />
          </button>

          <button
            type="button"
            className="player__btn"
            aria-label="下一首"
            disabled={!canSkip}
            onClick={() => goTo((index + 1) % queue.length)}
          >
            <Icon name="next" size={24} />
          </button>
        </div>

        {canSwitchKind && (
          <button type="button" className="link-btn" onClick={toggleKind}>
            {mediaKind === 'video' ? '听音频' : '看 MV'}
          </button>
        )}

        {mediaError && <p className="form__error">{mediaError}</p>}
      </div>

      <section className="lyrics" aria-label="歌词">
        <h2 className="panel__title">歌词</h2>
        {lyricsStatus === 'loading' && <p className="lyrics__hint">歌词加载中…</p>}
        {lyricsStatus === 'empty' && <p className="lyrics__hint">暂无歌词</p>}
        {lyricsStatus === 'error' && <p className="lyrics__hint">歌词加载失败</p>}
        {lyricsStatus === 'ready' && (
          <div className="lyrics__box" ref={lyricsBoxRef}>
            {lyrics.map((line, lineIndex) => (
              <p
                key={`${line.time}-${lineIndex}`}
                ref={(element) => {
                  lineRefs.current[lineIndex] = element;
                }}
                className={`lyrics__line${lineIndex === activeIndex ? ' is-active' : ''}`}
                onClick={() => commitSeek(line.time)}
              >
                {line.text}
              </p>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
