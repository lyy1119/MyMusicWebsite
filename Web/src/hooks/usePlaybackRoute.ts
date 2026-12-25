import axios from 'axios';
import { useEffect, useRef, useState } from 'react';
import { useLocation, useNavigate, useNavigationType } from 'react-router-dom';
import { getEntry } from '../api/entries';
import { fetchResumePositions } from '../api/history';
import type { HistorySource, MediaEntry, PlayLocationState } from '../api/types';
import {
  consumePlayIntent,
  clampSeekTarget,
  getSnapshot as getPlayerSnapshot,
  playTrack,
  refreshCurrentTrack,
  resume as resumePlayback,
  seek,
  setContext as setPlayerContext,
  setQueue as setPlayerQueue,
  subscribeTrackChange,
  playerStartsTrackFresh,
  type PlayMode,
  toPlayQueue,
} from '../player';
import { hasVideoRelation } from '../utils/media';
import { getErrorMessage } from '../utils/problem';

export function usePlaybackRoute(id: string) {
  // 'POP' = 浏览器前进/后退（含直接打开页面）；用来判断这次进入是不是历史导航
  const navigationType = useNavigationType();
  const location = useLocation();
  const navigate = useNavigate();
  // 进入播放页时的上下文只取一次：之后换歌靠队列与全局播放器
  const tParamRef = useRef<string | null>(new URLSearchParams(location.search).get('t'));
  const mountIdRef = useRef(id);
  const idRef = useRef(id);
  const contextRef = useRef<{ source: HistorySource; playlistId?: string }>({ source: 'direct' });
  const autoAdvanceRef = useRef(false);

  const [entry, setEntry] = useState<MediaEntry | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<{
    entryId: string;
    message: string;
    status?: number;
  } | null>(null);
  const [seekDraft, setSeekDraft] = useState<number | null>(null);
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
        setError({
          entryId: id,
          message: getErrorMessage(err, '作品加载失败'),
          status: axios.isAxiosError(err) ? err.response?.status : undefined,
        });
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

  return { entry, loading, error, seekDraft, setSeekDraft, autoAdvanceRef, contextRef };
}
