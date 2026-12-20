import { useEffect, type RefObject } from 'react';

/**
 * 播放页整体高度适配。
 *
 * 目标：让「播放组件 + 其它组件」的总高度落在当前可视高度内，
 * 避免播放页出现纵向滚动。做法是按类型动态收缩可变元素：
 * - 歌曲：先缩封面（上限沿用原有 UI 的 min(62vw, 272px)），再缩歌词框高度
 * - MV：先缩视频舞台高度（按视频实际宽高比同步收窄宽度），歌词框同样可缩
 *
 * 仅用窗口 resize 与少量依赖触发（不用 ResizeObserver 观察被改尺寸的元素，避免循环）。
 */

interface PlayFitOptions {
  /** 视频模式（MV 画面） */
  videoMode: boolean;
  /** 单列布局（非 split）：播放组件与歌词上下排布 */
  stacked: boolean;
  /** 网页全屏时不做适配（全屏有独立布局） */
  disabled: boolean;
}

/** 封面允许的最大尺寸：与原有 UI 一致（min(62vw, 272px)） */
function maxCoverSize(): number {
  return Math.min(window.innerWidth * 0.62, 272);
}

/** 封面最小尺寸（再小就没法看封面了） */
const MIN_COVER = 96;
/** 歌词框最小高度 */
const MIN_LYRICS = 120;
/** 舞台最小高度 */
const MIN_STAGE = 120;

/** 当前可用于播放页内容的高度（视口 - 顶栏 - 底部导航 - 页面上下内边距 - 余量） */
function availableHeight(root: HTMLElement): number {
  const topbar = document.querySelector('.topbar');
  const topbarH = topbar ? topbar.getBoundingClientRect().height : 0;
  const dock = root.closest('.app')?.querySelector('.docknav');
  const dockH = dock ? dock.getBoundingClientRect().height : 0;
  const main = root.closest('.app-main');
  const cs = main ? getComputedStyle(main) : null;
  const padTop = cs ? parseFloat(cs.paddingTop) || 0 : 16;
  const padBottom = cs ? parseFloat(cs.paddingBottom) || 0 : 26;
  const avail = window.innerHeight - topbarH - dockH - padTop - padBottom - 12;
  return Math.max(240, Math.floor(avail));
}

/** 读取舞台的宽高比（播放器会把视频实际比例写进 --video-aspect） */
function stageAspect(stage: HTMLElement): number {
  const computed = getComputedStyle(stage).aspectRatio;
  if (computed && computed !== 'auto') {
    const ratio = ratioOf(computed);
    if (ratio) return ratio;
  }
  const raw = stage.style.getPropertyValue('--video-aspect');
  const ratio = ratioOf(raw);
  return ratio ?? 16 / 9;
}

function ratioOf(text: string): number | null {
  const parts = text.split('/');
  if (parts.length === 2) {
    const w = parseFloat(parts[0]);
    const h = parseFloat(parts[1]);
    if (w > 0 && h > 0) return w / h;
  }
  const value = parseFloat(text);
  return value > 0 && Number.isFinite(value) ? value : null;
}

/**
 * @param ref 播放页根节点（.play）
 * @param opts 当前布局形态
 * @param deps 额外需要在变化时重新适配的依赖（例如条目 id、歌词状态、时长）
 */
export function usePlayFit(
  ref: RefObject<HTMLElement | null>,
  opts: PlayFitOptions,
  deps: unknown[],
): void {
  const { videoMode, stacked, disabled } = opts;

  useEffect(() => {
    const root = ref.current;
    if (!root) return;

    let raf = 0;

    const apply = () => {
      // 先把自定义变量/内联尺寸清掉，恢复到 CSS 默认值再测量
      root.style.removeProperty('--cover-size');
      root.style.removeProperty('--lyrics-box-h');
      const stage = root.querySelector<HTMLElement>('.player__stage');
      if (stage) {
        stage.style.width = '';
        stage.style.height = '';
      }
      if (disabled) return;

      // 窄屏无论用户选了哪种布局，实际都是上下排布
      const stackedNow = stacked || videoMode || window.innerWidth < 900;
      const avail = availableHeight(root);
      const player = root.querySelector<HTMLElement>('.player');
      if (!player) return;
      const lyrics = root.querySelector<HTMLElement>('.lyrics');
      const box = root.querySelector<HTMLElement>('.lyrics__box');
      const cover = root.querySelector<HTMLElement>('.player__cover');
      const gap = stackedNow && lyrics ? parseFloat(getComputedStyle(root).rowGap) || 0 : 0;

      /** 总高度超出可视高度的量（正数表示需要收缩） */
      const overflow = () => {
        const playerH = player.offsetHeight;
        const lyricsH = lyrics ? lyrics.offsetHeight : 0;
        const total = stackedNow ? playerH + gap + lyricsH : Math.max(playerH, lyricsH);
        return total - avail;
      };

      if (videoMode && stage) {
        // ---- MV：按「可用高度 - 控制条等固定部分」收缩视频舞台 ----
        const playerH = player.offsetHeight;
        const stageH = stage.offsetHeight;
        const chrome = Math.max(0, playerH - stageH);
        const maxStageH = Math.max(MIN_STAGE, avail - chrome);
        const ratio = stageAspect(stage);
        const maxWidth = player.clientWidth || stage.parentElement?.clientWidth || stage.offsetWidth;
        let height = Math.min(maxStageH, stage.offsetHeight || maxStageH);
        let width = height * ratio;
        if (width > maxWidth && maxWidth > 0) {
          width = maxWidth;
          height = width / ratio;
        }
        // 尺寸没变化就不写内联样式，避免无谓的重排
        if (Math.abs(height - stage.offsetHeight) > 1 || Math.abs(width - stage.offsetWidth) > 1) {
          stage.style.width = `${Math.round(width)}px`;
          stage.style.height = `${Math.round(height)}px`;
        }
      } else if (cover) {
        // ---- 歌曲：先缩封面（不能超过原有 UI 的最大尺寸）----
        const currentCover = cover.getBoundingClientRect().width || maxCoverSize();
        let excess = overflow();
        if (excess > 0) {
          const next = Math.max(MIN_COVER, Math.min(maxCoverSize(), Math.floor(currentCover - excess)));
          if (next < currentCover) root.style.setProperty('--cover-size', `${next}px`);
        }
      }

      // ---- 歌词框：还不够就继续压缩高度 ----
      if (box && lyrics) {
        let excess = overflow();
        if (excess > 0) {
          const currentBox = box.getBoundingClientRect().height;
          const next = Math.max(MIN_LYRICS, Math.floor(currentBox - excess));
          if (next < currentBox - 1) root.style.setProperty('--lyrics-box-h', `${next}px`);
        }
      }
    };

    const schedule = () => {
      cancelAnimationFrame(raf);
      raf = requestAnimationFrame(apply);
    };

    schedule();
    window.addEventListener('resize', schedule);
    return () => {
      window.removeEventListener('resize', schedule);
      cancelAnimationFrame(raf);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [videoMode, stacked, disabled, ...deps]);
}
