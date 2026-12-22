import { recordHistory, recordHistoryKeepalive } from '../api/history';

import type { HistorySource, RecordHistoryPayload } from '../api/types';

import { activeEl } from './media';

import { snapshot } from './state';

const REPORT_DEDUPE_MS = 5_000;

/** 进度上报上下文（source / playlist_id 由播放入口决定）。 */
let reportContext: { source: HistorySource; playlistId?: string } = { source: 'direct' };
let lastReport = { posMs: -1, at: 0 };

export function resetReport(): void {
  lastReport = { posMs: -1, at: 0 };
}

/* ------------------------------ 进度上报 ------------------------------ */

export function report(opts?: { keepalive?: boolean; force?: boolean; completed?: boolean }): void {
  const track = snapshot.current;
  if (!track) return;
  const media = activeEl();
  const positionMs = Math.round(media.currentTime * 1000);
  if (!Number.isFinite(positionMs) || positionMs <= 0) return;
  const liveDuration = Number.isFinite(media.duration) ? media.duration : 0;
  const durationMs = Math.round(
    (liveDuration > 0 ? liveDuration : (track.durationMs ?? 0) / 1000) * 1000,
  );
  // 同一位置 5 秒内不重复写库（暂停/切歌/隐藏页面可能连续触发）
  if (
    !opts?.force &&
    lastReport.posMs === positionMs &&
    Date.now() - lastReport.at < REPORT_DEDUPE_MS
  ) {
    return;
  }
  lastReport = { posMs: positionMs, at: Date.now() };

  const payload: RecordHistoryPayload = {
    entry_id: track.id,
    position_ms: positionMs,
    duration_ms: Math.max(0, durationMs),
    source: reportContext.source,
    ...(reportContext.playlistId ? { playlist_id: reportContext.playlistId } : {}),
    // 切歌/停止时标记完成：这一首不再作为「继续播放」的续播点
    ...(opts?.completed ? { completed: true } : {}),
  };
  if (opts?.keepalive) recordHistoryKeepalive(payload);
  else void recordHistory(payload).catch(() => undefined);
}

export function setContext(next: { source: HistorySource; playlistId?: string }): void {
  reportContext = { source: next.source, playlistId: next.playlistId };
}

/** 页面隐藏/卸载前的补报（供 PlayPage 之外的场景复用）。 */
export function flushProgress(): void {
  report({ keepalive: true });
}
