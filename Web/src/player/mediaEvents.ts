import type { PlayMode } from './types';
import { pending, clampSeekTarget } from './media';
import { applyVideoAspect } from './video';
import { applyAudioParams } from './audioGraph';
import { report } from './history';
import { persistPlaybackSession } from './persistence';
import { setMediaPlaybackState, updateMediaSession, syncPositionState } from './mediaSession';
import { pickShuffleIndex } from './queue';
import { snapshot, update } from './state';

/** ended 兜底：离结尾还差 1 秒以上的 ended 视为误触发。 */
const ENDED_GUARD_SEC = 1;

const MEDIA_ERR_SRC_NOT_SUPPORTED = 4;

let lastSessionPersistAt = 0;

/** 两个元素共用同一套事件处理；用 mode 守卫，非当前元素的噪声事件全部忽略。 */
export function bindMediaEvents(media: HTMLMediaElement, mode: PlayMode, goToIndex: (index: number) => void): void {
  const isActive = () => snapshot.mode === mode;

  media.addEventListener('loadedmetadata', () => {
    if (!isActive()) return;
    const duration = Number.isFinite(media.duration) ? media.duration : 0;
    const target = pending.seekSec;
    pending.seekSec = null;
    const applied = clampSeekTarget(target, duration);
    if (applied > 0) {
      try {
        media.currentTime = applied;
      } catch {
        // 忽略 seek 失败，从 0 播
      }
    }
    update({ duration, currentSec: applied > 0 ? applied : media.currentTime });
    if (mode === 'video') applyVideoAspect();
    // load() 之后浏览器可能把会话信息清掉，这里重新确认元数据与状态
    if (snapshot.current) updateMediaSession(snapshot.current);
    syncPositionState();
    const autoPlay = pending.autoPlay;
    pending.autoPlay = true;
    if (media.paused && autoPlay) void media.play().catch(() => undefined);
  });

  // seek 完成（包括暂停时拖动进度条）后刷新系统媒体面板的进度
  media.addEventListener('seeked', () => {
    if (!isActive()) return;
    syncPositionState();
    persistPlaybackSession();
  });

  media.addEventListener('durationchange', () => {
    if (!isActive()) return;
    const duration = Number.isFinite(media.duration) ? media.duration : 0;
    if (duration > 0 && Math.abs(duration - snapshot.duration) > 0.5) update({ duration });
  });

  media.addEventListener('timeupdate', () => {
    if (!isActive()) return;
    update({ currentSec: media.currentTime });
    syncPositionState();
    // 顺带刷新会话里的进度（最多 3 秒一次，避免频繁写 sessionStorage）
    if (Date.now() - lastSessionPersistAt > 3000) {
      lastSessionPersistAt = Date.now();
      persistPlaybackSession();
    }
  });

  media.addEventListener('play', () => {
    if (!isActive()) return;
    // 用户手势后恢复 AudioContext 并确保增益仍生效
    if (snapshot.current) applyAudioParams(snapshot.current);
    update({ playing: true, ended: false });
    setMediaPlaybackState('playing');
    persistPlaybackSession();
  });

  // playing：真正开始出声（含切歌/切档/模式切换后重新 load 完成）。
  // 切歌、切音质、音视频切换都会走 media.src + load()，浏览器在这一步可能把
  // Media Session 的会话状态短暂置为 empty/paused，这里再确认一次元数据与状态。
  media.addEventListener('playing', () => {
    if (!isActive()) return;
    if (!snapshot.playing) update({ playing: true, ended: false });
    if (snapshot.current) updateMediaSession(snapshot.current);
    setMediaPlaybackState('playing');
    syncPositionState();
  });

  media.addEventListener('pause', () => {
    if (!isActive()) return;
    if (!snapshot.playing) return;
    update({ playing: false });
    setMediaPlaybackState('paused');
    // 暂停时也刷新一次位置（暂停状态下不会再触发 timeupdate）
    syncPositionState();
    persistPlaybackSession();
    report();
  });

  media.addEventListener('ended', () => {
    if (!isActive()) return;
    const duration = Number.isFinite(media.duration) ? media.duration : 0;
    // 兜底守卫：进度明显没到结尾却收到 ended，多半是切档 seek 引起的误触发
    if (duration > 0 && media.currentTime < duration - ENDED_GUARD_SEC) return;
    report({ force: true });
    const { queue, index, repeatMode } = snapshot;

    // 单曲播放：播完就停，并把进度归零，方便再点播放时从头开始
    if (repeatMode === 'single') {
      try {
        media.currentTime = 0;
      } catch {
        // 忽略
      }
      update({ playing: false, currentSec: 0, ended: true });
      return;
    }
    // 单曲循环：重头再来
    if (repeatMode === 'one') {
      media.currentTime = 0;
      update({ currentSec: 0, ended: false });
      void media.play().catch(() => undefined);
      return;
    }
    // 列表播放：顺序播到底就停，不回到开头
    if (repeatMode === 'sequential') {
      if (queue.length > 1 && index >= 0 && index < queue.length - 1) {
        goToIndex(index + 1);
        return;
      }
      try {
        media.currentTime = 0;
      } catch {
        // 忽略
      }
      update({ playing: false, currentSec: 0, ended: true });
      return;
    }

    if (queue.length > 1 && index >= 0 && index < queue.length) {
      if (repeatMode === 'shuffle') {
        goToIndex(pickShuffleIndex(index, queue.length));
        return;
      }
      goToIndex((index + 1) % queue.length);
      return;
    }
    // 队列只有一首时的列表循环 / 随机，等价于单曲循环
    media.currentTime = 0;
    update({ currentSec: 0, ended: false });
    void media.play().catch(() => undefined);
  });

  media.addEventListener('error', () => {
    if (!isActive()) return;
    if (!snapshot.current) return;
    const code = media.error?.code;
    update({
      playing: false,
      error:
        mode === 'video'
          ? code === MEDIA_ERR_SRC_NOT_SUPPORTED
            ? '视频编码不受浏览器支持，可能仍在转码为通用格式'
            : '视频加载失败，可能是文件缺失或网络异常'
          : code === MEDIA_ERR_SRC_NOT_SUPPORTED
            ? '音频格式不受浏览器支持，可能是该条目还没有可播放的档位'
            : '音频加载失败，可能该音质档位暂不可用',
    });
  });
}
