import type { EntryKind, PlayQueueItem, Quality } from '../api/types';

/** 播放模式：audio 用全局 <audio>，video 用全局 <video>。 */
export type PlayMode = 'audio' | 'video';

/**
 * 循环方式：
 *   single     单曲播放：播完当前这一首就停
 *   sequential 列表播放：按队列顺序播完整个列表后停止
 *   all        列表循环：播完最后一首回到第一首
 *   shuffle    随机播放：自动切歌时随机挑一首
 *   one        单曲循环：当前这首反复播放
 */
export type RepeatMode = 'single' | 'sequential' | 'all' | 'shuffle' | 'one';

export const REPEAT_MODES: RepeatMode[] = ['single', 'sequential', 'all', 'shuffle', 'one'];

export const REPEAT_LABELS: Record<RepeatMode, string> = {
  single: '单曲播放',
  sequential: '列表播放',
  all: '列表循环',
  shuffle: '随机播放',
  one: '单曲循环',
};

export interface AudioProcessingParams {
  /** 线性振幅增益。1 表示保持原始响度。 */
  gain: number;
}

export interface PlayerTrack extends AudioProcessingParams {
  hls?: Record<string, string>;
  /** 上传者允许的画质白名单；undefined 表示不限制 */
  allowedQualities?: { audio?: string[]; video?: string[] } | null;
  id: string;
  title: string;
  artist: string | null;
  /** 专辑名（Media Session 的 album 字段用） */
  album?: string | null;
  kind: EntryKind;
  durationMs: number | null;
  qualities: Quality[];
  /** 是否已有网页通用视频版本 / 低码率版本（MV 的清晰度切换依赖它） */
  hasWebVideo?: boolean;
  hasWebVideo720?: boolean;
  hasWebVideoLow?: boolean;
  /** 原始文件可直接播放（提供「原画」档） */
  hasOriginalVideo?: boolean;
  originalVideoLabel?: string | null;
}

export interface PlayerSnapshot {
  current: PlayerTrack | null;
  mode: PlayMode;
  playing: boolean;
  /** 当前播放位置（秒） */
  currentSec: number;
  /** 当前曲目已播放结束并停在队列末尾（仅单曲播放 / 列表播放停住时置真） */
  ended: boolean;
  /** 媒体时长（秒）；元数据未就绪时退回条目记录时长 */
  duration: number;
  error: string | null;
  queue: PlayQueueItem[];
  index: number;
  /** 离开播放页后的视频小窗是否展开（用户可以关掉它） */
  miniVideoOpen: boolean;
  /** 当前码率/清晰度；null 表示自动（音频走 AAC 兜底，视频走网页通用版） */
  quality: string | null;
  /** 循环方式 */
  repeatMode: RepeatMode;
  /** 输出音量 0..1 */
  volume: number;
}
