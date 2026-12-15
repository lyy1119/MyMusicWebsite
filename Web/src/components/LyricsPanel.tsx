import { memo, useEffect, useMemo, useRef, useState } from 'react';
import { getCurrentTime, getSnapshot } from '../player';
import { findActiveBlock, type LyricBlock } from '../utils/lrc';
import { LyricsLines } from './LyricsLines';

type LyricsStatus = 'loading' | 'ready' | 'empty' | 'error';

interface LyricsPanelProps {
  blocks: LyricBlock[];
  status: LyricsStatus;
  /** 播放器当前条目就是本页条目（storeActive） */
  storeActive: boolean;
  /** 拖动进度条时的预览位置；null 表示没在拖动 */
  seekDraft: number | null;
  onSeek: (seconds: number) => void;
}

/** 短歌词阈值：相邻两句间隔小于它时，关掉高亮过渡并且不做平滑滚动。 */
const FAST_LINE_SEC = 0.35;
/** 连续快速切换时，用瞬时滚动（避免平滑滚动排队导致"追不上"）。 */
const FAST_SWITCH_MS = 400;

/**
 * 歌词面板：**独立的 rAF 同步循环**，不依赖 timeupdate。
 *
 * 设计要点（对应验收标准）：
 * - 每帧主动调用 `getCurrentTime()` 直接读 `HTMLAudioElement.currentTime`，
 *   完全不读由 timeupdate 更新的状态；timeupdate 只服务进度条等普通 UI
 * - 用闭包里的非响应式 `last` 记录上一次索引，**只有索引变化才 setState**
 * - 循环只在「本页条目就是当前播放条目」时运行；切歌/离开页面/暂停都会按 effect
 *   依赖重建或清理，不会出现多个循环并存
 * - 暂停、拖动、缓冲、倍速都不需要特殊处理：暂停/缓冲时 currentTime 不动，
 *   索引自然不变；倍速下 currentTime 更快，按真实时间算索引；拖动时用 draft 预览
 * - 页面隐藏时浏览器会自动暂停 rAF，回到前台后的第一帧立即按最新位置重新校准
 * - 歌词高亮即时切换；对 50–200ms 的短歌词关闭 CSS 过渡并用瞬时滚动，
 *   保证它们能完整显示、且滚动动画不阻塞后续切换
 */
export const LyricsPanel = memo(function LyricsPanel({
  blocks,
  status,
  storeActive,
  seekDraft,
  onSeek,
}: LyricsPanelProps) {
  const boxRef = useRef<HTMLDivElement | null>(null);
  const lineRefs = useRef<(HTMLParagraphElement | null)[]>([]);
  const [activeIndex, setActiveIndex] = useState(-1);
  /** 上一次高亮切换的时间戳（非响应式），用于判断是否连续快速切换 */
  const lastSwitchAtRef = useRef(0);
  /** 本次高亮切换是否用了瞬时滚动（推导给 CSS 用） */
  const [instantScroll, setInstantScroll] = useState(false);

  // 拖动时按拖动位置预览；否则跟随逐帧索引（不在这里做逐帧，见下面的 effect）
  const previewIndex = useMemo(() => {
    if (seekDraft == null) return null;
    return findActiveBlock(blocks, seekDraft);
  }, [blocks, seekDraft]);

  // ---------------- 核心：独立的 rAF 歌词同步循环 ----------------
  useEffect(() => {
    // 离开本条目 / 没有歌词时直接停掉，避免空转与多循环
    if (!storeActive || blocks.length === 0) {
      setActiveIndex(-1);
      return;
    }

    let raf = 0;
    let stopped = false;
    let last = -2;
    let lastIdleCheck = 0;

    const tick = () => {
      if (stopped) return;
      // 暂停时没必要每帧都算：降频到 ~150ms 一次（拖动/seek 后的校准仍然及时）
      if (!getSnapshot().playing) {
        const now = performance.now();
        if (now - lastIdleCheck < 150) {
          raf = requestAnimationFrame(tick);
          return;
        }
        lastIdleCheck = now;
      }
      // 直接用底层媒体时钟，不经 timeupdate
      const index = findActiveBlock(blocks, getCurrentTime());
      if (index !== last) {
        last = index;
        setActiveIndex(index);
      }
      raf = requestAnimationFrame(tick);
    };

    raf = requestAnimationFrame(tick);
    return () => {
      stopped = true;
      if (raf) cancelAnimationFrame(raf);
    };
  }, [blocks, storeActive]);

  // 实际渲染用的索引：拖动预览优先
  const shownIndex = useMemo(() => {
    const index = previewIndex ?? activeIndex;
    if (blocks.length === 0) return -1;
    return Math.min(Math.max(index, -1), blocks.length - 1);
  }, [previewIndex, activeIndex, blocks.length]);

  // 当前句是否是「短歌词」（与下一句的间隔很小）
  const isFastLine = useMemo(() => {
    if (shownIndex < 0) return false;
    const next = blocks[shownIndex + 1];
    if (!next) return false;
    return next.time - blocks[shownIndex].time < FAST_LINE_SEC;
  }, [blocks, shownIndex]);

  // 把当前行滚到容器中部；高亮与滚动解耦：
  // 高亮已经由 state 即时生效，这里的滚动不会阻塞后续的高亮更新。
  useEffect(() => {
    if (shownIndex < 0) return;
    const box = boxRef.current;
    const line = lineRefs.current[shownIndex];
    if (!box || !line) return;

    const now = Date.now();
    const fast = now - lastSwitchAtRef.current < FAST_SWITCH_MS || isFastLine;
    lastSwitchAtRef.current = now;
    setInstantScroll(fast);

    const top = line.offsetTop - box.clientHeight / 2 + line.offsetHeight / 2;
    box.scrollTo({ top: Math.max(0, top), behavior: fast ? 'auto' : 'smooth' });
  }, [shownIndex, isFastLine]);

  return (
    <section className="lyrics" aria-label="歌词">
      <h2 className="panel__title">歌词</h2>
      {status === 'loading' && <p className="lyrics__hint">歌词加载中…</p>}
      {status === 'empty' && <p className="lyrics__hint">暂无歌词</p>}
      {status === 'error' && <p className="lyrics__hint">歌词加载失败</p>}
      {status === 'ready' && (
        <div
          className={`lyrics__box${isFastLine || instantScroll ? ' is-fast' : ''}`}
          ref={boxRef}
        >
          <LyricsLines
            blocks={blocks}
            activeIndex={shownIndex}
            onSeek={onSeek}
            onBlockRef={(index, element) => {
              lineRefs.current[index] = element;
            }}
          />
        </div>
      )}
    </section>
  );
});
