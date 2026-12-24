import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react';
import axios from 'axios';
import { Link, useLocation, useNavigate, useNavigationType, useParams } from 'react-router-dom';
import { api } from '../api/client';
import { useAuth } from '../auth/useAuth';
import { getEntry } from '../api/entries';
import { fetchResumePositions } from '../api/history';
import type { HistorySource, MediaEntry, PlayLocationState } from '../api/types';
import { AddToPlaylistDialog } from '../components/AddToPlaylistDialog';
import { Cover } from '../components/Cover';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { availableDownloads } from '../utils/qualities';
import { DownloadDialog } from '../components/DownloadDialog';
import { LinkedMvPicker } from '../components/LinkedMvPicker';
import { LyricsPanel } from '../components/LyricsPanel';
import { QualityMenu } from '../components/QualityMenu';
import { ShareButton } from '../components/ShareButton';
import { PlayQueueDialog } from '../components/PlayQueueDialog';
import {
  addToQueue,
  consumePlayIntent,
  requestPlayIntent,
  clampSeekTarget,
  defaultMode,
  getSnapshot as getPlayerSnapshot,
  goToIndex,
  playTrack,
  refreshCurrentTrack,
  playerTrackFromEntry,
  resume as resumePlayback,
  qualityOptions,
  cycleRepeatMode,
  enterVideoFullscreen,
  exitVideoFullscreen,
  isVideoFullscreen,
  REPEAT_LABELS,
  seek,
  setContext as setPlayerContext,
  setQuality,
  setQueue as setPlayerQueue,
  subscribeTrackChange,
  canUseVideoFullscreen,
  toggle as togglePlayback,
  playerStartsTrackFresh,
  usePlayer,
  useVideoSlot,
  type PlayMode,
} from '../player';
import { parseLrc, type LyricBlock } from '../utils/lrc';
import { coverUrl, hasVideoRelation } from '../utils/media';
import { formatSeconds, pickQuality, qualityLabel, kindLabel } from '../utils/format';
import { getErrorMessage } from '../utils/problem';
import { toPlayQueue } from '../utils/queue';
import { useGoBack } from '../utils/navigation';
import { usePageMeta } from '../utils/meta';
import { usePlayFit } from '../utils/usePlayFit';

/** 歌曲播放页的三种布局 */
const PLAY_LAYOUT_KEY = 'pmusic_play_layout';
type PlayLayout = 'split' | 'lyrics' | 'cover';

const BLANK_DURATION = 0.1;

/** 播放页：曲目信息、歌词、进度拖动、上下首、加入歌单。 */
const REPEAT_ICONS = {
  single: 'single-play',
  sequential: 'play-list',
  all: 'repeat',
  shuffle: 'shuffle',
  one: 'repeat-one',
} as const;

function repeatIconName(mode: keyof typeof REPEAT_ICONS) {
  return REPEAT_ICONS[mode];
}

export function PlayPage() {
  const { id = '' } = useParams();
  // 'POP' = 浏览器前进/后退（含直接打开页面）；用来判断这次进入是不是历史导航
  const navigationType = useNavigationType();
  const { status: authStatus, uiPrefs, me } = useAuth();
  const goBack = useGoBack('/songs');
  const isGuest = authStatus === 'anonymous';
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
  const playRef = useRef<HTMLDivElement | null>(null);
  const [addingToPlaylist, setAddingToPlaylist] = useState(false);
  const [downloading, setDownloading] = useState(false);
  const [mvPickerOpen, setMvPickerOpen] = useState(false);
  // 封面图加载失败（例如接口 404）时同样回退到普通主题背景
  const [coverBgFailed, setCoverBgFailed] = useState(false);
  const [queueOpen, setQueueOpen] = useState(false);

  const [lyrics, setLyrics] = useState<LyricBlock[]>([]);
  const [lyricsStatus, setLyricsStatus] = useState<'loading' | 'ready' | 'empty' | 'error'>('loading');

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

  // 全屏（视频自身）/ 网页全屏（页面内铺满）
  const [webFullscreen, setWebFullscreen] = useState(false);
  // 歌曲页布局：分栏（默认）/ 仅歌词 / 仅封面
  const [layout, setLayout] = useState<PlayLayout>(() => {
    try {
      const saved = localStorage.getItem(PLAY_LAYOUT_KEY);
      return saved === 'lyrics' || saved === 'cover' ? saved : 'split';
    } catch {
      return 'split';
    }
  });

  // 让「播放组件 + 其它组件」的总高度落在可视高度内：
  // 歌曲缩封面与歌词框，MV 缩视频舞台高度。
  // 依赖里带上条目/歌词/时长，这些变化会改变实际高度，需要重新适配。
  usePlayFit(
    playRef,
    { videoMode, stacked: !videoMode && layout !== 'split', disabled: webFullscreen },
    // 时长/元数据就绪后视频宽高比可能变化，需要重新适配
    [id, entry?.id ?? '', lyricsStatus, layout, videoMode, player.duration],
  );
  const [videoFullscreen, setVideoFullscreen] = useState(false);

  // 网页全屏：给 body 加类，锁滚动并提升视频覆盖层层级
  useEffect(() => {
    document.body.classList.toggle('player-fullscreen', webFullscreen);
    return () => document.body.classList.remove('player-fullscreen');
  }, [webFullscreen]);

  // 视频自身全屏：跟随浏览器 fullscreenchange（用户按 Esc 也会同步）
  useEffect(() => {
    const onChange = () => setVideoFullscreen(isVideoFullscreen());
    document.addEventListener('fullscreenchange', onChange);
    onChange();
    return () => document.removeEventListener('fullscreenchange', onChange);
  }, []);

  // 网页全屏下按 Esc 退出
  useEffect(() => {
    if (!webFullscreen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setWebFullscreen(false);
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [webFullscreen]);

  useEffect(() => {
    try {
      localStorage.setItem(PLAY_LAYOUT_KEY, layout);
    } catch {
      // 隐私模式忽略
    }
  }, [layout]);

  const toggleVideoFullscreen = useCallback(async () => {
    try {
      if (isVideoFullscreen()) {
        await exitVideoFullscreen();
        return;
      }
      if (!canUseVideoFullscreen()) {
        // iOS 等不支持对 <video> 全屏时，退化成网页全屏
        setWebFullscreen(true);
        return;
      }
      if (webFullscreen) setWebFullscreen(false);
      await enterVideoFullscreen();
    } catch {
      setWebFullscreen(true);
    }
  }, [webFullscreen]);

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

        // ?t=（仅对进入时的曲目生效）优先，其次历史续播位置；真正 seek 前播放器会 clamp
        const queryTarget = data.id === mountIdRef.current ? Number(tParamRef.current) : Number.NaN;
        const explicitSeek = Number.isFinite(queryTarget) && queryTarget > 0 ? queryTarget : null;
        // 队列切歌（顺序/循环/随机/上一首/下一首）进来的曲目一律从 0 开始：
        // 只要播放器刚切到这一首，就不读历史续播点，避免"接着半截放"
        const justSwitched = playerStartsTrackFresh(data.id);
        const resumeMs = justSwitched ? 0 : (resumeMap.get(data.id) ?? 0);

        const snap = getPlayerSnapshot();
        // 播放器已经在放这一首（续播/自动切歌）时不重放，避免打断正在播的媒体
        const alreadyCurrent = snap.current?.id === data.id;
        const wantMode: PlayMode = data.kind === 'mv' && hasVideoRelation(data.relations) ? 'video' : 'audio';

        const isHistoryNav = navigationType === 'POP';
        const playingElsewhere = !alreadyCurrent && snap.playing;

        // 是否要起播：
        // - 带明确播放意图进来（点「播放」/「看 MV」/「继续播放」/「播放全部」/带 ?t=）
        // - 或者是站内跳转进来时播放器本来就在播放（例如从共享链接进来时自己正在听歌）
        // - 浏览器前进/后退回到播放页时不算：这时只看导航前是否在播放，不抢播
        // 否则只展示详情，不自动播放（这样「分享链接」不会突然出声）。
        const wantsPlay =
          consumePlayIntent(data.id) || explicitSeek != null || (playingElsewhere && !isHistoryNav);

        // 浏览器前进/后退回来、且正在播放的是另一首：
        // 保持原来的播放不动，页面直接跟到正在播放的那首（替换当前历史记录）。
        if (isHistoryNav && playingElsewhere && snap.current && !wantsPlay) {
          autoAdvanceRef.current = false;
          navigate(`/play/${snap.current.id}`, {
            replace: true,
            state: {
              queue: snap.queue,
              index: snap.index,
              source: contextRef.current.source,
              playlist_id: contextRef.current.playlistId,
            } satisfies PlayLocationState,
          });
          return;
        }

        // 只有真要播放（或本条目已是当前曲目）时才改全局队列，单纯浏览不要打乱用户的队列
        if (wantsPlay || alreadyCurrent) {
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
            const knownQueue = snap.queue;
            const found = knownQueue.findIndex((item) => item.id === data.id);
            if (found >= 0) setPlayerQueue(knownQueue, found);
            else setPlayerQueue(toPlayQueue([data]), 0);
          }
        }

        if (alreadyCurrent) refreshCurrentTrack(data);
        if (wantsPlay) {
          if (!alreadyCurrent) {
            playTrack(data, {
              seekTo: explicitSeek ?? (resumeMs > 0 ? resumeMs / 1000 : null),
              mode: wantMode,
            });
          } else if (explicitSeek != null) {
            // 同一首已在播放器里：显式 ?t=（例如历史页「继续播放」）仍然生效
            seek(clampSeekTarget(explicitSeek, getPlayerSnapshot().duration));
            resumePlayback();
          } else {
            // 明确要求播放但已经在播放器里（例如暂停中点了「播放」）：继续播
            resumePlayback();
          }
        } else if (alreadyCurrent && autoAdvanceRef.current) {
          // 队列切歌后落到新条目：接着放（切歌时全局播放器已经装载好了）
          resumePlayback();
        }
        autoAdvanceRef.current = false;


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
  }, [id, location.state, navigationType]);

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

  /* ---------------------- 播放控制 ---------------------- */

  const commitSeek = useCallback((value: number) => {
    seek(value);
    setSeekDraft(null);
  }, []);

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
  function openMv(mvId: string) {
    const snap = getPlayerSnapshot();
    requestPlayIntent(mvId);
    navigate(`/play/${mvId}`, {
      state: {
        queue: snap.queue,
        index: snap.index,
        source: contextRef.current.source,
        playlist_id: contextRef.current.playlistId,
      } satisfies PlayLocationState,
    });
  }

  /** 点「看 MV」：只挂了一个就直接跳，挂了多个先弹窗让用户选。 */
  function openLinkedMv() {
    const mvs = entry?.linked_mvs ?? [];
    if (mvs.length === 0) {
      if (entry?.linked_mv_id) openMv(entry.linked_mv_id);
      return;
    }
    if (mvs.length === 1) {
      openMv(mvs[0].id);
      return;
    }
    setMvPickerOpen(true);
  }

  /**
   * 老数据可能同时带 audio 与 video 关联：只有这时才保留「听音频 / 看 MV」切换。
   * 新一轮上传的 MV 会拆成独立条目，MV 本身不再有 audio 关联。
   */
  function switchMode() {
    if (!entry) return;
    const target: PlayMode = mode === 'video' ? 'audio' : 'video';
    const position = getPlayerSnapshot().currentSec;
    playTrack(entry, {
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
  const hasLinkedMvs = (entry?.linked_mvs?.length ?? 0) > 0 || !!entry?.linked_mv_id;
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
    setCoverBgFailed(false);
  }, [id]);

  // 封面毛玻璃背景：客户端按偏好决定是否渲染。
  // 没有封面时（has_cover 为 false 或封面接口 404）自动回退到普通主题背景。
  const coverBgEnabled =
    uiPrefs.coverBackground &&
    !coverBgFailed &&
    !!entry &&
    entry.has_cover !== false &&
    (entry.kind === 'mv' ? uiPrefs.coverBackgroundMV : uiPrefs.coverBackgroundSongs);

  // 页面元数据：服务端首屏已注入，站内跳转时由这里更新。
  // 注意：必须放在任何提前 return 之前，否则 loading 与 loaded 两次渲染的
  // hooks 数量不同，React 会报 #310（Rendered more hooks than during the previous render）。
  usePageMeta({
    title: entry
      ? entry.artist
        ? `${entry.title} · ${entry.artist} - 个人音乐站`
        : `${entry.title} - 个人音乐站`
      : '正在播放 - 个人音乐站',
    description: entry
      ? [entry.title, entry.artist, entry.album ? `专辑《${entry.album}》` : '']
          .filter(Boolean)
          .join(' · ') + '｜个人音乐站'
      : '正在播放｜个人音乐站',
    image: entry ? coverUrl(entry.id, 'large') : undefined,
    type: entry?.kind === 'mv' ? 'video.other' : 'music.song',
  });

  // 只在「还没有任何条目」时显示整页加载态：
  // 已经渲染过条目后切歌（下一页/自动切歌）不应该整页闪成 loading。
  if (loading && !entry) {
    return (
      <div className="page page--immersive">
        <Loading label="正在加载作品…" />
      </div>
    );
  }

  // 只有「加载结束」后才可能判定为不可播放：加载中 entry 必然为 null，
  // 若把它当成错误，就会出现"先显示无法播放、一秒后才正常"的闪烁。
  if (error || !entry) {
    const needLogin = isGuest;
    return (
      <div className="page page--immersive">
        <div className="player__topbar">
          <button
            type="button"
            className="icon-btn"
            aria-label="返回上一页"
            onClick={isGuest ? () => navigate('/login') : goBack}
          >
            <Icon name="chevron-left" size={20} />
          </button>
        </div>
        <ErrorBanner message={error ?? '作品不存在'} />
        <EmptyState
          title={needLogin ? '需要登录后查看' : '无法播放'}
          description={
            needLogin
              ? '这个作品仅对已登录用户共享。登录后即可直接播放。'
              : '作品可能已被删除，或你没有访问权限。'
          }
          action={
            needLogin ? (
              <Link to="/login" state={{ from: `/play/${id}` }} className="btn btn--primary">
                去登录
              </Link>
            ) : (
              <Link to="/songs" className="btn btn--primary">
                返回媒体库
              </Link>
            )
          }
        />
      </div>
    );
  }

  const downloads = availableDownloads(entry, me);
  const rangeStyle = { '--progress': `${progressPercent}%` } as CSSProperties;

  // ---- 控制区节点：分栏布局与单列布局共用，只是排布不同 ----
  const stackedLayout = !videoMode && layout !== 'split';

  const playControls = (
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
  );

  const qualityChips =
    !videoMode && qualityChoices.length > 0 ? (
      <QualityMenu
        options={qualityChoices}
        value={activeQuality}
        onSelect={setQuality}
        hint="音质"
      />
    ) : null;

  const queueButton = (
    <button
      type="button"
      className="queue-btn"
      aria-haspopup="dialog"
      aria-expanded={queueOpen}
      onClick={() => setQueueOpen(true)}
    >
      <Icon name="playlist" size={16} /> 播放列表 ({queueLength})
    </button>
  );

  const repeatButton = (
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
  );

  const addToPlaylistButton = isGuest ? null : (
    <button type="button" className="link-btn" onClick={() => setAddingToPlaylist(true)}>
      <Icon name="plus" size={15} /> 加入歌单
    </button>
  );

  const extraButtons = (
    <>
      {downloads.length > 0 && (
        <button type="button" className="link-btn" onClick={() => setDownloading(true)}>
          <Icon name="download" size={15} /> 下载
        </button>
      )}
      {canSwitchKind && (
        <button type="button" className="link-btn" onClick={switchMode}>
          {videoMode ? '听音频' : '看 MV'}
        </button>
      )}
      {entry.kind === 'song' && hasLinkedMvs && (
        <button type="button" className="link-btn" onClick={openLinkedMv}>
          <Icon name="video" size={15} /> 看 MV
        </button>
      )}
    </>
  );

  return (
    <div
      ref={playRef}
      className={`page page--immersive play${videoMode ? ' play--video' : ''}${
        webFullscreen ? ' is-web-fullscreen' : ''
      }${!videoMode && layout !== 'split' ? ` play--layout-${layout}` : ''}${
        coverBgEnabled ? ' play--cover-bg' : ''
      }`}
      style={
        coverBgEnabled
          ? ({ ['--cover-blur' as string]: `${uiPrefs.coverBackgroundBlur}px` } as CSSProperties)
          : undefined
      }
    >
      {coverBgEnabled && entry && (
        // 背景层：封面铺满 + 模糊 + 主题色蒙版，纯 CSS 渲染，不参与交互
        <div className="cover-bg" aria-hidden="true">
          <img
            className="cover-bg__image"
            src={coverUrl(entry.id, 'large')}
            alt=""
            onError={() => setCoverBgFailed(true)}
          />
          <span className="cover-bg__scrim" />
        </div>
      )}
      <div className="player">
        <div className="player__topbar">
          <button type="button" className="icon-btn" aria-label="返回上一页" onClick={goBack}>
            <Icon name="chevron-left" size={20} />
          </button>
          <span className="player__counter">
            {canSkip && queueIndex >= 0 ? `${queueIndex + 1} / ${queueLength}` : '正在播放'}
          </span>
          <span className="player__topbar-right">
            {!videoMode && (
              <span className="layout-switch" role="group" aria-label="页面布局">
                <button
                  type="button"
                  className={`layout-switch__item${layout === 'split' ? ' is-active' : ''}`}
                  aria-pressed={layout === 'split'}
                  aria-label="左侧封面，右侧歌词"
                  title="左侧封面 / 右侧歌词"
                  onClick={() => setLayout('split')}
                >
                  <Icon name="layout-split" size={15} />
                </button>
                <button
                  type="button"
                  className={`layout-switch__item${layout === 'lyrics' ? ' is-active' : ''}`}
                  aria-pressed={layout === 'lyrics'}
                  aria-label="仅歌词"
                  title="仅歌词（上下排列）"
                  onClick={() => setLayout('lyrics')}
                >
                  <Icon name="lyrics" size={15} />
                </button>
                <button
                  type="button"
                  className={`layout-switch__item${layout === 'cover' ? ' is-active' : ''}`}
                  aria-pressed={layout === 'cover'}
                  aria-label="仅封面"
                  title="仅封面（上下排列）"
                  onClick={() => setLayout('cover')}
                >
                  <Icon name="image" size={15} />
                </button>
              </span>
            )}
            <ShareButton entryId={entry.id} visibility={entry.visibility} compact />
            <span className="icon-btn icon-btn--ghost" aria-hidden="true">
              {kindLabel(entry.kind)}
            </span>
          </span>
        </div>

        {videoMode ? (
          // 全局 <video> 浮在这个占位框上方
          <div className="player__stage" ref={videoSlotRef} />
        ) : (
          <Cover entryId={entry.id} title={entry.title} className="player__cover" eager />
        )}

        <div className="player__info">
          {/* 点标题进入该歌曲 / MV 的详情页 */}
          <h1 className="player__title">
            <Link
              to={`/entry/${entry.id}`}
              className="player__title-link"
              title="查看详情"
            >
              {entry.title}
            </Link>
          </h1>
          <p className="player__sub">
            {entry.artist || '未知艺术家'}
            {entry.album ? ` · ${entry.album}` : ''}
          </p>
          <div className="player__tags">
            {videoMode && entry.video_label && (
              <span className={`tag${entry.video_label === '1080p' ? ' tag--accent' : ''}`}>
                {entry.video_label}
              </span>
            )}
            {entry.kind === 'mv' && <span className="tag tag--accent">MV</span>}
            {entry.visibility === 'shared' && <span className="tag">仅用户</span>}
            {entry.qualities.map((item) => (
              <span key={item} className={`tag${item === quality ? ' tag--strong' : ''}`}>
                {qualityLabel(item)}
              </span>
            ))}
            {entry.release_year ? <span className="muted">{entry.release_year}</span> : null}
          </div>
        </div>

        {videoMode && (
          <div className="video-strip" role="group" aria-label="播放控制">
            <button
              type="button"
              className="video-strip__btn"
              aria-label={playing ? '暂停' : '播放'}
              aria-pressed={playing}
              onClick={handleMainButton}
            >
              <Icon name={playing ? 'pause' : 'play'} size={18} filled />
            </button>
            <span className="video-strip__time">{formatSeconds(shownPosition)}</span>
            <input
              className="video-strip__range"
              type="range"
              min={0}
              max={Math.max(displayDuration, BLANK_DURATION)}
              step={0.1}
              value={Math.min(shownPosition, Math.max(displayDuration, BLANK_DURATION))}
              style={rangeStyle}
              aria-label="播放进度"
              onChange={(event) => setSeekDraft(Number(event.target.value))}
              onPointerUp={(event) => commitSeek(Number((event.target as HTMLInputElement).value))}
              onPointerCancel={() => setSeekDraft(null)}
              onKeyUp={(event) => commitSeek(Number((event.target as HTMLInputElement).value))}
              onBlur={() => setSeekDraft(null)}
            />
            <span className="video-strip__time">{formatSeconds(displayDuration)}</span>

            {qualityChoices.length > 0 && (
              <QualityMenu
                options={qualityChoices}
                value={activeQuality}
                onSelect={setQuality}
                hint="清晰度"
                compact
              />
            )}

            <button
              type="button"
              className="video-strip__btn"
              aria-label={webFullscreen ? '退出网页全屏' : '网页全屏'}
              title="网页全屏"
              onClick={() => setWebFullscreen((prev) => !prev)}
            >
              <Icon name={webFullscreen ? 'web-fullscreen-exit' : 'web-fullscreen'} size={17} />
            </button>
            <button
              type="button"
              className="video-strip__btn"
              aria-label={videoFullscreen ? '退出全屏' : '全屏'}
              title="全屏"
              onClick={() => void toggleVideoFullscreen()}
            >
              <Icon name={videoFullscreen ? 'fullscreen-exit' : 'fullscreen'} size={17} />
            </button>
          </div>
        )}

        {!videoMode && (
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
        )}

        {stackedLayout ? (
          // 单列布局：进度条下方一行 —— 左侧播放控件 + 音质，右侧 循环/播放列表/加入歌单
          <div className="player__controls-row">
            {playControls}
            {qualityChips}
            <div className="player__controls-end">
              {repeatButton}
              {queueButton}
              {addToPlaylistButton}
              {extraButtons}
            </div>
          </div>
        ) : (
          <>
            {!videoMode && playControls}

            <div className="player__toolrow">
              {queueButton}
              {repeatButton}
            </div>

            <div className="player__actions">
              {qualityChips}
              {addToPlaylistButton}
              {extraButtons}
            </div>
          </>
        )}

        {mediaError && <p className="form__error">{mediaError}</p>}
      </div>

      {entry.kind !== 'mv' && (
        <LyricsPanel
          blocks={lyrics}
          status={lyricsStatus}
          storeActive={storeActive}
          seekDraft={seekDraft}
          onSeek={commitSeek}
        />
      )}

      {queueOpen && (
        <PlayQueueDialog
          onClose={() => setQueueOpen(false)}
          onSelect={(nextIndex) => advanceTo(nextIndex)}
        />
      )}

      {mvPickerOpen && (entry.linked_mvs?.length ?? 0) > 1 && (
        <LinkedMvPicker
          items={entry.linked_mvs ?? []}
          onClose={() => setMvPickerOpen(false)}
          onPick={(mvId) => {
            setMvPickerOpen(false);
            openMv(mvId);
          }}
        />
      )}

      {downloading && downloads.length > 0 && (
        <DownloadDialog
          entryId={entry.id}
          title={entry.title}
          artist={entry.artist}
          options={downloads}
          hasCover={entry.has_cover !== false}
          lyricsId={entry.lyrics?.id ?? null}
          onClose={() => setDownloading(false)}
        />
      )}

      {addingToPlaylist && (
        <AddToPlaylistDialog entry={entry} onClose={() => setAddingToPlaylist(false)} />
      )}
    </div>
  );
}
