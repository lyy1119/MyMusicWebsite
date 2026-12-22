import { videoEl } from './media';
import { snapshot } from './state';

/* ------------------------------ 视频挂载点 ------------------------------ */

let videoSlotHost: HTMLElement | null = null;
let videoSlotOwner: object | null = null;
let videoBoxRaf: number | null = null;

/**
 * 把全局 <video> 定位到占位容器上。
 *
 * 这里刻意不搬动 DOM 节点：把正在播放的 <video> 从一个容器 appendChild 到另一个容器时，
 * 部分浏览器不会重绘首帧（表现为标题页黑屏，直到元素再次被搬动），而且会受祖先元素
 * transform / 布局未稳定的影响。改成「节点常驻 body、用 position: fixed 覆盖占位框」，
 * 只改几何不改树结构，稳定得多。
 */
function syncVideoBox(): void {
  const host = videoSlotHost;
  if (!host || !host.isConnected) {
    videoEl.style.opacity = '0';
    return;
  }
  const rect = host.getBoundingClientRect();
  const viewportH = window.innerHeight || document.documentElement.clientHeight || 0;
  const visible = rect.width > 1 && rect.height > 1 && rect.bottom > 0 && rect.top < viewportH;
  if (!visible) {
    videoEl.style.opacity = '0';
    return;
  }
  const radius = window.getComputedStyle(host).borderRadius;
  videoEl.style.left = `${Math.round(rect.left)}px`;
  videoEl.style.top = `${Math.round(rect.top)}px`;
  videoEl.style.width = `${Math.round(rect.width)}px`;
  videoEl.style.height = `${Math.round(rect.height)}px`;
  if (radius) videoEl.style.borderRadius = radius;
  videoEl.style.opacity = '1';
}

function isElementFullscreen(el: Element): boolean {
  return typeof document !== 'undefined' && document.fullscreenElement === el;
}

function startVideoBoxLoop(): void {
  if (videoBoxRaf !== null) return;
  const step = () => {
    // 视频元素自身进入全屏时由浏览器接管布局，此时不要写死内联几何
    if (!isElementFullscreen(videoEl)) syncVideoBox();
    videoBoxRaf = requestAnimationFrame(step);
  };
  videoBoxRaf = requestAnimationFrame(step);
}

/* ------------------------- 视频自身的全屏（原生） ------------------------- */

export function isVideoFullscreen(): boolean {
  return isElementFullscreen(videoEl);
}

export function canUseVideoFullscreen(): boolean {
  return typeof videoEl.requestFullscreen === 'function';
}

/** 让 <video> 自身进入全屏：使用浏览器原生视频全屏，界面由浏览器提供。 */
export async function enterVideoFullscreen(): Promise<void> {
  if (!canUseVideoFullscreen()) throw new Error('当前浏览器不支持视频全屏');
  // 全屏时只能看到视频本身，临时打开原生控件，否则无法暂停/拖动
  videoEl.controls = true;
  try {
    await videoEl.requestFullscreen();
  } catch (err) {
    videoEl.controls = false;
    throw err;
  }
}

export async function exitVideoFullscreen(): Promise<void> {
  if (isVideoFullscreen()) await document.exitFullscreen();
}

// 退出全屏（含用户按 Esc）后恢复我们的控制方式
if (typeof document !== 'undefined') {
  document.addEventListener('fullscreenchange', () => {
    if (document.fullscreenElement === videoEl) return;
    videoEl.controls = false;
    syncVideoBox();
  });
}

function stopVideoBoxLoop(): void {
  if (videoBoxRaf === null) return;
  cancelAnimationFrame(videoBoxRaf);
  videoBoxRaf = null;
}

/** 认领：视频覆盖到指定占位容器（播放页大画面 / MiniPlayer 小窗）。 */
export function claimVideoSlot(owner: object, host: HTMLElement): void {
  videoSlotOwner = owner;
  videoSlotHost = host;
  videoEl.classList.add('is-visible');
  // 小窗要盖在 mini-player 之上；播放页大画面则压在顶栏/底栏之下，避免滚动时盖住导航
  videoEl.style.zIndex = host.closest('.mini-player') ? '31' : '15';
  syncVideoBox();
  startVideoBoxLoop();
  applyVideoAspect();
  if (snapshot.mode === 'video' && snapshot.playing && videoEl.paused) {
    void videoEl.play().catch(() => undefined);
  }
}

/** 占位容器卸载时调用；只有当前认领者才真正释放，避免互相踩。 */
export function releaseVideoSlot(owner: object): void {
  if (videoSlotOwner !== owner) return;
  videoSlotOwner = null;
  videoSlotHost = null;
  stopVideoBoxLoop();
  videoEl.classList.remove('is-visible');
  syncVideoBox();
  applyVideoAspect();
}

export function applyVideoAspect(): void {
  if (!videoSlotHost) return;
  const width = videoEl.videoWidth;
  const height = videoEl.videoHeight;
  if (width > 0 && height > 0) {
    videoSlotHost.style.setProperty('--video-aspect', `${width} / ${height}`);
  }
}

/**
 * 排查用：在控制台执行 __playerDebug() 能看到视频元素与占位框的真实状态。
 * 常见问题（黑屏）可以据此判断是「没解码」还是「位置/尺寸不对」。
 */
if (typeof window !== 'undefined') {
  (window as unknown as Record<string, unknown>).__playerDebug = () => {
    const host = videoSlotHost;
    const rect = host?.getBoundingClientRect();
    return {
      mode: snapshot.mode,
      playing: snapshot.playing,
      readyState: videoEl.readyState,
      networkState: videoEl.networkState,
      paused: videoEl.paused,
      currentTime: videoEl.currentTime,
      duration: videoEl.duration,
      videoWidth: videoEl.videoWidth,
      videoHeight: videoEl.videoHeight,
      errorCode: videoEl.error?.code ?? null,
      src: videoEl.currentSrc || videoEl.getAttribute('src'),
      hostClass: host?.className ?? null,
      hostConnected: host?.isConnected ?? null,
      hostRect: rect
        ? { x: Math.round(rect.x), y: Math.round(rect.y), w: Math.round(rect.width), h: Math.round(rect.height) }
        : null,
      videoStyle: {
        opacity: videoEl.style.opacity,
        left: videoEl.style.left,
        top: videoEl.style.top,
        width: videoEl.style.width,
        height: videoEl.style.height,
        zIndex: videoEl.style.zIndex,
      },
    };
  };
}
