import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react';
import axios from 'axios';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import { api } from '../api/client';
import { getEntry } from '../api/entries';
import { fetchResumePositions } from '../api/history';
import type { HistorySource, MediaEntry, PlayLocationState } from '../api/types';
import { AddToPlaylistDialog } from '../components/AddToPlaylistDialog';
import { Cover } from '../components/Cover';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { PlayQueueDialog } from '../components/PlayQueueDialog';
import {
  addToQueue,
  clampSeekTarget,
  defaultMode,
  getSnapshot as getPlayerSnapshot,
  goToIndex,
  playTrack,
  playerTrackFromEntry,
  resume as resumePlayback,
  qualityOptions,
  cycleRepeatMode,
  REPEAT_LABELS,
  seek,
  setContext as setPlayerContext,
  setQuality,
  setQueue as setPlayerQueue,
  subscribeTrackChange,
  toggle as togglePlayback,
  usePlayer,
  useVideoSlot,
  type PlayMode,
} from '../player';
import { findActiveLine, parseLrc, type LrcLine } from '../utils/lrc';
import { hasVideoRelation } from '../utils/media';
import { formatSeconds, pickQuality, qualityLabel, kindLabel } from '../utils/format';
import { getErrorMessage } from '../utils/problem';
import { toPlayQueue } from '../utils/queue';

const BLANK_DURATION = 0.1;

/** 播放页：曲目信息、歌词、进度拖动、上下首、加入歌单。 */
const REPEAT_ICONS = {
  single: 'single-play',
  all: 'repeat',
  shuffle: 'shuffle',
  one: 'repeat-one',
} as const;

function repeatIconName(mode: keyof typeof REPEAT_ICONS) {
  return REPEAT_ICONS[mode];
}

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
  const [seekDraft, setSeekDraft] = useState<number | null>(null);
  const [addingToPlaylist, setAddingToPlaylist] = useState(false);
  const [queueOpen, setQueueOpen] = useState(false);

  const [lyrics, setLyrics] = useState<LrcLine[]>([]);
  const [lyricsStatus, setLyricsStatus] = useState<'loading' | 'ready' | 'empty' | 'error'>('loading');
  const lyricsBoxRef = useRef<HTMLDivElement | null>(null);
  const lineRefs = useRef<(HTMLParagraphElement | null)[]>([]);

  const storeActive = entry != null && player.current?.id === entry.id;
  const mode: PlayMode = storeActive
    ? player.mode
    : entry
      ? defaultMode(entry.kind)
      : 'audio';
  const videoMode = mode === 'video';
  // 只要页面是视频模式就立即认领槽位：
  // 否则 playTrack 会先把 src 设到一个隐藏的 <video> 上，之后再搬进舞台，
  // 部分浏览器会出现「首帧黑屏，直到再次布局/搬动才出画面」。
  const videoSlotRef = useVideoSlot(videoMode);

  // 全屏 / 网页全屏
  const [webFullscreen, setWebFullscreen] = useState(false);
  const [nativeFullscreen, setNativeFullscreen] = useState(false);

  // 两种全屏共用同一套布局：body 上加类，舞台铺满视口，视频覆盖层跟着提升层级
  useEffect(() => {
    const active = webFullscreen || nativeFullscreen;
    document.body.classList.toggle('player-fullscreen', active);
    return () => document.body.classList.remove('player-fullscreen');
  }, [webFullscreen, nativeFullscreen]);

  // 原生全屏状态跟随浏览器（用户按 F11 / Esc 也能同步）
  useEffect(() => {
    const onChange = () => {
      const isNative = document.fullscreenElement != null;
      setNativeFullscreen(isNative);
      if (!isNative) setWebFullscreen((prev) => prev && false);
    };
    document.addEventListener('fullscreenchange', onChange);
    return () => document.removeEventListener('fullscreenchange', onChange);
  }, []);

  // 网页全屏下按 Esc 退出（原生全屏由浏览器自己处理）
  useEffect(() => {
    if (!webFullscreen || nativeFullscreen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setWebFullscreen(false);
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [webFullscreen, nativeFullscreen]);

  const enterWebFullscreen = useCallback(() => {
    // 先退出原生全屏，避免两套状态打架
    if (document.fullscreenElement) void document.exitFullscreen().catch(() => undefined);
    setWebFullscreen(true);
  }, []);

  const exitWebFullscreen = useCallback(() => setWebFullscreen(false), []);

  const toggleNativeFullscreen = useCallback(async () => {
    try {
      if (document.fullscreenElement) {
        await document.exitFullscreen();
        setNativeFullscreen(false);
        return;
      }
      // 对 documentElement 请求全屏：全局 <video> 是 body 的直接子节点，
      // 若对舞台容器请求全屏，视频不在全屏子树里会直接看不见。
      await document.documentElement.requestFullscreen();
      setNativeFullscreen(true);
    } catch {
      // 不支持或权限被拒：退化为网页全屏
      setWebFullscreen(true);
    }
  }, []);

  /* ---------------------- 载入条目 / 队列 ---------------------- */

  useEffect(() => {
    let cancelled = false;
    idRef.current = id;

    setLoading(true);
    setError(null);
    setSeekDraft(null);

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
          if (found >= 0) {
            setPlayerQueue(queueFromState, locState?.index ?? found);
          } else {
            // 带来的队列里没有这一条（例如从歌曲点「看 MV」）：追加到队尾并作为当前项
            const appended = [...queueFromState, ...toPlayQueue([data])];
            setPlayerQueue(appended, appended.length - 1);
          }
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

        // 播放器已经在放这一首（续播/自动切歌）时不重放，避免打断正在播的媒体
        const alreadyCurrent = getPlayerSnapshot().current?.id === data.id;
        const wantMode: PlayMode = data.kind === 'mv' && hasVideoRelation(data.relations) ? 'video' : 'audio';

        if (!alreadyCurrent) {
          playTrack(playerTrackFromEntry(data), {
            seekTo: explicitSeek ?? (resumeMs > 0 ? resumeMs / 1000 : null),
            mode: wantMode,
          });
        } else if (explicitSeek != null) {
          // 同一首已在播放器里：显式 ?t=（例如历史页「继续播放」）仍然生效
          seek(clampSeekTarget(explicitSeek, getPlayerSnapshot().duration));
          resumePlayback();
        } else if (autoAdvanceRef.current) {
          // 队列切歌后落到新条目：接着放（切歌时全局播放器已经装载好了）
          resumePlayback();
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
  }, [id, lyricsEligible, lyricsVersion]);

  /* ---------------------- 播放控制 ---------------------- */

  function commitSeek(value: number) {
    seek(value);
    setSeekDraft(null);
  }

  /**
   * 主播放键：一般就是播放/暂停。
   * 但「把正在播的最后一条移出队列」后播放器里已经没有这一条了，
   * 这时点播放应当把它重新加回队列并起播，而不是没反应。
   */
  function handleMainButton() {
    if (playing || storeActive) {
      togglePlayback();
      return;
    }
    if (!entry) return;
    addToQueue(entry);
    const knownQueue = getPlayerSnapshot().queue;
    const found = knownQueue.findIndex((item) => item.id === entry.id);
    goToIndex(found >= 0 ? found : 0);
  }

  const advanceTo = useCallback((nextIndex: number) => {
    autoAdvanceRef.current = true;
    goToIndex(nextIndex);
  }, []);

  /** 跳到关联的 MV：把当前队列一起带过去，返回时队列不丢。 */
  function openLinkedMv() {
    if (!entry?.linked_mv_id) return;
    const snap = getPlayerSnapshot();
    navigate(`/play/${entry.linked_mv_id}`, {
      state: {
        queue: snap.queue,
        index: snap.index,
        source: contextRef.current.source,
        playlist_id: contextRef.current.playlistId,
      } satisfies PlayLocationState,
    });
  }

  /**
   * 老数据可能同时带 audio 与 video 关联：只有这时才保留「听音频 / 看 MV」切换。
   * 新一轮上传的 MV 会拆成独立条目，MV 本身不再有 audio 关联。
   */
  function switchMode() {
    if (!entry) return;
    const target: PlayMode = mode === 'video' ? 'audio' : 'video';
    const position = getPlayerSnapshot().currentSec;
    playTrack(playerTrackFromEntry(entry), {
      seekTo: position > 0.5 ? position : null,
      mode: target,
    });
  }

  /* ---------------------- 派生值 ---------------------- */

  const qualities = entry?.qualities ?? [];
  const quality = pickQuality(qualities);

  const durationSec = storeActive ? player.duration : 0;
  const liveSec = storeActive ? player.currentSec : 0;
  const displayDuration = durationSec > 0 ? durationSec : (entry?.duration_ms ?? 0) / 1000;
  const shownPosition = seekDraft ?? liveSec;
  const playing = storeActive ? player.playing : false;
  const progressPercent =
    displayDuration > 0 ? Math.min(100, Math.max(0, (shownPosition / displayDuration) * 100)) : 0;
  const activeIndex = useMemo(
    () => (lyrics.length > 0 ? findActiveLine(lyrics, shownPosition) : -1),
    [lyrics, shownPosition],
  );

  const hasAudioRelation = entry?.relations?.some((relation) => relation.role === 'audio') ?? false;
  const hasVideo = entry ? hasVideoRelation(entry.relations) : false;
  const canSwitchKind = hasAudioRelation && hasVideo;
  // 转码全在后台完成，播放端不再提示「正在转码」，只能选当前可用的档位
  const trackForQuality = useMemo(
    () => (entry ? playerTrackFromEntry(entry) : null),
    [entry],
  );
  const qualityChoices = useMemo(
    () => qualityOptions(trackForQuality, videoMode ? 'video' : 'audio'),
    [trackForQuality, videoMode],
  );
  const activeQuality = storeActive ? player.quality : null;

  const queueLength = player.queue.length;
  const queueIndex = player.index;
  const canSkip = queueLength > 1;
  const mediaError = storeActive ? player.error : null;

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
          <Link to="/songs" className="icon-btn" aria-label="返回资料库">
            <Icon name="chevron-left" size={20} />
          </Link>
        </div>
        <ErrorBanner message={error ?? '作品不存在'} />
        <EmptyState
          title="无法播放"
          description="作品可能已被删除，或你没有访问权限。"
          action={
            <Link to="/songs" className="btn btn--primary">
              返回资料库
            </Link>
          }
        />
      </div>
    );
  }

  const rangeStyle = { '--progress': `${progressPercent}%` } as CSSProperties;

  return (
    <div
      className={`page page--immersive play${videoMode ? ' play--video' : ''}${
        webFullscreen || nativeFullscreen ? ' is-web-fullscreen' : ''
      }`}
    >
      <div className="player">
        <div className="player__topbar">
          <Link to={entry.kind === 'mv' ? '/mv' : '/songs'} className="icon-btn" aria-label="返回资料库">
            <Icon name="chevron-left" size={20} />
          </Link>
          <span className="player__counter">
            {canSkip && queueIndex >= 0 ? `${queueIndex + 1} / ${queueLength}` : '正在播放'}
          </span>
          <span className="icon-btn icon-btn--ghost" aria-hidden="true">
            {kindLabel(entry.kind)}
          </span>
        </div>

        {videoMode ? (
          // 全局 <video> 会被搬进这个容器（大画面主体）
          <div className="player__stage" ref={videoSlotRef} />
        ) : (
          <Cover entryId={entry.id} title={entry.title} className="player__cover" eager />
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
            max={Math.max(displayDuration, BLANK_DURATION)}
            step={0.5}
            value={Math.min(shownPosition, Math.max(displayDuration, BLANK_DURATION))}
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
            onClick={handleMainButton}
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

        <div className="player__toolrow">
          <button
            type="button"
            className="queue-btn"
            aria-haspopup="dialog"
            aria-expanded={queueOpen}
            onClick={() => setQueueOpen(true)}
          >
            <Icon name="playlist" size={16} /> 播放列表 ({queueLength})
          </button>
          <button
            type="button"
            className="repeat-btn"
            aria-label={`循环方式：${REPEAT_LABELS[player.repeatMode]}，点击切换`}
            onClick={() => {
              cycleRepeatMode(); // 按钮文案与图标会随状态更新
            }}
          >
            <Icon name={repeatIconName(player.repeatMode)} size={16} />
            {REPEAT_LABELS[player.repeatMode]}
          </button>
        </div>

        <div className="player__actions">
          {qualityChoices.length > 1 && (
            <span className="player__quality" role="group" aria-label={videoMode ? '清晰度' : '码率'}>
              {qualityChoices.map((option) => (
                <button
                  key={String(option.value)}
                  type="button"
                  className={`quality-chip${activeQuality === option.value ? ' is-active' : ''}`}
                  aria-pressed={activeQuality === option.value}
                  onClick={() => setQuality(option.value)}
                >
                  {option.label}
                </button>
              ))}
            </span>
          )}
          {videoMode && (
            <>
              <button
                type="button"
                className="link-btn"
                aria-label={webFullscreen ? '退出网页全屏' : '网页全屏'}
                onClick={() => (webFullscreen ? exitWebFullscreen() : enterWebFullscreen())}
              >
                <Icon name={webFullscreen ? 'web-fullscreen-exit' : 'web-fullscreen'} size={15} />
                {webFullscreen ? '退出网页全屏' : '网页全屏'}
              </button>
              <button
                type="button"
                className="link-btn"
                aria-label={nativeFullscreen ? '退出全屏' : '全屏'}
                onClick={() => void toggleNativeFullscreen()}
              >
                <Icon name={nativeFullscreen ? 'fullscreen-exit' : 'fullscreen'} size={15} />
                {nativeFullscreen ? '退出全屏' : '全屏'}
              </button>
            </>
          )}
          <button type="button" className="link-btn" onClick={() => setAddingToPlaylist(true)}>
            <Icon name="plus" size={15} /> 加入歌单
          </button>
          {canSwitchKind && (
            <button type="button" className="link-btn" onClick={switchMode}>
              {videoMode ? '听音频' : '看 MV'}
            </button>
          )}
          {entry.kind === 'song' && entry.linked_mv_id && (
            <button type="button" className="link-btn" onClick={openLinkedMv}>
              <Icon name="video" size={15} /> 看 MV
            </button>
          )}
        </div>

        {mediaError && <p className="form__error">{mediaError}</p>}
      </div>

      {entry.kind !== 'mv' && (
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
      )}

      {queueOpen && (
        <PlayQueueDialog
          onClose={() => setQueueOpen(false)}
          onSelect={(nextIndex) => advanceTo(nextIndex)}
        />
      )}

      {addingToPlaylist && (
        <AddToPlaylistDialog entry={entry} onClose={() => setAddingToPlaylist(false)} />
      )}
    </div>
  );
}
