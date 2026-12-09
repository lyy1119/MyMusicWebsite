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
import { fetchResumePositions } from '../api/history';
import type { HistorySource, MediaEntry, PlayLocationState } from '../api/types';
import { Cover } from '../components/Cover';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import {
  clampSeekTarget,
  getSnapshot as getPlayerSnapshot,
  goToIndex,
  isVideoMode,
  playTrack,
  playerTrackFromEntry,
  resume as resumeAudio,
  seek as seekAudio,
  setContext as setPlayerContext,
  setQueue as setPlayerQueue,
  setVideoMode,
  subscribeTrackChange,
  toggle as toggleAudio,
  usePlayer,
} from '../player';
import { findActiveLine, parseLrc, type LrcLine } from '../utils/lrc';
import { coverUrl, hasVideoRelation, streamUrl } from '../utils/media';
import { formatSeconds, pickQuality, qualityLabel, kindLabel } from '../utils/format';
import { getErrorMessage } from '../utils/problem';
import { toPlayQueue } from '../utils/queue';

type MediaKind = 'audio' | 'video';

/** <video> 的 MEDIA_ERR_SRC_NOT_SUPPORTED（lib.dom 把常量放在实例上，这里直接比对数值）。 */
const MEDIA_ERR_SRC_NOT_SUPPORTED = 4;

/**
 * 播放页：曲目信息、歌词、进度拖动、上下首。
 * 音频由全局播放器（src/player）负责，本组件只操作它，不持有 <audio>；
 * MV 的视频模式仍然用页面内的 <video>，进入视频模式时让全局音频让位。
 */
export function PlayPage() {
  const { id = '' } = useParams();
  const location = useLocation();
  const navigate = useNavigate();
  const player = usePlayer();

  // 进入播放页时的上下文只取一次：之后换歌靠队列与全局播放器
  const tParamRef = useRef<string | null>(new URLSearchParams(location.search).get('t'));
  const mountIdRef = useRef(id);
  const idRef = useRef(id);
  const contextRef = useRef<{ source: HistorySource; playlistId?: string }>({ source: 'direct' });
  const autoAdvanceRef = useRef(false);

  const [entry, setEntry] = useState<MediaEntry | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [mediaError, setMediaError] = useState<string | null>(null);
  const [mediaKind, setMediaKind] = useState<MediaKind>('audio');

  const [videoPlaying, setVideoPlaying] = useState(false);
  const [videoSec, setVideoSec] = useState(0);
  const [videoDuration, setVideoDuration] = useState(0);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const videoSeekRef = useRef<number | null>(null);

  const [seekDraft, setSeekDraft] = useState<number | null>(null);

  const [lyrics, setLyrics] = useState<LrcLine[]>([]);
  const [lyricsStatus, setLyricsStatus] = useState<'loading' | 'ready' | 'empty' | 'error'>('loading');
  const lyricsBoxRef = useRef<HTMLDivElement | null>(null);
  const lineRefs = useRef<(HTMLParagraphElement | null)[]>([]);

  /* ---------------------- 载入条目 / 队列 ---------------------- */

  useEffect(() => {
    let cancelled = false;
    idRef.current = id;

    setLoading(true);
    setError(null);
    setMediaError(null);
    setVideoPlaying(false);
    setVideoSec(0);
    setVideoDuration(0);
    setSeekDraft(null);
    videoSeekRef.current = null;

    const locState = (location.state as PlayLocationState | null) ?? null;

    Promise.all([getEntry(id), fetchResumePositions()])
      .then(([data, resumeMap]) => {
        if (cancelled) return;
        setEntry(data);

        if (locState?.source) {
          contextRef.current = { source: locState.source, playlistId: locState.playlist_id };
          setPlayerContext(contextRef.current);
        }

        // 队列：优先用导航带来的，其次是全局播放器里已有的
        const queueFromState = locState?.queue ?? [];
        if (queueFromState.length > 0) {
          const found = queueFromState.findIndex((item) => item.id === data.id);
          setPlayerQueue(queueFromState, locState?.index ?? (found >= 0 ? found : 0));
        } else {
          const knownQueue = getPlayerSnapshot().queue;
          const found = knownQueue.findIndex((item) => item.id === data.id);
          if (found >= 0) setPlayerQueue(knownQueue, found);
          else setPlayerQueue(toPlayQueue([data]), 0);
        }

        // ?t=（仅对进入时的曲目生效）优先，其次历史续播位置；真正 seek 前播放器会 clamp
        const queryTarget = data.id === mountIdRef.current ? Number(tParamRef.current) : Number.NaN;
        const explicitSeek = Number.isFinite(queryTarget) && queryTarget > 0 ? queryTarget : null;
        const resumeMs = resumeMap.get(data.id) ?? 0;

        // 播放器已经在放这一首（续播/自动切歌）时保持音频模式，避免把正在放的音乐抢去视频
        const alreadyCurrent = getPlayerSnapshot().current?.id === data.id;
        const wantVideo =
          data.kind === 'mv' &&
          hasVideoRelation(data.relations) &&
          (!alreadyCurrent || autoAdvanceRef.current);
        setMediaKind(wantVideo ? 'video' : 'audio');
        setVideoMode(wantVideo);

        if (!alreadyCurrent) {
          playTrack(playerTrackFromEntry(data), {
            seekTo: explicitSeek ?? (resumeMs > 0 ? resumeMs / 1000 : null),
          });
        } else {
          // 同一首已在播放器里：显式 ?t=（例如历史页「继续播放」）仍然生效
          if (explicitSeek != null) {
            if (wantVideo) {
              videoSeekRef.current = explicitSeek;
            } else {
              seekAudio(clampSeekTarget(explicitSeek, getPlayerSnapshot().duration));
              resumeAudio();
            }
          } else if (autoAdvanceRef.current && !wantVideo) {
            // 队列切歌后落到音频条目：接着放（视频模式下切歌时全局音频是暂停的）
            resumeAudio();
          }
        }
        autoAdvanceRef.current = false;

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
  }, [id, location.state]);

  // 离开播放页不暂停音频（播放器是全局的）；只把视频模式标记复位
  useEffect(() => () => setVideoMode(false), []);

  /* ---------------------- 路由跟随全局播放器的换曲 ---------------------- */

  useEffect(
    () =>
      subscribeTrackChange((track) => {
        if (track.id === idRef.current) return;
        const snap = getPlayerSnapshot();
        navigate(`/play/${track.id}`, {
          replace: true,
          state: {
            queue: snap.queue,
            index: snap.index,
            source: contextRef.current.source,
            playlist_id: contextRef.current.playlistId,
          } satisfies PlayLocationState,
        });
      }),
    [navigate],
  );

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

  /* ---------------------- 视频（MV 模式） ---------------------- */

  function handleVideoLoadedMetadata() {
    const el = videoRef.current;
    if (!el) return;
    const duration = Number.isFinite(el.duration) ? el.duration : 0;
    setVideoDuration(duration);
    const target = videoSeekRef.current;
    videoSeekRef.current = null;
    // 拿不到时长（NaN/0）时清 clampSeekTarget 会返回 0，绝不 seek 到“末尾”
    const applied = clampSeekTarget(target, duration);
    if (applied > 0) {
      try {
        el.currentTime = applied;
      } catch {
        // 忽略：从 0 播
      }
    }
    setVideoSec(applied);
    if (isVideoMode()) void el.play().catch(() => undefined);
  }

  function handleVideoDurationChange() {
    const el = videoRef.current;
    if (!el) return;
    setVideoDuration(Number.isFinite(el.duration) ? el.duration : 0);
  }

  function handleVideoError() {
    const el = videoRef.current;
    const code = el?.error?.code;
    setVideoPlaying(false);
    if (entry && entry.has_web_video === false) {
      setMediaError(
        '该 MV 还在转码为浏览器通用格式，稍后刷新即可正常播放；当前原始格式可能无法被浏览器解码。',
      );
      return;
    }
    if (code === MEDIA_ERR_SRC_NOT_SUPPORTED) {
      setMediaError('视频编码不受浏览器支持，可点击「听音频」继续收听。');
      return;
    }
    setMediaError('视频加载失败，可点击「听音频」继续收听。');
  }

  function handleVideoEnded() {
    const snap = getPlayerSnapshot();
    if (snap.queue.length > 1 && snap.index >= 0 && snap.index < snap.queue.length) {
      advanceTo((snap.index + 1) % snap.queue.length);
      return;
    }
    const el = videoRef.current;
    if (!el) return;
    el.currentTime = 0;
    setVideoSec(0);
    void el.play().catch(() => undefined);
  }

  /* ---------------------- 播放控制 ---------------------- */

  function togglePlay() {
    if (mediaKind === 'video') {
      const el = videoRef.current;
      if (!el) return;
      if (el.paused) void el.play().catch(() => undefined);
      else el.pause();
      return;
    }
    toggleAudio();
  }

  function commitSeek(value: number) {
    if (mediaKind === 'video') {
      const el = videoRef.current;
      if (!el) return;
      const limit = Number.isFinite(el.duration) && el.duration > 0 ? el.duration : videoDuration;
      try {
        el.currentTime = Math.max(0, Math.min(value, Math.max(0, limit - 0.2)));
        setVideoSec(el.currentTime);
      } catch {
        // 元数据未就绪时忽略这次 seek
      }
    } else {
      seekAudio(value);
    }
    setSeekDraft(null);
  }

  const advanceTo = useCallback((nextIndex: number) => {
    autoAdvanceRef.current = true;
    goToIndex(nextIndex);
  }, []);

  function toggleKind() {
    if (!entry) return;
    setMediaError(null);
    if (mediaKind === 'video') {
      // 看视频 → 听音频：把视频当前进度交给全局播放器，播放器加载时会 clamp
      const position = videoRef.current?.currentTime ?? videoSec;
      videoRef.current?.pause();
      setVideoPlaying(false);
      setMediaKind('audio');
      setVideoMode(false);
      playTrack(playerTrackFromEntry(entry), { seekTo: position });
      return;
    }
    // 听音频 → 看视频：全局音频让位，视频从同一位置继续（加载时 clamp）
    const snap = getPlayerSnapshot();
    const position = snap.current?.id === entry.id ? snap.currentSec : 0;
    setVideoMode(true);
    videoSeekRef.current = position > 0.5 ? position : null;
    setVideoSec(position);
    setMediaKind('video');
  }

  /* ---------------------- 派生值 ---------------------- */

  const qualities = entry?.qualities ?? [];
  const quality = pickQuality(qualities);
  const audioMode = mediaKind === 'audio';
  const storeActive = player.current?.id === entry?.id;

  const durationSec = audioMode
    ? storeActive
      ? player.duration
      : 0
    : videoDuration;
  const playing = audioMode ? (storeActive ? player.playing : false) : videoPlaying;
  const displayDuration = durationSec > 0 ? durationSec : (entry?.duration_ms ?? 0) / 1000;
  const liveSec = audioMode ? (storeActive ? player.currentSec : 0) : videoSec;
  const shownPosition = seekDraft ?? liveSec;
  const progressPercent =
    displayDuration > 0 ? Math.min(100, Math.max(0, (shownPosition / displayDuration) * 100)) : 0;
  const activeIndex = useMemo(
    () => (lyrics.length > 0 ? findActiveLine(lyrics, shownPosition) : -1),
    [lyrics, shownPosition],
  );

  const hasAudioRelation = entry?.relations?.some((relation) => relation.role === 'audio') ?? false;
  const hasVideo = entry ? hasVideoRelation(entry.relations) : false;
  const canSwitchKind = hasAudioRelation && hasVideo;
  /** 有原始 video 但还没有通用版本：后端正在转码 */
  const transcoding = entry?.kind === 'mv' && hasVideo && entry.has_web_video === false;

  const queueLength = player.queue.length;
  const queueIndex = player.index;
  const canSkip = queueLength > 1;
  const audioError = audioMode ? player.error : null;

  useEffect(() => {
    const box = lyricsBoxRef.current;
    const line = activeIndex >= 0 ? lineRefs.current[activeIndex] : null;
    if (!box || !line) return;
    const top = line.offsetTop - box.clientHeight / 2 + line.offsetHeight / 2;
    box.scrollTo({ top: Math.max(0, top), behavior: 'smooth' });
  }, [activeIndex]);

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

  return (
    <div className="page page--immersive play">
      <div className="player">
        <div className="player__topbar">
          <Link to="/" className="icon-btn" aria-label="返回资料库">
            <Icon name="chevron-left" size={20} />
          </Link>
          <span className="player__counter">
            {canSkip ? `${queueIndex + 1} / ${queueLength}` : '正在播放'}
          </span>
          <span className="icon-btn icon-btn--ghost" aria-hidden="true">
            {kindLabel(entry.kind)}
          </span>
        </div>

        {audioMode ? (
          <Cover entryId={entry.id} title={entry.title} className="player__cover" eager />
        ) : (
          <video
            key={`video-${entry.id}`}
            ref={videoRef}
            className="player__video"
            src={streamUrl(entry.id, 'video')}
            poster={coverUrl(entry.id, 'large')}
            playsInline
            preload="metadata"
            onClick={togglePlay}
            onLoadedMetadata={handleVideoLoadedMetadata}
            onDurationChange={handleVideoDurationChange}
            onTimeUpdate={() => setVideoSec(videoRef.current?.currentTime ?? 0)}
            onPlay={() => setVideoPlaying(true)}
            onPause={() => setVideoPlaying(false)}
            onEnded={handleVideoEnded}
            onError={handleVideoError}
          />
        )}

        {transcoding && (
          <p className="player__notice">正在转码为浏览器通用格式，稍后刷新可正常播放</p>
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
            onClick={() => advanceTo((queueIndex - 1 + queueLength) % queueLength)}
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
            onClick={() => advanceTo((queueIndex + 1) % queueLength)}
          >
            <Icon name="next" size={24} />
          </button>
        </div>

        {canSwitchKind && (
          <button type="button" className="link-btn" onClick={toggleKind}>
            {mediaKind === 'video' ? '听音频' : '看 MV'}
          </button>
        )}

        {(mediaError || audioError) && (
          <p className="form__error">{mediaError ?? audioError}</p>
        )}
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
